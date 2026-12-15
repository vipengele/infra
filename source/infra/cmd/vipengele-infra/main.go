// Command vipengele-infra is the entrypoint for the vipengele-infra CLI.
package main

import "os"

// The release build sets these with -ldflags "-X main.version=… -X main.commit=…
// -X main.date=…". version is stamped without a leading v ("7.0.0"); a local
// build keeps "dev".
var (
	version = "dev"
	commit  = ""
	date    = ""
)

// defaultResourcesDir is the --dir default: the resources tree every command
// (and program.Run, via the `dir` stack config key) reads when none is given.
const defaultResourcesDir = "./resources"

// defaultProjectConfig is the --config default: the project config file.
const defaultProjectConfig = "./vipengele-infra.yaml"

func main() {
	os.Exit(newApp(buildInfo{Version: version, Commit: commit, Date: date}, appOptions{}).Execute())
}
