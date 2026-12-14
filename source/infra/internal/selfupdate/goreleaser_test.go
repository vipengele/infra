package selfupdate_test

import (
	"os"
	"strings"
	"testing"
	"text/template"

	"go.vipengele.org/infra/v6/internal/selfupdate"
	"go.vipengele.org/update"
	"gopkg.in/yaml.v3"
)

// The paths of the files that name the release assets, relative to this
// package: <root>/source/infra/internal/selfupdate.
const (
	goreleaserPath   = "../../.goreleaser.yml"
	shipWorkflowPath = "../../../../.github/workflows/toleo-ship.yml"
)

// goreleaserConfig is the part of .goreleaser.yml that names the release
// assets "vipengele-infra update" looks for.
type goreleaserConfig struct {
	ProjectName string `yaml:"project_name"`
	Builds      []struct {
		ID     string   `yaml:"id"`
		Binary string   `yaml:"binary"`
		GOOS   []string `yaml:"goos"`
		GOARCH []string `yaml:"goarch"`
		Ignore []struct {
			GOOS   string `yaml:"goos"`
			GOARCH string `yaml:"goarch"`
		} `yaml:"ignore"`
	} `yaml:"builds"`
	Archives []struct {
		ID           string   `yaml:"id"`
		IDs          []string `yaml:"ids"`
		Formats      []string `yaml:"formats"`
		NameTemplate string   `yaml:"name_template"`
	} `yaml:"archives"`
	Checksum struct {
		NameTemplate string `yaml:"name_template"`
	} `yaml:"checksum"`
}

// renderGoReleaser renders a GoReleaser name template for one platform. Both
// GoReleaser and this test use Go's text/template, so the whitespace trimming
// of ">-" folded scalars and "{{-" is the same.
func renderGoReleaser(t *testing.T, tmpl, binary, goos, goarch string) string {
	t.Helper()
	tp, err := template.New("name").Option("missingkey=error").Parse(strings.TrimSpace(tmpl))
	if err != nil {
		t.Fatalf("parsing %q: %v", tmpl, err)
	}
	var b strings.Builder
	data := map[string]string{"ProjectName": "vipengele-infra", "Binary": binary, "Os": goos, "Arch": goarch, "Version": "7.0.0", "Tag": "v7.0.0"}
	if err := tp.Execute(&b, data); err != nil {
		t.Fatalf("rendering %q: %v", tmpl, err)
	}
	return b.String()
}

// The raw binary of every platform the CLI is built for and the checksums
// file GoReleaser builds, and the signature toleo-ship.yml uploads beside them,
// are the assets selfupdate.Base selects on each platform. A name that drifts
// on either side leaves every installed CLI unable to find its update.
func TestGoReleaserAssetsAreTheOnesBaseSelects(t *testing.T) {
	raw, err := os.ReadFile(goreleaserPath)
	if err != nil {
		t.Fatal(err)
	}
	var gr goreleaserConfig
	if err := yaml.Unmarshal(raw, &gr); err != nil {
		t.Fatalf(".goreleaser.yml: %v", err)
	}

	checksums := renderGoReleaser(t, gr.Checksum.NameTemplate, "", "", "")
	signature := checksums + ".minisig"
	ship, err := os.ReadFile(shipWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ship), signature) {
		t.Errorf("toleo-ship.yml does not produce %s, the signature the update looks for", signature)
	}

	var cli struct {
		binary string
		goos   []string
		goarch []string
		ignore map[[2]string]bool
	}
	for _, b := range gr.Builds {
		if b.ID != "vipengele-infra" {
			continue
		}
		cli.binary, cli.goos, cli.goarch = b.Binary, b.GOOS, b.GOARCH
		cli.ignore = map[[2]string]bool{}
		for _, ig := range b.Ignore {
			cli.ignore[[2]string{ig.GOOS, ig.GOARCH}] = true
		}
	}
	if cli.binary != "vipengele-infra" {
		t.Fatalf("no build with the id and binary vipengele-infra in %s", goreleaserPath)
	}

	var rawArchive string
	for _, a := range gr.Archives {
		if len(a.Formats) == 1 && a.Formats[0] == "binary" {
			rawArchive = a.NameTemplate
		}
	}
	if rawArchive == "" {
		t.Fatal("no archive in the binary format: the update selects the raw binary")
	}

	names := map[[2]string]string{}
	rel := update.Release{Tag: "v7.0.0"}
	for _, goos := range cli.goos {
		for _, goarch := range cli.goarch {
			if cli.ignore[[2]string{goos, goarch}] {
				continue
			}
			name := renderGoReleaser(t, rawArchive, cli.binary, goos, goarch)
			names[[2]string{goos, goarch}] = name
			rel.Assets = append(rel.Assets, update.Asset{Name: name, URL: "https://example.invalid/" + name})
		}
	}
	rel.Assets = append(rel.Assets,
		update.Asset{Name: checksums, URL: "https://example.invalid/" + checksums},
		update.Asset{Name: signature, URL: "https://example.invalid/" + signature},
	)

	want := map[[2]string]string{
		{"darwin", "arm64"}: "vipengele-infra_7.0.0_darwin_arm64",
		{"linux", "amd64"}:  "vipengele-infra_7.0.0_linux_amd64",
		{"linux", "arm64"}:  "vipengele-infra_7.0.0_linux_arm64",
	}
	if len(names) != len(want) {
		t.Fatalf("GoReleaser builds the CLI for %d platforms, want %d: %v", len(names), len(want), names)
	}
	for p, name := range want {
		if names[p] != name {
			t.Errorf("GoReleaser names the %s/%s binary %q, want %q", p[0], p[1], names[p], name)
		}

		cfg := selfupdate.Base("7.0.0")
		cfg.GOOS, cfg.GOARCH = p[0], p[1]
		cfg.StateDir = t.TempDir()
		sel, err := cfg.Select(rel)
		if err != nil {
			t.Errorf("%s/%s: Select() error = %v", p[0], p[1], err)
			continue
		}
		if sel.Archive.Name != name {
			t.Errorf("%s/%s: selects %q, want %q", p[0], p[1], sel.Archive.Name, name)
		}
		if sel.Checksums.Name != "checksums.txt" || sel.Signature.Name != "checksums.txt.minisig" {
			t.Errorf("%s/%s: selects %q and %q, want checksums.txt and checksums.txt.minisig", p[0], p[1], sel.Checksums.Name, sel.Signature.Name)
		}
	}
}
