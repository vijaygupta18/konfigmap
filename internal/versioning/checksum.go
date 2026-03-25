package versioning

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
)

// ComputeChecksum computes a deterministic SHA256 checksum of ConfigMap data.
// Keys are sorted to ensure order-independence.
func ComputeChecksum(data map[string]string) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(data[k]))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil))
}

// ComputeDataSize returns the total size in bytes of all keys and values.
func ComputeDataSize(data map[string]string) int64 {
	var size int64
	for k, v := range data {
		size += int64(len(k)) + int64(len(v))
	}
	return size
}

// DataChanged returns true if the new data produces a different checksum.
func DataChanged(oldChecksum string, newData map[string]string) bool {
	return ComputeChecksum(newData) != oldChecksum
}

// FormatChecksum returns a short version for annotations.
func FormatChecksum(checksum string) string {
	s := strings.TrimPrefix(checksum, "sha256:")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
