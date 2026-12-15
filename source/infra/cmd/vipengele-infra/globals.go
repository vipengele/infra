package main

import "go.vipengele.org/cli/spec"

// globalFlags are the two flags every command shares: --dir, the resources
// tree, and --config, the project config file. go.vipengele.org/cli/core has no
// root-level custom flag, so each top-level command declares both as inherited
// flags (see shared) and every command below it reads them through these
// handles: dir.Get(inv) and config.Get(inv).
type globalFlags struct {
	dir    *spec.FlagOf[string]
	config *spec.FlagOf[string]
}

func newGlobalFlags() globalFlags {
	return globalFlags{
		dir: spec.StringFlag("dir", "resources directory",
			spec.Shorthand("d"), spec.Default(defaultResourcesDir), spec.Inherited()),
		config: spec.StringFlag("config", "project config file",
			spec.Shorthand("c"), spec.Default(defaultProjectConfig), spec.Inherited()),
	}
}

// shared returns the inherited flags a top-level command lists in its Flags,
// followed by the command's own. A command below a top-level one never lists
// them again: it inherits them.
func (g globalFlags) shared(own ...spec.Flag) []spec.Flag {
	return append([]spec.Flag{g.dir, g.config}, own...)
}
