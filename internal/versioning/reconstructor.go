package versioning

import (
	"fmt"
	"sort"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

// ReconstructVersion rebuilds the full ConfigMap data for a given version
// by finding the nearest snapshot and applying forward diffs.
func ReconstructVersion(snapshots []v1alpha1.ConfigMapSnapshot, targetVersion int) (map[string]string, error) {
	// Build version map
	byVersion := make(map[int]*v1alpha1.ConfigMapSnapshot, len(snapshots))
	for i := range snapshots {
		byVersion[snapshots[i].Spec.Version] = &snapshots[i]
	}

	target, ok := byVersion[targetVersion]
	if !ok {
		return nil, fmt.Errorf("version %d not found", targetVersion)
	}

	// If target is a full snapshot, return directly
	if target.Spec.Type == v1alpha1.SnapshotTypeFull {
		result := make(map[string]string, len(target.Spec.Data))
		for k, v := range target.Spec.Data {
			result[k] = v
		}
		return result, nil
	}

	// Find the anchor snapshot by walking backward through the chain
	chain := []int{targetVersion}
	current := targetVersion
	for {
		snap, ok := byVersion[current]
		if !ok {
			return nil, fmt.Errorf("broken chain: version %d not found", current)
		}
		if snap.Spec.Type == v1alpha1.SnapshotTypeFull {
			break
		}
		chain = append(chain, snap.Spec.BaseVersion)
		current = snap.Spec.BaseVersion
	}

	// Reverse chain so it goes from anchor snapshot → target
	sort.Ints(chain)

	// Start from anchor snapshot
	anchor := byVersion[chain[0]]
	if anchor.Spec.Type != v1alpha1.SnapshotTypeFull {
		return nil, fmt.Errorf("no anchor snapshot found in chain for version %d", targetVersion)
	}

	data := make(map[string]string, len(anchor.Spec.Data))
	for k, v := range anchor.Spec.Data {
		data[k] = v
	}

	// Apply forward diffs
	for _, ver := range chain[1:] {
		snap := byVersion[ver]
		if snap.Spec.Type == v1alpha1.SnapshotTypeFull {
			// Another snapshot in the chain — use it directly
			data = make(map[string]string, len(snap.Spec.Data))
			for k, v := range snap.Spec.Data {
				data[k] = v
			}
			continue
		}
		var err error
		data, err = ApplyDiff(data, snap.Spec.Patch)
		if err != nil {
			return nil, fmt.Errorf("apply diff v%d: %w", ver, err)
		}
	}

	return data, nil
}
