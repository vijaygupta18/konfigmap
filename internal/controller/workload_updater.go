package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

const checksumAnnotation = "konfigmap.io/config-checksum"

// WorkloadUpdater triggers rolling restarts on workloads by patching pod template annotations.
type WorkloadUpdater struct {
	client client.Client
}

// NewWorkloadUpdater creates a new WorkloadUpdater.
func NewWorkloadUpdater(c client.Client) *WorkloadUpdater {
	return &WorkloadUpdater{client: c}
}

// TriggerRollingRestart patches the pod template annotation on the given workload
// to trigger a rolling restart.
func (u *WorkloadUpdater) TriggerRollingRestart(ctx context.Context, namespace string, binding v1alpha1.WorkloadBinding, checksum string) error {
	key := types.NamespacedName{Name: binding.Name, Namespace: namespace}

	switch binding.Kind {
	case "Deployment":
		return u.patchDeployment(ctx, key, checksum)
	case "StatefulSet":
		return u.patchStatefulSet(ctx, key, checksum)
	case "DaemonSet":
		return u.patchDaemonSet(ctx, key, checksum)
	case "CronJob":
		return u.patchCronJob(ctx, key, checksum)
	case "Job":
		// Jobs are immutable once created — emit warning, skip
		return nil
	default:
		return fmt.Errorf("unsupported workload kind: %s", binding.Kind)
	}
}

func (u *WorkloadUpdater) patchDeployment(ctx context.Context, key types.NamespacedName, checksum string) error {
	deploy := &appsv1.Deployment{}
	if err := u.client.Get(ctx, key, deploy); err != nil {
		return fmt.Errorf("get deployment %s: %w", key, err)
	}
	if deploy.Spec.Template.Annotations == nil {
		deploy.Spec.Template.Annotations = make(map[string]string)
	}
	deploy.Spec.Template.Annotations[checksumAnnotation] = checksum
	return u.client.Update(ctx, deploy)
}

func (u *WorkloadUpdater) patchStatefulSet(ctx context.Context, key types.NamespacedName, checksum string) error {
	sts := &appsv1.StatefulSet{}
	if err := u.client.Get(ctx, key, sts); err != nil {
		return fmt.Errorf("get statefulset %s: %w", key, err)
	}
	if sts.Spec.Template.Annotations == nil {
		sts.Spec.Template.Annotations = make(map[string]string)
	}
	sts.Spec.Template.Annotations[checksumAnnotation] = checksum
	return u.client.Update(ctx, sts)
}

func (u *WorkloadUpdater) patchDaemonSet(ctx context.Context, key types.NamespacedName, checksum string) error {
	ds := &appsv1.DaemonSet{}
	if err := u.client.Get(ctx, key, ds); err != nil {
		return fmt.Errorf("get daemonset %s: %w", key, err)
	}
	if ds.Spec.Template.Annotations == nil {
		ds.Spec.Template.Annotations = make(map[string]string)
	}
	ds.Spec.Template.Annotations[checksumAnnotation] = checksum
	return u.client.Update(ctx, ds)
}

func (u *WorkloadUpdater) patchCronJob(ctx context.Context, key types.NamespacedName, checksum string) error {
	cj := &batchv1.CronJob{}
	if err := u.client.Get(ctx, key, cj); err != nil {
		return fmt.Errorf("get cronjob %s: %w", key, err)
	}
	if cj.Spec.JobTemplate.Spec.Template.Annotations == nil {
		cj.Spec.JobTemplate.Spec.Template.Annotations = make(map[string]string)
	}
	cj.Spec.JobTemplate.Spec.Template.Annotations[checksumAnnotation] = checksum
	return u.client.Update(ctx, cj)
}
