package versioning

import (
	"testing"
)

func TestComputeDiff(t *testing.T) {
	oldData := map[string]string{"a": "1", "b": "2", "c": "3"}
	newData := map[string]string{"a": "1", "b": "changed", "d": "4"}

	patch, err := ComputeDiff(oldData, newData)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if patch == "" {
		t.Fatal("expected non-empty patch")
	}
}

func TestApplyDiff(t *testing.T) {
	oldData := map[string]string{"a": "1", "b": "2", "c": "3"}
	newData := map[string]string{"a": "1", "b": "changed", "d": "4"}

	patch, err := ComputeDiff(oldData, newData)
	if err != nil {
		t.Fatalf("compute error: %v", err)
	}

	result, err := ApplyDiff(oldData, patch)
	if err != nil {
		t.Fatalf("apply error: %v", err)
	}

	if result["b"] != "changed" {
		t.Fatalf("expected b=changed, got %s", result["b"])
	}
	if _, ok := result["c"]; ok {
		t.Fatal("key c should have been removed")
	}
	if result["d"] != "4" {
		t.Fatalf("expected d=4, got %s", result["d"])
	}
}

func TestComputeDiff_NoDifference(t *testing.T) {
	data := map[string]string{"a": "1"}
	patch, err := ComputeDiff(data, data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if patch != "[]" {
		t.Fatalf("expected empty patch [], got %s", patch)
	}
}
