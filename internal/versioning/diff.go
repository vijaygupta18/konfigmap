package versioning

import (
	"encoding/json"
	"fmt"
	"sort"
)

// PatchOperation represents a single JSON Patch operation (RFC 6902).
type PatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value string `json:"value,omitempty"`
}

// ComputeDiff computes a JSON patch string that transforms oldData into newData.
// Operates on flat map[string]string — paths are top-level keys prefixed with /.
func ComputeDiff(oldData, newData map[string]string) (string, error) {
	ops := make([]PatchOperation, 0)

	// Find removed and changed keys
	oldKeys := sortedKeys(oldData)
	for _, k := range oldKeys {
		newVal, exists := newData[k]
		if !exists {
			ops = append(ops, PatchOperation{Op: "remove", Path: "/" + k})
		} else if oldData[k] != newVal {
			ops = append(ops, PatchOperation{Op: "replace", Path: "/" + k, Value: newVal})
		}
	}

	// Find added keys
	newKeys := sortedKeys(newData)
	for _, k := range newKeys {
		if _, exists := oldData[k]; !exists {
			ops = append(ops, PatchOperation{Op: "add", Path: "/" + k, Value: newData[k]})
		}
	}

	b, err := json.Marshal(ops)
	if err != nil {
		return "", fmt.Errorf("marshal patch: %w", err)
	}
	return string(b), nil
}

// ApplyDiff applies a JSON patch string to baseData and returns the result.
func ApplyDiff(baseData map[string]string, patchJSON string) (map[string]string, error) {
	var ops []PatchOperation
	if err := json.Unmarshal([]byte(patchJSON), &ops); err != nil {
		return nil, fmt.Errorf("unmarshal patch: %w", err)
	}

	result := make(map[string]string, len(baseData))
	for k, v := range baseData {
		result[k] = v
	}

	for _, op := range ops {
		key := op.Path
		if len(key) > 0 && key[0] == '/' {
			key = key[1:]
		}
		switch op.Op {
		case "add", "replace":
			result[key] = op.Value
		case "remove":
			delete(result, key)
		default:
			return nil, fmt.Errorf("unsupported patch op: %s", op.Op)
		}
	}
	return result, nil
}

// ChangedKeys returns the list of keys that differ between old and new data.
func ChangedKeys(oldData, newData map[string]string) []string {
	changed := []string{}
	for k, v := range oldData {
		if newV, ok := newData[k]; !ok || v != newV {
			changed = append(changed, k)
		}
	}
	for k := range newData {
		if _, ok := oldData[k]; !ok {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	return changed
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
