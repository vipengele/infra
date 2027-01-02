package kube

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// recordKey is the entry of the ConfigMap's data that holds a CallerRecord.
const recordKey = "record"

// CallerRecord is what the callers of one repository may read about the cluster
// and about their namespaces.
type CallerRecord struct {
	BaseDomain       string            `json:"base_domain"`
	DefaultRateLimit RateLimit         `json:"default_rate_limit"`
	Namespaces       []CallerNamespace `json:"namespaces"`
}

// CallerNamespace is one namespace of a CallerRecord.
type CallerNamespace struct {
	Name            string   `json:"name"`
	Manifest        string   `json:"manifest"`
	Memory          string   `json:"memory"`
	CPU             string   `json:"cpu"`
	GlobalResources []string `json:"global_resources,omitempty"`
	Domains         []string `json:"domains,omitempty"`
	// MaxRateLimit is nil when the default limit is the maximum.
	MaxRateLimit *RateLimit `json:"max_rate_limit,omitempty"`
}

// RateLimit is resource.RateLimit as a record writes it.
type RateLimit struct {
	RequestsPerSecond int `json:"requests_per_second"`
	Burst             int `json:"burst"`
}

// CallerRecordName is the name of the ConfigMap, in Namespace, that holds the
// record of repository. It is a hash because a repository's name need not be a
// valid object name.
func CallerRecordName(repository string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(repository)))
	return "vpg-infra-caller-" + hex.EncodeToString(sum[:])
}

// CallerRecordObject is the ConfigMap that holds the record of repository,
// created by the manifest manifestID.
func CallerRecordObject(repository, manifestID string, record CallerRecord) (Object, error) {
	b, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("encode the caller record: %w", err)
	}
	o := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"data":       map[string]any{recordKey: string(b)},
	}}
	o.SetNamespace(Namespace)
	o.SetName(CallerRecordName(repository))
	o.SetLabels(map[string]string{LabelManifest: manifestID})
	return o, nil
}

// ParseCallerRecord reads the record a ConfigMap of CallerRecordObject holds.
func ParseCallerRecord(o Object) (CallerRecord, error) {
	var record CallerRecord
	data, found, err := unstructured.NestedString(o.Object, "data", recordKey)
	if err == nil && !found {
		err = errors.New("no " + recordKey + " entry")
	}
	if err == nil {
		err = json.Unmarshal([]byte(data), &record)
	}
	if err != nil {
		return CallerRecord{}, fmt.Errorf("read the caller record: %w", err)
	}
	return record, nil
}
