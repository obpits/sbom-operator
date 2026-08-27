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

package controller

import (
	"context"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	sbomv1alpha1 "github.com/obpits/sbom-operator/api/v1alpha1"
)

// ImageSBOMReconciler reconciles a ImageSBOM object
type ImageSBOMReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	// Clientset is used for operations client.Client doesn't cover,
	// such as reading a completed scan Job's pod logs.
	Clientset kubernetes.Interface
}

// +kubebuilder:rbac:groups=sbom.sbom-operator.io,resources=imagesboms,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=sbom.sbom-operator.io,resources=imagesboms/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=sbom.sbom-operator.io,resources=imagesboms/finalizers,verbs=update
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=pods/log,verbs=get

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the ImageSBOM object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.24.1/pkg/reconcile
func (r *ImageSBOMReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var cr sbomv1alpha1.ImageSBOM
	if err := r.Get(ctx, req.NamespacedName, &cr); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	var job batchv1.Job
	jobKey := client.ObjectKey{Name: jobNameFor(&cr), Namespace: scanNamespace}
	if err := r.Get(ctx, jobKey, &job); err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}

		newJob, err := r.buildJob(&cr)
		if err != nil {
			return ctrl.Result{}, err
		}

		if err := r.Create(ctx, newJob); err != nil && !apierrors.IsAlreadyExists(err) {
			return ctrl.Result{}, err
		}

		log.Info("created scan job", "job", jobKey)

		cr.Status.Phase = "Generating"
		if err := r.Status().Update(ctx, &cr); err != nil {
			return ctrl.Result{}, err
		}

		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	switch {
	case job.Status.Succeeded > 0:
		return ctrl.Result{}, r.recordSuccess(ctx, &cr, &job)
	case job.Status.Failed > 0:
		return ctrl.Result{}, r.recordFailure(ctx, &cr, &job)
	default:
		if cr.Status.Phase != "Generating" {
			cr.Status.Phase = "Generating"
			if err := r.Status().Update(ctx, &cr); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}
}

// recordSuccess reads the completed scan Job's pod logs, parses the syft
// output, and writes the results into the ImageSBOM's status.
func (r *ImageSBOMReconciler) recordSuccess(ctx context.Context, cr *sbomv1alpha1.ImageSBOM, job *batchv1.Job) error {
	var podList corev1.PodList
	if err := r.List(ctx, &podList,
		client.InNamespace(scanNamespace),
		client.MatchingLabels{"job-name": job.Name},
	); err != nil {
		return err
	}
	if len(podList.Items) == 0 {
		return fmt.Errorf("no pods found for job %s/%s", scanNamespace, job.Name)
	}

	podName := podList.Items[0].Name
	raw, err := r.Clientset.CoreV1().
		Pods(scanNamespace).
		GetLogs(podName, &corev1.PodLogOptions{}).
		Do(ctx).
		Raw()
	if err != nil {
		return fmt.Errorf("fetching logs for pod %s/%s: %w", scanNamespace, podName, err)
	}

	packages, err := parseSyftOutput(raw)
	if err != nil {
		return fmt.Errorf("parsing syft output from pod %s/%s: %w", scanNamespace, podName, err)
	}

	now := metav1.Now()
	cr.Status.Phase = "Ready"
	cr.Status.Generator = "syft"
	cr.Status.GeneratorVersion = "v1.51.0"
	cr.Status.Format = "syft-json"
	cr.Status.GeneratedAt = &now
	cr.Status.PackageCount = int32(len(packages))
	cr.Status.Packages = packages

	meta.SetStatusCondition(&cr.Status.Conditions, metav1.Condition{
		Type:    "Ready",
		Status:  metav1.ConditionTrue,
		Reason:  "ScanSucceeded",
		Message: fmt.Sprintf("syft scan completed with %d packages", len(packages)),
	})

	return r.Status().Update(ctx, cr)
}

// recordFailure marks the ImageSBOM as failed after its scan Job failed.
func (r *ImageSBOMReconciler) recordFailure(ctx context.Context, cr *sbomv1alpha1.ImageSBOM, job *batchv1.Job) error {
	cr.Status.Phase = "Failed"

	meta.SetStatusCondition(&cr.Status.Conditions, metav1.Condition{
		Type:    "Ready",
		Status:  metav1.ConditionFalse,
		Reason:  "ScanFailed",
		Message: fmt.Sprintf("scan job %s/%s failed", scanNamespace, job.Name),
	})

	return r.Status().Update(ctx, cr)
}

// SetupWithManager sets up the controller with the Manager.
func (r *ImageSBOMReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&sbomv1alpha1.ImageSBOM{}).
		Owns(&batchv1.Job{}).
		Named("imagesbom").
		Complete(r)
}
