package versioning

import (
	"testing"
)

func TestComputeChecksum_EmptyData(t *testing.T) {
	sum := ComputeChecksum(map[string]string{})
	if sum == "" {
		t.Fatal("expected non-empty checksum for empty map")
	}
}

func TestComputeChecksum_Deterministic(t *testing.T) {
	data := map[string]string{"b": "2", "a": "1", "c": "3"}
	sum1 := ComputeChecksum(data)
	sum2 := ComputeChecksum(data)
	if sum1 != sum2 {
		t.Fatalf("checksums differ: %s vs %s", sum1, sum2)
	}
}

func TestComputeChecksum_DifferentData(t *testing.T) {
	sum1 := ComputeChecksum(map[string]string{"a": "1"})
	sum2 := ComputeChecksum(map[string]string{"a": "2"})
	if sum1 == sum2 {
		t.Fatal("different data should produce different checksums")
	}
}

func TestComputeChecksum_OrderIndependent(t *testing.T) {
	data1 := map[string]string{"z": "26", "a": "1"}
	data2 := map[string]string{"a": "1", "z": "26"}
	if ComputeChecksum(data1) != ComputeChecksum(data2) {
		t.Fatal("checksum should be order-independent")
	}
}

func TestComputeDataSize(t *testing.T) {
	data := map[string]string{"key": "value"}
	size := ComputeDataSize(data)
	// "key" (3) + "value" (5) = 8
	if size != 8 {
		t.Fatalf("expected size 8, got %d", size)
	}
}

func TestDataChanged(t *testing.T) {
	data := map[string]string{"a": "1"}
	checksum := ComputeChecksum(data)

	if DataChanged(checksum, data) {
		t.Fatal("same data should not show as changed")
	}
	if !DataChanged(checksum, map[string]string{"a": "2"}) {
		t.Fatal("different data should show as changed")
	}
}

func TestFormatChecksum(t *testing.T) {
	full := "sha256:abcdef1234567890"
	short := FormatChecksum(full)
	if short != "abcdef12" {
		t.Fatalf("expected abcdef12, got %s", short)
	}
}
