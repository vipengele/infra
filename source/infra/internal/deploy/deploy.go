// Package deploy makes a cluster match a manifest: it applies the objects the
// components render and removes those of the manifest they no longer render.
//
// The cluster is the only record of what was deployed (ADR 0048), so an object is
// removed only when everything needed to decide it is known. A failure at any step
// before the removal leaves every object in place.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"

	"go.vipengele.org/infra/v6/internal/kube"
)

// definitionTimeout is how long the API server has to serve the kinds of a
// resource definition.
const definitionTimeout = time.Minute

var (
	definitionKind = schema.GroupVersionKind{Group: "apiextensions.k8s.io", Version: "v1", Kind: "CustomResourceDefinition"}
	namespaceKind  = schema.GroupKind{Kind: "Namespace"}
)

// Report is what a deploy removed, and what it left although the manifest no
// longer holds it. The API server can still be finishing a removal, such as that
// of a namespace.
type Report struct {
	Removed []kube.Object
	Kept    []Kept
	// NewerRelease is the latest release of vpg-infra when it is newer than the one
	// that deployed, and otherwise empty. It is set on a deploy that fails too.
	NewerRelease string
}

// Kept is an object that is not removed because Protected would be lost with it.
// Protected is Object itself when that is the protected one.
type Kept struct {
	Object, Protected kube.Object
}

// Render runs every component. It returns no result when one fails, because the
// objects of a missing result look like ones to remove.
func Render(ctx context.Context, in kube.Input, components []kube.Component) ([]kube.Result, error) {
	var results []kube.Result
	var errs []error
	for _, component := range components {
		result, err := component(ctx, in)
		results = append(results, result)
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("render the manifest: %w", err)
	}
	return results, nil
}

// Deploy renders the manifest in.ManifestID and makes the cluster match it. It
// changes nothing when client is older than the cluster's minimum version or the
// version that last applied the manifest, when its commit is older than the one
// last applied, or while another deploy of the manifest runs. The components read
// c, whatever in.Cluster is.
//
// The lock of a deploy that died delays the next one by about a minute.
func (c *Cluster) Deploy(ctx context.Context, client Client, in kube.Input, components []kube.Component) (report Report, err error) {
	defer func() { report.NewerRelease = client.newerRelease() }()
	if err := client.atLeast(client.MinVersion, "the min_version of the cluster"); err != nil {
		return Report{}, err
	}
	l, err := c.lock(ctx, in.ManifestID, client)
	if err != nil {
		return Report{}, fmt.Errorf("lock the manifest: %w", err)
	}
	ctx, release := l.hold(ctx)
	defer func() { err = errors.Join(release(), err) }()

	in.Cluster = c
	results, err := Render(ctx, in, components)
	if err != nil {
		return Report{}, err
	}
	if err := l.record(ctx, client); err != nil {
		return Report{}, err
	}
	return c.deploy(ctx, in.ManifestID, results)
}

// deploy applies every object of results, and then removes the other objects of
// the manifest from the kinds results names. When it fails while removing, the
// Report holds what was removed until then.
//
// A field that results does not set, and that someone added by hand, stays:
// nothing tells it from a field that a controller added.
func (c *Cluster) deploy(ctx context.Context, manifestID string, results []kube.Result) (Report, error) {
	var objects []kube.Object
	for _, result := range results {
		objects = append(objects, result.Objects...)
	}
	if err := check(manifestID, results); err != nil {
		return Report{}, err
	}
	applied, err := c.apply(ctx, objects)
	if err != nil {
		return Report{}, err
	}
	remove, kept, err := c.plan(ctx, manifestID, results, applied)
	if err != nil {
		return Report{}, fmt.Errorf("find the objects to remove: %w", err)
	}
	report := Report{Kept: kept}
	for _, o := range remove {
		if err := c.remove(ctx, o); err != nil {
			return report, err
		}
		report.Removed = append(report.Removed, o)
	}
	return report, nil
}

// check refuses an object that no later deploy would find to remove.
func check(manifestID string, results []kube.Result) error {
	kinds := map[schema.GroupVersionKind]bool{}
	for _, result := range results {
		for _, kind := range result.Kinds {
			kinds[kind] = true
		}
	}
	for _, result := range results {
		for _, o := range result.Objects {
			if o.GetLabels()[kube.LabelManifest] != manifestID {
				return fmt.Errorf("%s does not carry the id of the manifest", Describe(o))
			}
			if !kinds[o.GroupVersionKind()] {
				return fmt.Errorf("%s is of a kind that no component manages", Describe(o))
			}
		}
	}
	return nil
}

// apply applies objects and returns their keys. It stops at the first failure, so
// that no object exists without what confines it.
func (c *Cluster) apply(ctx context.Context, objects []kube.Object) (map[key]bool, error) {
	applied := map[key]bool{}
	applyAll := func(objects []kube.Object) error {
		for _, o := range objects {
			client, err := c.resource(o.GroupVersionKind(), o.GetNamespace())
			if err != nil {
				return fmt.Errorf("apply %s: %w", Describe(o), err)
			}
			// Force takes back a field that was changed by hand.
			got, err := client.Apply(ctx, o.GetName(), o, metav1.ApplyOptions{FieldManager: fieldManager, Force: true})
			if err != nil {
				return fmt.Errorf("apply %s: %w", Describe(o), err)
			}
			if got.GetDeletionTimestamp() != nil {
				return fmt.Errorf("apply %s: it is being deleted: deploy again once it is gone", Describe(o))
			}
			applied[keyOf(got)] = true
		}
		return nil
	}

	definitions, rest := splitDefinitions(objects)
	if err := applyAll(definitions); err != nil {
		return nil, err
	}
	for _, o := range definitions {
		if err := c.awaitDefinition(ctx, o); err != nil {
			return nil, fmt.Errorf("wait for %s: %w", Describe(o), err)
		}
	}
	kube.SortForApply(rest)
	return applied, applyAll(rest)
}

// awaitDefinition waits until the API server serves every kind of a resource
// definition.
func (c *Cluster) awaitDefinition(ctx context.Context, definition kube.Object) error {
	return wait.PollUntilContextTimeout(ctx, 200*time.Millisecond, definitionTimeout, true, func(context.Context) (bool, error) {
		for _, kind := range definedKinds(definition) {
			if _, err := c.resource(kind, ""); apierrors.IsNotFound(err) {
				return false, nil
			} else if err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// plan returns the objects of the manifest that are not in applied, in the order
// to remove them, and apart from them those to keep.
func (c *Cluster) plan(ctx context.Context, manifestID string, results []kube.Result, applied map[key]bool) (remove []kube.Object, kept []Kept, err error) {
	selector := labels.SelectorFromSet(labels.Set{kube.LabelManifest: manifestID})
	seen := map[key]bool{}
	var unwanted []kube.Object
	for _, result := range results {
		for _, kind := range result.Kinds {
			objects, err := c.List(ctx, kind, "", selector)
			if err != nil {
				return nil, nil, err
			}
			for _, o := range objects {
				k := keyOf(o)
				// A controller copies the labels of its object to those it creates, and
				// removes them itself.
				if applied[k] || seen[k] || metav1.GetControllerOf(o) != nil || o.GetDeletionTimestamp() != nil {
					continue
				}
				seen[k] = true
				unwanted = append(unwanted, o)
			}
		}
	}

	protected := make([]kube.Object, len(unwanted))
	namespaces := map[string]kube.Object{} // the protected object of each namespace to keep
	for i, o := range unwanted {
		if protected[i], err = c.protected(ctx, o); err != nil {
			return nil, nil, err
		}
		if o.GroupVersionKind().GroupKind() == namespaceKind && protected[i] != nil {
			namespaces[o.GetName()] = protected[i]
		}
	}
	for i, o := range unwanted {
		// A namespace is removed whole or not at all. Without its limits, what is left
		// in it would run unconfined, and without its permissions its repository could
		// not deploy `protect: false`.
		for _, namespace := range []string{o.GetNamespace(), o.GetLabels()[kube.LabelNamespace]} {
			if protected[i] == nil {
				protected[i] = namespaces[namespace]
			}
		}
		if protected[i] != nil {
			kept = append(kept, Kept{Object: o, Protected: protected[i]})
		} else {
			remove = append(remove, o)
		}
	}
	definitions, rest := splitDefinitions(remove)
	kube.SortForRemoval(rest)
	return append(rest, definitions...), kept, nil
}

// protected returns a protected object that is lost when o is deleted, or nil: o
// itself, one in the namespace o, or one of a kind that o defines. Whichever
// manifest created it, and whether or not a component manages its kind, does not
// matter.
func (c *Cluster) protected(ctx context.Context, o kube.Object) (kube.Object, error) {
	if isProtected(o) {
		return o, nil
	}
	var kinds []schema.GroupVersionKind
	var namespace string
	switch o.GroupVersionKind().GroupKind() {
	case namespaceKind:
		namespace = o.GetName()
		var err error
		if kinds, err = c.namespacedKinds(); err != nil {
			return nil, err
		}
	case definitionKind.GroupKind():
		kinds = definedKinds(o)
	}
	for _, kind := range kinds {
		objects, err := c.List(ctx, kind, namespace, labels.Everything())
		if err != nil {
			return nil, err
		}
		for _, o := range objects {
			if isProtected(o) {
				return o, nil
			}
		}
	}
	return nil, nil
}

func (c *Cluster) remove(ctx context.Context, o kube.Object) error {
	client, err := c.resource(o.GroupVersionKind(), o.GetNamespace())
	if err != nil {
		return fmt.Errorf("remove %s: %w", Describe(o), err)
	}
	// An object of the same name created since is not the one that was examined.
	uid, background := o.GetUID(), metav1.DeletePropagationBackground
	err = client.Delete(ctx, o.GetName(), metav1.DeleteOptions{
		Preconditions:     &metav1.Preconditions{UID: &uid},
		PropagationPolicy: &background,
	})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("remove %s: %w", Describe(o), err)
	}
	return nil
}

// splitDefinitions separates the resource definitions from the other objects.
func splitDefinitions(objects []kube.Object) (definitions, rest []kube.Object) {
	for _, o := range objects {
		if o.GroupVersionKind().GroupKind() == definitionKind.GroupKind() {
			definitions = append(definitions, o)
		} else {
			rest = append(rest, o)
		}
	}
	return definitions, rest
}

// definedKinds returns the kind of a resource definition in each version it
// serves.
func definedKinds(definition kube.Object) []schema.GroupVersionKind {
	group, _, _ := unstructured.NestedString(definition.Object, "spec", "group")
	kind, _, _ := unstructured.NestedString(definition.Object, "spec", "names", "kind")
	versions, _, _ := unstructured.NestedSlice(definition.Object, "spec", "versions")
	var kinds []schema.GroupVersionKind
	for _, version := range versions {
		if v, _ := version.(map[string]any); v["served"] == true {
			name, _ := v["name"].(string)
			kinds = append(kinds, schema.GroupVersionKind{Group: group, Version: name, Kind: kind})
		}
	}
	return kinds
}

func isProtected(o kube.Object) bool {
	return o.GetAnnotations()[kube.AnnotationProtected] == "true"
}

// key identifies an object whichever version of its kind it is read in.
type key struct {
	kind            schema.GroupKind
	namespace, name string
}

func keyOf(o kube.Object) key {
	return key{o.GroupVersionKind().GroupKind(), o.GetNamespace(), o.GetName()}
}

// Describe names an object as its kind, namespace and name.
func Describe(o kube.Object) string {
	return o.GetKind() + " " + strings.TrimPrefix(o.GetNamespace()+"/"+o.GetName(), "/")
}
