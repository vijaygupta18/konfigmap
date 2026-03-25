package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func newInitCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "init [configmap-name]",
		Short: "Initialize version management for a ConfigMap",
		Long:  "Labels a ConfigMap with konfigmap.io/managed=true, auto-detects workloads, and creates a ManagedConfigMap resource with an initial snapshot.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(args[0], namespace)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runInit(name, namespace string) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("get kubeconfig: %w", err)
	}

	scheme := newScheme()
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	return runInitWithClient(c, name, namespace, os.Stdout)
}

func runInitWithClient(c client.Client, name, namespace string, out io.Writer) error {
	ctx := context.Background()

	// 1. Get the ConfigMap
	var cm corev1.ConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &cm); err != nil {
		return fmt.Errorf("get ConfigMap %s/%s: %w", namespace, name, err)
	}

	// 2. Label the ConfigMap
	if cm.Labels == nil {
		cm.Labels = make(map[string]string)
	}
	if cm.Labels["konfigmap.io/managed"] == "true" {
		fmt.Fprintf(out, "ConfigMap %s/%s is already managed by konfigmap\n", namespace, name)
	} else {
		cm.Labels["konfigmap.io/managed"] = "true"
		if err := c.Update(ctx, &cm); err != nil {
			return fmt.Errorf("label ConfigMap: %w", err)
		}
		fmt.Fprintf(out, "Labeled ConfigMap %s/%s with konfigmap.io/managed=true\n", namespace, name)
	}

	// 3. Auto-detect workloads that reference this ConfigMap
	bindings := detectWorkloads(ctx, c, name, namespace)
	if len(bindings) > 0 {
		fmt.Fprintf(out, "Detected workloads:\n")
		for _, b := range bindings {
			fmt.Fprintf(out, "  - %s/%s\n", b.Kind, b.Name)
		}
	} else {
		fmt.Fprintf(out, "No workloads detected referencing ConfigMap %s\n", name)
	}

	// 4. Create ManagedConfigMap
	mcm := &v1alpha1.ManagedConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: v1alpha1.ManagedConfigMapSpec{
			ConfigMapRef:     v1alpha1.ConfigMapReference{Name: name},
			WorkloadBindings: bindings,
			Retention: v1alpha1.RetentionPolicy{
				Snapshots:   10,
				DiffHistory: 50,
			},
		},
	}

	if err := c.Create(ctx, mcm); err != nil {
		return fmt.Errorf("create ManagedConfigMap: %w", err)
	}
	fmt.Fprintf(out, "Created ManagedConfigMap %s/%s\n", namespace, name)

	// 5. Create initial snapshot
	snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: name,
		Namespace:            namespace,
		Version:              1,
		Data:                 cm.Data,
		ChangedKeys:          sortedKeys(cm.Data),
		CreatedBy:            "kubectl-konfigmap-init",
	})
	snap.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion: "konfigmap.io/v1alpha1",
			Kind:       "ManagedConfigMap",
			Name:       mcm.Name,
			UID:        mcm.UID,
		},
	}

	if err := c.Create(ctx, snap); err != nil {
		return fmt.Errorf("create initial snapshot: %w", err)
	}
	fmt.Fprintf(out, "Created initial snapshot %s (v1)\n", snap.Name)

	return nil
}

// detectWorkloads scans Deployments, StatefulSets, DaemonSets, and CronJobs
// for references to the given ConfigMap name.
func detectWorkloads(ctx context.Context, c client.Client, configMapName, namespace string) []v1alpha1.WorkloadBinding {
	var bindings []v1alpha1.WorkloadBinding

	// Scan Deployments
	var deploys appsv1.DeploymentList
	if err := c.List(ctx, &deploys, client.InNamespace(namespace)); err == nil {
		for _, d := range deploys.Items {
			if podSpecReferencesConfigMap(&d.Spec.Template.Spec, configMapName) {
				bindings = append(bindings, v1alpha1.WorkloadBinding{Kind: "Deployment", Name: d.Name})
			}
		}
	}

	// Scan StatefulSets
	var stsList appsv1.StatefulSetList
	if err := c.List(ctx, &stsList, client.InNamespace(namespace)); err == nil {
		for _, s := range stsList.Items {
			if podSpecReferencesConfigMap(&s.Spec.Template.Spec, configMapName) {
				bindings = append(bindings, v1alpha1.WorkloadBinding{Kind: "StatefulSet", Name: s.Name})
			}
		}
	}

	// Scan DaemonSets
	var dsList appsv1.DaemonSetList
	if err := c.List(ctx, &dsList, client.InNamespace(namespace)); err == nil {
		for _, d := range dsList.Items {
			if podSpecReferencesConfigMap(&d.Spec.Template.Spec, configMapName) {
				bindings = append(bindings, v1alpha1.WorkloadBinding{Kind: "DaemonSet", Name: d.Name})
			}
		}
	}

	// Scan CronJobs
	var cjList batchv1.CronJobList
	if err := c.List(ctx, &cjList, client.InNamespace(namespace)); err == nil {
		for _, cj := range cjList.Items {
			if podSpecReferencesConfigMap(&cj.Spec.JobTemplate.Spec.Template.Spec, configMapName) {
				bindings = append(bindings, v1alpha1.WorkloadBinding{Kind: "CronJob", Name: cj.Name})
			}
		}
	}

	return bindings
}

// podSpecReferencesConfigMap checks if a PodSpec references the given ConfigMap.
func podSpecReferencesConfigMap(spec *corev1.PodSpec, configMapName string) bool {
	// Check volumes
	for _, vol := range spec.Volumes {
		if vol.ConfigMap != nil && vol.ConfigMap.Name == configMapName {
			return true
		}
	}

	// Check envFrom and env in containers
	for _, c := range spec.Containers {
		for _, ef := range c.EnvFrom {
			if ef.ConfigMapRef != nil && ef.ConfigMapRef.Name == configMapName {
				return true
			}
		}
		for _, e := range c.Env {
			if e.ValueFrom != nil && e.ValueFrom.ConfigMapKeyRef != nil && e.ValueFrom.ConfigMapKeyRef.Name == configMapName {
				return true
			}
		}
	}

	return false
}

func sortedKeys(data map[string]string) []string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	// Sort for determinism
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[i] > keys[j] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}
