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
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestConfigMapReconciler_CreatesSnapshot(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = appsv1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-config",
			Namespace: "default",
			Labels:    map[string]string{"konfigmap.io/managed": "true"},
		},
		Data: map[string]string{"key": "value"},
	}

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-config",
			Namespace: "default",
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
		},
	}

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-app", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:latest"}}},
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm, mcm, deploy).WithStatusSubresource(mcm).Build()

	r := &ConfigMapReconciler{
		Client:           c,
		Scheme:           scheme,
		WorkloadUpdater:  NewWorkloadUpdater(c),
		MaxConfigMapSize: 512 * 1024,
	}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	_, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error: %v", err)
	}

	// Verify snapshot was created
	snapList := &v1alpha1.ConfigMapSnapshotList{}
	err = c.List(context.Background(), snapList)
	if err != nil {
		t.Fatalf("list error: %v", err)
	}
	if len(snapList.Items) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snapList.Items))
	}
	if snapList.Items[0].Spec.Version != 1 {
		t.Fatalf("expected version 1, got %d", snapList.Items[0].Spec.Version)
	}

	// Fix 20: Verify ownerReference
	if len(snapList.Items[0].OwnerReferences) != 1 {
		t.Fatal("snapshot should have exactly one ownerReference")
	}
	if snapList.Items[0].OwnerReferences[0].Kind != "ManagedConfigMap" {
		t.Fatal("ownerReference should point to ManagedConfigMap")
	}
}
