# sbom-operator

A Kubernetes operator that generates a Software Bill of Materials (SBOM) for
container images running in your cluster and exposes the results as a
queryable custom resource — `kubectl get imagesbom` instead of running a
scanner by hand and reading a JSON file.

## Description

`sbom-operator` watches for distinct container image digests, runs
[Syft](https://github.com/anchore/syft) against each one in a disposable
Kubernetes Job, and stores the resulting package list (name, version, type)
on an `ImageSBOM` custom resource's `status`. `ImageSBOM` is cluster-scoped —
one object per image digest, deduplicated, independent of which namespace(s)
actually run that image — so `kubectl` alone is enough to answer "what
packages are actually running in this cluster, and in which versions"
without cross-referencing a separate scanner's output.

Current (v1) scope: an `ImageSBOM` is created and reconciled through to a
package list; a scan runs once per unique digest. Automatically discovering
image digests by watching Pods is planned but not yet implemented — for now,
`ImageSBOM` objects are created directly (see Usage below). See
[docs/reconcile-walkthrough.md](docs/reconcile-walkthrough.md) for a deep
dive into how the reconcile loop, scan Job, and status population work.

## Getting Started

### Prerequisites
- go version v1.24.6+
- docker version 17.03+.
- kubectl version v1.11.3+.
- Access to a Kubernetes v1.11.3+ cluster.

### To Deploy on the cluster
**Build and push your image to the location specified by `IMG`:**

```sh
make docker-build docker-push IMG=<some-registry>/sbom-operator:tag
```

**NOTE:** This image ought to be published in the personal registry you specified.
And it is required to have access to pull the image from the working environment.
Make sure you have the proper permission to the registry if the above commands don’t work.

**Install the CRDs into the cluster:**

```sh
make install
```

**Deploy the Manager to the cluster with the image specified by `IMG`:**

```sh
make deploy IMG=<some-registry>/sbom-operator:tag
```

> **NOTE**: If you encounter RBAC errors, you may need to grant yourself cluster-admin
privileges or be logged in as admin.

**Create instances of your solution**
You can apply the samples (examples) from the config/sample:

```sh
kubectl apply -k config/samples/
```

>**NOTE**: Ensure that the samples has default values to test it out.

## Usage

`ImageSBOM` is cluster-scoped, so none of these commands take a `-n`/`--namespace`
flag — the resource lives outside any namespace, the same way `Node` or
`PersistentVolume` do.

### Create an ImageSBOM for an image

There's no Pod-watcher yet (see Description), so for now you create the
`ImageSBOM` yourself, naming it deterministically from the image's digest:

```sh
cat <<EOF | kubectl apply -f -
apiVersion: sbom.sbom-operator.io/v1alpha1
kind: ImageSBOM
metadata:
  name: sha256-6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1
spec:
  imageRef: alpine:3.19
  digest: sha256:6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1
EOF
```

(`config/samples/sbom_v1alpha1_imagesbom.yaml` has the same example — apply
it directly with `kubectl apply -k config/samples/`.)

### Watch it reconcile

```sh
kubectl get imagesboms -w
```

```
NAME                                                                 AGE
sha256-6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1   2s
```

Behind the scenes this creates a scan Job in the `sbom-operator-system`
namespace running Syft against the image; you can watch that directly too:

```sh
kubectl get jobs -n sbom-operator-system -w
```

### Inspect the result

Once the scan Job succeeds, the package list, generator info, and a `Ready`
condition land on `status`:

```sh
kubectl describe imagesbom sha256-6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1
```

```
Name:         sha256-6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1
Namespace:
Labels:       <none>
Annotations:  <none>
API Version:  sbom.sbom-operator.io/v1alpha1
Kind:         ImageSBOM
Metadata:
  Creation Timestamp:  2026-08-27T02:03:11Z
  Generation:          1
  Resource Version:    297358
  UID:                 24d9732a-110d-448b-9874-c7535fbb9b64
Spec:
  Digest:     sha256:6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1
  Image Ref:  alpine:3.19
Status:
  Conditions:
    Last Transition Time:  2026-08-27T02:07:07Z
    Message:               syft scan completed with 15 packages
    Reason:                ScanSucceeded
    Status:                True
    Type:                  Ready
  Format:                  syft-json
  Generated At:            2026-08-27T02:07:07Z
  Generator:               syft
  Generator Version:       v1.51.0
  Package Count:           15
  Packages:
    Name:     alpine-baselayout
    Type:     apk
    Version:  3.4.3-r2
    Name:     alpine-baselayout-data
    Type:     apk
    Version:  3.4.3-r2
    Name:     alpine-keys
    Type:     apk
    Version:  2.4-r1
    Name:     apk-tools
    Type:     apk
    Version:  2.14.4-r0
    Name:     busybox
    Type:     apk
    Version:  1.36.1-r20
    Name:     busybox-binsh
    Type:     apk
    Version:  1.36.1-r20
    Name:     ca-certificates-bundle
    Type:     apk
    Version:  20250911-r0
    Name:     libc-utils
    Type:     apk
    Version:  0.7.2-r5
    Name:     libcrypto3
    Type:     apk
    Version:  3.1.8-r1
    Name:     libssl3
    Type:     apk
    Version:  3.1.8-r1
    Name:     musl
    Type:     apk
    Version:  1.2.4_git20230717-r5
    Name:     musl-utils
    Type:     apk
    Version:  1.2.4_git20230717-r5
    Name:     scanelf
    Type:     apk
    Version:  1.3.7-r2
    Name:     ssl_client
    Type:     apk
    Version:  1.36.1-r20
    Name:     zlib
    Type:     apk
    Version:  1.3.1-r0
  Phase:      Ready
Events:       <none>
```

(Captured from a real scan of `alpine:3.19` — exact package versions will
differ once that base image's own upstream packages move on.)

For scripting or filtering, `-o jsonpath` pulls just the package list:

```sh
kubectl get imagesbom sha256-6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1 \
  -o jsonpath='{.status.packages}'
```

Or with `jq` for readability, if you have it:

```sh
kubectl get imagesbom sha256-6baf... -o json | jq '.status.packages'
```

If a scan fails instead (bad `imageRef`, unreachable registry, etc.),
`status.phase` becomes `Failed` and the `Ready` condition flips to
`status: "False"` with a `ScanFailed` reason — check the scan Job's pod logs
directly for the underlying Syft error:

```sh
kubectl logs -n sbom-operator-system job/<job-name>
```

(The Job's name is a short hash derived from the `ImageSBOM`'s name, not the
`ImageSBOM`'s name itself — `kubectl get jobs -n sbom-operator-system` to
find it, or check `status.conditions[].message` on the `ImageSBOM`, which
includes it.)

### To Uninstall
**Delete the instances (CRs) from the cluster:**

```sh
kubectl delete -k config/samples/
```

**Delete the APIs(CRDs) from the cluster:**

```sh
make uninstall
```

**UnDeploy the controller from the cluster:**

```sh
make undeploy
```

## Project Distribution

Following the options to release and provide this solution to the users.

### By providing a bundle with all YAML files

1. Build the installer for the image built and published in the registry:

```sh
make build-installer IMG=<some-registry>/sbom-operator:tag
```

**NOTE:** The makefile target mentioned above generates an 'install.yaml'
file in the dist directory. This file contains all the resources built
with Kustomize, which are necessary to install this project without its
dependencies.

2. Using the installer

Users can just run 'kubectl apply -f <URL for YAML BUNDLE>' to install
the project, i.e.:

```sh
kubectl apply -f https://raw.githubusercontent.com/<org>/sbom-operator/<tag or branch>/dist/install.yaml
```

### By providing a Helm Chart

1. Build the chart using the optional helm plugin

```sh
kubebuilder edit --plugins=helm/v2-alpha
```

2. See that a chart was generated under 'dist/chart', and users
can obtain this solution from there.

**NOTE:** If you change the project, you need to update the Helm Chart
using the same command above to sync the latest changes. Furthermore,
if you create webhooks, you need to use the above command with
the '--force' flag and manually ensure that any custom configuration
previously added to 'dist/chart/values.yaml' or 'dist/chart/manager/manager.yaml'
is manually re-applied afterwards.

## Contributing
// TODO(user): Add detailed information on how you would like others to contribute to this project

**NOTE:** Run `make help` for more information on all potential `make` targets

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

## License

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

