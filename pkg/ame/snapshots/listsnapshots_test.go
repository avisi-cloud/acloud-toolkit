package snapshots

import (
	"context"
	"testing"
	"time"

	volumesnapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/utils/ptr"
)

func TestListTableRow(t *testing.T) {
	now := time.Now()
	created := metav1.NewTime(now.Add(-15 * 24 * time.Hour))

	tests := map[string]struct {
		snapshot volumesnapshotv1.VolumeSnapshot
		expected []string
	}{
		"ready snapshot of a PVC": {
			snapshot: volumesnapshotv1.VolumeSnapshot{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "ns-a", Name: "data", CreationTimestamp: created,
					Labels: map[string]string{SnapshotBatchLabelKey: "batch1"},
				},
				Spec: volumesnapshotv1.VolumeSnapshotSpec{
					Source:                  volumesnapshotv1.VolumeSnapshotSource{PersistentVolumeClaimName: ptr.To("data-0")},
					VolumeSnapshotClassName: ptr.To("csi"),
				},
				Status: &volumesnapshotv1.VolumeSnapshotStatus{
					BoundVolumeSnapshotContentName: ptr.To("snapcontent-1"),
					ReadyToUse:                     ptr.To(true),
					RestoreSize:                    ptr.To(resource.MustParse("10Gi")),
				},
			},
			expected: []string{"ns-a", "data", "true", "pvc/data-0", "10Gi", "csi", "snapcontent-1", "15d", "batch1"},
		},
		"imported snapshot without status": {
			snapshot: volumesnapshotv1.VolumeSnapshot{
				ObjectMeta: metav1.ObjectMeta{Namespace: "ns-a", Name: "imported", CreationTimestamp: created},
				Spec: volumesnapshotv1.VolumeSnapshotSpec{
					Source: volumesnapshotv1.VolumeSnapshotSource{VolumeSnapshotContentName: ptr.To("content")},
				},
			},
			expected: []string{"ns-a", "imported", "false", "volumesnapshot/content", "", "", "content", "15d", ""},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.expected, listTableRow(test.snapshot, now))
		})
	}
}

func TestGetSnapshotHandle(t *testing.T) {
	newContent := func(name string, fields map[string]any) *unstructured.Unstructured {
		content := &unstructured.Unstructured{Object: fields}
		content.SetAPIVersion("snapshot.storage.k8s.io/v1")
		content.SetKind("VolumeSnapshotContent")
		content.SetName(name)
		return content
	}
	client := newFakeSnapshotClient(
		newContent("created", map[string]any{"status": map[string]any{"snapshotHandle": "snap-1"}}),
		newContent("imported-without-status", map[string]any{"spec": map[string]any{"source": map[string]any{"snapshotHandle": "snap-2"}}}),
		newContent("no-handle-yet", map[string]any{"status": map[string]any{}}),
		newContent("no-status-yet", map[string]any{}),
	)

	for contentName, expected := range map[string]string{
		"created":                 "snap-1",
		"imported-without-status": "snap-2",
		"no-handle-yet":           "",
		"no-status-yet":           "",
		"deleted":                 "",
		"":                        "",
	} {
		t.Run(contentName, func(t *testing.T) {
			handle, err := getSnapshotHandle(context.Background(), contentName, client)
			require.NoError(t, err)
			assert.Equal(t, expected, handle)
		})
	}
}
