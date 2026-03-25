package canary

import (
	"net/http"
	"net/http/httptest"
	"testing"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

func TestHealthChecker_AllHealthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	hc := NewHealthChecker(v1alpha1.HealthCheckConfig{
		Endpoint:         "/healthz",
		IntervalSeconds:  0,
		SuccessThreshold: 2,
		FailureThreshold: 2,
		SuccessCodes:     []int{200},
	})

	podIPs := []string{server.Listener.Addr().String()}
	result := hc.CheckPods(podIPs)

	if !result.Passed {
		t.Fatalf("expected health check to pass, got failures: %v", result.FailedPods)
	}
	if result.Message != "all pods healthy" {
		t.Fatalf("unexpected message: %s", result.Message)
	}
}

func TestHealthChecker_Unhealthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	hc := NewHealthChecker(v1alpha1.HealthCheckConfig{
		Endpoint:         "/healthz",
		IntervalSeconds:  0,
		SuccessThreshold: 1,
		FailureThreshold: 1,
		SuccessCodes:     []int{200},
	})

	podIPs := []string{server.Listener.Addr().String()}
	result := hc.CheckPods(podIPs)

	if result.Passed {
		t.Fatal("expected health check to fail")
	}
	if len(result.FailedPods) != 1 {
		t.Fatalf("expected 1 failed pod, got %d", len(result.FailedPods))
	}
}

func TestHealthChecker_MixedPods(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()

	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer unhealthy.Close()

	hc := NewHealthChecker(v1alpha1.HealthCheckConfig{
		Endpoint:         "/healthz",
		IntervalSeconds:  0,
		SuccessThreshold: 1,
		FailureThreshold: 1,
		SuccessCodes:     []int{200},
	})

	podIPs := []string{
		healthy.Listener.Addr().String(),
		unhealthy.Listener.Addr().String(),
	}
	result := hc.CheckPods(podIPs)

	if result.Passed {
		t.Fatal("expected health check to fail with mixed pods")
	}
	if len(result.FailedPods) != 1 {
		t.Fatalf("expected 1 failed pod, got %d", len(result.FailedPods))
	}
}

func TestHealthChecker_ConnectionRefused(t *testing.T) {
	hc := NewHealthChecker(v1alpha1.HealthCheckConfig{
		Endpoint:         "/healthz",
		IntervalSeconds:  0,
		SuccessThreshold: 1,
		FailureThreshold: 1,
		SuccessCodes:     []int{200},
	})

	// Use a port that nothing is listening on
	podIPs := []string{"127.0.0.1:1"}
	result := hc.CheckPods(podIPs)

	if result.Passed {
		t.Fatal("expected health check to fail for unreachable pod")
	}
}

func TestHealthChecker_DefaultSuccessCodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	hc := NewHealthChecker(v1alpha1.HealthCheckConfig{
		Endpoint:         "/healthz",
		IntervalSeconds:  0,
		SuccessThreshold: 1,
		FailureThreshold: 1,
		SuccessCodes:     nil, // empty — should default to 200
	})

	podIPs := []string{server.Listener.Addr().String()}
	result := hc.CheckPods(podIPs)

	if !result.Passed {
		t.Fatal("expected health check to pass with default success codes")
	}
}
