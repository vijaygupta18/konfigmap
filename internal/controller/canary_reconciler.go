package controller

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/canary"
	kmetrics "github.com/vijaygupta/konfigmap/internal/metrics"
)

// CanaryReconciler manages progressive ConfigMap rollouts.
type CanaryReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder record.EventRecorder
}

func (r *CanaryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var mcm v1alpha1.ManagedConfigMap
	if err := r.Get(ctx, req.NamespacedName, &mcm); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Only process if canary is active
	if mcm.Status.ActiveCanary == nil {
		return ctrl.Result{}, nil
	}

	ac := mcm.Status.ActiveCanary
	switch ac.State {
	case "Progressing":
		return r.handleProgressing(ctx, &mcm)
	case "Paused":
		return ctrl.Result{}, nil // Wait for user to resume
	case "RollingBack":
		return r.handleRollback(ctx, &mcm)
	default:
		logger.Info("Unknown canary state", "state", ac.State)
		return ctrl.Result{}, nil
	}
}

func (r *CanaryReconciler) handleProgressing(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	ac := mcm.Status.ActiveCanary
	step := mcm.Spec.Canary.Steps[ac.CurrentStep]

	// Find the target snapshot
	var snap v1alpha1.ConfigMapSnapshot
	snapName := fmt.Sprintf("%s-v%d", mcm.Name, ac.TargetVersion)
	if err := r.Get(ctx, types.NamespacedName{Name: snapName, Namespace: mcm.Namespace}, &snap); err != nil {
		return ctrl.Result{}, fmt.Errorf("get target snapshot: %w", err)
	}

	canaryConfigMapName := fmt.Sprintf("%s-canary-v%d", mcm.Name, ac.TargetVersion)

	// Ensure canary ConfigMap exists
	var canaryCM corev1.ConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: canaryConfigMapName, Namespace: mcm.Namespace}, &canaryCM); err != nil {
		if errors.IsNotFound(err) {
			canaryCM = corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      canaryConfigMapName,
					Namespace: mcm.Namespace,
					Labels: map[string]string{
						"konfigmap.io/canary": "true",
					},
				},
				Data: snap.Spec.Data,
			}
			if err := r.Create(ctx, &canaryCM); err != nil {
				return ctrl.Result{}, fmt.Errorf("create canary configmap: %w", err)
			}
		} else {
			return ctrl.Result{}, err
		}
	}

	// Process each workload binding
	for _, binding := range mcm.Spec.WorkloadBindings {
		switch binding.Kind {
		case "Deployment":
			if err := r.handleDeploymentCanary(ctx, mcm, ac, &snap, binding, canaryConfigMapName, step); err != nil {
				return ctrl.Result{}, err
			}
		case "StatefulSet":
			// Fix 10: stub for StatefulSet canary
			logger.Info("StatefulSet canary not yet implemented, falling back to rolling restart")
		case "DaemonSet":
			// Fix 10: stub for DaemonSet canary
			logger.Info("DaemonSet canary not yet implemented, falling back to rolling restart")
		default:
			logger.Info("Unsupported workload kind for canary", "kind", binding.Kind)
		}
	}

	// Emit event on first step (Fix 12)
	if ac.CurrentStep == 0 && ac.CanaryDeploymentName != "" {
		r.recordEvent(mcm, corev1.EventTypeNormal, "CanaryStarted",
			"Started canary rollout to version %d, step %d/%d (%d%%)",
			ac.TargetVersion, ac.CurrentStep+1, len(mcm.Spec.Canary.Steps), step.Percentage)
	}

	// Update status
	mcm.Status.ActiveCanary = ac
	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	// Fix 11: Requeue for health check / step advancement
	if step.PauseDuration != nil {
		return ctrl.Result{RequeueAfter: step.PauseDuration.Duration}, nil
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

func (r *CanaryReconciler) handleDeploymentCanary(
	ctx context.Context,
	mcm *v1alpha1.ManagedConfigMap,
	ac *v1alpha1.ActiveCanary,
	snap *v1alpha1.ConfigMapSnapshot,
	binding v1alpha1.WorkloadBinding,
	canaryConfigMapName string,
	step v1alpha1.CanaryStep,
) error {
	logger := log.FromContext(ctx)

	// Get original Deployment
	var original appsv1.Deployment
	if err := r.Get(ctx, types.NamespacedName{Name: binding.Name, Namespace: mcm.Namespace}, &original); err != nil {
		return fmt.Errorf("get original deployment: %w", err)
	}

	canaryName := binding.Name + "-canary"

	// Calculate replica split
	totalReplicas := int32(1)
	if original.Spec.Replicas != nil {
		totalReplicas = *original.Spec.Replicas
	}

	// Store original replicas on first step
	if ac.CurrentStep == 0 && ac.OriginalReplicas == 0 {
		ac.OriginalReplicas = totalReplicas
	}
	if ac.OriginalReplicas > 0 {
		totalReplicas = ac.OriginalReplicas
	}

	canaryReplicas := canary.CalculateCanaryReplicas(totalReplicas, step.Percentage)
	originalReplicas := totalReplicas - canaryReplicas

	// Check if canary Deployment exists
	var canaryDeploy appsv1.Deployment
	canaryExists := true
	if err := r.Get(ctx, types.NamespacedName{Name: canaryName, Namespace: mcm.Namespace}, &canaryDeploy); err != nil {
		if errors.IsNotFound(err) {
			canaryExists = false
		} else {
			return err
		}
	}

	if !canaryExists {
		// Create canary Deployment — pass originalConfigMapName for ref rewriting
		cd := canary.CloneDeploymentForCanary(&original, mcm.Spec.ConfigMapRef.Name, canaryConfigMapName, canaryReplicas)
		cd.OwnerReferences = []metav1.OwnerReference{
			{
				APIVersion: v1alpha1.GroupVersion.String(),
				Kind:       "ManagedConfigMap",
				Name:       mcm.Name,
				UID:        mcm.UID,
			},
		}
		if err := r.Create(ctx, cd); err != nil {
			return fmt.Errorf("create canary deployment: %w", err)
		}
		logger.Info("Created canary Deployment", "name", canaryName, "replicas", canaryReplicas)
	} else {
		// Update canary replicas for current step
		canaryDeploy.Spec.Replicas = &canaryReplicas
		if err := r.Update(ctx, &canaryDeploy); err != nil {
			return fmt.Errorf("update canary deployment: %w", err)
		}
	}

	// Scale down original
	scaler := canary.NewScaler(r.Client)
	if err := scaler.ScaleDeployment(ctx, mcm.Namespace, binding.Name, originalReplicas); err != nil {
		return fmt.Errorf("scale original: %w", err)
	}

	// Update canary state
	ac.CanaryDeploymentName = canaryName
	kmetrics.CanaryInProgress.WithLabelValues(mcm.Name, mcm.Namespace).Set(1)
	kmetrics.CanaryCurrentStep.WithLabelValues(mcm.Name, mcm.Namespace).Set(float64(ac.CurrentStep))

	return nil
}

// AdvanceCanary moves to the next step or promotes if at the last step.
func (r *CanaryReconciler) AdvanceCanary(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	ac := mcm.Status.ActiveCanary

	isLastStep := ac.CurrentStep >= len(mcm.Spec.Canary.Steps)-1

	if isLastStep {
		// Promote: update original ConfigMap with canary data, restore replicas, clean up
		return r.promoteCanary(ctx, mcm)
	}

	// Advance to next step
	ac.CurrentStep++
	step := mcm.Spec.Canary.Steps[ac.CurrentStep]
	logger.Info("Advancing canary", "step", ac.CurrentStep, "percentage", step.Percentage)

	r.recordEvent(mcm, corev1.EventTypeNormal, "CanaryAdvanced",
		"Advanced canary to step %d/%d (%d%%)",
		ac.CurrentStep+1, len(mcm.Spec.Canary.Steps), step.Percentage)

	mcm.Status.ActiveCanary = ac
	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	// Requeue to process the new step
	return ctrl.Result{Requeue: true}, nil
}

func (r *CanaryReconciler) promoteCanary(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	ac := mcm.Status.ActiveCanary

	// Get canary ConfigMap data
	canaryConfigMapName := fmt.Sprintf("%s-canary-v%d", mcm.Name, ac.TargetVersion)
	var canaryCM corev1.ConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: canaryConfigMapName, Namespace: mcm.Namespace}, &canaryCM); err != nil {
		return ctrl.Result{}, fmt.Errorf("get canary configmap: %w", err)
	}

	// Update original ConfigMap with canary data
	var originalCM corev1.ConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: mcm.Spec.ConfigMapRef.Name, Namespace: mcm.Namespace}, &originalCM); err != nil {
		if !errors.IsNotFound(err) {
			return ctrl.Result{}, fmt.Errorf("get original configmap: %w", err)
		}
	} else {
		originalCM.Data = canaryCM.Data
		if err := r.Update(ctx, &originalCM); err != nil {
			return ctrl.Result{}, fmt.Errorf("update original configmap: %w", err)
		}
	}

	// Restore original replicas and delete canary resources (Fix 18: workload-type-aware)
	for _, binding := range mcm.Spec.WorkloadBindings {
		switch binding.Kind {
		case "Deployment":
			if ac.OriginalReplicas > 0 {
				scaler := canary.NewScaler(r.Client)
				if err := scaler.ScaleDeployment(ctx, mcm.Namespace, binding.Name, ac.OriginalReplicas); err != nil {
					logger.Error(err, "Failed to restore original replicas", "deployment", binding.Name)
				}
			}
		case "StatefulSet":
			logger.Info("StatefulSet promotion not yet implemented", "name", binding.Name)
		case "DaemonSet":
			logger.Info("DaemonSet promotion not yet implemented", "name", binding.Name)
		}
	}

	// Delete canary Deployment
	if ac.CanaryDeploymentName != "" {
		var canaryDeploy appsv1.Deployment
		if err := r.Get(ctx, types.NamespacedName{Name: ac.CanaryDeploymentName, Namespace: mcm.Namespace}, &canaryDeploy); err == nil {
			if err := r.Delete(ctx, &canaryDeploy); err != nil {
				logger.Error(err, "Failed to delete canary deployment")
			}
		}
	}

	// Delete canary ConfigMap
	if err := r.Delete(ctx, &canaryCM); err != nil {
		logger.Error(err, "Failed to delete canary configmap")
	}

	// Clear canary state and update version
	mcm.Status.ActiveCanary = nil
	mcm.Status.CurrentVersion = ac.TargetVersion
	kmetrics.CanaryInProgress.WithLabelValues(mcm.Name, mcm.Namespace).Set(0)
	kmetrics.CanarySuccessesTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()

	r.recordEvent(mcm, corev1.EventTypeNormal, "CanaryPromoted",
		"Canary promoted to version %d", ac.TargetVersion)

	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	logger.Info("Canary promoted", "configmap", mcm.Name, "version", ac.TargetVersion)
	return ctrl.Result{}, nil
}

func (r *CanaryReconciler) handleRollback(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	ac := mcm.Status.ActiveCanary

	// Delete canary Deployment
	if ac.CanaryDeploymentName != "" {
		var canaryDeploy appsv1.Deployment
		if err := r.Get(ctx, types.NamespacedName{Name: ac.CanaryDeploymentName, Namespace: mcm.Namespace}, &canaryDeploy); err == nil {
			if err := r.Delete(ctx, &canaryDeploy); err != nil {
				logger.Error(err, "Failed to delete canary deployment")
			}
		}
	}

	// Delete canary ConfigMap
	canaryConfigMapName := fmt.Sprintf("%s-canary-v%d", mcm.Name, ac.TargetVersion)
	var canaryCM corev1.ConfigMap
	if err := r.Get(ctx, types.NamespacedName{Name: canaryConfigMapName, Namespace: mcm.Namespace}, &canaryCM); err == nil {
		if err := r.Delete(ctx, &canaryCM); err != nil {
			logger.Error(err, "Failed to delete canary configmap")
		}
	}

	// Fix 18: Restore original replicas — workload-type-aware
	for _, binding := range mcm.Spec.WorkloadBindings {
		switch binding.Kind {
		case "Deployment":
			if ac.OriginalReplicas > 0 {
				scaler := canary.NewScaler(r.Client)
				if err := scaler.ScaleDeployment(ctx, mcm.Namespace, binding.Name, ac.OriginalReplicas); err != nil {
					logger.Error(err, "Failed to restore original replicas", "deployment", binding.Name)
				}
			}
		case "StatefulSet":
			logger.Info("StatefulSet rollback not yet implemented", "name", binding.Name)
		case "DaemonSet":
			logger.Info("DaemonSet rollback not yet implemented", "name", binding.Name)
		}
	}

	// Clear canary state
	mcm.Status.ActiveCanary = nil
	kmetrics.CanaryInProgress.WithLabelValues(mcm.Name, mcm.Namespace).Set(0)
	kmetrics.CanaryFailuresTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()

	r.recordEvent(mcm, corev1.EventTypeNormal, "CanaryFailed",
		"Canary rollout to version %d failed: %s", ac.TargetVersion, ac.FailureReason)

	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	logger.Info("Canary rollback completed", "configmap", mcm.Name)
	return ctrl.Result{}, nil
}

func (r *CanaryReconciler) recordEvent(mcm *v1alpha1.ManagedConfigMap, eventType, reason, messageFmt string, args ...interface{}) {
	if r.Recorder != nil {
		r.Recorder.Eventf(mcm, eventType, reason, messageFmt, args...)
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *CanaryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.Recorder = mgr.GetEventRecorderFor("konfigmap-canary")
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.ManagedConfigMap{}).
		Complete(r)
}
