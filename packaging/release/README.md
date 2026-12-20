# Versioned native releases

The release workflow builds the same source into five native targets:
`darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64` and
`windows/amd64`. Each platform ships one CGO-enabled `nb1` executable containing the CLI, daemon, embedded debugger and MCP. The release build uses Go 1.27.4. Building the root module from source requires Go 1.25.8 or newer.

Human CLI help and errors use a temporary fixed Fang fork based on upstream
v2.0.1; application console diagnostics use Charm Log v2.0.1 on stderr. This
pair avoids mixing incompatible ANSI and Lip Gloss APIs. Log requires
Go 1.25.8; this nb1 choice does not change the foundation libraries' own Go
requirements. English CLI messages, command JSON, MCP JSON-RPC and the daemon's
JSON event writer keep their existing boundaries. Application file logs retain
their JSON encoder, metadata, 10 MiB rotation, compression and backup policy.

The Fang dependency is the ordinary public module `github.com/vt128/fang/v2`
at `v2.0.2-0.20261117154700-ea7a74892849`, whose commit is
[ea7a7489284927655a069bd4da792c25a0259450](https://github.com/vt128/fang/commit/ea7a7489284927655a069bd4da792c25a0259450).
It backports `WithDarkBackground(bool)` to official v2.0.1; the separate
upstream-main proposal is [Fang PR #111](https://github.com/charmbracelet/fang/pull/111).
The opt-in option permits a known background without automatic detection;
its default remains upstream's behavior. The fork also preserves custom optional
argument positions, so `run [SERIAL] FILE` matches the actual command order;
that correction is proposed independently in [Fang PR #112](https://github.com/charmbracelet/fang/pull/112).
Command definitions, argument parsing and the reserved usage conventions remain
unchanged. No Fang replacement or release provenance exception is used. Keep the exact public version, sum and original
license notices in the normal module and archive records.

The CLI already contains the complete Web bundle. There is no Node dependency,
separate Web extraction, CDN fetch or post-install asset download.

## Prepare and review a release

The workflow has read-only repository permissions. Pull requests rehearse
the version in the release notes heading. A manual run with just `version`
also produces rehearsal packages. A tag push starts no release workflow on
this source. Rehearsals and historical tag builds cannot be promoted.

### 1. Approve the scope before preparing final files

Review the version, full master commit, included changes, exclusions, test
plan, known gaps, five targets, expected files, tag annotation, title and
English notes. Obtain explicit approval for this preparation. The first
line of `packaging/release/notes.md` must begin with `# nb1 vMAJOR.MINOR.PATCH`
for the approved version. The title and one-line annotation are `nb1 $VERSION`.

Supply the approved values as `VERSION` and `SOURCE`. Use an untagged master
commit with this workflow and its reviewed source dependencies available.

```sh
gh workflow run release.yml --repo b1ug/nb1 --ref master \
  -f version="$VERSION" -f prepare_source="$SOURCE"
```

The official workflow checks the source and workflow commit in each native job.
It inspects the extracted CLI and MCP, records native dependencies, checks
the offline daemon and embedded Web, and verifies the five inner archives.
The run ID and attempt are embedded in every prepared package. Assembly
uses five matching platform artifacts from one attempt. If a new build is
needed, use a complete run and review the new bytes. Retention is 14 days.

### 2. Approve the actual files before making any tag or release

From a clean trusted checkout at that commit, use Go 1.27.4, Python 3
and authenticated GitHub CLI. Set `RUN_ID` to the successful preparation run
and `REVIEW_FILE` to a new path **outside** the checkout.

```sh
python3 -B ci/promote-release.py review --version "$VERSION" \
  --source "$SOURCE" --run-id "$RUN_ID" > "$REVIEW_FILE"
```

Check that the command succeeded. Present the review file and its SHA-256
printed on stderr. It covers the commit, workflow hash, run, attempt, artifact
identity, title, annotation, notes and exact names, sizes and SHA-256 values
of all eight files, including `SHA256SUMS`. Review the CI, local and relevant
device evidence and limitations alongside the file. Obtain separate explicit
approval for this digest, the annotated tag and a normal latest GitHub Release.
A digest identifies the review. Human approval must be recorded separately.
Homebrew and site changes each require their own approval.

Only after that approval, create and push the new annotated tag at the
approved commit with the exact annotation from the review. Record its
**tag object ID** as `TAG_OBJECT` and check the peeled commit. Restrict
tag creation to trusted operators. Historical sources can still contain
automatic publishing workflows. Never retag or rerun an old release.

### Publish the approved bytes

Set `APPROVED_SHA256` from the independent approval record. Run locally
from the same clean source. The command has no build or tag creation step.

```sh
python3 -B ci/promote-release.py publish --version "$VERSION" \
  --source "$SOURCE" --run-id "$RUN_ID" --tag-object "$TAG_OBJECT" \
  --approved-sha256 "$APPROVED_SHA256"
```

The command downloads and verifies the same artifact, compares the entire
review digest, checks the annotated tag and rejects existing releases and
drafts. It uploads the exact eight files to a new draft, checks the draft
URL and downloads every asset. Immediately before publishing by release
ID, it checks the draft metadata and asset identities again. Keep other
editors out of the draft during this process because GitHub handles each
request separately. The command then reads back the public release, latest
status, tag and files.
If a step fails, inspect the remote state before any further action.
A failure can leave a draft or occur after publication. Never overwrite a
release or regenerate files to match an old approval. Any changed input
requires a new review and approval.

## Assets and verification

- Five `nb1-vVERSION-OS-ARCH` archives, each with the executable (including
  `nb1 mcp` and the embedded Web), README, licenses, build manifest and internal checksums.
- One platform-independent `blink1-control-vVERSION.zip`, containing the five
  Skill instruction/reference files and the original root LICENSE.
- `release.json` with all source, target, component, runtime and asset identities.
- Global `SHA256SUMS`, including `release.json` and all six archives.

Unix archives use `.tar.gz`. Windows uses `.zip` and `.exe`. Each platform archive
contains `build.json` and an internal `SHA256SUMS` for its files. For a single selected archive, compare its complete
outer hash against the global list, then verify the inner list after extraction.
Do not run `-c` against the global list when the other platform archives were
not downloaded.

Each component includes the original top-level `LICENSE*`, `COPYING*` and
`NOTICE*` files from its actual linked Go module selection, plus the Go
toolchain's LICENSE. Source versions/sums and each notice's original-byte hash
are recorded in `build.json`. This includes both GID v0.0.3 `LICENSE` and
`LICENSE-old`, and the MCP SDK's own LICENSE. The CLI also retains the bundled
Web/model/editor/font notices. Missing module notices are reported as an error,
not silently skipped; the packager copies texts without assigning license terms.

`ci/release-suite.py verify` is an offline, bounded, closed-inventory check. It
requires Go 1.27.4 to statically re-read the exact archived executable bytes
with `go version -m`, including foreign platforms; it never executes them.
The actual build information must equal the manifest and satisfy the expected
source, target, module and toolchain contracts. Platform keys must match five
distinct actual targets, with the complete required target set. It uses the
existing candidate suite's safe archive parser, but the release schema
and versioned filenames are separate. Candidate evidence retains `release:false`;
it is not relabeled as a release or silently promoted.

## Runtime and qualification boundaries

The extracted CLI help/version and MCP initialize/discovery checks use only
the OS system PATH. Linux records actual ELF/glibc requirements (or a genuinely
static executable); macOS records Mach-O minimum OS, system dylibs and actual
signature inspection; Windows rejects dependencies outside the system DLL
contracts. This prevents accidentally relying on the build runner's MinGW or
other private runtime directories.

Windows DLL names are read directly from the bounded AMD64 PE32+ import
directory, independent of objdump's platform-specific text and without reading
exported names as dependencies. Malformed/unmapped/truncated tables and
delay-import tables are rejected; the system-DLL and system-PATH checks remain.

These records are not a claim of Developer ID notarization, Windows publisher
signing, every old OS, real USB on every platform, MK3, managed Windows service,
login/reboot or optical qualification. Physical evidence stays separately
identified. No package installation, service registration or device selection
is performed automatically.

The public [Homebrew tap](https://github.com/b1ug/homebrew-tap) uses a real
versioned source archive after its Release exists. Prepare and verify that
version separately before updating the tap; publishing executable downloads
does not silently advance its Formula. See [Homebrew packaging](../homebrew/README.md).
The [English and Chinese documentation site](https://b1ug.github.io/nb1-guide/)
also has a separate, source-bound publishing workflow.
