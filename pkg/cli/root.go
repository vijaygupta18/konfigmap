package cli

import (
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

// NewRootCmd creates the root cobra command.
func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "konfigmap",
		Short: "Kubernetes ConfigMap version manager",
		Long:  "konfigmap adds version control, rollback, and canary rollout to Kubernetes ConfigMaps.",
	}

	cmd.AddCommand(
		newStatusCmd(),
		newHistoryCmd(),
		newDiffCmd(),
		newRollbackCmd(),
		newCanaryCmd(),
		newInspectCmd(),
		newGCCmd(),
		newInitCmd(),
	)

	return cmd
}

func newScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = scheme.AddToScheme(s)
	_ = v1alpha1.AddToScheme(s)
	return s
}
