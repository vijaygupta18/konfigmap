package canary

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestCloneDeploymentForCanary(t *testing.T) {
	replicas := int32(10)
	original := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "my-app"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "my-app"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "app", Image: "app:v1"}},
				},
			},
		},
	}

	canary := CloneDeploymentForCanary(original, "my-config", "my-config-canary-v2", 1)

	if canary.Name != "my-app-canary" {
		t.Fatalf("expected name my-app-canary, got %s", canary.Name)
	}
	if *canary.Spec.Replicas != 1 {
		t.Fatalf("expected 1 replica, got %d", *canary.Spec.Replicas)
	}
	if canary.Labels["konfigmap.io/canary"] != "true" {
		t.Fatal("missing canary label")
	}
	if canary.Labels["konfigmap.io/source-deployment"] != "my-app" {
		t.Fatal("missing source-deployment label")
	}
	// Pod labels should match original for Service routing
	if canary.Spec.Template.Labels["app"] != "my-app" {
		t.Fatal("pod labels should match original")
	}
}

func TestCloneDeploymentForCanary_RewritesVolumes(t *testing.T) {
	replicas := int32(3)
	original := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "my-app"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "my-app"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "app", Image: "app:v1"}},
					Volumes: []corev1.Volume{
						{
							Name: "config",
							VolumeSource: corev1.VolumeSource{
								ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{Name: "my-config"},
								},
							},
						},
					},
				},
			},
		},
	}

	canary := CloneDeploymentForCanary(original, "my-config", "my-config-canary-v2", 1)

	if canary.Spec.Template.Spec.Volumes[0].ConfigMap.Name != "my-config-canary-v2" {
		t.Fatalf("expected canary configmap name, got %s", canary.Spec.Template.Spec.Volumes[0].ConfigMap.Name)
	}
	// Original should not be modified
	if original.Spec.Template.Spec.Volumes[0].ConfigMap.Name != "my-config" {
		t.Fatal("original deployment volume was modified")
	}
}

func TestCloneDeploymentForCanary_RewritesEnvFrom(t *testing.T) {
	replicas := int32(3)
	original := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "my-app"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "my-app"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "app",
						Image: "app:v1",
						EnvFrom: []corev1.EnvFromSource{{
							ConfigMapRef: &corev1.ConfigMapEnvSource{
								LocalObjectReference: corev1.LocalObjectReference{Name: "my-config"},
							},
						}},
					}},
				},
			},
		},
	}

	canary := CloneDeploymentForCanary(original, "my-config", "my-config-canary-v2", 1)

	if canary.Spec.Template.Spec.Containers[0].EnvFrom[0].ConfigMapRef.Name != "my-config-canary-v2" {
		t.Fatal("envFrom configmap ref not rewritten")
	}
}

func TestCloneDeploymentForCanary_RewritesEnvValueFrom(t *testing.T) {
	replicas := int32(3)
	original := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "my-app"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "my-app"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "app",
						Image: "app:v1",
						Env: []corev1.EnvVar{{
							Name: "DB_HOST",
							ValueFrom: &corev1.EnvVarSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "my-config"},
									Key:                  "db.host",
								},
							},
						}},
					}},
				},
			},
		},
	}

	canary := CloneDeploymentForCanary(original, "my-config", "my-config-canary-v2", 1)

	if canary.Spec.Template.Spec.Containers[0].Env[0].ValueFrom.ConfigMapKeyRef.Name != "my-config-canary-v2" {
		t.Fatal("env configMapKeyRef not rewritten")
	}
}

func TestCalculateCanaryReplicas(t *testing.T) {
	tests := []struct {
		total      int32
		percentage int
		expected   int32
	}{
		{10, 10, 1},
		{10, 50, 5},
		{10, 100, 10},
		{3, 10, 1},  // rounds down to 0, but minimum is 1
		{1, 50, 1},  // minimum 1
		{100, 0, 0}, // 0% = 0 replicas
	}

	for _, tt := range tests {
		got := CalculateCanaryReplicas(tt.total, tt.percentage)
		if got != tt.expected {
			t.Errorf("CalculateCanaryReplicas(%d, %d) = %d, want %d", tt.total, tt.percentage, got, tt.expected)
		}
	}
}
