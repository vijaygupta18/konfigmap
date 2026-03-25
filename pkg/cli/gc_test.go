package cli

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestGCCommand_ConvertsExcessSnapshots(t *testing.T) {
	scheme := newScheme()

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-config",
			Namespace: "default",
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			Retention: v1alpha1.RetentionPolicy{
				Snapshots:   2,
				DiffHistory: 50,
			},
		},
	}

	// Create 4 full snapshots — retention says keep 2
	var objs []metav1.Object
	for i := 1; i <= 4; i++ {
		snap := &v1alpha1.ConfigMapSnapshot{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("my-config-v%d", i),
				Namespace: "default",
				Labels: map[string]string{
					"konfigmap.io/managed-configmap": "my-config",
					"konfigmap.io/version":           fmt.Sprintf("%d", i),
				},
			},
			Spec: v1alpha1.ConfigMapSnapshotSpec{
				Version: i,
				Type:    v1alpha1.SnapshotTypeFull,
				Data: map[string]string{
					"key": fmt.Sprintf("value-%d", i),
				},
				VersionInfo: v1alpha1.VersionInfo{
					Checksum: fmt.Sprintf("sha256:abc%d", i),
				},
			},
		}
		objs = append(objs, snap)
	}

	builder := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm)
	for _, obj := range objs {
		builder = builder.WithObjects(obj.(*v1alpha1.ConfigMapSnapshot))
	}
	c := builder.Build()

	var buf bytes.Buffer
	err := runGCWithClient(c, "my-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "GC complete") {
		t.Errorf("expected GC complete message\nGot:\n%s", output)
	}

	// Verify remaining snapshots
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(context.Background(), &snapList); err != nil {
		t.Fatalf("list error: %v", err)
	}

	fullCount := 0
	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeFull {
			fullCount++
		}
	}

	// Expect 3 full snapshots: 2 kept (newest) + 1 anchor (oldest, can't be converted)
	// v2 should be converted to a diff since v1 is the anchor below it
	if fullCount > 3 {
		t.Errorf("expected at most 3 full snapshots after GC (2 kept + 1 anchor), got %d", fullCount)
	}

	// Verify at least one diff was created
	diffCount := 0
	for _, s := range snapList.Items {
		if s.Spec.Type == v1alpha1.SnapshotTypeDiff {
			diffCount++
		}
	}
	if diffCount < 1 {
		t.Errorf("expected at least 1 diff after GC, got %d", diffCount)
	}
}

func TestGCCommand_SkipsActiveCanary(t *testing.T) {
	scheme := newScheme()

	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-config",
			Namespace: "default",
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef: v1alpha1.ConfigMapReference{Name: "my-config"},
			Retention:    v1alpha1.RetentionPolicy{Snapshots: 2, DiffHistory: 50},
		},
		Status: v1alpha1.ManagedConfigMapStatus{
			ActiveCanary: &v1alpha1.ActiveCanary{
				State:         "Progressing",
				TargetVersion: 5,
			},
		},
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mcm).Build()

	var buf bytes.Buffer
	err := runGCWithClient(c, "my-config", "default", &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(buf.String(), "canary rollout in progress") {
		t.Errorf("expected skip message for active canary\nGot:\n%s", buf.String())
	}
}
