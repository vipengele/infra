package main

import (
	"context"

	"go.vipengele.org/cli/spec"

	"go.vipengele.org/infra/v6/internal/validate"
)

// newValidate returns the "validate" command. It runs on unmerged pull requests
// with no network and no key, so the background update check is off.
func newValidate() *spec.Command {
	file := spec.StringFlag("file", "the manifest's entry file", spec.Shorthand("f"), spec.Default("vpg-infra.yaml"))
	return &spec.Command{
		Name:        "validate",
		Summary:     "Check a manifest and the files it includes",
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(_ context.Context, inv *spec.Invocation) error {
			warnings, err := validate.Validate(file.Get(inv))
			for _, w := range warnings {
				inv.Warning("%s", w)
			}
			if err != nil {
				return err
			}
			inv.Success("the manifest is valid")
			return nil
		},
	}
}
