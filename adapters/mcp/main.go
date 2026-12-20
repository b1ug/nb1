package main

import (
	"os"

	"github.com/b1ug/nb1/internal/mcpserver"
)

// Release builds set this through -ldflags "-X main.buildVersion=vX.Y.Z".
// Leave it empty in source builds to use the same revision label as nb1 mcp.
var buildVersion string

func main() {
	os.Exit(mcpserver.RunStdioCommand("nb1-mcp", os.Args[1:], mcpserver.Version(buildVersion), os.Stderr))
}
