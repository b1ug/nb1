// Package main is the entry point of the application.
package main

import (
	"os"

	"github.com/b1ug/nb1/cmd"
	"github.com/b1ug/nb1/config"
	"github.com/b1ug/nb1/internal/buildmeta"
	"github.com/b1ug/nb1/internal/mcpserver"
)

func main() {
	// The Makefile and older native build scripts set only the CLI linker
	// fields. Share them with diagnostics and the daemon before startup.
	if config.GitSummary != "" {
		buildmeta.GitSummary = config.GitSummary
	}
	if buildmeta.GitCommit == "" {
		buildmeta.GitCommit = config.GitCommit
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(mcpserver.RunStdioCommand("nb1 mcp", os.Args[2:], mcpserver.Version(config.GitSummary), os.Stderr))
	}
	cmd.Execute()
}
