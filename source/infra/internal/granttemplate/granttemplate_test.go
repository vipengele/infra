package granttemplate

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTemplateValid(t *testing.T) {
	tests := []struct {
		name       string
		in         string
		fields     []string
		hasLiteral bool
	}{
		{"single value", "{USER}", []string{"USER"}, false},
		{"single file standalone", "{CERT}", []string{"CERT"}, false},
		{"composed connection string", "{USER}:{PASSWORD}@{HOST}:{PORT}/{DBNAME}", []string{"USER", "PASSWORD", "HOST", "PORT", "DBNAME"}, true},
		{"pure literal", "static-value", nil, true},
		{"empty", "", nil, false},
		{"leading literal then field", "prefix-{USER}", []string{"USER"}, true},
		{"repeated field", "{USER}-{USER}", []string{"USER", "USER"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tpl, err := ParseTemplate(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.fields, tpl.Fields())
			assert.Equal(t, tc.hasLiteral, tpl.HasLiteral())
		})
	}
}

func TestParseTemplateErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"unbalanced open", "{USER"},
		{"unbalanced close", "USER}"},
		{"empty placeholder", "{}"},
		{"bad name leading digit", "{1USER}"},
		{"bad name with dash", "{US-ER}"},
		{"stray close after field", "{USER}}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseTemplate(tc.in)
			assert.Error(t, err)
		})
	}
}

// Every segment is exactly one of literal text or a field, so a placeholder with
// no text around it yields no empty literal beside it.
func TestParseTemplateHasNoEmptySegments(t *testing.T) {
	tpl, err := ParseTemplate("{USER}{HOST}")
	require.NoError(t, err)
	assert.Equal(t, []segment{{field: "USER"}, {field: "HOST"}}, tpl.segments)
}

// An empty placeholder is closed, so it is reported as invalid rather than as an
// unbalanced brace.
func TestParseTemplateNamesAnEmptyPlaceholder(t *testing.T) {
	_, err := ParseTemplate("{}")
	require.ErrorContains(t, err, "invalid placeholder {}")
}

func TestInterpolate(t *testing.T) {
	tpl, err := ParseTemplate("{USER}:{PASSWORD}@{HOST}:{PORT}/{DBNAME}")
	require.NoError(t, err)
	got, err := tpl.Interpolate(map[string]string{
		"USER": "svc", "PASSWORD": "pw", "HOST": "db.example.com", "PORT": "5432", "DBNAME": "app",
	})
	require.NoError(t, err)
	assert.Equal(t, "svc:pw@db.example.com:5432/app", got)

	// Repeated placeholders are each substituted; literal text is preserved.
	tpl, err = ParseTemplate("user={USER};u2={USER}")
	require.NoError(t, err)
	got, err = tpl.Interpolate(map[string]string{"USER": "svc"})
	require.NoError(t, err)
	assert.Equal(t, "user=svc;u2=svc", got)

	// A missing value is an error.
	tpl, err = ParseTemplate("{USER}")
	require.NoError(t, err)
	got, err = tpl.Interpolate(map[string]string{})
	assert.Error(t, err)
	assert.Empty(t, got)
}
