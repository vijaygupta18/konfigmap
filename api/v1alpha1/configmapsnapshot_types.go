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

// SnapshotType indicates whether this is a full snapshot or a diff.
// +kubebuilder:validation:Enum=snapshot;diff
type SnapshotType string

const (
	SnapshotTypeFull SnapshotType = "snapshot"
	SnapshotTypeDiff SnapshotType = "diff"
)

// VersionInfo contains metadata about when and how a version was created.
type VersionInfo struct {
	// When this version was created.
	CreatedAt metav1.Time `json:"createdAt"`
	// What created this version (kubectl-apply, helm-upgrade, argocd-sync, etc).
	CreatedBy string `json:"createdBy,omitempty"`
	// Which ConfigMap keys changed in this version.
	ChangedKeys []string `json:"changedKeys,omitempty"`
	// SHA256 checksum of the ConfigMap data.
	Checksum string `json:"checksum"`
	// Size of the ConfigMap data in bytes.
	ConfigMapSizeBytes int64 `json:"configMapSizeBytes,omitempty"`
}

// ConfigMapSnapshotSpec defines a version of a ConfigMap.
type ConfigMapSnapshotSpec struct {
	// Monotonically increasing version number.
	Version int `json:"version"`
	// Whether this is a full snapshot or compressed diff.
	Type SnapshotType `json:"type"`
	// Full ConfigMap data. Present when type=snapshot.
	// +optional
	Data map[string]string `json:"data,omitempty"`
	// JSON patch (RFC 6902) from baseVersion to this version. Present when type=diff.
	// +optional
	Patch string `json:"patch,omitempty"`
	// Version this diff is based on. Present when type=diff.
	// +optional
	BaseVersion int `json:"baseVersion,omitempty"`
	// Metadata about this version.
	VersionInfo VersionInfo `json:"versionInfo"`
}

// +kubebuilder:object:root=true
// +kubebuilder:printcolumn:name="ConfigMap",type=string,JSONPath=`.metadata.labels.konfigmap\.io/managed-configmap`
// +kubebuilder:printcolumn:name="Version",type=integer,JSONPath=`.spec.version`
// +kubebuilder:printcolumn:name="Type",type=string,JSONPath=`.spec.type`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ConfigMapSnapshot stores a version of a managed ConfigMap.
type ConfigMapSnapshot struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ConfigMapSnapshotSpec `json:"spec,omitempty"`
}

// +kubebuilder:object:root=true

// ConfigMapSnapshotList contains a list of ConfigMapSnapshot.
type ConfigMapSnapshotList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ConfigMapSnapshot `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ConfigMapSnapshot{}, &ConfigMapSnapshotList{})
}
