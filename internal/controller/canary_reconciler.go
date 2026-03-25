package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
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
	Scheme *runtime.Scheme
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

	// Process each Deployment binding
	for _, binding := range mcm.Spec.WorkloadBindings {
		if binding.Kind != "Deployment" {
			continue // Only Deployments support canary via cloning for now
		}

		// Get original Deployment
		var original appsv1.Deployment
		if err := r.Get(ctx, types.NamespacedName{Name: binding.Name, Namespace: mcm.Namespace}, &original); err != nil {
			return ctrl.Result{}, fmt.Errorf("get original deployment: %w", err)
		}

		canaryName := binding.Name + "-canary"
		canaryConfigMapName := fmt.Sprintf("%s-canary-v%d", mcm.Name, ac.TargetVersion)

		// Check if canary ConfigMap exists, create if not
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
		if err := r.Get(ctx, types.NamespacedName{Name: canaryName, Namespace: mcm.Namespace}, &canaryDeploy); err != nil {
			if errors.IsNotFound(err) {
				// Create canary Deployment — pass originalConfigMapName for ref rewriting (Fix 10)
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
					return ctrl.Result{}, fmt.Errorf("create canary deployment: %w", err)
				}
				logger.Info("Created canary Deployment", "name", canaryName, "replicas", canaryReplicas)
			} else {
				return ctrl.Result{}, err
			}
		} else {
			// Update canary replicas for current step
			canaryDeploy.Spec.Replicas = &canaryReplicas
			if err := r.Update(ctx, &canaryDeploy); err != nil {
				return ctrl.Result{}, fmt.Errorf("update canary deployment: %w", err)
			}
		}

		// Scale down original
		scaler := canary.NewScaler(r.Client)
		if err := scaler.ScaleDeployment(ctx, mcm.Namespace, binding.Name, originalReplicas); err != nil {
			return ctrl.Result{}, fmt.Errorf("scale original: %w", err)
		}

		// Update canary state
		ac.CanaryDeploymentName = canaryName
		kmetrics.CanaryInProgress.WithLabelValues(mcm.Name, mcm.Namespace).Set(1)
		kmetrics.CanaryCurrentStep.WithLabelValues(mcm.Name, mcm.Namespace).Set(float64(ac.CurrentStep))
	}

	// Update status
	mcm.Status.ActiveCanary = ac
	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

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

	// Restore original replicas
	for _, binding := range mcm.Spec.WorkloadBindings {
		if binding.Kind == "Deployment" && ac.OriginalReplicas > 0 {
			scaler := canary.NewScaler(r.Client)
			if err := scaler.ScaleDeployment(ctx, mcm.Namespace, binding.Name, ac.OriginalReplicas); err != nil {
				logger.Error(err, "Failed to restore original replicas")
			}
		}
	}

	// Clear canary state
	mcm.Status.ActiveCanary = nil
	kmetrics.CanaryInProgress.WithLabelValues(mcm.Name, mcm.Namespace).Set(0)
	kmetrics.CanaryFailuresTotal.WithLabelValues(mcm.Name, mcm.Namespace).Inc()

	if err := r.Status().Update(ctx, mcm); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}

	logger.Info("Canary rollback completed", "configmap", mcm.Name)
	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *CanaryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.ManagedConfigMap{}).
		Complete(r)
}
