package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func newStatusCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "status [name]",
		Short: "Show current version, canary state, bound workloads",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(args[0], namespace)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runStatus(name, namespace string) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("get kubeconfig: %w", err)
	}

	scheme := newScheme()
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	return runStatusWithClient(c, name, namespace, os.Stdout)
}

func runStatusWithClient(c client.Client, name, namespace string, out io.Writer) error {
	var mcm v1alpha1.ManagedConfigMap
	if err := c.Get(context.Background(), types.NamespacedName{Name: name, Namespace: namespace}, &mcm); err != nil {
		return fmt.Errorf("get ManagedConfigMap: %w", err)
	}

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "ConfigMap:\t%s\n", mcm.Spec.ConfigMapRef.Name)
	fmt.Fprintf(w, "Namespace:\t%s\n", mcm.Namespace)
	fmt.Fprintf(w, "Version:\t%d\n", mcm.Status.CurrentVersion)

	canaryState := "none"
	if mcm.Status.ActiveCanary != nil {
		canaryState = mcm.Status.ActiveCanary.State
	}
	fmt.Fprintf(w, "Canary:\t%s\n", canaryState)

	fmt.Fprintf(w, "Workloads:\t")
	for i, wb := range mcm.Spec.WorkloadBindings {
		if i > 0 {
			fmt.Fprintf(w, ", ")
		}
		fmt.Fprintf(w, "%s/%s", wb.Kind, wb.Name)
	}
	fmt.Fprintln(w)

	fmt.Fprintf(w, "Retention:\t%d snapshots, %d diffs\n", mcm.Spec.Retention.Snapshots, mcm.Spec.Retention.DiffHistory)
	w.Flush()

	return nil
}
