package webhook

import (
	"context"
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestValidateManagedConfigMap_Valid(t *testing.T) {
	mcm := &v1alpha1.ManagedConfigMap{
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Retention: v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps: []v1alpha1.CanaryStep{
					{Percentage: 10},
					{Percentage: 50},
					{Percentage: 100},
				},
			},
		},
	}

	errs := ValidateManagedConfigMap(mcm)
	if len(errs) > 0 {
		t.Fatalf("expected no errors, got: %v", errs)
	}
}

func TestValidateManagedConfigMap_LastStepNot100(t *testing.T) {
	mcm := &v1alpha1.ManagedConfigMap{
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps:   []v1alpha1.CanaryStep{{Percentage: 50}},
			},
		},
	}

	errs := ValidateManagedConfigMap(mcm)
	if len(errs) == 0 {
		t.Fatal("expected error for last step not being 100%")
	}
}

func TestValidateManagedConfigMap_StepsNotAscending(t *testing.T) {
	mcm := &v1alpha1.ManagedConfigMap{
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps:   []v1alpha1.CanaryStep{{Percentage: 50}, {Percentage: 30}, {Percentage: 100}},
			},
		},
	}

	errs := ValidateManagedConfigMap(mcm)
	if len(errs) == 0 {
		t.Fatal("expected error for non-ascending steps")
	}
}

func TestValidateManagedConfigMap_MissingConfigMapRef(t *testing.T) {
	mcm := &v1alpha1.ManagedConfigMap{
		Spec: v1alpha1.ManagedConfigMapSpec{
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
		},
	}

	errs := ValidateManagedConfigMap(mcm)
	if len(errs) == 0 {
		t.Fatal("expected error for missing configMapRef.name")
	}
}

func TestValidateManagedConfigMap_NoWorkloadBindings(t *testing.T) {
	mcm := &v1alpha1.ManagedConfigMap{
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
	}

	errs := ValidateManagedConfigMap(mcm)
	if len(errs) == 0 {
		t.Fatal("expected error for no workload bindings")
	}
}

func TestManagedConfigMapValidator_ValidateCreate_ConfigMapExists(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
	}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm).Build()

	validator := &ManagedConfigMapValidator{Client: cl}
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Retention: v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
	}

	_, err := validator.ValidateCreate(context.Background(), mcm)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestManagedConfigMapValidator_ValidateCreate_ConfigMapNotFound(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)

	cl := fake.NewClientBuilder().WithScheme(scheme).Build()

	validator := &ManagedConfigMapValidator{Client: cl}
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "missing-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Retention: v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
	}

	_, err := validator.ValidateCreate(context.Background(), mcm)
	if err == nil {
		t.Fatal("expected error for missing ConfigMap")
	}
}
