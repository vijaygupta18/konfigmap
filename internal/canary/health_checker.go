package canary

import (
	"fmt"
	"net/http"
	"time"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

// HealthCheckResult contains the result of health checking canary pods.
type HealthCheckResult struct {
	Passed     bool
	FailedPods []string
	Message    string
}

// HealthChecker performs HTTP health checks against pod IPs.
type HealthChecker struct {
	config v1alpha1.HealthCheckConfig
	client *http.Client
}

// NewHealthChecker creates a new HealthChecker.
func NewHealthChecker(config v1alpha1.HealthCheckConfig) *HealthChecker {
	return &HealthChecker{
		config: config,
		client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// CheckPods checks all pod addresses and returns the aggregate result.
// Each address should be in "host:port" or "ip:port" format.
// For pods, the caller should use podIP:healthCheckPort.
func (h *HealthChecker) CheckPods(podAddresses []string) HealthCheckResult {
	successCodes := make(map[int]bool, len(h.config.SuccessCodes))
	for _, code := range h.config.SuccessCodes {
		successCodes[code] = true
	}
	if len(successCodes) == 0 {
		successCodes[200] = true
	}

	var failedPods []string

	for _, addr := range podAddresses {
		healthy := h.checkSinglePod(addr, successCodes)
		if !healthy {
			failedPods = append(failedPods, addr)
		}
	}

	passed := len(failedPods) == 0
	msg := "all pods healthy"
	if !passed {
		msg = fmt.Sprintf("%d/%d pods failed health check", len(failedPods), len(podAddresses))
	}

	return HealthCheckResult{
		Passed:     passed,
		FailedPods: failedPods,
		Message:    msg,
	}
}

func (h *HealthChecker) checkSinglePod(addr string, successCodes map[int]bool) bool {
	url := fmt.Sprintf("http://%s%s", addr, h.config.Endpoint)

	successCount := 0
	failureCount := 0
	maxAttempts := h.config.SuccessThreshold + h.config.FailureThreshold

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(h.config.IntervalSeconds) * time.Second)
		}

		resp, err := h.client.Get(url)
		if err != nil {
			failureCount++
			if failureCount >= h.config.FailureThreshold {
				return false
			}
			continue
		}
		resp.Body.Close()

		if successCodes[resp.StatusCode] {
			successCount++
			if successCount >= h.config.SuccessThreshold {
				return true
			}
		} else {
			failureCount++
			if failureCount >= h.config.FailureThreshold {
				return false
			}
		}
	}

	return successCount >= h.config.SuccessThreshold
}
