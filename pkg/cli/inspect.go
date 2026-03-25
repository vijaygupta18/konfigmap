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

func newInspectCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "inspect [name] [version]",
		Short: "Inspect a specific version snapshot",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, err := strconv.Atoi(args[1])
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
			return runInspectWithClient(c, args[0], namespace, version, os.Stdout)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runInspectWithClient(c client.Client, name, namespace string, version int, out io.Writer) error {
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(context.Background(), &snapList,
		client.InNamespace(namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": name},
	); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	data, err := versioning.ReconstructVersion(snapList.Items, version)
	if err != nil {
		return fmt.Errorf("reconstruct version %d: %w", version, err)
	}

	// Find the snapshot for metadata
	var snap *v1alpha1.ConfigMapSnapshot
	for i := range snapList.Items {
		if snapList.Items[i].Spec.Version == version {
			snap = &snapList.Items[i]
			break
		}
	}

	fmt.Fprintf(out, "Version:     %d\n", version)
	if snap != nil {
		fmt.Fprintf(out, "Type:        %s\n", snap.Spec.Type)
		fmt.Fprintf(out, "Checksum:    %s\n", snap.Spec.VersionInfo.Checksum)
		fmt.Fprintf(out, "Created At:  %s\n", snap.Spec.VersionInfo.CreatedAt.Format("2006-01-02 15:04:05"))
		fmt.Fprintf(out, "Created By:  %s\n", snap.Spec.VersionInfo.CreatedBy)
	}
	fmt.Fprintf(out, "\nData:\n")

	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		fmt.Fprintf(out, "  %s: %s\n", k, data[k])
	}

	return nil
}
