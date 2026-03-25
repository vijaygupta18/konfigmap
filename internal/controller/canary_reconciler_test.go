package controller

import (
	"context"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func newCanaryTestScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	_ = appsv1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	return scheme
}

func TestCanaryReconciler_CreatesCanaryDeployment(t *testing.T) {
	scheme := newCanaryTestScheme()

	replicas := int32(10)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-app", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps: []v1alpha1.CanaryStep{
					{Percentage: 10},
					{Percentage: 100},
				},
				AutoRollback: true,
			},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				CurrentStep:   0,
				TargetVersion: 2,
			},
		},
	}

	snap := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-config-v2", Namespace: "default",
			Labels: map[string]string{
				"konfigmap.io/managed-configmap": "my-config",
				"konfigmap.io/version":           "2",
			},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 2, Type: v1alpha1.SnapshotTypeFull,
			Data: map[string]string{"key": "new-value"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(deploy, mcm, snap).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	result, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error: %v", err)
	}

	// Should requeue for health check / step advancement
	if result.RequeueAfter != 30*time.Second {
		t.Fatalf("expected RequeueAfter 30s, got %v", result.RequeueAfter)
	}

	// Verify canary Deployment was created
	canaryDeploy := &appsv1.Deployment{}
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app-canary", Namespace: "default"}, canaryDeploy)
	if err != nil {
		t.Fatalf("canary deployment not created: %v", err)
	}

	if *canaryDeploy.Spec.Replicas != 1 {
		t.Fatalf("expected 1 canary replica, got %d", *canaryDeploy.Spec.Replicas)
	}

	// Verify original was scaled down
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app", Namespace: "default"}, deploy)
	if err != nil {
		t.Fatalf("get original: %v", err)
	}
	if *deploy.Spec.Replicas != 9 {
		t.Fatalf("expected 9 original replicas, got %d", *deploy.Spec.Replicas)
	}

	// Verify canary ConfigMap was created
	var canaryCM corev1.ConfigMap
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config-canary-v2", Namespace: "default"}, &canaryCM)
	if err != nil {
		t.Fatalf("canary configmap not created: %v", err)
	}
	if canaryCM.Data["key"] != "new-value" {
		t.Fatal("canary configmap data mismatch")
	}
}

func TestCanaryReconciler_PauseDuration(t *testing.T) {
	scheme := newCanaryTestScheme()

	replicas := int32(4)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-app", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	pauseDuration := metav1.Duration{Duration: 2 * time.Minute}
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps: []v1alpha1.CanaryStep{
					{Percentage: 25, PauseDuration: &pauseDuration},
					{Percentage: 100},
				},
			},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				CurrentStep:   0,
				TargetVersion: 2,
			},
		},
	}

	snap := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config-v2", Namespace: "default"},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 2, Type: v1alpha1.SnapshotTypeFull,
			Data: map[string]string{"key": "val"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(deploy, mcm, snap).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}
	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	result, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error: %v", err)
	}

	if result.RequeueAfter != 2*time.Minute {
		t.Fatalf("expected RequeueAfter 2m, got %v", result.RequeueAfter)
	}
}

func TestCanaryReconciler_NoCanaryState(t *testing.T) {
	scheme := newCanaryTestScheme()

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(mcm).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	_, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error: %v", err)
	}
}

func TestCanaryReconciler_NotFound(t *testing.T) {
	scheme := newCanaryTestScheme()

	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	r := &CanaryReconciler{Client: c, Scheme: scheme}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "nonexistent", Namespace: "default"}}
	_, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error for nonexistent: %v", err)
	}
}

func TestCanaryReconciler_Rollback(t *testing.T) {
	scheme := newCanaryTestScheme()

	replicas := int32(7)
	originalDeploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-app", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	canaryReplicas := int32(1)
	canaryDeploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-app-canary", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/canary": "true"},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &canaryReplicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	canaryCM := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-config-canary-v2", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/canary": "true"},
		},
		Data: map[string]string{"key": "new-value"},
	}

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{Enabled: true, AutoRollback: true},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:                "RollingBack",
				TargetVersion:        2,
				CanaryDeploymentName: "my-app-canary",
				OriginalReplicas:     10,
				FailureReason:        "health check failed",
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(originalDeploy, canaryDeploy, canaryCM, mcm).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	_, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error: %v", err)
	}

	// Verify canary Deployment was deleted
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app-canary", Namespace: "default"}, &appsv1.Deployment{})
	if err == nil {
		t.Fatal("canary deployment should have been deleted")
	}

	// Verify canary ConfigMap was deleted
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config-canary-v2", Namespace: "default"}, &corev1.ConfigMap{})
	if err == nil {
		t.Fatal("canary configmap should have been deleted")
	}

	// Verify original was restored to original replicas
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app", Namespace: "default"}, originalDeploy)
	if err != nil {
		t.Fatalf("get original: %v", err)
	}
	if *originalDeploy.Spec.Replicas != 10 {
		t.Fatalf("expected 10 original replicas after rollback, got %d", *originalDeploy.Spec.Replicas)
	}

	// Verify canary state was cleared
	var updatedMCM v1alpha1.ManagedConfigMap
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config", Namespace: "default"}, &updatedMCM)
	if err != nil {
		t.Fatalf("get updated mcm: %v", err)
	}
	if updatedMCM.Status.ActiveCanary != nil {
		t.Fatal("expected ActiveCanary to be nil after rollback")
	}
}

func TestCanaryReconciler_AdvanceCanary(t *testing.T) {
	scheme := newCanaryTestScheme()

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps: []v1alpha1.CanaryStep{
					{Percentage: 10},
					{Percentage: 50},
					{Percentage: 100},
				},
			},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:                "Progressing",
				CurrentStep:          0,
				TargetVersion:        3,
				CanaryDeploymentName: "my-app-canary",
				OriginalReplicas:     10,
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(mcm).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	// Advance from step 0 to step 1
	result, err := r.AdvanceCanary(context.Background(), mcm)
	if err != nil {
		t.Fatalf("advance error: %v", err)
	}
	if !result.Requeue {
		t.Fatal("expected Requeue after advancing step")
	}

	// Verify step was incremented
	var updated v1alpha1.ManagedConfigMap
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config", Namespace: "default"}, &updated)
	if err != nil {
		t.Fatalf("get updated: %v", err)
	}
	if updated.Status.ActiveCanary.CurrentStep != 1 {
		t.Fatalf("expected step 1, got %d", updated.Status.ActiveCanary.CurrentStep)
	}
}

func TestCanaryReconciler_PromoteCanary(t *testing.T) {
	scheme := newCanaryTestScheme()

	replicas := int32(8)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-app", Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	canaryReplicas := int32(10)
	canaryDeploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-app-canary", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/canary": "true"},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &canaryReplicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "my-app"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "my-app"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}},
			},
		},
	}

	originalCM := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Data:       map[string]string{"key": "old-value"},
	}

	canaryCM := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-config-canary-v3", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/canary": "true"},
		},
		Data: map[string]string{"key": "new-value"},
	}

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "my-app"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps: []v1alpha1.CanaryStep{
					{Percentage: 50},
					{Percentage: 100},
				},
			},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			CurrentVersion: 2,
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:                "Progressing",
				CurrentStep:          1, // last step
				TargetVersion:        3,
				CanaryDeploymentName: "my-app-canary",
				OriginalReplicas:     10,
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(deploy, canaryDeploy, originalCM, canaryCM, mcm).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	// AdvanceCanary at last step should promote
	_, err := r.AdvanceCanary(context.Background(), mcm)
	if err != nil {
		t.Fatalf("promote error: %v", err)
	}

	// Verify original ConfigMap was updated
	var updatedCM corev1.ConfigMap
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config", Namespace: "default"}, &updatedCM)
	if err != nil {
		t.Fatalf("get original cm: %v", err)
	}
	if updatedCM.Data["key"] != "new-value" {
		t.Fatalf("expected original CM updated to new-value, got %s", updatedCM.Data["key"])
	}

	// Verify canary Deployment was deleted
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app-canary", Namespace: "default"}, &appsv1.Deployment{})
	if err == nil {
		t.Fatal("canary deployment should have been deleted after promotion")
	}

	// Verify canary ConfigMap was deleted
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config-canary-v3", Namespace: "default"}, &corev1.ConfigMap{})
	if err == nil {
		t.Fatal("canary configmap should have been deleted after promotion")
	}

	// Verify original replicas restored
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-app", Namespace: "default"}, deploy)
	if err != nil {
		t.Fatalf("get deploy: %v", err)
	}
	if *deploy.Spec.Replicas != 10 {
		t.Fatalf("expected 10 replicas after promotion, got %d", *deploy.Spec.Replicas)
	}

	// Verify canary state cleared and version updated
	var updatedMCM v1alpha1.ManagedConfigMap
	err = c.Get(context.Background(), types.NamespacedName{Name: "my-config", Namespace: "default"}, &updatedMCM)
	if err != nil {
		t.Fatalf("get updated mcm: %v", err)
	}
	if updatedMCM.Status.ActiveCanary != nil {
		t.Fatal("expected ActiveCanary nil after promotion")
	}
	if updatedMCM.Status.CurrentVersion != 3 {
		t.Fatalf("expected version 3 after promotion, got %d", updatedMCM.Status.CurrentVersion)
	}
}

func TestCanaryReconciler_StatefulSetStub(t *testing.T) {
	scheme := newCanaryTestScheme()

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "StatefulSet", Name: "my-sts"},
			},
			Canary: v1alpha1.CanaryConfig{
				Enabled: true,
				Steps:   []v1alpha1.CanaryStep{{Percentage: 50}},
			},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				CurrentStep:   0,
				TargetVersion: 2,
			},
		},
	}

	snap := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config-v2", Namespace: "default"},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 2, Type: v1alpha1.SnapshotTypeFull,
			Data: map[string]string{"key": "val"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(mcm, snap).
		WithStatusSubresource(mcm).Build()

	r := &CanaryReconciler{Client: c, Scheme: scheme}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: "my-config", Namespace: "default"}}
	_, err := r.Reconcile(context.Background(), req)
	if err != nil {
		t.Fatalf("reconcile error for StatefulSet stub: %v", err)
	}
}
