// Package buildmeta contains small linker-set release fields shared by the
// native CLI, diagnostics and daemon HTTP API. It intentionally has no runtime
// configuration or external dependencies so the standalone MCP build can use it.
package buildmeta

import "strings"

var (
	GitCommit  string
	GitSummary string
)

// DisplayVersion keeps native CLI, HTTP and MCP labels consistent. Go can
// synthesize a module pseudo-version for a checkout. Keep that value in the
// module metadata and identify the executable by its source revision.
func DisplayVersion(revision, modified, moduleVersion string) string {
	if summary := strings.TrimSpace(GitSummary); summary != "" {
		return summary
	}
	dirty := ""
	if modified == "true" {
		dirty = "-dirty"
	}
	if revision != "" {
		if len(revision) > 12 {
			revision = revision[:12]
		}
		return "candidate-" + revision + dirty
	}
	if moduleVersion == "" || moduleVersion == "(devel)" {
		return "development"
	}
	if strings.HasSuffix(moduleVersion, "-dirty") || strings.HasSuffix(moduleVersion, "+dirty") {
		return moduleVersion
	}
	return moduleVersion + dirty
}
