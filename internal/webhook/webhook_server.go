package webhook

import (
	"context"
	"fmt"
	"strings"

	v1alpha1 "github.com/vijaygupta/konfigmap/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// ManagedConfigMapValidator implements webhook.CustomValidator for ManagedConfigMap.
type ManagedConfigMapValidator struct {
	Client client.Client
}

// validate runs spec validation and ConfigMap existence check.
func (v *ManagedConfigMapValidator) validate(ctx context.Context, mcm *v1alpha1.ManagedConfigMap) (admission.Warnings, error) {
	var allErrs []string

	// Spec validation
	allErrs = append(allErrs, ValidateManagedConfigMap(mcm)...)

	// Check that the referenced ConfigMap exists
	var cm corev1.ConfigMap
	if err := v.Client.Get(ctx, types.NamespacedName{
		Name: mcm.Spec.ConfigMapRef.Name, Namespace: mcm.Namespace,
	}, &cm); err != nil {
		allErrs = append(allErrs, fmt.Sprintf("referenced ConfigMap %q not found", mcm.Spec.ConfigMapRef.Name))
	}

	if len(allErrs) > 0 {
		return nil, fmt.Errorf("validation failed: %s", strings.Join(allErrs, "; "))
	}
	return nil, nil
}

// ValidateCreate validates a ManagedConfigMap on creation.
func (v *ManagedConfigMapValidator) ValidateCreate(ctx context.Context, obj runtime.Object) (admission.Warnings, error) {
	mcm, ok := obj.(*v1alpha1.ManagedConfigMap)
	if !ok {
		return nil, fmt.Errorf("expected ManagedConfigMap, got %T", obj)
	}
	return v.validate(ctx, mcm)
}

// ValidateUpdate validates a ManagedConfigMap on update.
func (v *ManagedConfigMapValidator) ValidateUpdate(ctx context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	mcm, ok := newObj.(*v1alpha1.ManagedConfigMap)
	if !ok {
		return nil, fmt.Errorf("expected ManagedConfigMap, got %T", newObj)
	}
	return v.validate(ctx, mcm)
}

// ValidateDelete validates a ManagedConfigMap on deletion.
func (v *ManagedConfigMapValidator) ValidateDelete(ctx context.Context, obj runtime.Object) (admission.Warnings, error) {
	// No validation needed on delete
	return nil, nil
}
