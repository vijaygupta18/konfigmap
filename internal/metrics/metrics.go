package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	VersionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_versions_total",
			Help: "Total number of ConfigMap versions created",
		},
		[]string{"configmap", "namespace"},
	)

	CurrentVersion = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_current_version",
			Help: "Current active version number",
		},
		[]string{"configmap", "namespace"},
	)

	SnapshotsStored = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_snapshots_stored",
			Help: "Number of full snapshots currently stored",
		},
		[]string{"configmap", "namespace"},
	)

	DiffsStored = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_diffs_stored",
			Help: "Number of compressed diffs currently stored",
		},
		[]string{"configmap", "namespace"},
	)

	RollbacksTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_rollbacks_total",
			Help: "Total number of rollbacks performed",
		},
		[]string{"configmap", "namespace", "trigger"},
	)

	RollbackDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "konfigmap_rollback_duration_seconds",
			Help:    "Duration of rollback operations",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"configmap", "namespace"},
	)

	CanaryInProgress = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_canary_in_progress",
			Help: "1 if a canary rollout is active, 0 otherwise",
		},
		[]string{"configmap", "namespace"},
	)

	CanaryCurrentStep = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_canary_current_step",
			Help: "Current canary rollout step",
		},
		[]string{"configmap", "namespace"},
	)

	CanarySuccessesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_canary_successes_total",
			Help: "Total successful canary rollouts",
		},
		[]string{"configmap", "namespace"},
	)

	CanaryFailuresTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_canary_failures_total",
			Help: "Total failed canary rollouts",
		},
		[]string{"configmap", "namespace"},
	)

	CanaryHealthcheckFailuresTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_canary_healthcheck_failures_total",
			Help: "Total individual health check failures during canary",
		},
		[]string{"configmap", "namespace"},
	)

	GCRunsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "konfigmap_gc_runs_total",
			Help: "Total garbage collection cycles",
		},
	)

	GCSnapshotsConvertedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_gc_snapshots_converted_total",
			Help: "Total snapshots converted to diffs by GC",
		},
		[]string{"configmap", "namespace"},
	)

	GCVersionsDeletedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_gc_versions_deleted_total",
			Help: "Total old diffs deleted by GC",
		},
		[]string{"configmap", "namespace"},
	)

	GCSkippedCanaryTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_gc_skipped_active_canary_total",
			Help: "GC cycles skipped due to active canary",
		},
		[]string{"configmap", "namespace"},
	)

	ReconcileDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "konfigmap_reconcile_duration_seconds",
			Help:    "Duration of reconcile loops",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"reconciler"},
	)

	ReconcileErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_reconcile_errors_total",
			Help: "Total reconcile errors",
		},
		[]string{"reconciler"},
	)

	ManagedConfigMapsTotal = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "konfigmap_managed_configmaps_total",
			Help: "Total number of managed ConfigMaps",
		},
		[]string{"namespace"},
	)

	ConfigMapOversizedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "konfigmap_configmap_oversized_total",
			Help: "ConfigMaps skipped for exceeding size limit",
		},
		[]string{"namespace"},
	)
)

func init() {
	metrics.Registry.MustRegister(
		VersionsTotal, CurrentVersion, SnapshotsStored, DiffsStored,
		RollbacksTotal, RollbackDuration,
		CanaryInProgress, CanaryCurrentStep, CanarySuccessesTotal, CanaryFailuresTotal, CanaryHealthcheckFailuresTotal,
		GCRunsTotal, GCSnapshotsConvertedTotal, GCVersionsDeletedTotal, GCSkippedCanaryTotal,
		ReconcileDuration, ReconcileErrorsTotal,
		ManagedConfigMapsTotal, ConfigMapOversizedTotal,
	)
}
