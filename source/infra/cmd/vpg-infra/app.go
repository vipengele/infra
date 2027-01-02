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
	// Connect, when set, replaces the SSH connection to a cluster.
	Connect connectFunc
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

// The refusals below replace a usage error of a command that handles a secret,
// which can quote an argument.
const (
	secretUsageRefusal = "secret: the arguments are not valid; see vpg-infra secret --help. " +
		"A value is read from the standard input, never from an argument"
	vaultUsageRefusal = "vault: the arguments are not valid; see vpg-infra vault --help. " +
		"A key is read from the standard input, never from an argument"
)

// renderSecretUsageError returns the refusal of "secret" or "vault" for every
// usage error of their commands except a wrong argument count, whose message holds
// only numbers. An unknown subcommand, or a value parsed as a flag or a flag's
// value, is quoted by its message. It returns "" for every other error.
func renderSecretUsageError(err error) string {
	var refusal string
	switch msg := err.Error(); {
	case usageErrorOf(msg, "", newSecret()):
		refusal = secretUsageRefusal
	case usageErrorOf(msg, "", newVault(nil)):
		refusal = vaultUsageRefusal
	default:
		return ""
	}
	var count *spec.ArgCountError
	if errors.As(err, &count) {
		return ""
	}
	return refusal
}

// usageErrorOf reports whether msg is of a usage error of c or of a command below
// it. Such a message starts with the path of its command and a colon. Without the
// colon, the error of another command that starts with a file path, as in "secret
// store/vpg-infra.yaml:3: ...", would match.
func usageErrorOf(msg, parent string, c *spec.Command) bool {
	path := parent + c.Name
	return strings.HasPrefix(msg, path+": ") ||
		slices.ContainsFunc(c.Commands, func(sub *spec.Command) bool { return usageErrorOf(msg, path+" ", sub) })
}

// newApp returns the App: vpg-infra's identity, build information,
// standard flags (JSON output and logging among them) and directory layout, the
// "update", "init", "secret", "validate", "deploy" and "vault" commands, and the background update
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
	if opts.Connect == nil {
		opts.Connect = connectSSH
	}
	app.Add(newDeploy(base, opts.Connect))
	app.Add(newVault(opts.Connect))
	return app
}
