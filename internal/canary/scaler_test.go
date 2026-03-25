package canary

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestScaler_ScaleDeployment(t *testing.T) {
	replicas := int32(5)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
		},
	}

	scheme := runtime.NewScheme()
	_ = appsv1.AddToScheme(scheme)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(deploy).Build()

	scaler := NewScaler(fakeClient)
	ctx := context.Background()

	err := scaler.ScaleDeployment(ctx, "default", "my-app", 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := scaler.GetCurrentReplicas(ctx, "default", "my-app")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 3 {
		t.Fatalf("expected 3 replicas, got %d", got)
	}
}

func TestScaler_GetCurrentReplicas_Default(t *testing.T) {
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{},
	}

	scheme := runtime.NewScheme()
	_ = appsv1.AddToScheme(scheme)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(deploy).Build()

	scaler := NewScaler(fakeClient)
	ctx := context.Background()

	got, err := scaler.GetCurrentReplicas(ctx, "default", "my-app")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 1 {
		t.Fatalf("expected default 1 replica, got %d", got)
	}
}

func TestScaler_ScaleDeployment_NotFound(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = appsv1.AddToScheme(scheme)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	scaler := NewScaler(fakeClient)
	ctx := context.Background()

	err := scaler.ScaleDeployment(ctx, "default", "nonexistent", 3)
	if err == nil {
		t.Fatal("expected error for nonexistent deployment")
	}
}
