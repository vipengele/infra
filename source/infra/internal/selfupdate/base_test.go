package selfupdate_test

import (
	"context"
	"testing"

	"go.vipengele.org/infra/v6/internal/selfupdate"
)

// The release lookup is unauthenticated on purpose: a GH_TOKEN in the
// environment must never reach the update check.
func TestBaseLooksUpReleasesWithoutAToken(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_should-not-be-used")
	t.Setenv("GITHUB_TOKEN", "ghp_should-not-be-used")
	cfg := selfupdate.Base("7.0.0")
	tok, err := cfg.Token(context.Background())
	if err != nil || tok != "" {
		t.Fatalf("Token = (%q, %v), want an empty token and no error", tok, err)
	}
}
