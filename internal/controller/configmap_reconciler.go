package controller

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	kmetrics "github.com/vijaygupta/konfigmap/internal/metrics"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

// ConfigMapReconciler watches labeled ConfigMaps and creates versioned snapshots.
type ConfigMapReconciler struct {
	client.Client
	Scheme           *runtime.Scheme
	WorkloadUpdater  *WorkloadUpdater
	MaxConfigMapSize int64 // bytes, default 512KB
	Recorder         record.EventRecorder
}

func (r *ConfigMapReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	// 1. Get the ConfigMap
	var cm corev1.ConfigMap
	if err := r.Get(ctx, req.NamespacedName, &cm); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// 2. Check size limit
	dataSize := versioning.ComputeDataSize(cm.Data)
	if dataSize > r.MaxConfigMapSize {
		logger.Info("ConfigMap exceeds size limit, skipping", "size", dataSize, "limit", r.MaxConfigMapSize)
		kmetrics.ConfigMapOversizedTotal.WithLabelValues(cm.Namespace).Inc()
		return ctrl.Result{}, nil
	}

	// 3. Find corresponding ManagedConfigMap
	var mcm v1alpha1.ManagedConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: cm.Name, Namespace: cm.Namespace}, &mcm); err != nil {
		if errors.IsNotFound(err) {
			logger.Info("No ManagedConfigMap found for labeled ConfigMap", "configmap", cm.Name)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// 4. List existing snapshots to determine next version
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := r.List(ctx, &snapList,
		client.InNamespace(cm.Namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": mcm.Name},
	); err != nil {
		return ctrl.Result{}, err
	}

	// Sort by version descending
	sort.Slice(snapList.Items, func(i, j int) bool {
		return snapList.Items[i].Spec.Version > snapList.Items[j].Spec.Version
	})

	// 5. Check if data actually changed
	newChecksum := versioning.ComputeChecksum(cm.Data)
	previousVersion := 0
	if len(snapList.Items) > 0 {
		previousVersion = snapList.Items[0].Spec.Version
		latestChecksum := snapList.Items[0].Spec.VersionInfo.Checksum
		if latestChecksum == newChecksum {
			// No change
			return ctrl.Result{}, nil
		}
	}

	// 6. Compute next version number
	nextVersion := previousVersion + 1

	// 7. Compute changed keys
	var changedKeys []string
	if len(snapList.Items) > 0 && snapList.Items[0].Spec.Type == v1alpha1.SnapshotTypeFull {
		changedKeys = versioning.ChangedKeys(snapList.Items[0].Spec.Data, cm.Data)
	}

	// 8. Create snapshot
	snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: mcm.Name,
		Namespace:            cm.Namespace,
		Version:              nextVersion,
		Data:                 cm.Data,
		ChangedKeys:          changedKeys,
		CreatedBy:            "controller",
	})

	// Set owner reference
	snap.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion: v1alpha1.GroupVersion.String(),
			Kind:       "ManagedConfigMap",
			Name:       mcm.Name,
			UID:        mcm.UID,
		},
	}

	if err := r.Create(ctx, snap); err != nil {
		return ctrl.Result{}, fmt.Errorf("create snapshot: %w", err)
	}

	logger.Info("Created ConfigMapSnapshot", "version", nextVersion, "configmap", cm.Name)

	// 9. Update metrics
	kmetrics.VersionsTotal.WithLabelValues(cm.Name, cm.Namespace).Inc()
	kmetrics.CurrentVersion.WithLabelValues(cm.Name, cm.Namespace).Set(float64(nextVersion))

	// 10. Emit event (Fix 12)
	if r.Recorder != nil {
		r.Recorder.Eventf(&mcm, corev1.EventTypeNormal, "Versioned",
			"ConfigMap %s versioned: v%d → v%d. Changed keys: %v",
			mcm.Name, previousVersion, nextVersion, changedKeys)
	}

	// 11. Update ManagedConfigMap status (Fix 1: set ObservedGeneration)
	mcm.Status.CurrentVersion = nextVersion
	mcm.Status.ManagedWorkloads = len(mcm.Spec.WorkloadBindings)
	mcm.Status.ObservedGeneration = mcm.Generation
	if err := r.Status().Update(ctx, &mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	// 12. If canary enabled and workload supports it, set active canary
	if mcm.Spec.Canary.Enabled {
		mcm.Status.ActiveCanary = &v1alpha1.ActiveCanary{
			State:         "Progressing",
			CurrentStep:   0,
			TargetVersion: nextVersion,
		}
		if err := r.Status().Update(ctx, &mcm); err != nil {
			return ctrl.Result{}, fmt.Errorf("update canary status: %w", err)
		}
		return ctrl.Result{}, nil
	}

	// 13. No canary — trigger rolling restart on all workloads
	shortChecksum := versioning.FormatChecksum(newChecksum)
	for _, binding := range mcm.Spec.WorkloadBindings {
		if err := r.WorkloadUpdater.TriggerRollingRestart(ctx, cm.Namespace, binding, shortChecksum); err != nil {
			logger.Error(err, "Failed to trigger restart", "workload", binding.Kind+"/"+binding.Name)
		}
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
// Fix 9: Use label selector predicate to only watch managed ConfigMaps.
func (r *ConfigMapReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Fix 12: Wire event recorder
	r.Recorder = mgr.GetEventRecorderFor("konfigmap-controller")

	labelPredicate, _ := predicate.LabelSelectorPredicate(metav1.LabelSelector{
		MatchLabels: map[string]string{"konfigmap.io/managed": "true"},
	})
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.ConfigMap{}, builder.WithPredicates(labelPredicate)).
		Complete(r)
}
