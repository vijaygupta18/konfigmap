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

func newCanaryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "canary",
		Short: "Manage canary rollouts",
	}

	cmd.AddCommand(
		newCanaryStatusCmd(),
		newCanaryPauseCmd(),
		newCanaryPromoteCmd(),
		newCanaryAbortCmd(),
	)

	return cmd
}

func newCanaryStatusCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "status [name]",
		Short: "Show canary rollout status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCanaryStatus(args[0], namespace)
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runCanaryStatus(name, namespace string) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("get kubeconfig: %w", err)
	}

	scheme := newScheme()
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	return runCanaryStatusWithClient(c, name, namespace, os.Stdout)
}

func runCanaryStatusWithClient(c client.Client, name, namespace string, out io.Writer) error {
	ctx := context.Background()

	var mcm v1alpha1.ManagedConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &mcm); err != nil {
		return fmt.Errorf("get ManagedConfigMap: %w", err)
	}

	if mcm.Status.ActiveCanary == nil {
		fmt.Fprintf(out, "No active canary rollout for %s\n", name)
		return nil
	}

	ac := mcm.Status.ActiveCanary
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "ConfigMap:\t%s\n", name)
	fmt.Fprintf(w, "State:\t%s\n", ac.State)
	fmt.Fprintf(w, "Target Version:\tv%d\n", ac.TargetVersion)
	fmt.Fprintf(w, "Current Step:\t%d/%d\n", ac.CurrentStep+1, len(mcm.Spec.Canary.Steps))
	if ac.CurrentStep < len(mcm.Spec.Canary.Steps) {
		fmt.Fprintf(w, "Step Percentage:\t%d%%\n", mcm.Spec.Canary.Steps[ac.CurrentStep].Percentage)
	}
	if ac.CanaryDeploymentName != "" {
		fmt.Fprintf(w, "Canary Deployment:\t%s\n", ac.CanaryDeploymentName)
	}
	if ac.FailureReason != "" {
		fmt.Fprintf(w, "Failure Reason:\t%s\n", ac.FailureReason)
	}
	w.Flush()

	return nil
}

func newCanaryPauseCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "pause [name]",
		Short: "Pause an active canary rollout",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCanaryAction(args[0], namespace, "pause")
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func newCanaryPromoteCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "promote [name]",
		Short: "Promote canary to 100% — skip remaining steps",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCanaryAction(args[0], namespace, "promote")
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func newCanaryAbortCmd() *cobra.Command {
	var namespace string

	cmd := &cobra.Command{
		Use:   "abort [name]",
		Short: "Abort canary rollout and rollback",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCanaryAction(args[0], namespace, "abort")
		},
	}

	cmd.Flags().StringVarP(&namespace, "namespace", "n", "default", "Kubernetes namespace")
	return cmd
}

func runCanaryAction(name, namespace, action string) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("get kubeconfig: %w", err)
	}

	scheme := newScheme()
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("create client: %w", err)
	}

	return runCanaryActionWithClient(c, name, namespace, action, os.Stdout)
}

func runCanaryActionWithClient(c client.Client, name, namespace, action string, out io.Writer) error {
	ctx := context.Background()

	var mcm v1alpha1.ManagedConfigMap
	if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &mcm); err != nil {
		return fmt.Errorf("get ManagedConfigMap: %w", err)
	}

	if mcm.Status.ActiveCanary == nil {
		return fmt.Errorf("no active canary rollout for %s", name)
	}

	switch action {
	case "pause":
		if mcm.Status.ActiveCanary.State == "Paused" {
			fmt.Fprintf(out, "Canary for %s is already paused\n", name)
			return nil
		}
		mcm.Status.ActiveCanary.State = "Paused"
		if err := c.Status().Update(ctx, &mcm); err != nil {
			return fmt.Errorf("update status: %w", err)
		}
		fmt.Fprintf(out, "Paused canary rollout for %s at step %d\n", name, mcm.Status.ActiveCanary.CurrentStep+1)

	case "promote":
		// Set state to trigger the controller to promote immediately
		lastStep := len(mcm.Spec.Canary.Steps) - 1
		mcm.Status.ActiveCanary.CurrentStep = lastStep
		mcm.Status.ActiveCanary.State = "Promoting"
		if err := c.Status().Update(ctx, &mcm); err != nil {
			return fmt.Errorf("update status: %w", err)
		}
		fmt.Fprintf(out, "Promoting canary for %s to 100%% (v%d)\n", name, mcm.Status.ActiveCanary.TargetVersion)

	case "abort":
		mcm.Status.ActiveCanary.State = "RollingBack"
		mcm.Status.ActiveCanary.FailureReason = "manually aborted via CLI"
		if err := c.Status().Update(ctx, &mcm); err != nil {
			return fmt.Errorf("update status: %w", err)
		}
		fmt.Fprintf(out, "Aborting canary for %s — rolling back to v%d\n", name, mcm.Status.CurrentVersion)
	}

	return nil
}
