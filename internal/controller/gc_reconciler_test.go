package controller

import (
	"context"
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestGCReconciler_ConvertsOldSnapshots(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = v1alpha1.AddToScheme(scheme)

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			Retention:    v1alpha1.RetentionPolicy{Snapshots: 2, DiffHistory: 10},
		},
	}

	// Create 4 snapshots — GC should convert 2 oldest to diffs (keeping 2)
	snaps := make([]client.Object, 4)
	for i := 0; i < 4; i++ {
		snaps[i] = &v1alpha1.ConfigMapSnapshot{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("my-config-v%d", i+1),
				Namespace: "default",
				Labels: map[string]string{
					"konfigmap.io/managed-configmap": "my-config",
					"konfigmap.io/version":           fmt.Sprintf("%d", i+1),
				},
			},
			Spec: v1alpha1.ConfigMapSnapshotSpec{
				Version: i + 1,
				Type:    v1alpha1.SnapshotTypeFull,
				Data:    map[string]string{"key": fmt.Sprintf("value-%d", i+1)},
				VersionInfo: v1alpha1.VersionInfo{
					Checksum: fmt.Sprintf("sha256:checksum%d", i+1),
				},
			},
		}
	}

	objs := append([]client.Object{mcm}, snaps...)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()

	gc := &GCReconciler{Client: c, Scheme: scheme}
	err := gc.RunGCForManagedConfigMap(context.Background(), mcm)
	if err != nil {
		t.Fatalf("GC error: %v", err)
	}

	// Verify: v3, v4 remain as snapshots; v1 kept as anchor; v2 converted to diff
	var snapList v1alpha1.ConfigMapSnapshotList
	_ = c.List(context.Background(), &snapList)

	snapshotCount := 0
	diffCount := 0
	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeFull {
			snapshotCount++
		} else {
			diffCount++
		}
	}

	// Should have 3 snapshots (v1 anchor + v3 + v4) and 1 diff (v2)
	if snapshotCount != 3 {
		t.Fatalf("expected 3 snapshots, got %d", snapshotCount)
	}
	if diffCount != 1 {
		t.Fatalf("expected 1 diff, got %d", diffCount)
	}
}
