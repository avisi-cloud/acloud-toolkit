package snapshots

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	volumesnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/client-go/dynamic"
	"k8s.io/utils/ptr"

	"github.com/avisi-cloud/acloud-toolkit/pkg/k8s"
	"github.com/avisi-cloud/acloud-toolkit/pkg/table"
)

// List prints the VolumeSnapshots in the namespace (or all namespaces). When batchID is set, only snapshots of that
// batch (labeled SnapshotBatchLabelKey=batchID) are listed.
func List(ctx context.Context, namespace string, allNamespaces, fetchSnapshotHandle bool, batchID string) error {
	labelSelector := ""
	if batchID != "" {
		if err := ValidateSnapshotBatchID(batchID); err != nil {
			return err
		}
		labelSelector = SnapshotBatchLabelSelector(batchID)
	}
	kubeconfig, err := k8s.GetClientConfig()
	if err != nil {
		return err
	}
	config, err := kubeconfig.ClientConfig()
	if err != nil {
		return err
	}
	client, err := dynamic.NewForConfig(config)
	if err != nil {
		return err
	}
	namespace, err = resolveNamespace(kubeconfig, namespace, allNamespaces)
	if err != nil {
		return err
	}

	listSnapshots, err := listVolumeSnapshots(ctx, client, namespace, labelSelector)
	if err != nil {
		return err
	}

	header := []string{"Namespace", "Name", "Ready", "Source", "Restoresize", "Classname", "Content", "Age", "Batch"}
	if fetchSnapshotHandle {
		header = append(header, "Snapshot Handle")
	}
	now := time.Now()
	body := make([][]string, 0, len(listSnapshots))
	for _, snapshot := range listSnapshots {
		row := listTableRow(snapshot, now)
		if fetchSnapshotHandle {
			snapshotHandle, err := getSnapshotHandle(ctx, getVolumeSnapshotContentNameForSnapshot(snapshot), client)
			if err != nil {
				return err
			}
			row = append(row, snapshotHandle)
		}
		body = append(body, row)
	}
	table.Print(header, body)

	return nil
}

func listTableRow(snapshot volumesnapshotv1.VolumeSnapshot, now time.Time) []string {
	sourceName := ""
	if snapshot.Spec.Source.PersistentVolumeClaimName != nil {
		sourceName = fmt.Sprintf("pvc/%s", *snapshot.Spec.Source.PersistentVolumeClaimName)
	}
	if snapshot.Spec.Source.VolumeSnapshotContentName != nil {
		sourceName = fmt.Sprintf("volumesnapshot/%s", *snapshot.Spec.Source.VolumeSnapshotContentName)
	}
	restoreSize := ""
	if snapshot.Status != nil && snapshot.Status.RestoreSize != nil {
		restoreSize = snapshot.Status.RestoreSize.String()
	}
	return []string{
		snapshot.GetNamespace(),
		snapshot.GetName(),
		strconv.FormatBool(isReady(snapshot)),
		sourceName,
		restoreSize,
		ptr.Deref(snapshot.Spec.VolumeSnapshotClassName, ""),
		getVolumeSnapshotContentNameForSnapshot(snapshot),
		duration.HumanDuration(now.Sub(snapshot.GetCreationTimestamp().Time)),
		snapshot.GetLabels()[SnapshotBatchLabelKey],
	}
}

// getSnapshotHandle returns an empty string if the content has no handle yet or no longer exists, for example because
// the snapshot is being deleted.
func getSnapshotHandle(ctx context.Context, contentName string, client dynamic.Interface) (string, error) {
	if contentName == "" {
		return "", nil
	}
	content, err := geVolumeSnapshotContent(ctx, client, contentName)
	if errors.Is(err, ErrNoVolumeSnapshotContentFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if content.Status != nil && content.Status.SnapshotHandle != nil {
		return *content.Status.SnapshotHandle, nil
	}
	return ptr.Deref(content.Spec.Source.SnapshotHandle, ""), nil
}

func getVolumeSnapshotContentNameForSnapshot(snapshot volumesnapshotv1.VolumeSnapshot) string {
	contentName := ""
	if snapshot.Spec.Source.VolumeSnapshotContentName != nil {
		contentName = *snapshot.Spec.Source.VolumeSnapshotContentName
	}
	if snapshot.Status != nil && snapshot.Status.BoundVolumeSnapshotContentName != nil {
		contentName = *snapshot.Status.BoundVolumeSnapshotContentName
	}
	return contentName
}
