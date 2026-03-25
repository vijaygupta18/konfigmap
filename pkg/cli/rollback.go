package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func newRollbackCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "rollback [name] [version]",
		Short: "Rollback to a previous version",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetVersion, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("invalid version: %w", err)
			}
			cfg, err := config.GetConfig()
			if err != nil {
				return fmt.Errorf("get kubeconfig: %w", err)
			}
			c, err := client.New(cfg, client.Options{Scheme: newScheme()})
			if err != nil {
				return fmt.Errorf("create client: %w", err)
			}
			return runRollbackWithClient(c, args[0], namespace, targetVersion, os.Stdout)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runRollbackWithClient(c client.Client, name, namespace string, targetVersion int, out io.Writer) error {
	ctx := context.Background()

	// Get the ManagedConfigMap
	var mcm v1alpha1.ManagedConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &mcm); err != nil {
		return fmt.Errorf("get ManagedConfigMap: %w", err)
	}

	// List all snapshots
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(ctx, &snapList,
		client.InNamespace(namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": name},
	); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	// Reconstruct target version data
	data, err := versioning.ReconstructVersion(snapList.Items, targetVersion)
	if err != nil {
		return fmt.Errorf("reconstruct version %d: %w", targetVersion, err)
	}

	// Update the ConfigMap
	var cm corev1.ConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: mcm.Spec.ConfigMapRef.Name, Namespace: namespace}, &cm); err != nil {
		return fmt.Errorf("get ConfigMap: %w", err)
	}
	cm.Data = data
	if err := c.Update(ctx, &cm); err != nil {
		return fmt.Errorf("update ConfigMap: %w", err)
	}

	// Determine next version number
	nextVersion := mcm.Status.CurrentVersion + 1

	// Compute changed keys
	var changedKeys []string
	allKeys := make(map[string]bool)
	for k := range data {
		allKeys[k] = true
	}
	sortedKeys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)
	changedKeys = sortedKeys

	// Create a new snapshot for the rollback
	snap := versioning.CreateSnapshot(versioning.CreateSnapshotParams{
		ManagedConfigMapName: name,
		Namespace:            namespace,
		Version:              nextVersion,
		Data:                 data,
		ChangedKeys:          changedKeys,
		CreatedBy:            "cli-rollback",
	})
	if err := c.Create(ctx, snap); err != nil {
		return fmt.Errorf("create rollback snapshot: %w", err)
	}

	fmt.Fprintf(out, "Rolled back %s to version %d (created as v%d)\n", name, targetVersion, nextVersion)
	return nil
}
