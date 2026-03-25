package controller

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestTriggerRollingRestart(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = appsv1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "my-app"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "my-app"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "app", Image: "app:latest"}},
				},
			},
		},
	}

	client := fake.NewClientBuilder().WithScheme(scheme).WithObjects(deploy).Build()
	updater := NewWorkloadUpdater(client)

	binding := v1alpha1.WorkloadBinding{Kind: "Deployment", Name: "my-app"}
	err := updater.TriggerRollingRestart(context.Background(), "default", binding, "abc12345")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify annotation was added
	updated := &appsv1.Deployment{}
	err = client.Get(context.Background(), types.NamespacedName{Name: "my-app", Namespace: "default"}, updated)
	if err != nil {
		t.Fatalf("get error: %v", err)
	}

	ann := updated.Spec.Template.Annotations["konfigmap.io/config-checksum"]
	if ann != "abc12345" {
		t.Fatalf("expected annotation abc12345, got %s", ann)
	}
}
