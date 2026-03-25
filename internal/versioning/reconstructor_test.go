package versioning

import (
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestReconstructFromChain(t *testing.T) {
	// Simulate: snapshot@v1, diff@v2, diff@v3
	baseData := map[string]string{"a": "1", "b": "2"}

	// v1→v2: change b, add c
	patch12, _ := ComputeDiff(baseData, map[string]string{"a": "1", "b": "changed", "c": "3"})
	// v2→v3: remove a
	patch23, _ := ComputeDiff(
		map[string]string{"a": "1", "b": "changed", "c": "3"},
		map[string]string{"b": "changed", "c": "3"},
	)

	snapshots := []v1alpha1.ConfigMapSnapshot{
		{Spec: v1alpha1.ConfigMapSnapshotSpec{Version: 1, Type: v1alpha1.SnapshotTypeFull, Data: baseData}},
		{Spec: v1alpha1.ConfigMapSnapshotSpec{Version: 2, Type: v1alpha1.SnapshotTypeDiff, Patch: patch12, BaseVersion: 1}},
		{Spec: v1alpha1.ConfigMapSnapshotSpec{Version: 3, Type: v1alpha1.SnapshotTypeDiff, Patch: patch23, BaseVersion: 2}},
	}

	result, err := ReconstructVersion(snapshots, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, ok := result["a"]; ok {
		t.Fatal("key a should have been removed in v3")
	}
	if result["b"] != "changed" {
		t.Fatalf("expected b=changed, got %s", result["b"])
	}
	if result["c"] != "3" {
		t.Fatalf("expected c=3, got %s", result["c"])
	}
}

func TestReconstructFromChain_DirectSnapshot(t *testing.T) {
	data := map[string]string{"x": "1"}
	snapshots := []v1alpha1.ConfigMapSnapshot{
		{Spec: v1alpha1.ConfigMapSnapshotSpec{Version: 5, Type: v1alpha1.SnapshotTypeFull, Data: data}},
	}

	result, err := ReconstructVersion(snapshots, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["x"] != "1" {
		t.Fatal("direct snapshot reconstruction failed")
	}
}

func TestReconstructFromChain_NoAnchorSnapshot(t *testing.T) {
	snapshots := []v1alpha1.ConfigMapSnapshot{
		{Spec: v1alpha1.ConfigMapSnapshotSpec{Version: 2, Type: v1alpha1.SnapshotTypeDiff, Patch: "[]", BaseVersion: 1}},
	}

	_, err := ReconstructVersion(snapshots, 2)
	if err == nil {
		t.Fatal("expected error when no anchor snapshot exists")
	}
}
