package e2e

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func TestRollback_RestoreVersionOneAfterThreeUpdates(t *testing.T) {
	ctx := context.Background()
	ns := "default"

	// 1. Create ManagedConfigMap
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "e2e-rollback-cm",
			Namespace: ns,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "e2e-rollback-cm"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "rollback-app"}},
			Retention:        v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
	}
	if err := testClient.Create(ctx, mcm); err != nil {
		t.Fatalf("failed to create ManagedConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, mcm)

	// 2. Create labeled ConfigMap with v1 data
	v1Data := map[string]string{"app.name": "myapp", "db.host": "localhost", "db.port": "5432"}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "e2e-rollback-cm",
			Namespace: ns,
			Labels:    map[string]string{"konfigmap.io/managed": "true"},
		},
		Data: v1Data,
	}
	if err := testClient.Create(ctx, cm); err != nil {
		t.Fatalf("failed to create ConfigMap: %v", err)
	}
	defer testClient.Delete(ctx, cm)

	// Wait for v1 snapshot
	items, _ := waitForSnapshots(ctx, ns, mcm.Name, 1, 10*time.Second)
	if len(items) < 1 {
		t.Fatal("expected snapshot v1 from reconciler")
	}

	// 3. Update to v2
	cm.Data = map[string]string{"app.name": "myapp", "db.host": "staging-db.internal", "db.port": "5432"}
	if err := testClient.Update(ctx, cm); err != nil {
		t.Fatalf("failed to update ConfigMap to v2: %v", err)
	}
	items, _ = waitForSnapshots(ctx, ns, mcm.Name, 2, 10*time.Second)
	if len(items) < 2 {
		t.Fatal("expected snapshot v2 from reconciler")
	}

	// 4. Update to v3
	cm.Data = map[string]string{"app.name": "myapp-v2", "db.host": "prod-db.internal", "db.port": "3306"}
	if err := testClient.Update(ctx, cm); err != nil {
		t.Fatalf("failed to update ConfigMap to v3: %v", err)
	}
	items, _ = waitForSnapshots(ctx, ns, mcm.Name, 3, 10*time.Second)
	if len(items) < 3 {
		t.Fatal("expected snapshot v3 from reconciler")
	}

	// 5. Verify 3 snapshots exist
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

	// 6. Simulate rollback: reconstruct v1 data and apply to ConfigMap
	restoredData, err := versioning.ReconstructVersion(snapList.Items, 1)
	if err != nil {
		t.Fatalf("failed to reconstruct version 1: %v", err)
	}
	if restoredData["db.host"] != "localhost" {
		t.Fatalf("expected restored db.host=localhost, got %s", restoredData["db.host"])
	}

	// 7. Update ConfigMap to restored v1 data — this triggers reconciler to create v4
	cm.Data = restoredData
	if err := testClient.Update(ctx, cm); err != nil {
		t.Fatalf("failed to update ConfigMap for rollback: %v", err)
	}

	items, _ = waitForSnapshots(ctx, ns, mcm.Name, 4, 10*time.Second)
	if len(items) < 4 {
		t.Fatalf("expected 4 snapshots after rollback, got %d", len(items))
	}

	// 8. Verify v4 has same data as v1
	var v4 *v1alpha1.ConfigMapSnapshot
	for i := range items {
		if items[i].Spec.Version == 4 {
			v4 = &items[i]
			break
		}
	}
	if v4 == nil {
		t.Fatal("version 4 snapshot not found")
	}
	if v4.Spec.Data["db.host"] != "localhost" {
		t.Fatalf("v4 should have db.host=localhost (restored), got %s", v4.Spec.Data["db.host"])
	}
	if v4.Spec.Data["app.name"] != "myapp" {
		t.Fatalf("v4 should have app.name=myapp (restored), got %s", v4.Spec.Data["app.name"])
	}

	// 9. Verify v4 checksum matches v1 checksum
	v1Checksum := versioning.ComputeChecksum(v1Data)
	if v4.Spec.VersionInfo.Checksum != v1Checksum {
		t.Fatal("v4 checksum should match v1 checksum after rollback")
	}
}
