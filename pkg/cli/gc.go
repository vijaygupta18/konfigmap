package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	// Process from highest to lowest version — this ensures we don't try to
	// convert the anchor (lowest) snapshot since there's nothing below it.
	if len(fullSnapshots) > maxSnapshots {
		toConvert := fullSnapshots[maxSnapshots:]
		// Track which snapshots remain as full (both kept and unconvertible)
		remainingFull := make(map[int]map[string]string)
		for _, s := range fullSnapshots[:maxSnapshots] {
			remainingFull[s.Spec.Version] = s.Spec.Data
		}

		// Sort toConvert by version ascending — process lowest first so the
		// very oldest becomes the anchor and subsequent ones diff off it.
		sort.Slice(toConvert, func(i, j int) bool {
			return toConvert[i].Spec.Version < toConvert[j].Spec.Version
		})
		for i := 0; i < len(toConvert); i++ {
			snap := toConvert[i]

			// Find the nearest full snapshot below this version (kept or unconverted)
			baseVersion := 0
			for v := range remainingFull {
				if v < snap.Spec.Version && v > baseVersion {
					baseVersion = v
				}
			}
			if baseVersion == 0 {
				// This is the anchor — keep it as a full snapshot
				remainingFull[snap.Spec.Version] = snap.Spec.Data
				continue
			}

			baseData := remainingFull[baseVersion]

			// Compute forward diff
			patch, err := versioning.ComputeDiff(baseData, snap.Spec.Data)
			if err != nil {
				fmt.Fprintf(out, "Warning: failed to compute diff for v%d: %v\n", snap.Spec.Version, err)
				continue
			}

			// Save snapshot metadata before deleting
			version := snap.Spec.Version
			versionInfo := snap.Spec.VersionInfo
			labels := snap.Labels
			ownerRefs := snap.OwnerReferences

			// Delete old full snapshot first
			snapCopy := snap
			if err := c.Delete(ctx, &snapCopy); err != nil {
				fmt.Fprintf(out, "Warning: failed to delete old snapshot v%d: %v\n", version, err)
				continue
			}

			// Create new diff snapshot with same name
			diffSnap := &v1alpha1.ConfigMapSnapshot{
				ObjectMeta: metav1.ObjectMeta{
					Name:            fmt.Sprintf("%s-v%d", name, version),
					Namespace:       namespace,
					Labels:          labels,
					OwnerReferences: ownerRefs,
				},
				Spec: v1alpha1.ConfigMapSnapshotSpec{
					Version:     version,
					Type:        v1alpha1.SnapshotTypeDiff,
					Patch:       patch,
					BaseVersion: baseVersion,
					VersionInfo: versionInfo,
				},
			}

			if err := c.Create(ctx, diffSnap); err != nil {
				fmt.Fprintf(out, "Warning: failed to create diff for v%d: %v\n", version, err)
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
