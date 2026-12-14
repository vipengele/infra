package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.vipengele.org/cli/spec"
	"go.vipengele.org/infra/v6/internal/types"
	"go.vipengele.org/infra/v6/internal/validate"
)

func newValidateCmd(g globalFlags) *spec.Command {
	return &spec.Command{
		Name:        "validate",
		Summary:     "Validate the resource definitions for an environment",
		Description: "validate <env>",
		Args:        spec.ExactArgs(1),
		Flags:       g.shared(),
		Run: func(_ context.Context, inv *spec.Invocation) error {
			dir, configPath := g.dir.Get(inv), g.config.Get(inv)
			// Provider defaults from vipengele-infra.yaml are optional: a missing file means
			// no defaults (zero). A file that exists but fails to parse is a real
			// error — propagate it so validate gives the same signal as deploy.
			var defaults types.ProviderDefaults
			var opts []validate.ValidateOption
			if _, err := os.Stat(configPath); err == nil {
				projCfg, err := loadProjectConfig(configPath)
				if err != nil {
					return err
				}
				defaults = projCfg.Providers
				opts = append(opts, validate.WithBackupsBucket(projCfg.Backups.configured()))
			} else if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("stat %s: %w", configPath, err)
			}
			if err := validate.ValidateResources(inv.Args[0], dir, defaults, opts...); err != nil {
				return err
			}
			fmt.Println("\nall resource files are valid")
			return nil
		},
	}
}
