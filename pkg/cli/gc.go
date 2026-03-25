package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func newGCCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "gc [name]",
		Short: "Trigger garbage collection of old snapshots",
		Long:  "Manually triggers garbage collection for a ManagedConfigMap, converting excess snapshots to diffs and deleting old diffs.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGC(args[0], namespace)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runGC(name, namespace string) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("get kubeconfig: %w", err)
	}

	scheme := newScheme()
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	return runGCWithClient(c, name, namespace, os.Stdout)
}

func runGCWithClient(c client.Client, name, namespace string, out io.Writer) error {
	ctx := context.Background()

	// 1. Get ManagedConfigMap for retention policy
	var mcm v1alpha1.ManagedConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &mcm); err != nil {
		return fmt.Errorf("get ManagedConfigMap: %w", err)
	}

	// 2. Check for active canary — skip if in progress
	if mcm.Status.ActiveCanary != nil {
		fmt.Fprintf(out, "Skipping GC for %s: canary rollout in progress\n", name)
		return nil
	}

	// 3. List all snapshots for this ManagedConfigMap
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(ctx, &snapList, client.InNamespace(namespace), client.MatchingLabels{
		"konfigmap.io/managed-configmap": name,
	}); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	// Separate into full snapshots and diffs, sorted by version descending
	var fullSnapshots, diffs []v1alpha1.ConfigMapSnapshot
	for _, snap := range snapList.Items {
		if snap.Spec.Type == v1alpha1.SnapshotTypeFull {
			fullSnapshots = append(fullSnapshots, snap)
		} else {
			diffs = append(diffs, snap)
		}
	}

	sort.Slice(fullSnapshots, func(i, j int) bool {
		return fullSnapshots[i].Spec.Version > fullSnapshots[j].Spec.Version
	})
	sort.Slice(diffs, func(i, j int) bool {
		return diffs[i].Spec.Version > diffs[j].Spec.Version
	})

	maxSnapshots := mcm.Spec.Retention.Snapshots
	maxDiffs := mcm.Spec.Retention.DiffHistory

	convertedCount := 0
	deletedCount := 0

	// 4. Convert excess full snapshots to diffs (keep the newest maxSnapshots)
	if len(fullSnapshots) > maxSnapshots {
		toConvert := fullSnapshots[maxSnapshots:]
		for _, snap := range toConvert {
			// Find the base version (the nearest older full snapshot that will be kept)
			baseVersion := 0
			for _, kept := range fullSnapshots[:maxSnapshots] {
				if kept.Spec.Version < snap.Spec.Version && kept.Spec.Version > baseVersion {
					baseVersion = kept.Spec.Version
				}
			}
			if baseVersion == 0 {
				// No anchor snapshot below this one; skip conversion
				continue
			}

			// Find the base snapshot data
			var baseData map[string]string
			for _, kept := range fullSnapshots {
				if kept.Spec.Version == baseVersion {
					baseData = kept.Spec.Data
					break
				}
			}
			if baseData == nil {
				continue
			}

			// Compute forward diff
			patch, err := versioning.ComputeDiff(baseData, snap.Spec.Data)
			if err != nil {
				fmt.Fprintf(out, "Warning: failed to compute diff for v%d: %v\n", snap.Spec.Version, err)
				continue
			}

			// Create new diff snapshot
			diffSnap := snap.DeepCopy()
			diffSnap.Name = fmt.Sprintf("%s-v%d", name, snap.Spec.Version)
			diffSnap.ResourceVersion = ""
			diffSnap.UID = ""
			diffSnap.Spec.Type = v1alpha1.SnapshotTypeDiff
			diffSnap.Spec.Patch = patch
			diffSnap.Spec.BaseVersion = baseVersion
			diffSnap.Spec.Data = nil

			if err := c.Create(ctx, diffSnap); err != nil {
				fmt.Fprintf(out, "Warning: failed to create diff for v%d: %v\n", snap.Spec.Version, err)
				continue
			}

			// Delete old full snapshot
			snapCopy := snap
			if err := c.Delete(ctx, &snapCopy); err != nil {
				fmt.Fprintf(out, "Warning: failed to delete old snapshot v%d: %v\n", snap.Spec.Version, err)
				continue
			}

			convertedCount++
		}
	}

	// 5. Delete excess diffs
	// Re-list diffs after conversion
	var updatedSnapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(ctx, &updatedSnapList, client.InNamespace(namespace), client.MatchingLabels{
		"konfigmap.io/managed-configmap": name,
	}); err == nil {
		var allDiffs []v1alpha1.ConfigMapSnapshot
		for _, snap := range updatedSnapList.Items {
			if snap.Spec.Type == v1alpha1.SnapshotTypeDiff {
				allDiffs = append(allDiffs, snap)
			}
		}

		sort.Slice(allDiffs, func(i, j int) bool {
			return allDiffs[i].Spec.Version > allDiffs[j].Spec.Version
		})

		if len(allDiffs) > maxDiffs {
			toDelete := allDiffs[maxDiffs:]
			for _, snap := range toDelete {
				snapCopy := snap
				if err := c.Delete(ctx, &snapCopy); err != nil {
					fmt.Fprintf(out, "Warning: failed to delete old diff v%d: %v\n", snap.Spec.Version, err)
					continue
				}
				deletedCount++
			}
		}
	}

	fmt.Fprintf(out, "GC complete for %s: converted %d snapshots to diffs, deleted %d expired diffs\n",
		name, convertedCount, deletedCount)

	return nil
}
