package cli

import (
	"bytes"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestInitCommand_CreatesResources(t *testing.T) {
	scheme := newScheme()
	_ = appsv1.AddToScheme(scheme)

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "app-config",
			Namespace: "default",
		},
		Data: map[string]string{
			"database.url": "postgres://localhost:5432/db",
			"log.level":    "info",
		},
	}

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "web",
						Image: "web:latest",
						EnvFrom: []corev1.EnvFromSource{{
							ConfigMapRef: &corev1.ConfigMapEnvSource{
								LocalObjectReference: corev1.LocalObjectReference{Name: "app-config"},
							},
						}},
					}},
				},
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm, deploy).Build()

	var buf bytes.Buffer
	err := runInitWithClient(c, "app-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()

	// Should detect the deployment
	if !strings.Contains(output, "Deployment/web") {
		t.Errorf("output should contain detected Deployment/web\nGot:\n%s", output)
	}

	// Should create ManagedConfigMap
	if !strings.Contains(output, "Created ManagedConfigMap") {
		t.Errorf("output should contain 'Created ManagedConfigMap'\nGot:\n%s", output)
	}

	// Should create initial snapshot
	if !strings.Contains(output, "Created initial snapshot") {
		t.Errorf("output should contain 'Created initial snapshot'\nGot:\n%s", output)
	}

	// Verify snapshot was created
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(t.Context(), &snapList); err != nil {
		t.Fatalf("list snapshots: %v", err)
	}
	if len(snapList.Items) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snapList.Items))
	}
	if snapList.Items[0].Spec.Version != 1 {
		t.Errorf("expected version 1, got %d", snapList.Items[0].Spec.Version)
	}
}

func TestInitCommand_AlreadyManaged(t *testing.T) {
	scheme := newScheme()

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "app-config",
			Namespace: "default",
			Labels:    map[string]string{"konfigmap.io/managed": "true"},
		},
		Data: map[string]string{"key": "val"},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm).Build()

	var buf bytes.Buffer
	err := runInitWithClient(c, "app-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "already managed") {
		t.Errorf("output should mention already managed\nGot:\n%s", buf.String())
	}
}
