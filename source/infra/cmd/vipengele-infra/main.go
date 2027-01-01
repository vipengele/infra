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

func main() {
	os.Exit(newApp(buildInfo{Version: version, Commit: commit, Date: date}, appOptions{}).Execute())
}
