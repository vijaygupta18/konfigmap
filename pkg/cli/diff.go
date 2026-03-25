package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"

	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/versioning"
)

func newDiffCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "diff [name] [version1] [version2]",
		Short: "Show diff between two versions",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			v1, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("invalid version1: %w", err)
			}
			v2, err := strconv.Atoi(args[2])
			if err != nil {
				return fmt.Errorf("invalid version2: %w", err)
			}
			cfg, err := config.GetConfig()
			if err != nil {
				return fmt.Errorf("get kubeconfig: %w", err)
			}
			c, err := client.New(cfg, client.Options{Scheme: newScheme()})
			if err != nil {
				return fmt.Errorf("create client: %w", err)
			}
			return runDiffWithClient(c, args[0], namespace, v1, v2, os.Stdout)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runDiffWithClient(c client.Client, name, namespace string, v1, v2 int, out io.Writer) error {
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(context.Background(), &snapList,
		client.InNamespace(namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": name},
	); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	data1, err := versioning.ReconstructVersion(snapList.Items, v1)
	if err != nil {
		return fmt.Errorf("reconstruct version %d: %w", v1, err)
	}

	data2, err := versioning.ReconstructVersion(snapList.Items, v2)
	if err != nil {
		return fmt.Errorf("reconstruct version %d: %w", v2, err)
	}

	// Collect all keys
	allKeys := make(map[string]bool)
	for k := range data1 {
		allKeys[k] = true
	}
	for k := range data2 {
		allKeys[k] = true
	}

	sortedKeys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	fmt.Fprintf(out, "--- v%d\n+++ v%d\n\n", v1, v2)

	for _, key := range sortedKeys {
		val1, in1 := data1[key]
		val2, in2 := data2[key]

		if in1 && !in2 {
			fmt.Fprintf(out, "- [%s]: %s\n", key, val1)
		} else if !in1 && in2 {
			fmt.Fprintf(out, "+ [%s]: %s\n", key, val2)
		} else if val1 != val2 {
			fmt.Fprintf(out, "- [%s]: %s\n", key, val1)
			fmt.Fprintf(out, "+ [%s]: %s\n", key, val2)
		}
	}

	return nil
}
