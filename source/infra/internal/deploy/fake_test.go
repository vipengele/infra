package deploy

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/kube"
)

// fakeAPI is an API server that holds objects by the path they are served at. It
// stores an applied object as it is sent, and merges nothing.
type fakeAPI struct {
	sync.Mutex
	config  *rest.Config
	version int                             // of the object that was last created or updated
	kinds   map[string][]metav1.APIResource // by group and version
	objects map[string]kube.Object
	// writes are the requests that are not reads, as <method> <path>.
	writes []string
	// fail holds the status to answer a request with, as <method> <path>.
	fail map[string]int
	// onApply sees each applied object before it is stored.
	onApply func(path string, o kube.Object)
	// beforeRead runs before the answer to a read of path.
	beforeRead func(path string)
	// afterList runs after the objects at path are listed.
	afterList func(path string)
}

func resourceOf(name, kind string, namespaced bool) metav1.APIResource {
	return metav1.APIResource{Name: name, Kind: kind, Namespaced: namespaced, Verbs: metav1.Verbs{"list"}}
}

func newFake(t *testing.T) (*fakeAPI, *Cluster) {
	f := &fakeAPI{
		kinds: map[string][]metav1.APIResource{
			"v1": {
				resourceOf("namespaces", "Namespace", false),
				resourceOf("configmaps", "ConfigMap", true),
				resourceOf("resourcequotas", "ResourceQuota", true),
			},
			"rbac.authorization.k8s.io/v1": {
				resourceOf("clusterroles", "ClusterRole", false),
				resourceOf("clusterrolebindings", "ClusterRoleBinding", false),
			},
			"coordination.k8s.io/v1":  {resourceOf("leases", "Lease", true)},
			"apiextensions.k8s.io/v1": {resourceOf("customresourcedefinitions", "CustomResourceDefinition", false)},
		},
		objects: map[string]kube.Object{},
		fail:    map[string]int{},
	}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	f.config = &rest.Config{Host: server.URL}
	cluster, err := New(f.config)
	require.NoError(t, err)
	return f, cluster
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	path := r.URL.Path
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+path)
	}
	if code, ok := f.fail[r.Method+" "+path]; ok {
		answer(w, code, metav1.Status{Status: metav1.StatusFailure, Code: int32(code)})
		return
	}
	notFound := metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonNotFound, Code: http.StatusNotFound}

	switch r.Method {
	case http.MethodPost, http.MethodPut:
		o := &unstructured.Unstructured{}
		if json.NewDecoder(r.Body).Decode(&o.Object) != nil {
			answer(w, http.StatusBadRequest, metav1.Status{Status: metav1.StatusFailure})
			return
		}
		at := f.path(o)
		_, inNamespace := f.objects["/api/v1/namespaces/"+o.GetNamespace()]
		old, exists := f.objects[at]
		switch {
		case o.GetNamespace() != "" && !inNamespace, r.Method == http.MethodPut && !exists:
			answer(w, http.StatusNotFound, notFound)
		case r.Method == http.MethodPost && exists:
			answer(w, http.StatusConflict, metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonAlreadyExists, Code: http.StatusConflict})
		case r.Method == http.MethodPut && old.GetResourceVersion() != o.GetResourceVersion():
			answer(w, http.StatusConflict, metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonConflict, Code: http.StatusConflict})
		default:
			f.version++
			o.SetResourceVersion(strconv.Itoa(f.version))
			f.objects[at] = o
			answer(w, http.StatusOK, o)
		}
	case http.MethodPatch:
		o := &unstructured.Unstructured{}
		if r.Header.Get("Content-Type") != string(types.ApplyPatchType) || r.URL.Query().Get("force") != "true" ||
			json.NewDecoder(r.Body).Decode(&o.Object) != nil {
			answer(w, http.StatusBadRequest, metav1.Status{Status: metav1.StatusFailure})
			return
		}
		o.SetUID(types.UID(path))
		if f.onApply != nil {
			f.onApply(path, o)
		}
		f.objects[path] = o
		answer(w, http.StatusOK, o)
	case http.MethodDelete:
		var options metav1.DeleteOptions
		_ = json.NewDecoder(r.Body).Decode(&options)
		o, ok := f.objects[path]
		switch {
		case !ok:
			answer(w, http.StatusNotFound, notFound)
		case options.Preconditions == nil || *options.Preconditions.UID != o.GetUID():
			answer(w, http.StatusConflict, metav1.Status{Status: metav1.StatusFailure, Reason: metav1.StatusReasonConflict})
		default:
			delete(f.objects, path)
			answer(w, http.StatusOK, metav1.Status{Status: metav1.StatusSuccess})
		}
	default:
		if f.beforeRead != nil {
			f.beforeRead(path)
		}
		if o, ok := f.objects[path]; ok {
			answer(w, http.StatusOK, o)
			return
		}
		if body := f.discovery(path); body != nil {
			answer(w, http.StatusOK, body)
			return
		}
		list := f.list(path, r.URL.Query().Get("labelSelector"))
		if list == nil {
			answer(w, http.StatusNotFound, notFound)
			return
		}
		answer(w, http.StatusOK, list)
		if f.afterList != nil {
			f.afterList(path)
		}
	}
}

func answer(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeAPI) discovery(path string) any {
	switch path {
	case "/api":
		return metav1.APIVersions{Versions: []string{"v1"}}
	case "/apis":
		var groups metav1.APIGroupList
		for _, gv := range slices.Sorted(maps.Keys(f.kinds)) {
			if group, version, ok := strings.Cut(gv, "/"); ok {
				v := metav1.GroupVersionForDiscovery{GroupVersion: gv, Version: version}
				groups.Groups = append(groups.Groups, metav1.APIGroup{
					Name: group, Versions: []metav1.GroupVersionForDiscovery{v}, PreferredVersion: v,
				})
			}
		}
		return groups
	}
	gv := strings.TrimPrefix(strings.TrimPrefix(path, "/apis/"), "/api/")
	if kinds, ok := f.kinds[gv]; ok {
		return metav1.APIResourceList{GroupVersion: gv, APIResources: kinds}
	}
	return nil
}

// list answers a list request at path, or nil when path is not the place of a
// kind.
func (f *fakeAPI) list(path, selector string) any {
	match, _ := labels.Parse(selector)
	for gv, kinds := range f.kinds {
		for _, kind := range kinds {
			root, namespace := "/apis/"+gv, ""
			if gv == "v1" {
				root = "/api/v1"
			}
			rest := strings.TrimPrefix(path, root)
			if in, ok := strings.CutPrefix(rest, "/namespaces/"); ok && strings.Contains(in, "/") {
				namespace, rest, _ = strings.Cut(in, "/")
				rest = "/" + rest
			}
			if !strings.HasPrefix(path, root) || rest != "/"+kind.Name {
				continue
			}
			items := []any{}
			for _, at := range slices.Sorted(maps.Keys(f.objects)) {
				o := f.objects[at]
				if o.GetAPIVersion() == gv && o.GetKind() == kind.Kind && match.Matches(labels.Set(o.GetLabels())) &&
					(namespace == "" || o.GetNamespace() == namespace) {
					items = append(items, o.Object)
				}
			}
			return map[string]any{"apiVersion": gv, "kind": kind.Kind + "List", "metadata": map[string]any{}, "items": items}
		}
	}
	return nil
}

// put stores objects that are on the cluster before the deploy.
func (f *fakeAPI) put(objects ...kube.Object) {
	for _, o := range objects {
		path := f.path(o)
		o.SetUID(types.UID(path))
		f.objects[path] = o
	}
}

func (f *fakeAPI) path(o kube.Object) string {
	path := "/apis/" + o.GetAPIVersion()
	if o.GetAPIVersion() == "v1" {
		path = "/api/v1"
	}
	if o.GetNamespace() != "" {
		path += "/namespaces/" + o.GetNamespace()
	}
	for _, kind := range f.kinds[o.GetAPIVersion()] {
		if kind.Kind == o.GetKind() {
			return path + "/" + kind.Name + "/" + o.GetName()
		}
	}
	panic("no kind " + o.GetKind())
}

// manifestID is another one in each run, so that what an interrupted run left on
// a real cluster is not of this manifest.
var manifestID = "01" + strings.ToUpper(rand.String(24))

var (
	namespaceGVK   = schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}
	configMapGVK   = schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}
	quotaGVK       = schema.GroupVersionKind{Version: "v1", Kind: "ResourceQuota"}
	clusterRoleGVK = schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}
	bindingGVK     = clusterRoleGVK.GroupVersion().WithKind("ClusterRoleBinding")
	widgetGVK      = schema.GroupVersionKind{Group: "example.com", Version: "v1", Kind: "Widget"}
)

// object returns an object of the manifest manifestID.
func object(kind schema.GroupVersionKind, namespace, name string) kube.Object {
	o := &unstructured.Unstructured{}
	o.SetGroupVersionKind(kind)
	o.SetNamespace(namespace)
	o.SetName(name)
	o.SetLabels(map[string]string{kube.LabelManifest: manifestID})
	return o
}

func protect(o kube.Object) kube.Object {
	o.SetAnnotations(map[string]string{kube.AnnotationProtected: "true"})
	return o
}

func ofManifest(id string, o kube.Object) kube.Object {
	o.SetLabels(map[string]string{kube.LabelManifest: id})
	return o
}

// widgets is the definition of the kind widgetGVK.
func widgets() kube.Object {
	o := object(definitionKind, "", "widgets.example.com")
	o.Object["spec"] = map[string]any{
		"group": "example.com",
		"scope": "Namespaced",
		"names": map[string]any{"kind": "Widget", "plural": "widgets"},
		"versions": []any{
			map[string]any{
				"name": "v1", "served": true, "storage": true,
				"schema": map[string]any{"openAPIV3Schema": map[string]any{"type": "object"}},
			},
			map[string]any{
				"name": "v1alpha1", "served": false, "storage": false,
				"schema": map[string]any{"openAPIV3Schema": map[string]any{"type": "object"}},
			},
		},
	}
	return o
}

// rendered is the result of a component that manages every kind of these tests.
func rendered(objects ...kube.Object) []kube.Result {
	return []kube.Result{{
		Objects: objects,
		Kinds:   []schema.GroupVersionKind{namespaceGVK, configMapGVK, quotaGVK, clusterRoleGVK, bindingGVK, definitionKind, widgetGVK},
	}}
}

func described(objects []kube.Object) []string {
	var out []string
	for _, o := range objects {
		out = append(out, describe(o))
	}
	return out
}

// reasons maps each kept object to the protected object it is kept for.
func reasons(kept []Kept) map[string]string {
	out := map[string]string{}
	for _, k := range kept {
		out[describe(k.Object)] = describe(k.Protected)
	}
	return out
}
