package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"go.vipengele.org/cli/spec"
)

func newMatrixCmd(g globalFlags) *spec.Command {
	base := spec.StringFlag("base", "base git ref (required)")
	head := spec.StringFlag("head", "head git ref", spec.Default("HEAD"))

	return &spec.Command{
		Name:    "matrix",
		Summary: "Compute the GHA environment matrix from a git diff",
		Args:    spec.NoArgs(),
		Flags:   g.shared(base, head),
		Run: func(_ context.Context, inv *spec.Invocation) error {
			if base.Get(inv) == "" {
				return fmt.Errorf("--base is required")
			}
			out, err := exec.Command("git", "diff", "--name-only", base.Get(inv)+"..."+head.Get(inv)).Output() // #nosec G204 -- git binary hardcoded; base/head are operator/CI-supplied --base/--head flags, passed as a single non-shell-interpreted arg
			if err != nil {
				return fmt.Errorf("git diff: %w", err)
			}

			envs := map[string]bool{}
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				parts := strings.SplitN(line, "/", 3)
				if len(parts) >= 2 && parts[0] == "resources" && parts[1] != "" {
					envs[parts[1]] = true
				}
			}

			sorted := make([]string, 0, len(envs))
			for e := range envs {
				sorted = append(sorted, e)
			}
			sort.Strings(sorted)

			type entry struct {
				Environment string `json:"environment"`
				StackConfig string `json:"stack_config"`
			}
			entries := make([]entry, 0, len(sorted))
			for _, e := range sorted {
				entries = append(entries, entry{
					Environment: e,
					StackConfig: "vipengele-infra." + e + ".yaml",
				})
			}

			data, err := json.Marshal(entries)
			if err != nil {
				return err
			}
			fmt.Println(string(data))
			return nil
		},
	}
}
