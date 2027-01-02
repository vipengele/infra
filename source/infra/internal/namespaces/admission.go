package namespaces

import (
	"strings"

	"go.vipengele.org/infra/v6/internal/kube"
)

// check is one rule of an admission policy, and what its refusal says.
type check struct{ expression, message string }

// policy is a ValidatingAdmissionPolicy for the declared namespaces.
type policy struct {
	name string
	// rules select what the policy checks, and except what it leaves out of them.
	rules, except []any
	// condition, when it is set, is an expression, and the policy checks only the
	// requests for which it is true.
	condition string
	variables []any
	checks    []check
}

// rule selects resources of an API group, in every version of it. Without its
// scope, the policy would also check the cluster-wide objects of the group: a
// namespace selector does not leave those out.
func rule(group string, resources ...string) map[string]any {
	var names []any
	for _, r := range resources {
		names = append(names, r)
	}
	return map[string]any{
		"apiGroups":   []any{group},
		"apiVersions": []any{"*"},
		"operations":  []any{"CREATE", "UPDATE"},
		"resources":   names,
		"scope":       "Namespaced",
	}
}

// objects is the policy and the binding that enforces it. A check that cannot be
// evaluated refuses the request.
func (p policy) objects(manifestID string) []kube.Object {
	match := map[string]any{
		"namespaceSelector": map[string]any{"matchLabels": map[string]any{labelDeclared: "true"}},
		"resourceRules":     p.rules,
	}
	if p.except != nil {
		match["excludeResourceRules"] = p.except
	}
	var validations []any
	for _, c := range p.checks {
		validations = append(validations, map[string]any{"expression": c.expression, "message": c.message})
	}
	spec := map[string]any{
		"failurePolicy":    "Fail",
		"matchConstraints": match,
		"validations":      validations,
	}
	if p.condition != "" {
		spec["matchConditions"] = []any{map[string]any{"name": "checked-callers", "expression": p.condition}}
	}
	if p.variables != nil {
		spec["variables"] = p.variables
	}
	o := object(policyKind, p.name, manifestID)
	o.Object["spec"] = spec

	binding := object(bindingKind, p.name, manifestID)
	binding.Object["spec"] = map[string]any{
		"policyName":        p.name,
		"validationActions": []any{"Deny"},
	}
	return []kube.Object{o, binding}
}

// clusterIssuer is the name of the ClusterIssuer that every certificate of a
// declared namespace comes from.
const clusterIssuer = "letsencrypt"

// Patterns, in the syntax CEL and Go share. None holds a single quote, since an
// expression has each in a raw string.
const (
	labelPattern     = "^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$"
	rateLimitPattern = "^ratelimit-[-a-z0-9]*[a-z0-9]$"
	// matchPattern is the one form of a route's rule. Traefik reads a rule as a Go
	// expression, in which nothing but a backtick ends a string that a backtick
	// starts. So an argument without one cannot add a matcher or an operator.
	matchPattern = "^Host\\(`[-a-z0-9.]+`\\)( && PathRegexp\\(`[ -_a-~]+`\\))?( && Method\\(`[A-Z]+`\\))?$"
)

// Who the policies do not check. The controllers of Kubernetes update objects
// that are being removed, and a refusal would leave those there for good.
const (
	notKubernetes  = "!request.userInfo.username.startsWith('system:serviceaccount:kube-system:')"
	notCertManager = "request.userInfo.username != 'system:serviceaccount:cert-manager:cert-manager'"
)

// ownHost is an expression that is true when h is a host of the namespace: one of
// its domains, or a single label under <namespace>.<base domain>. It reads the
// variables of hostVariables.
const ownHost = `(h in variables.domains || h.endsWith(variables.suffix) &&
  h.substring(0, size(h) - size(variables.suffix)).matches(r'` + labelPattern + `'))`

// hostVariables are what ownHost reads. A base domain holds no quote.
func hostVariables(baseDomain string) []any {
	return []any{
		map[string]any{"name": "domains", "expression": "namespaceObject.metadata.annotations['" + annotationDomains + "'].split(',')"},
		map[string]any{"name": "suffix", "expression": "'.' + namespaceObject.metadata.name + '." + baseDomain + "'"},
	}
}

// onlyFields is an expression that is true when the object at path has no other
// field than names. It covers fields that a later version of the API adds.
func onlyFields(path string, names ...string) string {
	return "dyn(" + path + ").all(k, k in ['" + strings.Join(names, "', '") + "'])"
}

// What the admission policies refuse, for the one who reads the refusal.
const (
	serviceRefusal         = "a Service in this namespace must be of type ClusterIP, without externalIPs and externalName"
	routeFieldsRefusal     = "an IngressRoute in this namespace may only set entryPoints, tls and routes, and a route only match, kind, services and middlewares"
	entryPointRefusal      = "an IngressRoute in this namespace must name the entry point websecure and no other"
	routeTLSRefusal        = "the tls of an IngressRoute in this namespace must set secretName and nothing else"
	matchRefusal           = "the match of a route must be Host(`<host>`), then optionally && PathRegexp(`<regexp>`), then optionally && Method(`<METHOD>`), with a host of this namespace and without ||"
	routeServiceRefusal    = "a route may only send to Services of its own namespace, each set by name and port"
	routeMiddlewareRefusal = "a route needs a rate limit, and may only name ratelimit-* Middlewares of its own namespace"
	middlewareRefusal      = "a Middleware in this namespace must be called ratelimit-* and may only set rateLimit.average, above 0, and rateLimit.burst, neither above the namespace's maximum"
	certificateRefusal     = "a Certificate in this namespace may only set secretName, dnsNames, issuerRef and privateKey"
	certificateHostRefusal = "a Certificate may only name hosts of its own namespace"
	issuerRefusal          = "a Certificate in this namespace must come from the ClusterIssuer " + clusterIssuer
	tlsSecretRefusal       = "only cert-manager may write a certificate into a Secret of this namespace"
	endpointsRefusal       = "only Kubernetes may write the endpoints of a Service in this namespace"
	otherKindRefusal       = "this kind could claim a host or change the proxy, so this namespace may not hold it"
)

// admissionObjects are the policies that keep what is put into a declared
// namespace to the namespace's own hosts, Services and rate limits. baseDomain is
// the cluster's. A policy checks only what is written while it is enforced.
func admissionObjects(baseDomain, manifestID string) []kube.Object {
	maximum := func(annotation string) string {
		return "int(namespaceObject.metadata.annotations['" + annotation + "'])"
	}
	policies := []policy{
		{
			name:      "vpg-infra-services",
			rules:     []any{rule("", "services")},
			condition: notKubernetes,
			checks: []check{{
				`object.spec.type == 'ClusterIP' &&
  (!has(object.spec.externalIPs) || size(object.spec.externalIPs) == 0) &&
  (!has(object.spec.externalName) || object.spec.externalName == '')`,
				serviceRefusal,
			}},
		},
		{
			name:      "vpg-infra-ingressroutes",
			rules:     []any{rule("traefik.io", "ingressroutes")},
			condition: notKubernetes,
			variables: hostVariables(baseDomain),
			checks: []check{
				{
					onlyFields("object.spec", "entryPoints", "routes", "tls") + " &&\n  object.spec.routes.all(route, " +
						onlyFields("route", "match", "kind", "services", "middlewares") + ")",
					routeFieldsRefusal,
				},
				// Without an entry point, a route is on every one of them.
				{"has(object.spec.entryPoints) && object.spec.entryPoints == ['websecure']", entryPointRefusal},
				{
					"has(object.spec.tls) && has(object.spec.tls.secretName) && object.spec.tls.secretName != '' &&\n  " +
						onlyFields("object.spec.tls", "secretName"),
					routeTLSRefusal,
				},
				{
					"object.spec.routes.all(route, route.match.matches(r'" + matchPattern + "') && !route.match.contains('||') &&\n" +
						"  [route.match.split('`')[1]].all(h, " + ownHost + "))",
					matchRefusal,
				},
				// A name with an @, such as api@internal, is not one of the namespace.
				{
					`object.spec.routes.all(route, has(route.services) && route.services.all(s, dyn(s).all(k, v,
  k == 'name' ? v.matches(r'` + labelPattern + `') :
  k == 'kind' ? v == 'Service' :
  k == 'namespace' ? v == request.namespace :
  k == 'port')))`,
					routeServiceRefusal,
				},
				// Traefik drops a route whose Middleware does not exist.
				{
					`object.spec.routes.all(route, has(route.middlewares) && size(route.middlewares) > 0 &&
  route.middlewares.all(m, dyn(m).all(k, v,
    k == 'name' ? v.matches(r'` + rateLimitPattern + `') :
    k == 'namespace' && v == request.namespace)))`,
					routeMiddlewareRefusal,
				},
			},
		},
		{
			name:      "vpg-infra-middlewares",
			rules:     []any{rule("traefik.io", "middlewares")},
			condition: notKubernetes,
			checks: []check{{
				"object.metadata.name.matches(r'" + rateLimitPattern + "') &&\n  " +
					onlyFields("object.spec", "rateLimit") + " && has(object.spec.rateLimit) &&\n  " +
					onlyFields("object.spec.rateLimit", "average", "burst") + " &&\n" +
					"  has(object.spec.rateLimit.average) && object.spec.rateLimit.average > 0 &&\n" +
					"  object.spec.rateLimit.average <= " + maximum(annotationMaxRequests) + " &&\n" +
					"  has(object.spec.rateLimit.burst) && object.spec.rateLimit.burst <= " + maximum(annotationMaxBurst),
				middlewareRefusal,
			}},
		},
		{
			name:      "vpg-infra-certificates",
			rules:     []any{rule("cert-manager.io", "certificates")},
			condition: notKubernetes,
			variables: hostVariables(baseDomain),
			checks: []check{
				// The lifetime is left out: short ones would use up the limit that
				// Let's Encrypt sets for the whole base domain.
				{onlyFields("object.spec", "secretName", "dnsNames", "issuerRef", "privateKey"), certificateRefusal},
				{
					// An empty list of domains reads as one empty name.
					"has(object.spec.dnsNames) && size(object.spec.dnsNames) > 0 &&\n  object.spec.dnsNames.all(h, h != '' && " + ownHost + ")",
					certificateHostRefusal,
				},
				{
					// Without a kind, the issuer is one of the namespace.
					`has(object.spec.issuerRef.kind) && dyn(object.spec.issuerRef).all(k, v,
  k == 'name' ? v == '` + clusterIssuer + `' :
  k == 'kind' ? v == 'ClusterIssuer' :
  k == 'group' && v == 'cert-manager.io')`,
					issuerRefusal,
				},
			},
		},
		{
			// Traefik picks a certificate by the names in it, from those of every
			// namespace. One made by hand for the host of another namespace would be
			// served there, and CEL cannot read its names.
			name:      "vpg-infra-tls-secrets",
			rules:     []any{rule("", "secrets")},
			condition: notKubernetes + " && " + notCertManager,
			checks: []check{{
				`!has(object.data) || !('tls.crt' in object.data) ||
  request.operation == 'UPDATE' && has(oldObject.data) && 'tls.crt' in oldObject.data &&
  oldObject.data['tls.crt'] == object.data['tls.crt']`,
				tlsSecretRefusal,
			}},
		},
		{
			// Traefik sends to any address these hold, and every declared namespace
			// lets Traefik in, so they would reach the pods of another one.
			name:      "vpg-infra-endpoints",
			rules:     []any{rule("", "endpoints"), rule("discovery.k8s.io", "endpointslices")},
			condition: notKubernetes,
			checks:    []check{{"false", endpointsRefusal}},
		},
		{
			// Whole API groups, so that a kind they gain is refused too. cert-manager
			// makes requests, orders and challenges from a Certificate, and the
			// Ingress or HTTPRoute that answers a challenge.
			name: "vpg-infra-other-kinds",
			rules: []any{
				rule("traefik.io", "*"),
				rule("traefik.containo.us", "*"),
				rule("hub.traefik.io", "*"),
				rule("networking.k8s.io", "ingresses"),
				rule("gateway.networking.k8s.io", "*"),
				rule("gateway.networking.x-k8s.io", "*"),
				// A ServiceProfile with dstOverrides, or an HTTPRoute of a Service,
				// sends the traffic of a Service to one of another namespace.
				rule("linkerd.io", "*"),
				rule("policy.linkerd.io", "httproutes"),
				// The certificate of a request is in its status.
				rule("cert-manager.io", "*/*"),
				rule("acme.cert-manager.io", "*/*"),
			},
			except: []any{
				rule("traefik.io", "ingressroutes", "middlewares"),
				rule("cert-manager.io", "certificates", "certificates/*"),
			},
			condition: notKubernetes + " && " + notCertManager,
			checks: []check{{
				// Linkerd reads the paths of a service from an HTTPRoute of its Server.
				// A parent without a group or a kind is a Gateway.
				"request.resource.resource == 'httproutes' && " + onlyFields("object.spec", "parentRefs", "rules") + ` &&
  has(object.spec.parentRefs) && object.spec.parentRefs.all(p, has(p.group) && has(p.kind) && dyn(p).all(k, v,
    k == 'group' ? v == 'policy.linkerd.io' :
    k == 'kind' ? v == 'Server' :
    k == 'namespace' ? v == request.namespace :
    k == 'name'))`,
				otherKindRefusal,
			}},
		},
	}

	var objects []kube.Object
	for _, p := range policies {
		objects = append(objects, p.objects(manifestID)...)
	}
	return objects
}
