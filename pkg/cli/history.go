package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func newHistoryCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "history [name]",
		Short: "Show version history for a ManagedConfigMap",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.GetConfig()
			if err != nil {
				return fmt.Errorf("get kubeconfig: %w", err)
			}
			c, err := client.New(cfg, client.Options{Scheme: newScheme()})
			if err != nil {
				return fmt.Errorf("create client: %w", err)
			}
			return runHistoryWithClient(c, args[0], namespace, os.Stdout)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runHistoryWithClient(c client.Client, name, namespace string, out io.Writer) error {
	var snapList v1alpha1.ConfigMapSnapshotList
	if err := c.List(context.Background(), &snapList,
		client.InNamespace(namespace),
		client.MatchingLabels{"konfigmap.io/managed-configmap": name},
	); err != nil {
		return fmt.Errorf("list snapshots: %w", err)
	}

	items := snapList.Items
	sort.Slice(items, func(i, j int) bool {
		return items[i].Spec.Version < items[j].Spec.Version
	})

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "VERSION\tTYPE\tCHANGED KEYS\tCREATED AT\tCREATED BY\n")
	for _, snap := range items {
		changedKeys := strings.Join(snap.Spec.VersionInfo.ChangedKeys, ", ")
		createdAt := snap.Spec.VersionInfo.CreatedAt.Format("2006-01-02 15:04:05")
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n",
			snap.Spec.Version,
			snap.Spec.Type,
			changedKeys,
			createdAt,
			snap.Spec.VersionInfo.CreatedBy,
		)
	}
	w.Flush()

	return nil
}
