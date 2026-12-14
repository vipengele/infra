package main

import (
	"fmt"

	"go.vipengele.org/infra/v6/internal/selfupdate"
	vcli "go.vipengele.org/cli/core"
	"go.vipengele.org/cli/core/buildinfo"
	"go.vipengele.org/cli/spec"
	"go.vipengele.org/update"
	"go.vipengele.org/update/updatecmd"
)

// buildInfo is what the release build stamps into package main. Version is
// stamped without a leading v, as "7.0.0", or left at "dev".
type buildInfo struct {
	Version string
	Commit  string
	Date    string
}

// appOptions adjusts the App newApp builds. The zero value is the production
// App.
type appOptions struct {
	// Update, when set, is applied to the update Config before anything uses it,
	// so it reaches both "vipengele-infra update" and the background check.
	// Tests set its seams: HTTPClient, StateDir, Now, IsTerminal and Getenv.
	Update func(*update.Config)
}

// info is the build information "vipengele-infra version" prints: the running
// binary's, as buildinfo.Read reports it, with the stamped version normalised
// by selfupdate.Version and the stamped commit and date wherever they are set.
func (b buildInfo) info() buildinfo.Info {
	info := buildinfo.Read()
	info.Version = selfupdate.Version(b.Version)
	if b.Commit != "" {
		info.Commit = b.Commit
	}
	if b.Date != "" {
		info.Date = b.Date
	}
	return info
}

// newApp returns the App: vipengele-infra's identity, build information,
// standard flags and directory layout around the command tree of commands, the
// "update" command, and the background update check around every command.
func newApp(b buildInfo, opts appOptions) *vcli.App {
	base := selfupdate.Base(b.Version)
	if opts.Update != nil {
		opts.Update(&base)
	}
	checkBefore, checkAfter, err := base.UpdateCheckHooks()
	if err != nil {
		panic(fmt.Sprintf("vipengele-infra: invalid update configuration: %v", err))
	}

	app := vcli.New(selfupdate.Identity(),
		vcli.WithBuildInfo(b.info()),
		vcli.WithVerbose(),
		vcli.WithQuiet(),
		vcli.WithNoColor(),
		vcli.WithCompletion(),
		vcli.WithPathsLayout(selfupdate.PathsLayout),
		vcli.WithPreRun(checkBefore),
		vcli.WithPostRun(checkAfter),
	)
	for _, cmd := range commands() {
		app.Add(cmd)
	}
	for _, cmd := range updatecmd.Commands(base) {
		app.Add(cmd)
	}
	return app
}

// commands returns vipengele-infra's top-level commands, each with its
// subcommands. Every call builds a fresh tree. The root, its standard flags and
// the "version", "update" and "completion" commands belong to the App.
func commands() []*spec.Command {
	g := newGlobalFlags()
	return []*spec.Command{
		newValidateCmd(g),
		newMatrixCmd(g),
		newPluginsCmd(g),
		newPreviewCmd(g),
		newDeployCmd(g),
		newStackCmd(g),
		newReleasesCmd(g),
		newReleaseCmd(g),
		newSecretCmd(g),
		newPkiCmd(g),
		newServiceCmd(g),
		newEphemeralCmd(g),
		newDBCmd(g),
	}
}
