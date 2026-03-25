package cli

import (
	"bytes"
	"strings"
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func testScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = corev1.AddToScheme(s)
	_ = v1alpha1.AddToScheme(s)
	return s
}

func TestHistoryCommand_OutputFormat(t *testing.T) {
	scheme := testScheme()
	snap1 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v1", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 1,
			Type:    v1alpha1.SnapshotTypeFull,
			Data:    map[string]string{"key1": "val1"},
			VersionInfo: v1alpha1.VersionInfo{
				CreatedAt: metav1.Now(),
				CreatedBy: "kubectl-apply",
				Checksum:  "sha256:abc",
			},
		},
	}
	snap2 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v2", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 2,
			Type:    v1alpha1.SnapshotTypeFull,
			Data:    map[string]string{"key1": "val2"},
			VersionInfo: v1alpha1.VersionInfo{
				CreatedAt:   metav1.Now(),
				CreatedBy:   "helm-upgrade",
				ChangedKeys: []string{"key1"},
				Checksum:    "sha256:def",
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(snap1, snap2).Build()

	var buf bytes.Buffer
	err := runHistoryWithClient(c, "my-mcm", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	for _, expected := range []string{"VERSION", "TYPE", "kubectl-apply", "helm-upgrade", "snapshot"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output missing %q\nGot:\n%s", expected, output)
		}
	}
}

func TestDiffCommand_ShowsChanges(t *testing.T) {
	scheme := testScheme()
	snap1 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v1", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version:     1,
			Type:        v1alpha1.SnapshotTypeFull,
			Data:        map[string]string{"key1": "old-value", "removed": "gone"},
			VersionInfo: v1alpha1.VersionInfo{Checksum: "sha256:abc"},
		},
	}
	snap2 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v2", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version:     2,
			Type:        v1alpha1.SnapshotTypeFull,
			Data:        map[string]string{"key1": "new-value", "added": "new"},
			VersionInfo: v1alpha1.VersionInfo{Checksum: "sha256:def"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(snap1, snap2).Build()

	var buf bytes.Buffer
	err := runDiffWithClient(c, "my-mcm", "default", 1, 2, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "--- v1") {
		t.Error("missing v1 header")
	}
	if !strings.Contains(output, "+++ v2") {
		t.Error("missing v2 header")
	}
	if !strings.Contains(output, "old-value") {
		t.Error("missing old value")
	}
	if !strings.Contains(output, "new-value") {
		t.Error("missing new value")
	}
	if !strings.Contains(output, "removed") {
		t.Error("missing removed key")
	}
	if !strings.Contains(output, "added") {
		t.Error("missing added key")
	}
}

func TestInspectCommand_ShowsData(t *testing.T) {
	scheme := testScheme()
	snap := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v1", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: 1,
			Type:    v1alpha1.SnapshotTypeFull,
			Data:    map[string]string{"db_host": "localhost", "db_port": "5432"},
			VersionInfo: v1alpha1.VersionInfo{
				CreatedAt: metav1.Now(),
				CreatedBy: "kubectl-apply",
				Checksum:  "sha256:abc123",
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(snap).Build()

	var buf bytes.Buffer
	err := runInspectWithClient(c, "my-mcm", "default", 1, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	for _, expected := range []string{"Version:", "snapshot", "kubectl-apply", "db_host", "localhost", "db_port", "5432"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output missing %q\nGot:\n%s", expected, output)
		}
	}
}

func TestRollbackCommand_UpdatesConfigMap(t *testing.T) {
	scheme := testScheme()
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "my-mcm", Namespace: "default"},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: "app-config"},
			WorkloadBindings: []v1alpha1.WorkloadBinding{{Kind: "Deployment", Name: "web"}},
		},
		Status: v1alpha1.ManagedConfigMapStatus{CurrentVersion: 2},
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "app-config", Namespace: "default"},
		Data:       map[string]string{"key1": "v2-value"},
	}
	snap1 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v1", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version:     1,
			Type:        v1alpha1.SnapshotTypeFull,
			Data:        map[string]string{"key1": "v1-value"},
			VersionInfo: v1alpha1.VersionInfo{Checksum: "sha256:abc"},
		},
	}
	snap2 := &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-mcm-v2", Namespace: "default",
			Labels: map[string]string{"konfigmap.io/managed-configmap": "my-mcm"},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version:     2,
			Type:        v1alpha1.SnapshotTypeFull,
			Data:        map[string]string{"key1": "v2-value"},
			VersionInfo: v1alpha1.VersionInfo{Checksum: "sha256:def"},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(mcm, cm, snap1, snap2).
		WithStatusSubresource(mcm).
		Build()

	var buf bytes.Buffer
	err := runRollbackWithClient(c, "my-mcm", "default", 1, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "Rolled back") {
		t.Errorf("expected rollback confirmation, got: %s", output)
	}
	if !strings.Contains(output, "v3") {
		t.Errorf("expected new version v3, got: %s", output)
	}
}
