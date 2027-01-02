package kube

import "strings"

const (
	// LabelManifest is on every object, and holds the id of the manifest that
	// created it.
	LabelManifest = "vpg-infra.vipengele.org/manifest"
	// LabelNamespace is on an object made elsewhere for a namespace, and holds
	// that namespace's name.
	LabelNamespace = "vpg-infra.vipengele.org/namespace"
	// AnnotationProtected set to "true" keeps an object from ever being deleted.
	AnnotationProtected = "vpg-infra.vipengele.org/protected"
)

const (
	// Namespace is the namespace of vpg-infra's own objects.
	Namespace = "vpg-infra"
	// VaultKeySecret is the Secret that holds a vault's private key.
	VaultKeySecret = "vpg-infra-vault-key"
)

// The resources of the Linkerd sidecar, which every pod in the mesh carries, and
// the CPU limit of a service that declares none.
const (
	SidecarMemory     = "64Mi"
	SidecarCPU        = "100m"
	DefaultServiceCPU = "500m"
)

// VersionRecord is the name of the object that records the version a manifest
// was deployed with.
func VersionRecord(manifestID string) string {
	return "vpg-infra-version-" + strings.ToLower(manifestID)
}

// PreviewGroup is the group of every caller that may preview, whatever its
// repository.
const PreviewGroup = "vpg-infra:preview"

// The groups of the callers of one repository, written <owner>/<repo>.

// DeployGroup is the group that deploys from repository.
func DeployGroup(repository string) string { return repositoryGroup("deploy", repository) }

// RepositoryPreviewGroup is the group that previews from repository.
func RepositoryPreviewGroup(repository string) string {
	return repositoryGroup("preview", repository)
}

// ReleaseGroup is the group that releases from repository.
func ReleaseGroup(repository string) string { return repositoryGroup("release", repository) }

func repositoryGroup(role, repository string) string {
	return "vpg-infra:" + role + ":" + strings.ToLower(repository)
}
