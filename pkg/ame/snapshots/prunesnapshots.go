package snapshots

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	volumesnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/client-go/dynamic"
	"k8s.io/utils/ptr"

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
	// IncludeSkipped also prunes the snapshots that are skipped by default, see isSkippedByDefault.
	IncludeSkipped bool
	DryRun         bool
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
	return pruneSnapshots(ctx, client, namespace, olderThan, opts.IncludeSkipped, opts.DryRun)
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

func pruneSnapshots(ctx context.Context, client dynamic.Interface, namespace string, olderThan time.Duration, includeSkipped, dryRun bool) error {
	allSnapshots, err := listVolumeSnapshots(ctx, client, namespace, "")
	if err != nil {
		return err
	}
	now := time.Now()
	snapshotsToDelete := selectSnapshotsToPrune(allSnapshots, now.Add(-olderThan), includeSkipped)
	if len(snapshotsToDelete) == 0 {
		fmt.Println("No snapshots found to prune")
		return nil
	}

	body := make([][]string, 0, len(snapshotsToDelete))
	for _, snapshot := range snapshotsToDelete {
		body = append(body, []string{
			snapshot.GetNamespace(),
			snapshot.GetName(),
			sourcePVCName(snapshot),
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

// selectSnapshotsToPrune returns the snapshots created before cutoff, except for the newest ready one of each source PVC.
// Snapshots that are already being deleted are left out, and never count as the newest ready one.
//
// The newest ready one is determined separately for the snapshots that are skipped by default. If a snapshot managed by
// another tool counted for the others as well, all others could be deleted, and the last usable one would be gone once
// that tool cleans up its own.
func selectSnapshotsToPrune(allSnapshots []volumesnapshotv1.VolumeSnapshot, cutoff time.Time, includeSkipped bool) []volumesnapshotv1.VolumeSnapshot {
	type group struct {
		namespace, pvcName string
		skippedByDefault   bool
	}
	groupOf := func(snapshot volumesnapshotv1.VolumeSnapshot) group {
		return group{snapshot.GetNamespace(), sourcePVCName(snapshot), isSkippedByDefault(snapshot)}
	}

	var candidates []volumesnapshotv1.VolumeSnapshot
	newestReady := map[group]volumesnapshotv1.VolumeSnapshot{}
	for _, snapshot := range allSnapshots {
		if snapshot.GetDeletionTimestamp() != nil || (isSkippedByDefault(snapshot) && !includeSkipped) {
			continue
		}
		candidates = append(candidates, snapshot)
		if !isReady(snapshot) || sourcePVCName(snapshot) == "" {
			continue
		}
		key := groupOf(snapshot)
		if newest, ok := newestReady[key]; !ok || snapshot.CreationTimestamp.After(newest.CreationTimestamp.Time) {
			newestReady[key] = snapshot
		}
	}

	var selected []volumesnapshotv1.VolumeSnapshot
	for _, snapshot := range candidates {
		if !snapshot.CreationTimestamp.Time.Before(cutoff) {
			continue
		}
		if newest, ok := newestReady[groupOf(snapshot)]; ok && newest.GetName() == snapshot.GetName() {
			continue
		}
		selected = append(selected, snapshot)
	}
	return selected
}

// isSkippedByDefault reports whether the snapshot has no source PVC (such as an imported one) or belongs to something
// else, according to its owner references or managed-by label.
func isSkippedByDefault(snapshot volumesnapshotv1.VolumeSnapshot) bool {
	_, managed := snapshot.GetLabels()[managedByLabelKey]
	return managed || len(snapshot.GetOwnerReferences()) > 0 || sourcePVCName(snapshot) == ""
}

func isReady(snapshot volumesnapshotv1.VolumeSnapshot) bool {
	return snapshot.Status != nil && snapshot.Status.ReadyToUse != nil && *snapshot.Status.ReadyToUse
}

// sourcePVCName returns the name of the source PVC, or an empty string if the snapshot has none.
func sourcePVCName(snapshot volumesnapshotv1.VolumeSnapshot) string {
	return ptr.Deref(snapshot.Spec.Source.PersistentVolumeClaimName, "")
}
