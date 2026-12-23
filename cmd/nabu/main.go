package main

import (
	"fmt"
	"os"

	"github.com/eleven-am/nabu/internal/bootstrap"
	"github.com/eleven-am/nabu/internal/server"
)

var (
	version = "dev"
	commit  = "unknown"
)

func currentBuild() server.Build {
	return server.Build{Version: version, Commit: commit}
}

func main() {
	if err := bootstrap.Main(currentBuild()); err != nil {
		fmt.Fprintln(os.Stderr, "nabu:", err)
		os.Exit(1)
	}
}
