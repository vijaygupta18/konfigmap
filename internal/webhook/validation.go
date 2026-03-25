package webhook

import (
	"fmt"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
)

// ValidateManagedConfigMap validates a ManagedConfigMap spec.
func ValidateManagedConfigMap(mcm *v1alpha1.ManagedConfigMap) []string {
	var errs []string

	if mcm.Spec.ConfigMapRef.Name == "" {
		errs = append(errs, "configMapRef.name is required")
	}

	if len(mcm.Spec.WorkloadBindings) == 0 {
		errs = append(errs, "at least one workloadBinding is required")
	}

	for i, wb := range mcm.Spec.WorkloadBindings {
		validKinds := map[string]bool{
			"Deployment": true, "StatefulSet": true, "DaemonSet": true,
			"CronJob": true, "Job": true,
		}
		if !validKinds[wb.Kind] {
			errs = append(errs, fmt.Sprintf("workloadBindings[%d].kind %q is invalid", i, wb.Kind))
		}
		if wb.Name == "" {
			errs = append(errs, fmt.Sprintf("workloadBindings[%d].name is required", i))
		}
	}

	if mcm.Spec.Retention.Snapshots < 1 {
		errs = append(errs, "retention.snapshots must be >= 1")
	}

	if mcm.Spec.Canary.Enabled {
		steps := mcm.Spec.Canary.Steps
		if len(steps) == 0 {
			errs = append(errs, "canary.steps must have at least one step when canary is enabled")
		} else {
			// Last step must be 100%
			if steps[len(steps)-1].Percentage != 100 {
				errs = append(errs, "canary.steps: last step must have percentage 100")
			}

			// Steps must be ascending
			for i := 1; i < len(steps); i++ {
				if steps[i].Percentage <= steps[i-1].Percentage {
					errs = append(errs, fmt.Sprintf("canary.steps[%d].percentage must be greater than steps[%d].percentage", i, i-1))
				}
			}
		}
	}

	return errs
}
