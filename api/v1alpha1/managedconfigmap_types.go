/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WorkloadBinding references a workload that consumes a managed ConfigMap.
type WorkloadBinding struct {
	// Kind of workload: Deployment, StatefulSet, DaemonSet, CronJob, Job
	// +kubebuilder:validation:Enum=Deployment;StatefulSet;DaemonSet;CronJob;Job
	Kind string `json:"kind"`
	// Name of the workload
	Name string `json:"name"`
}

// RetentionPolicy defines how many versions to keep.
type RetentionPolicy struct {
	// Number of full snapshots to retain for instant rollback.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=10
	Snapshots int `json:"snapshots"`
	// Number of compressed diff versions to retain for audit trail.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=500
	// +kubebuilder:default=50
	DiffHistory int `json:"diffHistory"`
}

// CanaryStep defines one step in a progressive rollout.
type CanaryStep struct {
	// Percentage of pods to receive the new config in this step.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	Percentage int `json:"percentage"`
	// How long to wait and health-check before advancing.
	// +optional
	PauseDuration *metav1.Duration `json:"pauseDuration,omitempty"`
}

// HealthCheckConfig defines how to verify canary pod health.
type HealthCheckConfig struct {
	// HTTP endpoint to check.
	Endpoint string `json:"endpoint"`
	// Port to check on.
	Port int `json:"port"`
	// Seconds between health check attempts.
	// +kubebuilder:validation:Minimum=5
	// +kubebuilder:validation:Maximum=300
	// +kubebuilder:default=10
	IntervalSeconds int `json:"intervalSeconds"`
	// Consecutive successes required to pass.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=3
	SuccessThreshold int `json:"successThreshold"`
	// Consecutive failures required to fail.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=2
	FailureThreshold int `json:"failureThreshold"`
	// HTTP status codes considered healthy.
	// +kubebuilder:default={200}
	SuccessCodes []int `json:"successCodes,omitempty"`
}

// CanaryConfig defines progressive rollout settings.
type CanaryConfig struct {
	// Whether canary rollout is enabled.
	// +kubebuilder:default=false
	Enabled bool `json:"enabled"`
	// Rollout steps. Last step must be percentage 100.
	Steps []CanaryStep `json:"steps,omitempty"`
	// Health check configuration.
	// +optional
	HealthCheck *HealthCheckConfig `json:"healthCheck,omitempty"`
	// Whether to auto-rollback on health check failure.
	// +kubebuilder:default=true
	AutoRollback bool `json:"autoRollback"`
}

// ManagedConfigMapSpec defines the desired state.
type ManagedConfigMapSpec struct {
	// Reference to the ConfigMap to manage.
	ConfigMapRef ConfigMapReference `json:"configMapRef"`
	// Workloads that consume this ConfigMap.
	WorkloadBindings []WorkloadBinding `json:"workloadBindings"`
	// Version retention policy.
	// +optional
	Retention RetentionPolicy `json:"retention,omitempty"`
	// Canary rollout configuration.
	// +optional
	Canary CanaryConfig `json:"canary,omitempty"`
}

// ConfigMapReference is a reference to a ConfigMap by name.
type ConfigMapReference struct {
	Name string `json:"name"`
}

// ActiveCanary tracks the state of an in-progress canary rollout.
type ActiveCanary struct {
	// Current state: Progressing, Paused, RollingBack
	State string `json:"state"`
	// Which step we're on (0-indexed).
	CurrentStep int `json:"currentStep"`
	// Target version being rolled out.
	TargetVersion int `json:"targetVersion"`
	// Name of the canary Deployment.
	CanaryDeploymentName string `json:"canaryDeploymentName,omitempty"`
	// Original replica count before scaling.
	OriginalReplicas int32 `json:"originalReplicas,omitempty"`
	// Reason for failure if RollingBack.
	FailureReason string `json:"failureReason,omitempty"`
}

// ManagedConfigMapStatus defines the observed state.
type ManagedConfigMapStatus struct {
	// Current active version number.
	CurrentVersion int `json:"currentVersion,omitempty"`
	// Active canary rollout state, nil if none.
	// +optional
	ActiveCanary *ActiveCanary `json:"activeCanary,omitempty"`
	// Last version that was rolled back from.
	LastRollbackVersion int `json:"lastRollbackVersion,omitempty"`
	// Number of managed workloads.
	ManagedWorkloads int `json:"managedWorkloads,omitempty"`
	// ObservedGeneration reflects the generation of the most recently observed ManagedConfigMap.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Standard conditions.
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Version",type=integer,JSONPath=`.status.currentVersion`
// +kubebuilder:printcolumn:name="Canary",type=string,JSONPath=`.status.activeCanary.state`,priority=0
// +kubebuilder:printcolumn:name="Workloads",type=integer,JSONPath=`.status.managedWorkloads`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ManagedConfigMap is the Schema for the managedconfigmaps API
type ManagedConfigMap struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ManagedConfigMapSpec   `json:"spec,omitempty"`
	Status            ManagedConfigMapStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ManagedConfigMapList contains a list of ManagedConfigMap
type ManagedConfigMapList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ManagedConfigMap `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ManagedConfigMap{}, &ManagedConfigMapList{})
}
