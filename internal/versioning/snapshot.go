package versioning

import (
	"fmt"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// CreateSnapshotParams holds the parameters for creating a new snapshot.
type CreateSnapshotParams struct {
	ManagedConfigMapName string
	Namespace            string
	Version              int
	Data                 map[string]string
	ChangedKeys          []string
	CreatedBy            string
}

// CreateSnapshot creates a new ConfigMapSnapshot resource with full data.
func CreateSnapshot(params CreateSnapshotParams) *v1alpha1.ConfigMapSnapshot {
	dataCopy := make(map[string]string, len(params.Data))
	for k, v := range params.Data {
		dataCopy[k] = v
	}

	return &v1alpha1.ConfigMapSnapshot{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s-v%d", params.ManagedConfigMapName, params.Version),
			Namespace: params.Namespace,
			Labels: map[string]string{
				"konfigmap.io/managed-configmap": params.ManagedConfigMapName,
				"konfigmap.io/version":           fmt.Sprintf("%d", params.Version),
			},
		},
		Spec: v1alpha1.ConfigMapSnapshotSpec{
			Version: params.Version,
			Type:    v1alpha1.SnapshotTypeFull,
			Data:    dataCopy,
			VersionInfo: v1alpha1.VersionInfo{
				CreatedAt:          metav1.Now(),
				CreatedBy:          params.CreatedBy,
				ChangedKeys:        params.ChangedKeys,
				Checksum:           ComputeChecksum(params.Data),
				ConfigMapSizeBytes: ComputeDataSize(params.Data),
			},
		},
	}
}
