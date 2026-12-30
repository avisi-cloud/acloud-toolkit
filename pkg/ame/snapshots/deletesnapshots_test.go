package snapshots

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func newTestSnapshot(namespace, name, batchID string) *unstructured.Unstructured {
	snapshot := &unstructured.Unstructured{}
	snapshot.SetUID(types.UID(namespace + "-" + name + "-uid"))
	snapshot.SetAPIVersion("snapshot.storage.k8s.io/v1")
	snapshot.SetKind("VolumeSnapshot")
	snapshot.SetNamespace(namespace)
	snapshot.SetName(name)
	if batchID != "" {
		snapshot.SetLabels(map[string]string{SnapshotBatchLabelKey: batchID})
	}
	return snapshot
}

func newFakeSnapshotClient(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{volumesnapshotResource: "VolumeSnapshotList"},
		objects...,
	)
}

func remainingSnapshots(t *testing.T, client *dynamicfake.FakeDynamicClient) []string {
	t.Helper()
	list, err := client.Resource(volumesnapshotResource).Namespace(metav1.NamespaceAll).List(context.Background(), metav1.ListOptions{})
	require.NoError(t, err)
	names := []string{}
	for _, item := range list.Items {
		names = append(names, item.GetNamespace()+"/"+item.GetName())
	}
	return names
}

func testSnapshots() []runtime.Object {
	return []runtime.Object{
		newTestSnapshot("ns-a", "a-batch1", "batch1"),
		newTestSnapshot("ns-a", "a-batch2", "batch2"),
		newTestSnapshot("ns-a", "a-unlabeled", ""),
		newTestSnapshot("ns-b", "b-batch1", "batch1"),
	}
}

func TestListVolumeSnapshotsByBatchInOneNamespace(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	snapshots, err := listVolumeSnapshots(context.Background(), client, "ns-a", SnapshotBatchLabelSelector("batch1"))
	require.NoError(t, err)

	require.Len(t, snapshots, 1)
	assert.Equal(t, "a-batch1", snapshots[0].GetName())
}

func TestListVolumeSnapshotsByBatchInAllNamespaces(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	snapshots, err := listVolumeSnapshots(context.Background(), client, metav1.NamespaceAll, SnapshotBatchLabelSelector("batch1"))
	require.NoError(t, err)

	names := []string{}
	for _, snapshot := range snapshots {
		names = append(names, snapshot.GetNamespace()+"/"+snapshot.GetName())
	}
	assert.ElementsMatch(t, []string{"ns-a/a-batch1", "ns-b/b-batch1"}, names)
}

func TestDeleteSnapshotsByBatch(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	require.NoError(t, deleteSnapshotsByBatch(context.Background(), client, "ns-a", "batch1", false))

	assert.ElementsMatch(t,
		[]string{"ns-a/a-batch2", "ns-a/a-unlabeled", "ns-b/b-batch1"},
		remainingSnapshots(t, client),
		"only batch1 snapshots in the selected namespace are deleted")
}

func TestDeleteSnapshotsByBatchOnlyDeletesListedObject(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	require.NoError(t, deleteSnapshotsByBatch(context.Background(), client, "ns-a", "batch1", false))

	var deleteActions []k8stesting.DeleteAction
	for _, action := range client.Actions() {
		if deleteAction, ok := action.(k8stesting.DeleteAction); ok {
			deleteActions = append(deleteActions, deleteAction)
		}
	}
	require.Len(t, deleteActions, 1)
	preconditions := deleteActions[0].GetDeleteOptions().Preconditions
	require.NotNil(t, preconditions)
	require.NotNil(t, preconditions.UID)
	assert.Equal(t, types.UID("ns-a-a-batch1-uid"), *preconditions.UID)
	assert.Nil(t, preconditions.ResourceVersion, "new snapshots still get status updates, which must not block the delete")
}

func TestDeleteSnapshotsByBatchDryRun(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	require.NoError(t, deleteSnapshotsByBatch(context.Background(), client, metav1.NamespaceAll, "batch1", true))

	assert.Len(t, remainingSnapshots(t, client), 4, "dry-run deletes nothing")
}

func TestDeleteSnapshotsByBatchNoMatches(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	require.NoError(t, deleteSnapshotsByBatch(context.Background(), client, metav1.NamespaceAll, "unknown", false))

	assert.Len(t, remainingSnapshots(t, client), 4)
}

func TestDeleteSnapshotsByBatchInAllNamespaces(t *testing.T) {
	client := newFakeSnapshotClient(testSnapshots()...)

	require.NoError(t, deleteSnapshotsByBatch(context.Background(), client, metav1.NamespaceAll, "batch1", false))

	assert.ElementsMatch(t, []string{"ns-a/a-batch2", "ns-a/a-unlabeled"}, remainingSnapshots(t, client))
}
