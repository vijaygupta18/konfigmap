package canary

import (
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CloneDeploymentForCanary creates a canary Deployment based on the original.
// The canary uses the same pod labels (for Service routing) but references
// the canary ConfigMap instead of the original.
func CloneDeploymentForCanary(original *appsv1.Deployment, originalConfigMapName, canaryConfigMapName string, replicas int32) *appsv1.Deployment {
	canary := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      original.Name + "-canary",
			Namespace: original.Namespace,
			Labels: map[string]string{
				"konfigmap.io/canary":            "true",
				"konfigmap.io/source-deployment": original.Name,
			},
		},
		Spec: *original.Spec.DeepCopy(),
	}

	canary.Spec.Replicas = &replicas

	// Rewrite ConfigMap volume references to point at canary ConfigMap
	for i, vol := range canary.Spec.Template.Spec.Volumes {
		if vol.ConfigMap != nil && vol.ConfigMap.Name == originalConfigMapName {
			canary.Spec.Template.Spec.Volumes[i].ConfigMap.Name = canaryConfigMapName
		}
	}

	// Rewrite env var ConfigMap references
	for i, c := range canary.Spec.Template.Spec.Containers {
		for j, env := range c.EnvFrom {
			if env.ConfigMapRef != nil && env.ConfigMapRef.Name == originalConfigMapName {
				canary.Spec.Template.Spec.Containers[i].EnvFrom[j].ConfigMapRef.Name = canaryConfigMapName
			}
		}
		for j, env := range c.Env {
			if env.ValueFrom != nil && env.ValueFrom.ConfigMapKeyRef != nil && env.ValueFrom.ConfigMapKeyRef.Name == originalConfigMapName {
				canary.Spec.Template.Spec.Containers[i].Env[j].ValueFrom.ConfigMapKeyRef.Name = canaryConfigMapName
			}
		}
	}

	// Add canary annotation
	if canary.Spec.Template.Annotations == nil {
		canary.Spec.Template.Annotations = make(map[string]string)
	}
	canary.Spec.Template.Annotations["konfigmap.io/canary"] = "true"

	return canary
}

// CalculateCanaryReplicas computes how many replicas the canary should have
// given the total replicas and the target percentage.
func CalculateCanaryReplicas(totalReplicas int32, percentage int) int32 {
	canary := int32(float64(totalReplicas) * float64(percentage) / 100.0)
	if canary < 1 && percentage > 0 {
		canary = 1
	}
	return canary
}
