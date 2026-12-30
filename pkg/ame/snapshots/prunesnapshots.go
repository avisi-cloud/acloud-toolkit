package snapshots

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	volumesnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/client-go/dynamic"

	"github.com/avisi-cloud/acloud-toolkit/pkg/k8s"
	"github.com/avisi-cloud/acloud-toolkit/pkg/table"
)

const (
	managedByLabelKey = "app.kubernetes.io/managed-by"

	day = 24 * time.Hour
)

type PruneOpts struct {
	// OlderThan is the minimum age of the snapshots to delete, in days (30d) or as a Go duration (720h).
	OlderThan     string
	Namespace     string
	AllNamespaces bool
	DryRun        bool
}

// Prune deletes the VolumeSnapshots older than opts.OlderThan. See selectSnapshotsToPrune for the snapshots it keeps.
func Prune(ctx context.Context, opts PruneOpts) error {
	olderThan, err := parseAge(opts.OlderThan)
	if err != nil {
		return err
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
	namespace, err := resolveNamespace(kubeconfig, opts.Namespace, opts.AllNamespaces)
	if err != nil {
		return err
	}
	return pruneSnapshots(ctx, client, namespace, olderThan, opts.DryRun)
}

// parseAge parses a positive age in whole days (30d) or as a Go duration (720h).
func parseAge(value string) (time.Duration, error) {
	var age time.Duration
	if daysValue, ok := strings.CutSuffix(value, "d"); ok {
		const maxDays = math.MaxInt64 / int64(day)
		days, err := strconv.ParseInt(daysValue, 10, 64)
		if err != nil || days > maxDays || days < -maxDays {
			return 0, fmt.Errorf("invalid age %q: the number of days must be a whole number of at most %d", value, maxDays)
		}
		age = time.Duration(days) * day
	} else {
		var err error
		if age, err = time.ParseDuration(value); err != nil {
			return 0, fmt.Errorf("invalid age %q: use days (30d) or a Go duration (720h)", value)
		}
	}
	if age <= 0 {
		return 0, fmt.Errorf("invalid age %q: must be greater than zero", value)
	}
	return age, nil
}

func pruneSnapshots(ctx context.Context, client dynamic.Interface, namespace string, olderThan time.Duration, dryRun bool) error {
	allSnapshots, err := listVolumeSnapshots(ctx, client, namespace, "")
	if err != nil {
		return err
	}
	now := time.Now()
	snapshotsToDelete := selectSnapshotsToPrune(allSnapshots, now.Add(-olderThan))
	if len(snapshotsToDelete) == 0 {
		fmt.Println("No snapshots found to prune")
		return nil
	}

	body := make([][]string, 0, len(snapshotsToDelete))
	for _, snapshot := range snapshotsToDelete {
		body = append(body, []string{
			snapshot.GetNamespace(),
			snapshot.GetName(),
			*snapshot.Spec.Source.PersistentVolumeClaimName,
			duration.HumanDuration(now.Sub(snapshot.GetCreationTimestamp().Time)),
		})
	}
	table.Print([]string{"Namespace", "Name", "Source PVC", "Age"}, body)

	if dryRun {
		fmt.Printf("\n%d snapshot(s) would be deleted (dry-run). Use --dry-run=false to delete them.\n", len(snapshotsToDelete))
		return nil
	}

	fmt.Printf("\nDeleting %d snapshot(s)...\n", len(snapshotsToDelete))
	return deleteSnapshots(ctx, client, snapshotsToDelete)
}

// selectSnapshotsToPrune returns the prunable snapshots created before cutoff, except for the newest ready one of each
// source PVC.
//
// Only prunable snapshots count for the newest ready one. If a snapshot managed by another tool counted as well, all
// other snapshots of the PVC could be deleted, and the last usable one would be gone once that tool cleans up its own.
func selectSnapshotsToPrune(allSnapshots []volumesnapshotv1.VolumeSnapshot, cutoff time.Time) []volumesnapshotv1.VolumeSnapshot {
	newestReady := map[types.NamespacedName]volumesnapshotv1.VolumeSnapshot{}
	for _, snapshot := range allSnapshots {
		if !isPrunable(snapshot) || !isReady(snapshot) {
			continue
		}
		pvc := sourcePVC(snapshot)
		if newest, ok := newestReady[pvc]; !ok || snapshot.CreationTimestamp.After(newest.CreationTimestamp.Time) {
			newestReady[pvc] = snapshot
		}
	}

	var selected []volumesnapshotv1.VolumeSnapshot
	for _, snapshot := range allSnapshots {
		if !isPrunable(snapshot) || !snapshot.CreationTimestamp.Time.Before(cutoff) {
			continue
		}
		if newest, ok := newestReady[sourcePVC(snapshot)]; ok && newest.GetName() == snapshot.GetName() {
			continue
		}
		selected = append(selected, snapshot)
	}
	return selected
}

// isPrunable reports whether prune may delete the snapshot, regardless of its age. Snapshots that are already being
// deleted are left out too, so they never count as the newest ready snapshot of a PVC.
func isPrunable(snapshot volumesnapshotv1.VolumeSnapshot) bool {
	pvcName := snapshot.Spec.Source.PersistentVolumeClaimName
	_, managed := snapshot.GetLabels()[managedByLabelKey]
	return pvcName != nil && *pvcName != "" &&
		len(snapshot.GetOwnerReferences()) == 0 &&
		!managed &&
		snapshot.GetDeletionTimestamp() == nil
}

func isReady(snapshot volumesnapshotv1.VolumeSnapshot) bool {
	return snapshot.Status != nil && snapshot.Status.ReadyToUse != nil && *snapshot.Status.ReadyToUse
}

// sourcePVC returns the source PVC of a prunable snapshot.
func sourcePVC(snapshot volumesnapshotv1.VolumeSnapshot) types.NamespacedName {
	return types.NamespacedName{Namespace: snapshot.GetNamespace(), Name: *snapshot.Spec.Source.PersistentVolumeClaimName}
}
