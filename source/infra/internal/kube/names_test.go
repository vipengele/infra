package kube

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/util/validation"
)

func TestNames(t *testing.T) {
	assert.Equal(t, "vpg-infra:deploy:acme/shop", DeployGroup("Acme/Shop"))
	assert.Equal(t, "vpg-infra:preview:acme/shop", RepositoryPreviewGroup("Acme/Shop"))
	assert.Equal(t, "vpg-infra:release:acme/shop", ReleaseGroup("Acme/Shop"))
	assert.Equal(t, "vpg-infra:preview", PreviewGroup)
	assert.Equal(t, "vpg-infra-version-01arz3ndektsv4rrffq69g5fav", VersionRecord("01ARZ3NDEKTSV4RRFFQ69G5FAV"))

	name := CallerRecordName("Acme/Shop")
	assert.Equal(t, CallerRecordName("acme/shop"), name)
	assert.NotEqual(t, CallerRecordName("acme/other"), name)
	assert.Empty(t, validation.IsDNS1123Subdomain(name))
}
