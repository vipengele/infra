package namespaces

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"go.vipengele.org/infra/v6/internal/kube"
)

// A policy that no binding names is never enforced, and one that fails open
// enforces nothing when an expression cannot be evaluated.
func TestAdmissionPoliciesAreEnforced(t *testing.T) {
	policies := map[string]kube.Object{}
	bound := map[string]bool{}
	for _, o := range render(t, cloud()) {
		switch o.GroupVersionKind() {
		case policyKind:
			policies[o.GetName()] = o
		case bindingKind:
			name, _, _ := unstructured.NestedString(o.Object, "spec", "policyName")
			actions, _, _ := unstructured.NestedSlice(o.Object, "spec", "validationActions")
			assert.Equal(t, []any{"Deny"}, actions, o.GetName())
			bound[name] = true
		}
	}

	require.Len(t, policies, 8)
	for name, o := range policies {
		assert.True(t, bound[name], name)
		failure, _, _ := unstructured.NestedString(o.Object, "spec", "failurePolicy")
		assert.Equal(t, "Fail", failure, name)
		selected, _, _ := unstructured.NestedStringMap(o.Object, "spec", "matchConstraints", "namespaceSelector", "matchLabels")
		assert.Equal(t, map[string]string{labelDeclared: "true"}, selected, name)
		rules, _, _ := unstructured.NestedSlice(o.Object, "spec", "matchConstraints", "resourceRules")
		require.NotEmpty(t, rules, name)
		for _, r := range rules {
			assert.Equal(t, "Namespaced", r.(map[string]any)["scope"], name)
		}
		// The API server refuses an empty expression, and a policy that loses its
		// exceptions or its condition refuses what it is meant to leave alone.
		_, excepts, _ := unstructured.NestedFieldNoCopy(o.Object, "spec", "matchConstraints", "excludeResourceRules")
		assert.Equal(t, name == "vpg-infra-other-kinds", excepts, name)
		_, conditional, _ := unstructured.NestedFieldNoCopy(o.Object, "spec", "matchConditions")
		assert.Equal(t, name != priorityClassPolicy, conditional, name)
	}
}

func TestAdmissionReadsBaseDomain(t *testing.T) {
	set := cloud()
	set.Clusters[0].BaseDomain = "example.com"
	objects := render(t, set)

	for _, name := range []string{"vpg-infra-ingressroutes", "vpg-infra-certificates"} {
		variables, _, err := unstructured.NestedSlice(objects["ValidatingAdmissionPolicy//"+name].Object, "spec", "variables")
		require.NoError(t, err)
		assert.Contains(t, variables, map[string]any{
			"name": "suffix", "expression": "'.' + namespaceObject.metadata.name + '.example.com'",
		}, name)
	}
}

// CEL evaluates a pattern with the regexp package of Go.
func TestMatchPattern(t *testing.T) {
	pattern := regexp.MustCompile(matchPattern)
	const host = "Host(`api.shop.example.com`)"
	for _, match := range []string{
		host,
		host + " && PathRegexp(`^/v1/[^/\\n]+(/.*)?$`)",
		host + " && Method(`GET`)",
		host + " && PathRegexp(`^/v1$`) && Method(`GET`)",
	} {
		require.True(t, pattern.MatchString(match), match)
		// The policy reads the host from between the first two backticks.
		assert.Equal(t, "api.shop.example.com", strings.Split(match, "`")[1])
	}
	for _, match := range []string{
		"", " " + host, host + "\n", "!" + host, "(" + host + ")", "Host(``)", "Host(`*`)", "Host(`A.example.com`)",
		"Host(\"api.shop.example.com\")", "Host(`a`, `b`)", "HostRegexp(`a`)",
		host + " || " + host,
		host + " && " + host,
		host + " && PathRegexp(`^/`) || " + host,
		host + " && PathRegexp(`^/`) && PathRegexp(`^/`)",
		host + " && PathRegexp(\"^/\")",
		host + " && PathRegexp(`\n`)",
		host + " && Method(`GET`) && PathRegexp(`^/`)",
		host + " && Method(`GET`) || " + host,
		host + " && Method(`get`)",
		host + " // ",
	} {
		assert.False(t, pattern.MatchString(match), match)
	}
}

func TestNamePatterns(t *testing.T) {
	for pattern, names := range map[string]struct{ good, bad []string }{
		labelPattern:     {[]string{"a", "api", "web-2"}, []string{"", "-a", "a-", "a.b", "A", "api@internal", "api\n", "*"}},
		rateLimitPattern: {[]string{"ratelimit-a", "ratelimit-api-1"}, []string{"ratelimit", "ratelimit-", "auth", "ratelimit-a@file", "a-ratelimit-b"}},
	} {
		for _, name := range names.good {
			assert.Regexp(t, pattern, name)
		}
		for _, name := range names.bad {
			assert.NotRegexp(t, pattern, name)
		}
	}
}
