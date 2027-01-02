package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	vcli "go.vipengele.org/cli/core"
	"go.vipengele.org/cli/core/buildinfo"
	"go.vipengele.org/cli/spec"
	"go.vipengele.org/infra/v6/internal/selfupdate"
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
	// so it reaches both "vpg-infra update" and the background check.
	// Tests set its seams: HTTPClient, StateDir, Now, IsTerminal and Getenv.
	Update func(*update.Config)
}

// info is the build information "vpg-infra version" prints: the running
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

// secretUsageRefusal replaces a usage error of a "secret" command, which can
// quote an argument.
const secretUsageRefusal = "secret: the arguments are not valid; see vpg-infra secret --help. " +
	"A value is read from the standard input, never from an argument"

// renderSecretUsageError returns secretUsageRefusal for every usage error of a
// "secret" command except a wrong argument count, whose message holds only
// numbers. An unknown subcommand, or a value parsed as a flag or a flag's value,
// is quoted by its message. It returns "" for every other error.
func renderSecretUsageError(err error) string {
	// The message of a usage error starts with the path of its command and a colon.
	// Without the colon, the error of another command that starts with a file path, as
	// in "secret store/vpg-infra.yaml:3: ...", would match.
	secret := newSecret()
	msg := err.Error()
	if !strings.HasPrefix(msg, secret.Name+": ") &&
		!slices.ContainsFunc(secret.Commands, func(c *spec.Command) bool {
			return strings.HasPrefix(msg, secret.Name+" "+c.Name+": ")
		}) {
		return ""
	}
	var count *spec.ArgCountError
	if errors.As(err, &count) {
		return ""
	}
	return secretUsageRefusal
}

// newApp returns the App: vpg-infra's identity, build information,
// standard flags (JSON output and logging among them) and directory layout, the
// "update", "init", "secret" and "validate" commands, and the background update
// check around every command. The root, its standard flags and the "version" and
// "completion" commands belong to the App.
func newApp(b buildInfo, opts appOptions) *vcli.App {
	base := selfupdate.Base(b.Version)
	if opts.Update != nil {
		opts.Update(&base)
	}
	checkBefore, checkAfter, err := base.UpdateCheckHooks()
	if err != nil {
		panic(fmt.Sprintf("vpg-infra: invalid update configuration: %v", err))
	}

	app := vcli.New(selfupdate.Identity(),
		vcli.WithBuildInfo(b.info()),
		vcli.WithVerbose(),
		vcli.WithQuiet(),
		vcli.WithNoColor(),
		vcli.WithCompletion(),
		vcli.WithLogging(),
		vcli.WithJSON(),
		vcli.WithPathsLayout(selfupdate.PathsLayout),
		vcli.WithPreRun(checkBefore),
		vcli.WithPostRun(checkAfter),
		vcli.WithErrorRenderer(renderSecretUsageError),
	)
	for _, cmd := range updatecmd.Commands(base) {
		app.Add(cmd)
	}
	app.Add(newInit())
	app.Add(newSecret())
	app.Add(newValidate())
	return app
}
