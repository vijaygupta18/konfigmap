package canary

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Scaler manages replica counts during canary rollouts.
type Scaler struct {
	client client.Client
}

// NewScaler creates a new Scaler.
func NewScaler(c client.Client) *Scaler {
	return &Scaler{client: c}
}

// ScaleDeployment sets the replica count on a Deployment.
func (s *Scaler) ScaleDeployment(ctx context.Context, namespace, name string, replicas int32) error {
	deploy := &appsv1.Deployment{}
	if err := s.client.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, deploy); err != nil {
		return fmt.Errorf("get deployment %s: %w", name, err)
	}
	deploy.Spec.Replicas = &replicas
	return s.client.Update(ctx, deploy)
}

// GetCurrentReplicas returns the current spec replicas for a Deployment.
func (s *Scaler) GetCurrentReplicas(ctx context.Context, namespace, name string) (int32, error) {
	deploy := &appsv1.Deployment{}
	if err := s.client.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, deploy); err != nil {
		return 0, fmt.Errorf("get deployment %s: %w", name, err)
	}
	if deploy.Spec.Replicas == nil {
		return 1, nil // K8s default
	}
	return *deploy.Spec.Replicas, nil
}
