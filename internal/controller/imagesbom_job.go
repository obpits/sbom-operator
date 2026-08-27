package controller

import (
	"crypto/sha256"
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	sbomv1alpha1 "github.com/obpits/sbom-operator/api/v1alpha1"
)

// scanNamespace is where scan Jobs are created. Hardcoded for now to the
// same namespace the operator itself is deployed into.
const scanNamespace = "sbom-operator-system"

// jobNameFor derives a deterministic Job name from the ImageSBOM's name.
//
// It can't just reuse cr.Name directly: Kubernetes auto-labels a Job's pod
// template with a "job-name" label whose value is the Job's own name, and
// label values are capped at 63 characters. cr.Name (sha256-<64 hex chars>)
// is 71 characters, which would fail that validation the moment a Job is
// actually created. Hashing keeps the name deterministic (same CR always
// maps to the same Job name, preserving the create-and-ignore-AlreadyExists
// idempotency) while staying well under the limit.
func jobNameFor(cr *sbomv1alpha1.ImageSBOM) string {
	sum := sha256.Sum256([]byte(cr.Name))
	return fmt.Sprintf("scan-%x", sum[:16])
}

// buildJob constructs (but does not create) the scan Job for the given ImageSBOM.
func (r *ImageSBOMReconciler) buildJob(cr *sbomv1alpha1.ImageSBOM) (*batchv1.Job, error) {
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobNameFor(cr),
			Namespace: scanNamespace,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: ptr.To(int32(2)),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{
						{
							Name:  "syft",
							Image: "anchore/syft:v1.51.0",
							Args:  []string{"scan", cr.Spec.ImageRef, "-o", "syft-json"},
						},
					},
				},
			},
		},
	}

	if err := controllerutil.SetControllerReference(cr, job, r.Scheme); err != nil {
		return nil, err
	}

	return job, nil
}
