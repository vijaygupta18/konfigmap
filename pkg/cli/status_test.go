package cli

import (
	"bytes"
	"strings"
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStatusCommand_OutputFormat(t *testing.T) {
	scheme := newScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-mcm",
			Namespace: "default",
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "app-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{
				{Kind: "Deployment", Name: "web"},
				{Kind: "StatefulSet", Name: "db"},
			},
			Retention: v1alpha1.RetentionPolicy{Snapshots: 10, DiffHistory: 50},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			CurrentVersion:   3,
			ManagedWorkloads: 2,
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).Build()

	var buf bytes.Buffer
	err := runStatusWithClient(c, "my-mcm", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	expectedFields := []string{
		"app-config",
		"default",
		"3",
		"none",
		"Deployment/web",
		"StatefulSet/db",
		"10 snapshots",
		"50 diffs",
	}

	for _, field := range expectedFields {
		if !strings.Contains(output, field) {
			t.Errorf("output missing expected field %q\nGot:\n%s", field, output)
		}
	}
}
