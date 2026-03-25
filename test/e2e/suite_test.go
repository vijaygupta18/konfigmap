package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	"github.com/vijaygupta/konfigmap/internal/controller"
)

var (
	testClient client.Client
	testEnv    *envtest.Environment
	mgrCancel  context.CancelFunc
)

func TestMain(m *testing.M) {
	logf.SetLogger(zap.New(zap.WriteTo(os.Stderr), zap.UseDevMode(true)))

	testEnv = &envtest.Environment{
		CRDDirectoryPaths: []string{
			filepath.Join("..", "..", "config", "crd", "bases"),
		},
	}

	cfg, err := testEnv.Start()
	if err != nil {
		panic(err)
	}

	_ = v1alpha1.AddToScheme(scheme.Scheme)
	_ = corev1.AddToScheme(scheme.Scheme)

	// Create a manager and wire up the ConfigMapReconciler
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme.Scheme,
		Metrics: metricsserver.Options{
			BindAddress: "0", // disable metrics server in tests
		},
	})
	if err != nil {
		panic(err)
	}

	reconciler := &controller.ConfigMapReconciler{
		Client:           mgr.GetClient(),
		Scheme:           mgr.GetScheme(),
		WorkloadUpdater:  controller.NewWorkloadUpdater(mgr.GetClient()),
		MaxConfigMapSize: 512 * 1024,
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		panic(err)
	}

	// Start manager in background
	var mgrCtx context.Context
	mgrCtx, mgrCancel = context.WithCancel(context.Background())
	go func() {
		if err := mgr.Start(mgrCtx); err != nil {
			panic(err)
		}
	}()

	// Use the manager's client (cached) for test assertions
	testClient = mgr.GetClient()

	code := m.Run()

	mgrCancel()
	testEnv.Stop()
	os.Exit(code)
}
