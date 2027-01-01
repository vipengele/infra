package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/pflag"
	vcli "go.vipengele.org/cli/core"
	"go.vipengele.org/cli/core/buildinfo"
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

// secretFlagRefusal replaces a flag error of a "secret" command, which quotes
// the argument.
const secretFlagRefusal = "secret: an argument starting with - is not a known flag with a valid value; " +
	"a value is read from the standard input, never from an argument"

// renderSecretFlagError returns secretFlagRefusal for a flag error of a "secret"
// command that quotes what was typed, because a value starting with - is parsed
// as a flag. It returns "" for every other error.
func renderSecretFlagError(err error) string {
	// The message of a usage error starts with the path of its command.
	if msg := err.Error(); !strings.HasPrefix(msg, "secret ") && !strings.HasPrefix(msg, "secret: ") {
		return ""
	}
	var syntax *pflag.InvalidSyntaxError
	var unknown *pflag.NotExistError
	var invalid *pflag.InvalidValueError
	if errors.As(err, &syntax) || errors.As(err, &unknown) || errors.As(err, &invalid) {
		return secretFlagRefusal
	}
	return ""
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
		vcli.WithErrorRenderer(renderSecretFlagError),
	)
	for _, cmd := range updatecmd.Commands(base) {
		app.Add(cmd)
	}
	app.Add(newInit())
	app.Add(newSecret())
	app.Add(newValidate())
	return app
}
