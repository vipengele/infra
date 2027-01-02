//go:build k3s

package namespaces

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/k3stest"
)

var (
	services       = schema.GroupVersionResource{Version: "v1", Resource: "services"}
	secrets        = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	endpoints      = schema.GroupVersionResource{Version: "v1", Resource: "endpoints"}
	endpointSlices = schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}
	ingresses      = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}
	ingressRoutes  = schema.GroupVersionResource{Group: "traefik.io", Version: "v1alpha1", Resource: "ingressroutes"}
	middlewares    = ingressRoutes.GroupVersion().WithResource("middlewares")
	httpRoutes     = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
	policyRoutes   = schema.GroupVersionResource{Group: "policy.linkerd.io", Version: "v1beta3", Resource: "httproutes"}
	profiles       = schema.GroupVersionResource{Group: "linkerd.io", Version: "v1alpha2", Resource: "serviceprofiles"}
	certificates   = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	clusterIssuers = certificates.GroupVersion().WithResource("clusterissuers")
)

// admissionCase is an object that is put into the namespace shop of the example.
type admissionCase struct {
	name     string
	resource schema.GroupVersionResource
	kind     string
	// object is called example when it has no name.
	object string
	// refusal is what the API server answers, and empty when it takes the object.
	refusal string
}

const goodMatch = "Host(`api.shop.example.com`)"

// route is the IngressRoute of one route, whose rule is match.
func route(match string) string {
	return `{"spec": {"entryPoints": ["websecure"], "tls": {"secretName": "api"}, "routes": [{"kind": "Rule", "match": "` +
		strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(match) +
		`", "services": [{"name": "api", "port": 80}], "middlewares": [{"name": "ratelimit-api"}]}]}}`
}

// edit is text with the first old replaced, which it must hold.
func edit(text, old, new string) string {
	if !strings.Contains(text, old) {
		panic("no " + old + " in " + text)
	}
	return strings.Replace(text, old, new, 1)
}

func admissionCases() []admissionCase {
	const (
		service     = `{"spec": {"ports": [{"port": 80}], "selector": {"app": "api"}}}`
		middleware  = `{"metadata": {"name": "ratelimit-api"}, "spec": {"rateLimit": {"average": 100, "burst": 200}}}`
		certificate = `{"spec": {"secretName": "api", "dnsNames": ["api.shop.example.com", "shop.example.com"],
		  "issuerRef": {"kind": "ClusterIssuer", "name": "letsencrypt"}}}`
		tlsSecret = `{"type": "kubernetes.io/tls", "data": {"tls.crt": "", "tls.key": ""}}`
	)
	good := route(goodMatch)
	var cases []admissionCase
	add := func(resource schema.GroupVersionResource, kind, refusal, name, object string) {
		cases = append(cases, admissionCase{kind + "/" + name, resource, kind, object, refusal})
	}

	add(services, "Service", "", "no type", service)
	add(services, "Service", "", "ClusterIP", edit(service, `{"ports"`, `{"type": "ClusterIP", "ports"`))
	for name, field := range map[string]string{
		"NodePort":      `"type": "NodePort"`,
		"LoadBalancer":  `"type": "LoadBalancer"`,
		"ExternalName":  `"type": "ExternalName", "externalName": "example.net"`,
		"external IP":   `"externalIPs": ["203.0.113.9"]`,
		"external name": `"externalName": "example.net"`,
	} {
		add(services, "Service", serviceRefusal, name, edit(service, `{"ports"`, `{`+field+`, "ports"`))
	}

	for name, match := range map[string]string{
		"host":                     goodMatch,
		"host of a service":        "Host(`web.shop.example.com`)",
		"domain":                   "Host(`shop.example.com`)",
		"path":                     goodMatch + " && PathRegexp(`^/v1/[^/\\n]+(/.*)?$`)",
		"path with a quote":        goodMatch + " && PathRegexp(`^/it's \"1\"$`)",
		"operator in a path":       goodMatch + " && PathRegexp(`^/a && Host$`)",
		"method":                   goodMatch + " && Method(`GET`)",
		"path and method":          goodMatch + " && PathRegexp(`^/v1$`) && Method(`GET`)",
		"alternatives in the path": goodMatch + " && PathRegexp(`^/(a|b)$`)",
	} {
		add(ingressRoutes, "IngressRoute", "", name, route(match))
	}
	for name, match := range map[string]string{
		"or":                          goodMatch + " || Host(`shop.example.com`)",
		"or without spaces":           goodMatch + "||Host(`other.example.com`)",
		"or after the path":           goodMatch + " && PathRegexp(`^/`) || Host(`other.example.com`)",
		"or in the path":              goodMatch + " && PathRegexp(`^/a||b$`)",
		"path that closes its string": goodMatch + " && PathRegexp(`^/`) || PathRegexp(`^/`)",
		"path in quotes":              goodMatch + " && PathRegexp(\"^/\")",
		"method with another host":    goodMatch + " && Method(`GET`) || Host(`other.example.com`)",
		"method in lower case":        goodMatch + " && Method(`get`)",
		"second host":                 goodMatch + " && Host(`shop.example.com`)",
		"two hosts in one":            "Host(`api.shop.example.com`, `other.example.com`)",
		"two hosts in one string":     "Host(`api.shop.example.com,other.example.com`)",
		"foreign host":                "Host(`api.other.example.com`)",
		"base domain":                 "Host(`example.com`)",
		"host beside the base domain": "Host(`api.shop.example.com.evil.net`)",
		"host without the dot":        "Host(`apishop.example.com`)",
		"two labels":                  "Host(`a.b.shop.example.com`)",
		"no label":                    "Host(`.shop.example.com`)",
		"foreign domain":              "Host(`www.example.org`)",
		"wildcard host":               "Host(`*.shop.example.com`)",
		"any host":                    "Host(`*`)",
		"empty host":                  "Host(``)",
		"host in upper case":          "Host(`API.shop.example.com`)",
		"host with a last dot":        "Host(`api.shop.example.com.`)",
		"host in quotes":              "Host(\"api.shop.example.com\")",
		"host in single quotes":       "Host('api.shop.example.com')",
		"matcher in lower case":       "host(`api.shop.example.com`)",
		"HostRegexp":                  "HostRegexp(`^api.shop.example.com$`)",
		"no host":                     "PathRegexp(`^/`)",
		"not":                         "!" + goodMatch,
		"parentheses":                 "(" + goodMatch + ")",
		"space before":                " " + goodMatch,
		"line feed after":             goodMatch + "\n",
		"line feed in the host":       "Host(`api.shop.example.com\n`)",
		"line feed in the path":       goodMatch + " && PathRegexp(`^/\n`)",
		"two spaces":                  goodMatch + "  && Method(`GET`)",
		"comment":                     goodMatch + " /* */",
		"another matcher":             goodMatch + " && Header(`X-A`, `b`)",
		"header in the path":          goodMatch + " && PathRegexp(`^/`, `b`)",
		"second line":                 goodMatch + "\n|| Host(`other.example.com`)",
		"empty":                       "",
	} {
		add(ingressRoutes, "IngressRoute", matchRefusal, name, route(match))
	}
	add(ingressRoutes, "IngressRoute", matchRefusal, "foreign host in the second route",
		edit(good, `"routes": [`, `"routes": [{"match": "Host(`+"`other.example.com`"+`)",
		  "services": [{"name": "api", "port": 80}], "middlewares": [{"name": "ratelimit-api"}]}, `))

	add(ingressRoutes, "IngressRoute", "", "own namespace by name",
		edit(edit(good, `{"name": "api"`, `{"name": "api", "kind": "Service", "namespace": "shop"`),
			`{"name": "ratelimit-api"`, `{"name": "ratelimit-api", "namespace": "shop"`))
	const routeField, specField = `{"kind": "Rule"`, `{"spec": {`
	for _, c := range []struct{ refusal, name, old, new string }{
		{entryPointRefusal, "entry point web", `"websecure"`, `"web"`},
		{entryPointRefusal, "second entry point", `"websecure"`, `"websecure", "web"`},
		{entryPointRefusal, "no entry point", `"entryPoints": ["websecure"], `, ``},

		{routeFieldsRefusal, "priority", routeField, `{"kind": "Rule", "priority": 1000`},
		{routeFieldsRefusal, "syntax", routeField, `{"kind": "Rule", "syntax": "v2"`},
		{routeFieldsRefusal, "no access log", routeField, `{"kind": "Rule", "observability": {"accessLogs": false}`},
		{routeFieldsRefusal, "parent", specField, `{"spec": {"parentRefs": [{"name": "other", "namespace": "other"}], `},
		{routeFieldsRefusal, "class", specField, `{"spec": {"ingressClassName": "traefik", `},

		{routeTLSRefusal, "no tls", `"tls": {"secretName": "api"}, `, ``},
		{routeTLSRefusal, "no secret", `{"secretName": "api"}`, `{}`},
		{routeTLSRefusal, "tls.options", `{"secretName": "api"`, `{"secretName": "api", "options": {"name": "weak"}`},
		{routeTLSRefusal, "certResolver", `{"secretName": "api"`, `{"secretName": "api", "certResolver": "acme"`},
		{routeTLSRefusal, "tls.domains", `{"secretName": "api"`, `{"secretName": "api", "domains": [{"main": "other.example.com"}]`},
		{routeTLSRefusal, "tls.store", `{"secretName": "api"`, `{"secretName": "api", "store": {"name": "default"}`},

		{routeServiceRefusal, "no service", `"services": [{"name": "api", "port": 80}], `, ``},
		{routeServiceRefusal, "api@internal", `{"name": "api", "port": 80}`, `{"name": "api@internal", "kind": "TraefikService"}`},
		{routeServiceRefusal, "api@internal as a Service", `{"name": "api", "port": 80}`, `{"name": "api@internal"}`},
		{routeServiceRefusal, "TraefikService", `{"name": "api"`, `{"name": "api", "kind": "TraefikService"`},
		{routeServiceRefusal, "Service of another namespace", `{"name": "api"`, `{"name": "api", "namespace": "other"`},
		{routeServiceRefusal, "servers transport", `{"name": "api"`, `{"name": "api", "serversTransport": "insecure"`},
		{routeServiceRefusal, "middleware on the service", `{"name": "api"`, `{"name": "api", "middlewares": [{"name": "ratelimit-api"}]`},
		{routeServiceRefusal, "cookie for the base domain", `{"name": "api"`, `{"name": "api", "sticky": {"cookie": {"domain": "example.com"}}`},

		{routeMiddlewareRefusal, "no rate limit", `, "middlewares": [{"name": "ratelimit-api"}]`, ``},
		{routeMiddlewareRefusal, "empty rate limits", `[{"name": "ratelimit-api"}]`, `[]`},
		{routeMiddlewareRefusal, "another middleware", `{"name": "ratelimit-api"}`, `{"name": "ratelimit-api"}, {"name": "auth"}`},
		{routeMiddlewareRefusal, "Middleware of another namespace", `{"name": "ratelimit-api"`, `{"name": "ratelimit-api", "namespace": "other"`},
		{routeMiddlewareRefusal, "Middleware of another provider", `"ratelimit-api"`, `"ratelimit-api@file"`},
	} {
		add(ingressRoutes, "IngressRoute", c.refusal, c.name, edit(good, c.old, c.new))
	}

	add(middlewares, "Middleware", "", "at the maximum", middleware)
	add(middlewares, "Middleware", "", "below the maximum", edit(edit(middleware, "100", "1"), "200", "1"))
	for _, c := range []struct{ name, old, new string }{
		{"average above the maximum", "100", "101"},
		{"burst above the maximum", "200", "201"},
		{"average of zero", "100", "0"},
		{"no average", `"average": 100, `, ``},
		{"no burst", `, "burst": 200`, ``},
		{"period", `{"average"`, `{"period": "1ms", "average"`},
		{"sourceCriterion", `{"average"`, `{"sourceCriterion": {"requestHeaderName": "X-Any"}, "average"`},
		{"empty sourceCriterion", `{"average"`, `{"sourceCriterion": {}, "average"`},
		{"redis", `{"average"`, `{"redis": {"endpoints": ["example.net:6379"]}, "average"`},
		{"another name", "ratelimit-api", "api"},
		{"name of the prefix only", "ratelimit-api", "ratelimit"},
		{"forwardAuth beside the limit", `"spec": {`, `"spec": {"forwardAuth": {"address": "https://example.net"}, `},
		{"forwardAuth", `"rateLimit": {"average": 100, "burst": 200}`, `"forwardAuth": {"address": "https://example.net"}`},
		{"headers", `"rateLimit": {"average": 100, "burst": 200}`, `"headers": {"customRequestHeaders": {"X-A": "b"}}`},
		{"no kind", `"rateLimit": {"average": 100, "burst": 200}`, ``},
	} {
		add(middlewares, "Middleware", middlewareRefusal, c.name, edit(middleware, c.old, c.new))
	}

	const dnsNames = `"api.shop.example.com", "shop.example.com"`
	add(certificates, "Certificate", "", "own hosts", certificate)
	add(certificates, "Certificate", "", "group of the issuer", edit(certificate, `{"kind"`, `{"group": "cert-manager.io", "kind"`))
	add(certificates, "Certificate", "", "private key", edit(certificate, specField, `{"spec": {"privateKey": {"rotationPolicy": "Always"}, `))
	for _, c := range []struct{ refusal, name, old, new string }{
		{certificateHostRefusal, "foreign host", dnsNames, dnsNames + `, "other.example.com"`},
		{certificateHostRefusal, "wildcard", dnsNames, `"*.shop.example.com"`},
		{certificateHostRefusal, "base domain", dnsNames, `"example.com"`},
		{certificateHostRefusal, "upper case", dnsNames, `"API.shop.example.com"`},
		{certificateHostRefusal, "no host", `"dnsNames": [` + dnsNames + `],`, ``},
		{certificateRefusal, "common name", specField, `{"spec": {"commonName": "other.example.com", `},
		{certificateRefusal, "IP address", specField, `{"spec": {"ipAddresses": ["203.0.113.9"], `},
		{certificateRefusal, "authority", specField, `{"spec": {"isCA": true, `},
		{certificateRefusal, "lifetime", specField, `{"spec": {"duration": "2h", "renewBefore": "1h", `},
		{issuerRefusal, "issuer of the namespace", `"ClusterIssuer"`, `"Issuer"`},
		{issuerRefusal, "no kind of issuer", `"kind": "ClusterIssuer", `, ``},
		{issuerRefusal, "another issuer", `"letsencrypt"`, `"other"`},
		{issuerRefusal, "another group", `{"kind"`, `{"group": "example.net", "kind"`},
	} {
		add(certificates, "Certificate", c.refusal, c.name, edit(certificate, c.old, c.new))
	}

	add(secrets, "Secret", "", "no certificate", `{"data": {"PASSWORD": "YQ=="}}`)
	add(secrets, "Secret", tlsSecretRefusal, "certificate", tlsSecret)
	add(secrets, "Secret", tlsSecretRefusal, "certificate in another type", edit(tlsSecret, `"kubernetes.io/tls"`, `"Opaque"`))

	add(endpoints, "Endpoints", endpointsRefusal, "address", `{"subsets": [{"addresses": [{"ip": "10.42.0.9"}], "ports": [{"port": 80}]}]}`)
	add(endpointSlices, "EndpointSlice", endpointsRefusal, "address",
		`{"metadata": {"labels": {"kubernetes.io/service-name": "api"}}, "addressType": "IPv4", "endpoints": [{"addresses": ["10.42.0.9"]}]}`)

	const httpRoute = `{"spec": {"parentRefs": [{"group": "policy.linkerd.io", "kind": "Server", "name": "api"}]}}`
	add(httpRoutes, "HTTPRoute", "", "of a Server", httpRoute)
	add(httpRoutes, "HTTPRoute", "", "of a Server, with rules",
		edit(httpRoute, `{"spec": {`, `{"spec": {"rules": [{"matches": [{"path": {"value": "/metrics"}}]}], `))
	add(httpRoutes, "HTTPRoute", otherKindRefusal, "of a Server, with hostnames",
		edit(httpRoute, `{"spec": {`, `{"spec": {"hostnames": ["other.example.com"], `))
	add(httpRoutes, "HTTPRoute", otherKindRefusal, "of a section of a Server", edit(httpRoute, `{"group"`, `{"sectionName": "http", "group"`))
	add(httpRoutes, "HTTPRoute", otherKindRefusal, "of a Server of another namespace", edit(httpRoute, `{"group"`, `{"namespace": "other", "group"`))
	add(httpRoutes, "HTTPRoute", otherKindRefusal, "of a Gateway", `{"spec": {"parentRefs": [{"name": "edge"}]}}`)
	add(httpRoutes, "HTTPRoute", otherKindRefusal, "without a parent", `{"spec": {}}`)
	add(policyRoutes, "HTTPRoute", "", "of Linkerd, of a Server", httpRoute)
	add(policyRoutes, "HTTPRoute", otherKindRefusal, "of Linkerd, of a Service",
		`{"spec": {"parentRefs": [{"group": "core", "kind": "Service", "name": "api", "port": 80}]}}`)
	add(profiles, "ServiceProfile", otherKindRefusal, "with dstOverrides",
		`{"metadata": {"name": "api.shop.svc.cluster.local"},
		  "spec": {"dstOverrides": [{"authority": "api.other.svc.cluster.local:80", "weight": 1}]}}`)
	traefik := func(resource string) schema.GroupVersionResource {
		return ingressRoutes.GroupVersion().WithResource(resource)
	}
	for _, c := range []struct {
		resource     schema.GroupVersionResource
		kind, object string
	}{
		{ingresses, "Ingress", `{"spec": {"rules": [{"host": "api.shop.example.com"}]}}`},
		{traefik("ingressroutetcps"), "IngressRouteTCP", "{\"spec\": {\"routes\": [{\"match\": \"HostSNI(`*`)\"}]}}"},
		{traefik("ingressrouteudps"), "IngressRouteUDP", `{"spec": {"routes": []}}`},
		{traefik("middlewaretcps"), "MiddlewareTCP", `{"spec": {}}`},
		{traefik("serverstransports"), "ServersTransport", `{"spec": {"insecureSkipVerify": true}}`},
		{traefik("serverstransporttcps"), "ServersTransportTCP", `{"spec": {}}`},
		{traefik("tlsoptions"), "TLSOption", `{"metadata": {"name": "default"}, "spec": {"minVersion": "VersionTLS10"}}`},
		{traefik("tlsstores"), "TLSStore", `{"metadata": {"name": "default"}, "spec": {"defaultCertificate": {"secretName": "api"}}}`},
		{traefik("traefikservices"), "TraefikService", `{"spec": {"weighted": {"services": [{"name": "api@internal", "kind": "TraefikService"}]}}}`},
		{httpRoutes.GroupVersion().WithResource("gateways"), "Gateway",
			`{"spec": {"gatewayClassName": "traefik", "listeners": [{"name": "web", "port": 80, "protocol": "HTTP"}]}}`},
		{certificates.GroupVersion().WithResource("issuers"), "Issuer", `{"spec": {"selfSigned": {}}}`},
		{certificates.GroupVersion().WithResource("certificaterequests"), "CertificateRequest",
			`{"spec": {"request": "YQ==", "issuerRef": {"kind": "ClusterIssuer", "name": "letsencrypt"}}}`},
		{schema.GroupVersionResource{Group: "acme.cert-manager.io", Version: "v1", Resource: "orders"}, "Order",
			`{"spec": {"request": "YQ==", "dnsNames": ["other.example.com"], "issuerRef": {"kind": "ClusterIssuer", "name": "letsencrypt"}}}`},
	} {
		add(c.resource, c.kind, otherKindRefusal, "any", c.object)
	}
	return cases
}

// read is the object of c, for the namespace shop.
func (c admissionCase) read(t *testing.T) *unstructured.Unstructured {
	o := decode(t, c.object)
	o.SetAPIVersion(c.resource.GroupVersion().String())
	o.SetKind(c.kind)
	o.SetNamespace("shop")
	if o.GetName() == "" {
		o.SetName("example")
	}
	return o
}

func TestDeclaredNamespaceAdmission(t *testing.T) {
	config := k3stest.Config(t)
	client := k3stest.Client(t, config)
	applyExample(t, client)
	dryRun := metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}

	for _, c := range admissionCases() {
		t.Run(c.name, func(t *testing.T) {
			o := c.read(t)
			// The API server enforces a new policy, and counts a new quota, only
			// after a moment.
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				_, err := client.Resource(c.resource).Namespace("shop").Create(t.Context(), o.DeepCopy(), dryRun)
				if c.refusal == "" {
					assert.NoError(collect, err)
				} else {
					assert.ErrorContains(collect, err, c.refusal)
				}
			}, 30*time.Second, 200*time.Millisecond)
		})
	}

	t.Run("update", func(t *testing.T) {
		o := admissionCase{resource: middlewares, kind: "Middleware",
			object: `{"metadata": {"name": "ratelimit-update"}, "spec": {"rateLimit": {"average": 1, "burst": 1}}}`}.read(t)
		created, err := client.Resource(middlewares).Namespace("shop").Create(t.Context(), o, metav1.CreateOptions{})
		require.NoError(t, err)
		require.NoError(t, unstructured.SetNestedField(created.Object, int64(101), "spec", "rateLimit", "average"))

		_, err = client.Resource(middlewares).Namespace("shop").Update(t.Context(), created, metav1.UpdateOptions{})

		assert.ErrorContains(t, err, middlewareRefusal)
	})

	t.Run("cert-manager", func(t *testing.T) {
		as := rest.CopyConfig(config)
		as.Impersonate = rest.ImpersonationConfig{
			UserName: "system:serviceaccount:cert-manager:cert-manager",
			Groups:   []string{"system:serviceaccounts", "system:serviceaccounts:cert-manager", "system:authenticated"},
		}
		certManager := k3stest.Client(t, as)
		secret := admissionCase{resource: secrets, kind: "Secret",
			object: `{"type": "kubernetes.io/tls", "data": {"tls.crt": "", "tls.key": ""}}`}.read(t)
		solver := admissionCase{resource: ingresses, kind: "Ingress",
			object: `{"spec": {"rules": [{"host": "api.shop.example.com"}]}}`}.read(t)

		created, err := certManager.Resource(secrets).Namespace("shop").Create(t.Context(), secret, metav1.CreateOptions{})
		require.NoError(t, err)
		_, err = certManager.Resource(ingresses).Namespace("shop").Create(t.Context(), solver, dryRun)
		require.NoError(t, err)

		// Others may write such a Secret as long as its certificate stays.
		created.SetAnnotations(map[string]string{"note": "a"})
		created, err = client.Resource(secrets).Namespace("shop").Update(t.Context(), created, metav1.UpdateOptions{})
		require.NoError(t, err)
		require.NoError(t, unstructured.SetNestedField(created.Object, "YQ==", "data", "tls.crt"))
		_, err = client.Resource(secrets).Namespace("shop").Update(t.Context(), created, metav1.UpdateOptions{})
		assert.ErrorContains(t, err, tlsSecretRefusal)
	})

	t.Run("Kubernetes writes endpoints", func(t *testing.T) {
		o := admissionCase{resource: services, kind: "Service",
			object: `{"metadata": {"name": "sliced"}, "spec": {"ports": [{"port": 80}], "selector": {"app": "none"}}}`}.read(t)
		_, err := client.Resource(services).Namespace("shop").Create(t.Context(), o, metav1.CreateOptions{})
		require.NoError(t, err)
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			list, err := client.Resource(endpointSlices).Namespace("shop").List(t.Context(),
				metav1.ListOptions{LabelSelector: "kubernetes.io/service-name=sliced"})
			require.NoError(c, err)
			assert.NotEmpty(c, list.Items)
		}, time.Minute, 200*time.Millisecond)
	})

	// The cluster's own issuer is in no namespace, and not for the policies.
	t.Run("ClusterIssuer", func(t *testing.T) {
		o := admissionCase{resource: clusterIssuers, kind: "ClusterIssuer", object: `{"spec": {"selfSigned": {}}}`}.read(t)
		o.SetNamespace("")
		_, err := client.Resource(clusterIssuers).Create(t.Context(), o, dryRun)
		assert.NoError(t, err)
	})
}
