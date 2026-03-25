package versioning

import (
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Ensure metav1 is used (needed for import but not directly referenced in tests).
var _ = metav1.Now

func TestCreateSnapshot(t *testing.T) {
	data := map[string]string{"db.host": "localhost", "db.port": "5432"}
	changedKeys := []string{"db.port"}

	snap := CreateSnapshot(CreateSnapshotParams{
		ManagedConfigMapName: "my-app-config",
		Namespace:            "default",
		Version:              3,
		Data:                 data,
		ChangedKeys:          changedKeys,
		CreatedBy:            "kubectl-apply",
	})

	if snap.Name != "my-app-config-v3" {
		t.Fatalf("expected name my-app-config-v3, got %s", snap.Name)
	}
	if snap.Namespace != "default" {
		t.Fatalf("expected namespace default, got %s", snap.Namespace)
	}
	if snap.Spec.Version != 3 {
		t.Fatalf("expected version 3, got %d", snap.Spec.Version)
	}
	if snap.Spec.Type != v1alpha1.SnapshotTypeFull {
		t.Fatalf("expected type snapshot, got %s", snap.Spec.Type)
	}
	if snap.Spec.Data["db.host"] != "localhost" {
		t.Fatal("data mismatch")
	}
	if snap.Labels["konfigmap.io/managed-configmap"] != "my-app-config" {
		t.Fatal("missing managed-configmap label")
	}
	if snap.Labels["konfigmap.io/version"] != "3" {
		t.Fatal("missing version label")
	}
	if snap.Spec.VersionInfo.Checksum == "" {
		t.Fatal("checksum should not be empty")
	}
	if snap.Spec.VersionInfo.CreatedBy != "kubectl-apply" {
		t.Fatal("createdBy mismatch")
	}
}
