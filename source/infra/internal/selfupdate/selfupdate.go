// Package selfupdate builds the go.vipengele.org/update Config vipengele-infra
// updates itself with: the identity the releases are read under, the key they
// are verified against and the names of the assets .goreleaser.yml publishes.
// The install script is rendered from the same Config, so the installer and
// "vipengele-infra update" trust the same key and name the same assets.
package selfupdate

import (
	"context"
	_ "embed"
	"strings"

	"go.vipengele.org/cli/spec"
	"go.vipengele.org/cli/spec/paths"
	"go.vipengele.org/update"
	"golang.org/x/mod/semver"
)

// publicKey is the minisign public key every release's checksums.txt is signed
// with. It is the only key "vipengele-infra update" and install.sh trust: a
// release signed with any other key is refused. toleo-ship.yml verifies each
// signature against this file before it uploads it.
//
//go:embed minisign.pub
var publicKey string

// PathsLayout is the directory layout of every directory vipengele-infra
// resolves. XDG on every operating system keeps the configuration at
// $XDG_CONFIG_HOME/vipengele-infra, or ~/.config/vipengele-infra, and the
// update state at $XDG_STATE_HOME/vipengele-infra, or
// ~/.local/state/vipengele-infra, on macOS as well as on Linux.
const PathsLayout = paths.LayoutXDG

// AssetTemplate names the release asset selected on each platform: the raw
// binary, vipengele-infra_<version>_<os>_<arch>. It is the name the
// vipengele-infra-agent download scheme in the Pulumi program follows too.
const AssetTemplate = "{name}_{version}_{os}_{arch}"

// ChecksumsAsset names the checksums file of a release. Its signature is
// checksums.txt.minisig.
const ChecksumsAsset = "checksums.txt"

// Identity is vipengele-infra's identity as the vipengele libraries know it.
// Its EnvPrefix names the VIPENGELE_INFRA_* variables: VIPENGELE_INFRA_HOME,
// VIPENGELE_INFRA_NO_COLOR, VIPENGELE_INFRA_VERSION and the per-key
// configuration overrides. Owner and Repo name the GitHub repository releases
// are read from.
func Identity() spec.Identity {
	return spec.Identity{
		Name:      "vipengele-infra",
		Owner:     "vipengele",
		Repo:      "infra",
		EnvPrefix: "VIPENGELE_INFRA",
		DirName:   "vipengele-infra",
	}
}

// Version returns the stamped version as the vipengele libraries expect it:
// with a leading v when the stamp is a semantic version without one, so that
// "1.2.3" is the release "v1.2.3". Anything else, "dev" included, is returned
// unchanged. Without the v a release binary counts as a development build and
// never checks for or installs an update.
func Version(stamped string) string {
	if !strings.HasPrefix(stamped, "v") && semver.IsValid("v"+stamped) {
		return "v" + stamped
	}
	return stamped
}

// Base returns the update Config of the binary stamped with version. The
// release lookup is unauthenticated: Token returns "", so a GH_TOKEN in the
// environment, which deployments scope per repository, never reaches the
// update check, and a bad one cannot become a recorded failed attempt.
func Base(version string) update.Config {
	return update.Config{
		Identity:       Identity(),
		Version:        Version(version),
		TrustedKeys:    []string{publicKey},
		PathsLayout:    PathsLayout,
		AssetTemplate:  AssetTemplate,
		ChecksumsAsset: ChecksumsAsset,
		Token:          func(context.Context) (string, error) { return "", nil },
	}
}
