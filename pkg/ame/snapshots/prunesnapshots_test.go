package snapshots

import (
	"context"
	"errors"
	"testing"
	"time"

	volumesnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"
)

const testMaxAge = 30 * day

// newPVCSnapshot returns a ready snapshot of the PVC.
func newPVCSnapshot(namespace, name, pvcName string, ageInDays int) *unstructured.Unstructured {
	snapshot := newTestSnapshot(namespace, name, "")
	snapshot.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-time.Duration(ageInDays) * day)))
	snapshot.Object["spec"] = map[string]any{"source": map[string]any{"persistentVolumeClaimName": pvcName}}
	snapshot.Object["status"] = map[string]any{"readyToUse": true}
	return snapshot
}

func newNotReadySnapshot(namespace, name, pvcName string, ageInDays int) *unstructured.Unstructured {
	snapshot := newPVCSnapshot(namespace, name, pvcName, ageInDays)
	snapshot.Object["status"] = map[string]any{"readyToUse": false}
	return snapshot
}

func newSnapshotWithoutStatus(namespace, name, pvcName string, ageInDays int) *unstructured.Unstructured {
	snapshot := newPVCSnapshot(namespace, name, pvcName, ageInDays)
	delete(snapshot.Object, "status")
	return snapshot
}

func TestParseAge(t *testing.T) {
	for value, expected := range map[string]time.Duration{
		"1d":      24 * time.Hour,
		"30d":     720 * time.Hour,
		"106751d": 106751 * day,
		"720h":    720 * time.Hour,
		"1h30m":   90 * time.Minute,
	} {
		t.Run(value, func(t *testing.T) {
			age, err := parseAge(value)
			require.NoError(t, err)
			assert.Equal(t, expected, age)
		})
	}
}

func TestParseAgeRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{
		"", " ", "d", "abc", "30", "30 d", "1.5d", "1d12h", "30D", "1w",
		"0", "0d", "0h",
		"-1d", "-24h", "-106752d", "-213504d",
		"106752d", "213504d", "99999999999999999999d", "9999999999h",
	} {
		t.Run(value, func(t *testing.T) {
			_, err := parseAge(value)
			assert.ErrorContains(t, err, "invalid age")
		})
	}
}

func TestPruneRejectsInvalidAge(t *testing.T) {
	assert.ErrorContains(t, Prune(context.Background(), PruneOpts{}), "invalid age")
}

func TestPruneSnapshots(t *testing.T) {
	owned := newPVCSnapshot("ns-a", "owned", "data", 90)
	owned.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "owner", UID: "owner-uid"}})

	managed := newPVCSnapshot("ns-a", "managed", "data", 90)
	managed.SetLabels(map[string]string{managedByLabelKey: "some-operator"})

	newestManaged := newPVCSnapshot("ns-a", "newest-managed", "data", 1)
	newestManaged.SetLabels(map[string]string{managedByLabelKey: "some-operator"})

	imported := newPVCSnapshot("ns-a", "imported", "", 90)
	imported.Object["spec"] = map[string]any{"source": map[string]any{"volumeSnapshotContentName": "content"}}

	recentImported := newPVCSnapshot("ns-a", "recent-imported", "", 1)
	recentImported.Object["spec"] = imported.Object["spec"]

	now := metav1.Now()
	newestTerminating := newPVCSnapshot("ns-a", "newest-terminating", "data", 1)
	newestTerminating.SetDeletionTimestamp(&now)
	newestTerminating.SetFinalizers([]string{"example.com/finalizer"})

	oldTerminating := newPVCSnapshot("ns-a", "old-terminating", "data", 60)
	oldTerminating.SetDeletionTimestamp(&now)
	oldTerminating.SetFinalizers([]string{"example.com/finalizer"})

	olderManaged := newPVCSnapshot("ns-a", "older-managed", "data", 120)
	olderManaged.SetLabels(map[string]string{managedByLabelKey: "some-operator"})

	tiedReady1 := newPVCSnapshot("ns-a", "tied-ready-1", "data", 60)
	tiedReady2 := newPVCSnapshot("ns-a", "tied-ready-2", "data", 60)
	tiedNotReady := newNotReadySnapshot("ns-a", "tied-not-ready", "data", 60)
	tiedReady2.SetCreationTimestamp(tiedReady1.GetCreationTimestamp())
	tiedNotReady.SetCreationTimestamp(tiedReady1.GetCreationTimestamp())

	tests := map[string]struct {
		snapshots      []runtime.Object
		includeSkipped bool
		includeNewest  bool
		expected       []string
	}{
		"deletes only snapshots older than the given age": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "new", "data", 1),
				newPVCSnapshot("ns-a", "recent", "data", 29),
				newPVCSnapshot("ns-a", "old", "data", 31),
			},
			expected: []string{"ns-a/new", "ns-a/recent"},
		},
		"keeps the newest ready snapshot of each PVC whatever its age": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "data-1", "data", 90),
				newPVCSnapshot("ns-a", "data-2", "data", 60),
				newPVCSnapshot("ns-a", "data-3", "data", 75),
				newPVCSnapshot("ns-a", "logs-1", "logs", 100),
			},
			expected: []string{"ns-a/data-2", "ns-a/logs-1"},
		},
		"a newer snapshot that is not ready does not replace the newest ready one": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "ready", "data", 90),
				newNotReadySnapshot("ns-a", "not-ready-old", "data", 60),
				newNotReadySnapshot("ns-a", "not-ready-new", "data", 1),
			},
			expected: []string{"ns-a/ready", "ns-a/not-ready-new"},
		},
		"a snapshot without status is not ready": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "ready", "data", 90),
				newSnapshotWithoutStatus("ns-a", "no-status-old", "data", 60),
				newSnapshotWithoutStatus("ns-a", "no-status-new", "data", 1),
			},
			expected: []string{"ns-a/ready", "ns-a/no-status-new"},
		},
		"PVCs with the same name in two namespaces are different PVCs": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "snapshot", "data", 90),
				newPVCSnapshot("ns-b", "snapshot", "data", 60),
				newPVCSnapshot("ns-b", "snapshot-old", "data", 90),
			},
			expected: []string{"ns-a/snapshot", "ns-b/snapshot"},
		},
		"skips snapshots without a source PVC": {
			snapshots: []runtime.Object{imported},
			expected:  []string{"ns-a/imported"},
		},
		"skips snapshots with an owner reference": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "new", "data", 1), owned},
			expected:  []string{"ns-a/new", "ns-a/owned"},
		},
		"skips snapshots with a managed-by label": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "new", "data", 1), managed},
			expected:  []string{"ns-a/new", "ns-a/managed"},
		},
		"a skipped snapshot does not count as the newest ready one": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), newestManaged},
			expected:  []string{"ns-a/old", "ns-a/newest-managed"},
		},
		"a snapshot that is being deleted does not count as the newest ready one": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), newestTerminating},
			expected:  []string{"ns-a/old", "ns-a/newest-terminating"},
		},
		"keeps all ready snapshots that share the newest creation timestamp": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), tiedReady1, tiedReady2, tiedNotReady},
			expected:  []string{"ns-a/tied-ready-1", "ns-a/tied-ready-2"},
		},
		"skips an old snapshot that is already being deleted": {
			snapshots: []runtime.Object{newPVCSnapshot("ns-a", "new", "data", 1), oldTerminating},
			expected:  []string{"ns-a/new", "ns-a/old-terminating"},
		},
		"include skipped: deletes old snapshots that are skipped by default": {
			snapshots:      []runtime.Object{newPVCSnapshot("ns-a", "new", "data", 1), newestManaged, managed, owned, imported},
			includeSkipped: true,
			expected:       []string{"ns-a/new", "ns-a/newest-managed"},
		},
		"include skipped: keeps the newest ready one of both the regular and the skipped snapshots": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "regular-1", "data", 100),
				newPVCSnapshot("ns-a", "regular-2", "data", 95),
				managed,
				olderManaged,
			},
			includeSkipped: true,
			expected:       []string{"ns-a/regular-2", "ns-a/managed"},
		},
		"include skipped: a recent snapshot without a source PVC is kept": {
			snapshots:      []runtime.Object{recentImported, imported},
			includeSkipped: true,
			expected:       []string{"ns-a/recent-imported"},
		},
		"include skipped: a snapshot that is being deleted still does not count": {
			snapshots:      []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), newestTerminating},
			includeSkipped: true,
			expected:       []string{"ns-a/old", "ns-a/newest-terminating"},
		},
		"include newest: deletes the newest ready snapshot of a PVC if it is old enough": {
			snapshots: []runtime.Object{
				newPVCSnapshot("ns-a", "data-1", "data", 90),
				newPVCSnapshot("ns-a", "data-2", "data", 60),
				newPVCSnapshot("ns-a", "logs-1", "logs", 90),
				newPVCSnapshot("ns-a", "logs-2", "logs", 1),
			},
			includeNewest: true,
			expected:      []string{"ns-a/logs-2"},
		},
		"include newest: snapshots that are skipped by default are still skipped": {
			snapshots:     []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), managed, owned, imported},
			includeNewest: true,
			expected:      []string{"ns-a/managed", "ns-a/owned", "ns-a/imported"},
		},
		"include newest and skipped: deletes everything that is old enough": {
			snapshots:      []runtime.Object{newPVCSnapshot("ns-a", "old", "data", 90), managed, owned, imported, newestManaged},
			includeSkipped: true,
			includeNewest:  true,
			expected:       []string{"ns-a/newest-managed"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			client := newFakeSnapshotClient(test.snapshots...)

			require.NoError(t, pruneSnapshots(context.Background(), client, metav1.NamespaceAll, testMaxAge, PruneOpts{IncludeSkipped: test.includeSkipped, IncludeNewest: test.includeNewest}))

			assert.ElementsMatch(t, test.expected, remainingSnapshots(t, client))
		})
	}
}

func TestSelectSnapshotsToPruneCountsKeptNewest(t *testing.T) {
	var allSnapshots []volumesnapshotv1.VolumeSnapshot
	for _, object := range []*unstructured.Unstructured{
		newPVCSnapshot("ns-a", "data-1", "data", 90),
		newPVCSnapshot("ns-a", "data-2", "data", 60),
		newPVCSnapshot("ns-a", "logs", "logs", 1),
	} {
		var snapshot volumesnapshotv1.VolumeSnapshot
		require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &snapshot))
		allSnapshots = append(allSnapshots, snapshot)
	}
	cutoff := time.Now().Add(-testMaxAge)

	selected, keptNewest := selectSnapshotsToPrune(allSnapshots, cutoff, PruneOpts{})
	assert.Len(t, selected, 1)
	assert.Equal(t, 1, keptNewest, "only counts the kept snapshots that are older than the cutoff")

	selected, keptNewest = selectSnapshotsToPrune(allSnapshots, cutoff, PruneOpts{IncludeNewest: true})
	assert.Len(t, selected, 2)
	assert.Zero(t, keptNewest)
}

func prunableTestSnapshots() []runtime.Object {
	return []runtime.Object{
		newPVCSnapshot("ns-a", "new", "data", 1),
		newPVCSnapshot("ns-a", "old-1", "data", 60),
		newPVCSnapshot("ns-a", "old-2", "data", 90),
		newPVCSnapshot("ns-b", "new", "data", 1),
		newPVCSnapshot("ns-b", "old", "data", 60),
	}
}

func TestPruneSnapshotsDryRun(t *testing.T) {
	client := newFakeSnapshotClient(prunableTestSnapshots()...)

	require.NoError(t, pruneSnapshots(context.Background(), client, metav1.NamespaceAll, testMaxAge, PruneOpts{DryRun: true}))

	assert.Len(t, remainingSnapshots(t, client), 5, "dry-run deletes nothing")
}

func TestPruneSnapshotsInOneNamespace(t *testing.T) {
	client := newFakeSnapshotClient(prunableTestSnapshots()...)

	require.NoError(t, pruneSnapshots(context.Background(), client, "ns-a", testMaxAge, PruneOpts{}))

	assert.ElementsMatch(t, []string{"ns-a/new", "ns-b/new", "ns-b/old"}, remainingSnapshots(t, client))
}

func TestPruneSnapshotsInAllNamespaces(t *testing.T) {
	client := newFakeSnapshotClient(prunableTestSnapshots()...)

	require.NoError(t, pruneSnapshots(context.Background(), client, metav1.NamespaceAll, testMaxAge, PruneOpts{}))

	assert.ElementsMatch(t, []string{"ns-a/new", "ns-b/new"}, remainingSnapshots(t, client))
}

func TestPruneSnapshotsContinuesAfterFailedDelete(t *testing.T) {
	client := newFakeSnapshotClient(prunableTestSnapshots()...)
	errDelete := errors.New("delete refused")
	client.PrependReactor("delete", "volumesnapshots", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.(k8stesting.DeleteAction).GetName() == "old-1" {
			return true, nil, errDelete
		}
		return false, nil, nil
	})

	err := pruneSnapshots(context.Background(), client, metav1.NamespaceAll, testMaxAge, PruneOpts{})

	require.ErrorIs(t, err, errDelete)
	assert.ErrorContains(t, err, "ns-a/old-1")
	assert.ElementsMatch(t, []string{"ns-a/new", "ns-a/old-1", "ns-b/new"}, remainingSnapshots(t, client))
}

func TestPruneSnapshotsOnlyDeletesUnchangedListedObject(t *testing.T) {
	old := newPVCSnapshot("ns-a", "old", "data", 60)
	old.SetResourceVersion("42")
	client := newFakeSnapshotClient(newPVCSnapshot("ns-a", "new", "data", 1), old)

	require.NoError(t, pruneSnapshots(context.Background(), client, "ns-a", testMaxAge, PruneOpts{}))

	var preconditions []*metav1.Preconditions
	for _, action := range client.Actions() {
		if deleteAction, ok := action.(k8stesting.DeleteAction); ok {
			preconditions = append(preconditions, deleteAction.GetDeleteOptions().Preconditions)
		}
	}
	assert.Equal(t, []*metav1.Preconditions{{UID: ptr.To(types.UID("ns-a-old-uid")), ResourceVersion: ptr.To("42")}}, preconditions)
}

func TestPruneTableRows(t *testing.T) {
	now := time.Now()
	snapshot := volumesnapshotv1.VolumeSnapshot{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns-a", Name: "old", CreationTimestamp: metav1.NewTime(now.Add(-60 * day))},
	}
	withPVC := snapshot
	withPVC.Spec.Source.PersistentVolumeClaimName = ptr.To("data")

	assert.Equal(t,
		[][]string{{"ns-a", "old", "data", "60d"}, {"ns-a", "old", "", "60d"}},
		pruneTableRows([]volumesnapshotv1.VolumeSnapshot{withPVC, snapshot}, now))
}
