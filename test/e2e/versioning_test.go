package e2e

import (
	"context"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func TestVersioning_CreateSnapshotOnConfigMapChange(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	// 1. Create a labeled ConfigMap
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-versioning-cm",
			Namespace: ns,
			Labels:    map[string]string{"konfigmap.io/managed": "true"},
		},
		Data: map[string]string{"db.host": "localhost", "db.port": "5432"},
	}
	if err := testClient.Create(ctx, cm); err != nil {
		t.Fatalf("failed to create ConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, cm)

	// 2. Create a ManagedConfigMap
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-versioning-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "test-versioning-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "test-app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 5, DiffHistory: 10},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// 3. Create a snapshot (simulating what the reconciler would do)
	snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: mcm.Name,
		Namespace:            ns,
		Version:              1,
		Data:                 cm.Data,
		ChangedKeys:          []string{"db.host", "db.port"},
		CreatedBy:            "e2e-test",
	})
	snap.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion: v1alpha1.GroupVersion.String(),
			Kind:       "ManagedConfigMap",
			Name:       mcm.Name,
			UID:        mcm.UID,
		},
	}
	if err := testClient.Create(ctx, snap); err != nil {
		t.Fatalf("failed to create snapshot v1: %v", err)
	}
	defer testClient.Delete(ctx, snap)

	// 4. Verify the snapshot exists in the API
	var retrieved v1alpha1.ConfigMapSnapshot
	if err := testClient.Get(ctx, types.NamespacedName{Name: snap.Name, Namespace: ns}, &retrieved); err != nil {
		t.Fatalf("failed to get snapshot: %v", err)
	}
	if retrieved.Spec.Version != 1 {
		t.Fatalf("expected version 1, got %d", retrieved.Spec.Version)
	}
	if retrieved.Spec.Type != v1alpha1.SnapshotTypeFull {
		t.Fatalf("expected type snapshot, got %s", retrieved.Spec.Type)
	}
	if retrieved.Spec.Data["db.host"] != "localhost" {
		t.Fatal("data mismatch in snapshot")
	}

	// 5. Simulate ConfigMap update: create v2 snapshot
	newData := map[string]string{"db.host": "prod-db.internal", "db.port": "5432"}
	snap2 := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: mcm.Name,
		Namespace:            ns,
		Version:              2,
		Data:                 newData,
		ChangedKeys:          versioning.ChangedKeys(cm.Data, newData),
		CreatedBy:            "e2e-test",
	})
	if err := testClient.Create(ctx, snap2); err != nil {
		t.Fatalf("failed to create snapshot v2: %v", err)
	}
	defer testClient.Delete(ctx, snap2)

	// 6. Verify both snapshots exist via label selector
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := testClient.List(ctx, &snapList,
		client.InNamespace(ns),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}
	if len(snapList.Items) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snapList.Items))
	}

	// 7. Verify checksums differ
	if snapList.Items[0].Spec.VersionInfo.Checksum == snapList.Items[1].Spec.VersionInfo.Checksum {
		t.Fatal("snapshots should have different checksums")
	}
}

func TestVersioning_MultipleVersionsTracked(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-multi-version-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "test-multi-version-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// Create 5 snapshots with evolving data
	for i := 1; i <= 5; i++ {
		data := map[string]string{
			"version": fmt.Sprintf("%d", i),
			"config":  fmt.Sprintf("value-%d", i),
		}
		snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
			ManagedConfigMapName: mcm.Name,
			Namespace:            ns,
			Version:              i,
			Data:                 data,
			ChangedKeys:          []string{"version", "config"},
			CreatedBy:            "e2e-test",
		})
		if err := testClient.Create(ctx, snap); err != nil {
			t.Fatalf("failed to create snapshot v%d: %v", i, err)
		}
		defer testClient.Delete(ctx, snap)
	}

	// Verify all 5 exist
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := testClient.List(ctx, &snapList,
		client.InNamespace(ns),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}
	if len(snapList.Items) != 5 {
		t.Fatalf("expected 5 snapshots, got %d", len(snapList.Items))
	}
}
