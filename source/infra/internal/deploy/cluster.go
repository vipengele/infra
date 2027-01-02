package deploy

import (
	"context"
	"fmt"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/kube"
)

// fieldManager owns the fields a deploy applies. Under another name, a field that
// the files no longer hold would stay on the cluster.
const fieldManager = "vpg-infra"

// Cluster is the cluster a manifest is deployed to. It serves one deploy: a kind
// whose definition that deploy removed is an error to read afterwards.
type Cluster struct {
	discovery discovery.DiscoveryInterface
	dynamic   dynamic.Interface
	// kinds holds the kinds found so far. One that is absent is not remembered,
	// because a deploy may add its definition.
	kinds  map[schema.GroupVersionKind]metav1.APIResource
	timing lockTiming
}

var _ kube.Reader = (*Cluster)(nil)

// New returns the cluster config connects to.
func New(config *rest.Config) (*Cluster, error) {
	config = rest.CopyConfig(config)
	config.QPS = -1 // The API server limits its callers itself.
	d, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("connect to the cluster: %w", err)
	}
	client, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("connect to the cluster: %w", err)
	}
	return &Cluster{
		discovery: d, dynamic: client, kinds: map[schema.GroupVersionKind]metav1.APIResource{}, timing: defaultLockTiming,
	}, nil
}

// Get implements kube.Reader.
func (c *Cluster) Get(ctx context.Context, kind schema.GroupVersionKind, namespace, name string) (kube.Object, error) {
	client, err := c.resource(kind, namespace)
	if err != nil {
		return nil, err
	}
	return client.Get(ctx, name, metav1.GetOptions{})
}

// List implements kube.Reader. A kind the cluster does not know has no objects.
func (c *Cluster) List(ctx context.Context, kind schema.GroupVersionKind, namespace string, selector labels.Selector) ([]kube.Object, error) {
	client, err := c.resource(kind, namespace)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	list, err := client.List(ctx, metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", kind.Kind, err)
	}
	objects := make([]kube.Object, len(list.Items))
	for i := range list.Items {
		objects[i] = &list.Items[i]
	}
	return objects, nil
}

// resource returns the client of the objects of kind in namespace, which is
// ignored for a cluster-scoped kind. The error of a kind the cluster does not
// know satisfies apierrors.IsNotFound. An API group that does not answer is
// another error: its objects may exist.
func (c *Cluster) resource(kind schema.GroupVersionKind, namespace string) (dynamic.ResourceInterface, error) {
	found, ok := c.kinds[kind]
	if !ok {
		list, err := c.discovery.ServerResourcesForGroupVersion(kind.GroupVersion().String())
		if err != nil && !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("look up %s: %w", kind.Kind, err)
		}
		i := -1
		if err == nil {
			// A subresource, such as deployments/status, can have the kind of its parent.
			i = slices.IndexFunc(list.APIResources, func(r metav1.APIResource) bool {
				return r.Kind == kind.Kind && slices.Contains(r.Verbs, "list")
			})
		}
		if i < 0 {
			return nil, apierrors.NewNotFound(schema.GroupResource{Group: kind.Group, Resource: kind.Kind}, "")
		}
		found = list.APIResources[i]
		c.kinds[kind] = found
	}
	client := c.dynamic.Resource(kind.GroupVersion().WithResource(found.Name))
	if !found.Namespaced {
		return client, nil
	}
	return client.Namespace(namespace), nil
}

// namespacedKinds returns every kind whose objects are in a namespace, each in
// one version. An API group that does not answer is an error.
func (c *Cluster) namespacedKinds() ([]schema.GroupVersionKind, error) {
	lists, err := c.discovery.ServerPreferredNamespacedResources()
	if err != nil {
		return nil, fmt.Errorf("list the kinds of the cluster: %w", err)
	}
	var kinds []schema.GroupVersionKind
	for _, list := range lists {
		for _, r := range list.APIResources {
			if slices.Contains(r.Verbs, "list") {
				kinds = append(kinds, schema.FromAPIVersionAndKind(list.GroupVersion, r.Kind))
			}
		}
	}
	return kinds, nil
}
