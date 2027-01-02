package kube

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCallerRecordRoundTrip(t *testing.T) {
	record := CallerRecord{
		BaseDomain:       "example.com",
		DefaultRateLimit: RateLimit{RequestsPerSecond: 20, Burst: 40},
		Namespaces: []CallerNamespace{
			{
				Name: "shop", Manifest: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Memory: "2Gi", CPU: "2",
				GlobalResources: []string{"global/postgres/main"}, Domains: []string{"shop.example.com"},
				MaxRateLimit: &RateLimit{RequestsPerSecond: 100, Burst: 200},
			},
			{Name: "web", Manifest: "01BX5ZZKBKACTAV9WEVGEMMVRZ", Memory: "1Gi", CPU: "500m"},
		},
	}

	o, err := CallerRecordObject("Acme/Shop", "01CLOUD", record)
	require.NoError(t, err)
	assert.Equal(t, "ConfigMap", o.GetKind())
	assert.Equal(t, "vpg-infra", o.GetNamespace())
	assert.Equal(t, CallerRecordName("acme/shop"), o.GetName())
	assert.Equal(t, map[string]string{LabelManifest: "01CLOUD"}, o.GetLabels())

	read, err := ParseCallerRecord(o)
	require.NoError(t, err)
	assert.Equal(t, record, read)

	delete(o.Object, "data")
	_, err = ParseCallerRecord(o)
	assert.ErrorContains(t, err, "no record entry")
}
