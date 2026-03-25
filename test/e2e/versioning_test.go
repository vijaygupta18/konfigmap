package e2e

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

// waitForSnapshots polls until the expected number of snapshots exist or timeout.
func waitForSnapshots(ctx context.Context, ns, mcmName string, count int, timeout time.Duration) ([]v1alpha1.ConfigMapSnapshot, error) {
	deadline := time.After(timeout)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case <-deadline:
			var snapList v1alpha1.ConfigMapSnapshotList
			_ = testClient.List(ctx, &snapList,
				client.InNamespace(ns),
				client.MatchingLabels{"konfigmap.io/managed-configmap": mcmName},
			)
			return snapList.Items, nil
		case <-tick.C:
			var snapList v1alpha1.ConfigMapSnapshotList
			if err := testClient.List(ctx, &snapList,
				client.InNamespace(ns),
				client.MatchingLabels{"konfigmap.io/managed-configmap": mcmName},
			); err != nil {
				continue
			}
			if len(snapList.Items) >= count {
				return snapList.Items, nil
			}
		}
	}
}

func TestVersioning_ReconcilerCreatesSnapshot(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	// 1. Create ManagedConfigMap first (reconciler looks it up by ConfigMap name)
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "e2e-versioning-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "e2e-versioning-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "test-app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 5, DiffHistory: 10},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// 2. Create a labeled ConfigMap — this triggers the reconciler
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "e2e-versioning-cm",
			Namespace: ns,
			Labels:    map[string]string{"konfigmap.io/managed": "true"},
		},
		Data: map[string]string{"db.host": "localhost", "db.port": "5432"},
	}
	if err := testClient.Create(ctx, cm); err != nil {
		t.Fatalf("failed to create ConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, cm)

	// 3. Wait for the reconciler to create a snapshot
	items, err := waitForSnapshots(ctx, ns, mcm.Name, 1, 10*time.Second)
	if err != nil {
		t.Fatalf("error waiting for snapshots: %v", err)
	}
	if len(items) < 1 {
		t.Fatal("expected at least 1 snapshot created by reconciler, got 0")
	}

	// 4. Verify snapshot properties
	snap := items[0]
	if snap.Spec.Version != 1 {
		t.Fatalf("expected version 1, got %d", snap.Spec.Version)
	}
	if snap.Spec.Type != v1alpha1.SnapshotTypeFull {
		t.Fatalf("expected type snapshot, got %s", snap.Spec.Type)
	}
	if snap.Spec.Data["db.host"] != "localhost" {
		t.Fatal("snapshot data mismatch")
	}
	if snap.Spec.VersionInfo.Checksum == "" {
		t.Fatal("checksum should not be empty")
	}

	// 5. Verify ownerReference points to ManagedConfigMap
	if len(snap.OwnerReferences) != 1 {
		t.Fatalf("expected 1 ownerReference, got %d", len(snap.OwnerReferences))
	}
	if snap.OwnerReferences[0].Kind != "ManagedConfigMap" {
		t.Fatalf("expected ownerRef kind ManagedConfigMap, got %s", snap.OwnerReferences[0].Kind)
	}

	// 6. Update ConfigMap — should trigger v2 snapshot
	cm.Data["db.host"] = "prod-db.internal"
	if err := testClient.Update(ctx, cm); err != nil {
		t.Fatalf("failed to update ConfigMap: %v", err)
	}

	items, _ = waitForSnapshots(ctx, ns, mcm.Name, 2, 10*time.Second)
	if len(items) < 2 {
		t.Fatalf("expected 2 snapshots after update, got %d", len(items))
	}

	// Find v2
	var v2Found bool
	for _, s := range items {
		if s.Spec.Version == 2 {
			v2Found = true
			if s.Spec.Data["db.host"] != "prod-db.internal" {
				t.Fatalf("v2 snapshot should have updated db.host, got %s", s.Spec.Data["db.host"])
			}
		}
	}
	if !v2Found {
		t.Fatal("version 2 snapshot not found")
	}
}
