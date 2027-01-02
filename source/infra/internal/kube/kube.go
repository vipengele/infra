// Package kube is the contract between the engine that applies a manifest to a
// cluster and the components that render its objects (ADR 0048).
package kube

import (
	"context"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/resource"
)

// Object is one cluster object.
type Object = *unstructured.Unstructured

// Reader reads the cluster and changes nothing.
type Reader interface {
	// Get returns one object. namespace is empty for a cluster-scoped kind. The
	// error of a missing object satisfies apierrors.IsNotFound.
	Get(ctx context.Context, kind schema.GroupVersionKind, namespace, name string) (Object, error)
	// List returns the objects selector matches, in every namespace when
	// namespace is empty.
	List(ctx context.Context, kind schema.GroupVersionKind, namespace string, selector labels.Selector) ([]Object, error)
}

// Input is what a component renders from.
type Input struct {
	Set        resource.Set
	ManifestID string
	Cluster    Reader
}

// Result is what a component renders.
type Result struct {
	Objects []Object
	// Kinds holds every kind the component manages, whether or not Objects has
	// one of it: the engine looks through these kinds for objects to remove.
	Kinds []schema.GroupVersionKind
}

// Component renders one part of a manifest.
type Component func(context.Context, Input) (Result, error)
