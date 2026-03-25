package controller

import (
	"context"
	"fmt"
	"sort"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	kmetrics "github.com/vijaygupta/konfigmap/internal/metrics"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

// GCReconciler periodically cleans up old ConfigMapSnapshots.
type GCReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Interval time.Duration // default 5m
}

// Start implements manager.Runnable — runs GC on a timer.
func (r *GCReconciler) Start(ctx context.Context) error {
	if r.Interval == 0 {
		r.Interval = 5 * time.Minute
	}
	ticker := time.NewTicker(r.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			r.runGC(ctx)
		}
	}
}

func (r *GCReconciler) runGC(ctx context.Context) {
	logger := log.FromContext(ctx).WithName("gc")
	kmetrics.GCRunsTotal.Inc()

	var mcmList v1alpha1.ManagedConfigMapList
	if err := r.List(ctx, &mcmList); err != nil {
		logger.Error(err, "Failed to list ManagedConfigMaps")
		return
	}

	for i := range mcmList.Items {
		mcm := &mcmList.Items[i]

		// Skip if canary is active
		if mcm.Status.ActiveCanary != nil {
			kmetrics.GCSkippedCanaryTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()
			continue
		}

		if err := r.RunGCForManagedConfigMap(ctx, mcm); err != nil {
			logger.Error(err, "GC failed for ManagedConfigMap", "name", mcm.Name)
		}
	}
}

// RunGCForManagedConfigMap runs garbage collection for a single ManagedConfigMap.
func (r *GCReconciler) RunGCForManagedConfigMap(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) error {
	logger := log.FromContext(ctx).WithName("gc")

	// List all snapshots for this ManagedConfigMap
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := r.List(ctx, &snapList,
		client.InNamespace(mcm.Namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	// Sort by version ascending
	sort.Slice(snapList.Items, func(i, j int) bool {
		return snapList.Items[i].Spec.Version < snapList.Items[j].Spec.Version
	})

	// Separate snapshots and diffs
	var fullSnapshots []int // versions that are full snapshots
	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeFull {
			fullSnapshots = append(fullSnapshots, s.Spec.Version)
		}
	}

	retention := mcm.Spec.Retention
	if retention.Snapshots == 0 {
		retention.Snapshots = 10
	}

	// Convert excess snapshots to diffs (keep the N most recent + always keep the oldest as anchor)
	if len(fullSnapshots) > retention.Snapshots+1 {
		// Versions to convert: everything except the oldest (anchor) and the N most recent
		toConvert := fullSnapshots[1 : len(fullSnapshots)-retention.Snapshots]

		byVersion := make(map[int]*v1alpha1.ConfigMapSnapshot, len(snapList.Items))
		for i := range snapList.Items {
			byVersion[snapList.Items[i].Spec.Version] = &snapList.Items[i]
		}

		for _, ver := range toConvert {
			snap := byVersion[ver]
			prevVer := ver - 1
			prevSnap, ok := byVersion[prevVer]
			if !ok {
				continue // Can't compute diff without previous version
			}

			// Compute forward diff from previous version
			var prevData map[string]string
			if prevSnap.Spec.Type == v1alpha1.SnapshotTypeFull {
				prevData = prevSnap.Spec.Data
			} else {
				// Reconstruct previous version
				var err error
				prevData, err = versioning.ReconstructVersion(snapList.Items, prevVer)
				if err != nil {
					logger.Error(err, "Failed to reconstruct version for diff", "version", prevVer)
					continue
				}
			}

			patch, err := versioning.ComputeDiff(prevData, snap.Spec.Data)
			if err != nil {
				logger.Error(err, "Failed to compute diff", "version", ver)
				continue
			}

			// Fix 8: Two-step conversion — delete old snapshot, then create diff replacement
			diffSnap := snap.DeepCopy()
			diffSnap.ResourceVersion = "" // new resource
			diffSnap.Spec.Type = v1alpha1.SnapshotTypeDiff
			diffSnap.Spec.Patch = patch
			diffSnap.Spec.BaseVersion = prevVer
			diffSnap.Spec.Data = nil

			if err := r.Delete(ctx, snap); err != nil {
				logger.Info("Failed to delete old snapshot, will retry next GC cycle", "version", ver)
				continue
			}
			if err := r.Create(ctx, diffSnap); err != nil {
				logger.Error(err, "Failed to create diff snapshot", "version", ver)
				continue
			}

			kmetrics.GCSnapshotsConvertedTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()
			logger.Info("Converted snapshot to diff", "version", ver)
		}
	}

	// Delete excess diffs
	var diffs []v1alpha1.ConfigMapSnapshot
	// Re-list after potential conversions
	if err := r.List(ctx, &snapList,
		client.InNamespace(mcm.Namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		return fmt.Errorf("re-list snapshots: %w", err)
	}

	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeDiff {
			diffs = append(diffs, s)
		}
	}

	sort.Slice(diffs, func(i, j int) bool {
		return diffs[i].Spec.Version < diffs[j].Spec.Version
	})

	// Fix 19: DiffHistory: 0 is valid — means keep no diffs. Kubebuilder default handles new resources.
	maxDiffs := retention.DiffHistory

	if len(diffs) > maxDiffs {
		toDelete := diffs[:len(diffs)-maxDiffs]
		for i := range toDelete {
			if err := r.Delete(ctx, &toDelete[i]); err != nil {
				logger.Error(err, "Failed to delete old diff", "version", toDelete[i].Spec.Version)
				continue
			}
			kmetrics.GCVersionsDeletedTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()
		}
	}

	// Update stored counts
	var snapCount, diffCount int
	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeFull {
			snapCount++
		} else {
			diffCount++
		}
	}
	kmetrics.SnapshotsStored.WithLabelValues(mcm.Name, mcm.Namespace).Set(float64(snapCount))
	kmetrics.DiffsStored.WithLabelValues(mcm.Name, mcm.Namespace).Set(float64(diffCount))

	return nil
}
