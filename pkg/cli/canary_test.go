package cli

import (
	"bytes"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestCanaryStatus_NoActiveCanary(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).Build()

	var buf bytes.Buffer
	err := runCanaryStatusWithClient(c, "my-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "No active canary") {
		t.Errorf("expected no active canary message\nGot:\n%s", buf.String())
	}
}

func TestCanaryStatus_WithActiveCanary(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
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
			CurrentVersion: 5,
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:                "Progressing",
				CurrentStep:          1,
				TargetVersion:        6,
				CanaryDeploymentName: "my-app-canary",
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).Build()

	var buf bytes.Buffer
	err := runCanaryStatusWithClient(c, "my-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	for _, expected := range []string{"Progressing", "v6", "2/3", "50%", "my-app-canary"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output missing %q\nGot:\n%s", expected, output)
		}
	}
}

func TestCanaryPause(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				CurrentStep:   0,
				TargetVersion: 3,
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).WithStatusSubresource(mcm).Build()

	var buf bytes.Buffer
	err := runCanaryActionWithClient(c, "my-config", "default", "pause", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "Paused") {
		t.Errorf("expected Paused message\nGot:\n%s", buf.String())
	}
}

func TestCanaryAbort(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			CurrentVersion: 5,
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				CurrentStep:   1,
				TargetVersion: 6,
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).WithStatusSubresource(mcm).Build()

	var buf bytes.Buffer
	err := runCanaryActionWithClient(c, "my-config", "default", "abort", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "Aborting") {
		t.Errorf("expected Aborting message\nGot:\n%s", buf.String())
	}
}

func TestCanaryAction_NoActiveCanary(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-config", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).Build()

	var buf bytes.Buffer
	err := runCanaryActionWithClient(c, "my-config", "default", "pause", &buf)
	if err == nil {
		t.Fatal("expected error for no active canary")
	}

	if !strings.Contains(err.Error(), "no active canary") {
		t.Errorf("expected 'no active canary' error, got: %v", err)
	}
}
