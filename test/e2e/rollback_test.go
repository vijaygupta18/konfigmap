package e2e

import (
	"context"
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func TestRollback_RestoreVersionOneAfterThreeUpdates(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-rollback-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "test-rollback-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "rollback-app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// Create 3 versions of ConfigMap data
	versions := []map[string]string{
		{"app.name": "myapp", "db.host": "localhost", "db.port": "5432"},
		{"app.name": "myapp", "db.host": "staging-db.internal", "db.port": "5432"},
		{"app.name": "myapp-v2", "db.host": "prod-db.internal", "db.port": "3306"},
	}

	for i, data := range versions {
		ver := i + 1
		snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
			ManagedConfigMapName: mcm.Name,
			Namespace:            ns,
			Version:              ver,
			Data:                 data,
			CreatedBy:            "e2e-test",
		})
		if err := testClient.Create(ctx, snap); err != nil {
			t.Fatalf("failed to create snapshot v%d: %v", ver, err)
		}
		defer testClient.Delete(ctx, snap)
	}

	// Verify 3 snapshots exist
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := testClient.List(ctx, &snapList,
		client.InNamespace(ns),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}
	if len(snapList.Items) != 3 {
		t.Fatalf("expected 3 snapshots, got %d", len(snapList.Items))
	}

	// Reconstruct version 1 from the stored snapshots
	restoredData, err := versioning.ReconstructVersion(snapList.Items, 1)
	if err != nil {
		t.Fatalf("failed to reconstruct version 1: %v", err)
	}

	// Verify restored data matches original v1
	if restoredData["app.name"] != "myapp" {
		t.Fatalf("expected app.name=myapp, got %s", restoredData["app.name"])
	}
	if restoredData["db.host"] != "localhost" {
		t.Fatalf("expected db.host=localhost, got %s", restoredData["db.host"])
	}
	if restoredData["db.port"] != "5432" {
		t.Fatalf("expected db.port=5432, got %s", restoredData["db.port"])
	}

	// Create v4 as rollback (same data as v1)
	rollbackSnap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: mcm.Name,
		Namespace:            ns,
		Version:              4,
		Data:                 restoredData,
		ChangedKeys:          versioning.ChangedKeys(versions[2], restoredData),
		CreatedBy:            "rollback",
	})
	if err := testClient.Create(ctx, rollbackSnap); err != nil {
		t.Fatalf("failed to create rollback snapshot v4: %v", err)
	}
	defer testClient.Delete(ctx, rollbackSnap)

	// Verify v4 has same checksum as v1
	if rollbackSnap.Spec.VersionInfo.Checksum != versioning.ComputeChecksum(versions[0]) {
		t.Fatal("rollback snapshot checksum should match original v1")
	}

	// Verify 4 snapshots total
	if err := testClient.List(ctx, &snapList,
		client.InNamespace(ns),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}
	if len(snapList.Items) != 4 {
		t.Fatalf("expected 4 snapshots after rollback, got %d", len(snapList.Items))
	}
}

func TestRollback_ReconstructFromDiffChain(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-diff-chain-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "test-diff-chain-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 1, DiffHistory: 50},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// Create v1 as full snapshot
	v1Data := map[string]string{"a": "1", "b": "2", "c": "3"}
	snap1 := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: mcm.Name,
		Namespace:            ns,
		Version:              1,
		Data:                 v1Data,
		CreatedBy:            "e2e-test",
	})
	if err := testClient.Create(ctx, snap1); err != nil {
		t.Fatalf("failed to create snapshot v1: %v", err)
	}
	defer testClient.Delete(ctx, snap1)

	// Create v2 as diff from v1
	v2Data := map[string]string{"a": "1", "b": "changed", "d": "4"}
	patch12, err := versioning.ComputeDiff(v1Data, v2Data)
	if err != nil {
		t.Fatalf("failed to compute diff: %v", err)
	}

	diffSnap := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s-v2", mcm.Name),
			Namespace: ns,
			Labels: map[string]string{
				"konfigmap.io/managed-configmap": mcm.Name,
				"konfigmap.io/version":           "2",
			},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version:     2,
			Type:        v1alpha1.SnapshotTypeDiff,
			Patch:       patch12,
			BaseVersion: 1,
			VersionInfo: v1alpha1.VersionInfo{
				CreatedAt: metav1.Now(),
				Checksum:  versioning.ComputeChecksum(v2Data),
			},
		},
	}
	if err := testClient.Create(ctx, diffSnap); err != nil {
		t.Fatalf("failed to create diff snapshot v2: %v", err)
	}
	defer testClient.Delete(ctx, diffSnap)

	// List and reconstruct v2 from stored data
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := testClient.List(ctx, &snapList,
		client.InNamespace(ns),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}

	reconstructed, err := versioning.ReconstructVersion(snapList.Items, 2)
	if err != nil {
		t.Fatalf("failed to reconstruct version 2: %v", err)
	}

	if reconstructed["b"] != "changed" {
		t.Fatalf("expected b=changed, got %s", reconstructed["b"])
	}
	if _, ok := reconstructed["c"]; ok {
		t.Fatal("key c should have been removed in v2")
	}
	if reconstructed["d"] != "4" {
		t.Fatalf("expected d=4, got %s", reconstructed["d"])
	}
}
