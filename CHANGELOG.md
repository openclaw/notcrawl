# Changelog

## Unreleased

- Text output: show control characters in names and messages as codes and keep labels on one line.

## 0.7.2 - 2026-12-22

**Highlights:** Fixed a data loss bug in v0.5.4 through v0.7.1. `subscribe --restore REMOTE --help` or `update --restore --ref ""` could delete local pages missing from the snapshot.

- Handle help before running any command and reject missing or blank values. Previously, asking for help during `subscribe --restore` or passing a blank `update --restore --ref` could delete local pages absent from the snapshot.
- In scripts, omit unused options instead of passing empty values. For example, omit `--ref` to use the current snapshot. Unexpected extra arguments now fail.
- Pass an explicit remote to `notcrawl subscribe [flags] REMOTE` even when `share.remote` is set. Use `notcrawl update` to refresh an existing checkout. Automation metadata no longer lists bare `subscribe`.

## 0.7.1 - 2026-12-22

**Highlights:** A wrong database ID no longer empties an existing CSV or TSV. `tap --help` and `export-md --help` now show help without running the command.

- Keep an existing CSV or TSV when the database lookup fails and preserve the previous bulk index if a database export fails.
- Show subcommand help without loading the archive or running the command, including `tap` and `export-md`.
- Preserve exact numbers during Notion API sync and retrieve full database row properties when configured for Notion API 2026-12-01. Sync again to repair previously rounded or missing values.
  Run `notcrawl sync --source api` and repeat the export. A normal incremental sync repairs these database properties without `--full`.
- Retry read-only Notion API requests on HTTP 500 and 529 and stop retrying when API access is blocked.
- Avoid splitting entire Markdown pages for terminal previews and update the terminal ANSI library to 0.12.1.

## 0.7.0 - 2026-12-21

**Highlights:** API sync is now incremental by default. The first sync after upgrading refetches everything once. Use `--full` to force a complete refresh. If Notion omits a child page from its parent, you may need `--full` once the child reappears under that parent without a change to the parent’s revision. The CodeQL update fixes token redaction in debug artifacts.

- Reuse unchanged API page revisions after one upgrade refetch, with `--full` for a fresh crawl. Report deferred daily comment checks, add `sync --json`, and fail explicitly when a requested Desktop cache is missing. Thanks @MODS-Group! #256

- Use CodeQL Action 4.39.7 for the upstream fix to token redaction in debug artifacts.

## 0.6.15 - 2026-12-21

**Highlights:** Protect archived copies when SQLite reads fail and fix four reachable Go standard-library vulnerabilities.

- Report SQLite errors when reading fallback records so a failed read cannot silently replace or skip a stored copy.

- Build with Go 1.27.5 to fix four reachable standard-library vulnerabilities while retaining the Go 1.27.1 minimum.

- Update CrawlKit to 0.19.1, SQLite to 1.64.0, terminal rendering dependencies, and CodeQL to 4.39.5 while preserving the Go 1.27.1 minimum and SQLite-compatible libc pin. Thanks @dependabot! #258 #259 #260

- Refresh Go support libraries and snapshot checks, and update CodeQL to 4.39.6. Thanks @dependabot! #262 #266

- Wait seven days before Dependabot proposes routine Go module or GitHub Actions updates.

## 0.6.14 - 2026-12-05

**Highlights:** Preserve archived pages when Notion returns partial query results and retain exact numeric values in exports.

- Preserve existing API pages when Notion truncates a collection query, and warn that sync received partial results. Thanks @git-jxj! #252

- Preserve archived numeric property literals in Markdown, CSV, and TSV exports instead of rounding large integers and precise decimals through floating-point conversion.

- Update CrawlKit to 0.19.0, SQLite to 1.63.0, setup-go to 7.1.0, CodeQL to 4.39.4, and the TruffleHog action and scanner to 3.100.1 while preserving the Go 1.27.1 minimum and SQLite-compatible libc pin. Thanks @dependabot! #249 #250 #251 #253 #254

- Refresh CrawlKit, terminal rendering, Go support libraries, Release Drafter, and both the TruffleHog action and scanner while preserving the Go 1.27.1 minimum and SQLite-compatible libc pin. Thanks @dependabot! #244 #245

## 0.6.13 - 2026-11-15

**Highlights:** Fix the reachable Go security vulnerability GO-2026-6859 and refresh SQLite with its compatible libc dependency.

- Build with Go 1.27.4 to fix reachable GO-2026-6859 while retaining the Go 1.27.1 minimum; refresh SQLite, terminal metadata, Go support libraries, CodeQL, and both the TruffleHog action and scanner. Thanks @dependabot! #238 #239 #240
- Pin modernc.org/libc to v1.80.1, matching SQLite v1.62.0's required dependency.

## 0.6.12 - 2026-11-06

**Highlights:** Preserve literal SQLite paths when opening archives, taking snapshots, and checking freshness.

- Update CrawlKit to v0.17.4 to preserve literal SQLite paths when opening archives, taking snapshots, and checking freshness; reject ambiguous Windows paths.

## 0.6.11 - 2026-11-05

**Highlights:** Keep targeted Notion MCP repair running through transient rate limits and gateway failures.

- Retry transient Notion MCP gateway failures during targeted repair with bounded, cancelable backoff. Thanks @yashiels.
- Keep snapshot CI build caches separate from validation jobs and refresh them when either release configuration, the Makefile, or the workflow changes.
- Share one Linux CI worker and Go build cache across dependency, lint, and test gates to avoid repeated setup and compilation.
- Keep weekly main CodeQL scans instead of repeating analysis on every main push, preserving pull-request and manual scans with independent scheduling.
- Verify RPM release packages with normalized binary member paths.

## 0.6.10 - 2026-10-26

**Highlights:** Make Notion MCP page search and fetch reliable when auxiliary tools are advertised, and refresh SQLite and CrawlKit.

- Select Notion MCP page search and fetch actions reliably when the connector also advertises auxiliary tools. Thanks @yashiels.
- Update SQLite's libc dependency to v1.79.1 while retaining the Go 1.27.1 minimum and Go 1.27.3 build toolchain.
- Refresh CodeQL to v4.39.1, the TruffleHog action and scanner to v3.99.7, and GoReleaser to v2.19.0.
- Update CrawlKit to v0.17.3 so SQLite lock waits honor context deadlines, with SQLite 3.54.1.

## 0.6.9 - 2026-10-23

**Highlights:** Preserve API-synced code blocks and rich-text spacing, and refresh CrawlKit and SQLite.

### Fixed

- Preserve whitespace in API-synced code blocks and use safe Markdown fences for embedded backticks. Thanks @parth-garg01.
- Join Notion API rich-text segments without inserted spaces so formatted spans no longer produce text like `world !` or `foo ()`. Thanks @parth-garg01.

### Dependencies

- Update CrawlKit to v0.17.2 and SQLite to v1.61.0 while retaining the Go 1.27.1 minimum and Go 1.27.3 build toolchain.

## 0.6.8 - 2026-10-20

**Highlights:** Rebuild with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability.

### Security

- Build with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability GO-2026-6809 while retaining the Go 1.27.1 minimum.

## 0.6.7 - 2026-10-20

**Highlights:** Refresh SQLite dependencies, CrawlKit, and security analysis tooling.

- Update SQLite's libc dependency to v1.79.0 and refresh the upstream pprof test dependency while retaining the Go 1.27.1 minimum and Go 1.27.2 build toolchain.
- Update CrawlKit to v0.17.1 and refresh govulncheck, CodeQL, and TruffleHog security analysis tooling while retaining the Go 1.27.1 minimum and Go 1.27.2 build toolchain.

## 0.6.6 - 2026-10-16

**Highlights:** Preserve archived link destinations and captions in Markdown exports, and refresh dependencies and release tooling.

- Preserve archived bookmark, embed, link-preview, tweet, and video destinations in Markdown exports, including API captions. Thanks @transitive-bullshit.
- Update CrawlKit to v0.17.0, Go support dependencies, and dead-code tooling while retaining the Go 1.27.1 minimum and patched Go 1.27.2 toolchain.
- Refresh CodeQL, TruffleHog, and Release Drafter actions; group matching action updates and expose a nonpublishing release dry run. Thanks @dependabot and @vincentkoc.
- Refresh the GoReleaser and GitHub App token actions while retaining the pinned GoReleaser binary version. Thanks @dependabot.

## 0.6.5 - 2026-10-11

**Highlights:** Address Go standard-library security vulnerabilities and refresh dependencies and release tooling.

- Select Go 1.27.2 for builds and CI to address standard-library vulnerabilities while retaining the Go 1.27.1 minimum; refresh terminal/text dependencies and SQLite compiler tooling.
- Update the pinned Release Drafter actions to v7.9.0 and dead-code tooling to v0.51.0; retain the Go 1.27.1 minimum.

## 0.6.4 - 2026-09-30

**Highlights:** Restore API tables in Markdown and search, and preserve cached content during incomplete or stalled API responses.

- Render archived API simple tables in Markdown and include their cells in search, with FTS rebuild recovery for existing archives. Thanks @mihailmariusiondev.
- Reject incomplete or wrong-type API block fields before writing their batch, preserving cached content, descendants, search, and Markdown instead of treating partial block objects as complete coverage.
- Retry request-local API timeouts within the existing four-attempt limit while still stopping promptly for caller cancellation or deadline expiry. Thanks @oddm643.
- Update CrawlKit to v0.16.6 for snapshot sidecar path hardening that rejects overlapping roots and nested destination directory symlinks, preventing writes or pruning outside the target while preserving literal whitespace in directory names.
- Update SQLite to v1.60.1, libc to v1.77.1, go-strftime to v1.1.0, and the pinned CodeQL and TruffleHog actions while retaining the Go 1.27.1 minimum.

## 0.6.3 - 2026-09-22

**Highlights:** Safer Markdown cleanup and more reliable API mirror reconciliation.

- Preserve handwritten Markdown that quotes an export ownership marker when pruning stale generated pages.
- Retire API pages omitted from a successful full discovery, including stale search and Markdown content, while preserving other live sources and unseen pages during empty, partial, or targeted syncs. Thanks @dub-agent.
- Reject malformed API block listings before treating a page as complete, preserving cached blocks, search text, Markdown, and omitted pages when a response is incomplete.
- Escape backslashes, control characters, and Unicode line separators in Markdown front matter so metadata remains valid YAML and retains its values.

## 0.6.2 - 2026-09-13

- Preserve CSV/TSV properties named `page_id`, `page_title`, or `url`, and make duplicate-header ordering and fallback page titles deterministic.
- Accept valid read-only SQL with leading comments, newline/tab separators, or punctuation adjacent to the first keyword, while retaining single-statement and SQLite write protections.
- Update crawlkit to v0.16.2 and refresh the pprof and modernc compiler dependencies used by upstream tests.

## 0.6.1 - 2026-09-11

**Highlights:** More reliable archive sharing and searchable progress after interrupted syncs.

- Preserve exact signed 64-bit integer literals during snapshot subscribe/update and restore, rejecting out-of-range literals without modifying the archive; decimal and exponent notation retain floating-point behavior. Thanks @vincentkoc.
- Allow publishing archives with no Markdown pages, keeping generated snapshot commits separate from unrelated staged files.
- Remove structured signed-file URL credentials from outgoing shares and Markdown, including known Desktop JSON envelopes and fallback copies in existing archives, while preserving local recovery bytes, exact numeric values, and ordinary link parameters. Thanks @vincentkoc.
- Commit API content batches and their search index together, retaining searchable progress when a later request fails. Thanks @vincentkoc.
- Reject incomplete API continuation metadata without retiring unseen blocks or marking page coverage complete. Thanks @vincentkoc.
- Preserve completed API and Desktop todo checkboxes in Markdown exports. Thanks @vincentkoc.
- Document fail-closed export errors, private read-only diagnosis, separate-path recovery limits, and partial or stale output after failure. Thanks @vincentkoc.
- Update CrawlKit to v0.16.1, refresh Go runtime dependencies, vulnerability scanning, and dead-code tooling, and retain the Go 1.27.1 minimum.

## 0.6.0 - 2026-09-07

**Highlights:** Choose which workspaces Desktop sync adds to your archive.

- Add opt-in `notion.desktop.space_ids` selection for Desktop sync and `tap`, retaining existing archive content and all-workspace defaults. Thanks @transitive-bullshit.

## 0.5.9 - 2026-09-05

**Highlights:** Safer SQL inspection and clearer sync diagnostics.

- Enforce read-only SQL access without rejecting valid CTEs, quoted punctuation, or comments; leave archive creation and upgrades to sync. Thanks @SebTardif.
- Add per-invocation `sync --verbose` diagnostics on stderr with phases, counts, API attempts, HTTP statuses, and retry delays while excluding private request data and upstream errors. Thanks @transitive-bullshit.
- Bound official Notion API success responses to 8 MiB and fail oversized responses without retrying. Thanks @SebTardif.
- Return gzip and output-file finalization errors before committing Git share snapshots. Thanks @SebTardif.
- Return output-file close errors before reporting successful CSV/TSV database exports. Thanks @SebTardif.
- Reject repeated official API cursors without limiting healthy pagination or rewriting opaque cursor values. Thanks @SebTardif.
- Reject repeated Notion MCP `tools/list` cursors and cap discovery at 100 pages so a malformed pager cannot livelock sync.
- Bound the release-check HTTP client to a 5-second timeout so a stalled GitHub Releases host cannot pin the background version notification. Thanks @SebTardif.
- Update CrawlKit to v0.14.9, including upstream snapshot-path validation, scheduler-history recovery, and bounded release checks.
- Update Go to 1.27.1, SQLite to v1.58.0, go-runewidth to v0.0.29, indirect Go modules, vulnerability and dead-code tooling, and the stale and secret-scanning GitHub Actions.

## v0.5.8 - 2026-08-14

### Dependencies

- Update CrawlKit to v0.14.6, fixing TUI filter input, Unicode backspace handling, and overlapping refreshes; update Kong and indirect Go modules.
## 0.5.7 - 2026-08-02

### Fixed

- Bound default Notion API requests to 60 seconds so a stalled peer cannot hang sync indefinitely. Thanks @SebTardif.

### Dependencies

- Update CrawlKit to v0.14.5, modernc.org/sqlite to v1.56.0, indirect Go modules, and the vulnerability and dead-code tooling.

## 0.5.6 - 2026-08-02

### Dependencies

- Update CrawlKit to v0.14.4, modernc.org/sqlite to v1.55.0, and refresh the TruffleHog GitHub Action with an immutable version pin.

### Tooling

- Let the unified release workflow create the immutable release tag and consume organization-managed signing, notarization, and Homebrew credentials without local secret access.
- Accept the shared release pipeline's normalized archive member paths in local release verification.

## 0.5.5 - 2026-07-26

### Dependencies

- Update terminal and text support dependencies, including `go-isatty` v0.0.24, `go-runewidth` v0.0.27, and `x/text` v0.40.0.

### Tooling

- Standardize the maintainer Make targets and keep the official local release path fail-closed on signing and notarization verification.
- Move releases to the shared OpenClaw CI pipeline, including signed and notarized macOS archives, GitHub-hosted Linux packages, and verified Homebrew handoff.

## 0.5.4 - 2026-07-17

### Highlights

- Make git-share imports non-destructive by default, preserving local-only rows and tombstones while reserving exact replacement for explicit `--restore` mode.
- Notarize both official macOS binaries and require Apple notarization verification before release publication.

### Sharing and retention

- Preserve stable row identity and mixed-source fallback payloads during share merges, with optional overwritten-payload history through `--retain-revisions`.
- Record deletion time, source, and reason for explicit deletes, authoritative enumeration, and parent-delete events.

### Dependencies

- Update CrawlKit to v0.14.3.

### Release infrastructure

- Fail closed without an approved runtime notarization profile and verify both submissions again when validating release archives.
- Add credential-free macOS release-script regressions to hosted CI.

## 0.5.3 - 2026-07-17

### Highlights

- Keep Notion API sync running when unsupported block children appear, preserve previously mirrored page content, and leave incomplete pages eligible for repair. Thanks @oliver-mee.
- Retry transient request and response-body transport failures for read-only Notion API operations without replaying mutating requests. Thanks @davelutztx.

### Dependencies

- Update CrawlKit to v0.14.2.
- Update Kong to v1.16.0.
- Update modernc.org/sqlite to v1.54.0.

### Tooling

- Update the GoReleaser, stale-issue, Release Drafter, and TruffleHog GitHub Actions.

## 0.5.2 - 2026-07-09

- Sign official macOS release binaries with the OpenClaw Foundation Developer ID while keeping local and cross-platform builds credential-free.
- Update CrawlKit to v0.13.4 and refresh its hardened TOML dependency.
- Update Go to 1.26.5 to resolve GO-2026-5856 in `crypto/tls`.

## 0.5.1 - 2026-06-19

- Retry concurrent Git snapshot branch-and-tag pushes after rebasing and retargeting the unpublished tag.
- Retry transient Cloudflare 524 timeouts from Notion API requests. Thanks @davelutztx.
- Update `golang.org/x/sys` to v0.46.0, resolving a Windows integer-overflow advisory in the dependency graph.
- Add immutable Git share snapshot tags and non-mutating historical imports with `update --ref`.
- Move Desktop SQLite bundle snapshots, Markdown sidecar synchronization, and Git share commits/remotes onto CrawlKit; refresh Go dependencies.

## 0.5.0 - 2026-06-17

- Add targeted `notion-mcp` sync through a preconfigured Codex Notion app to repair incomplete Desktop/API pages and fetch explicit page IDs or bounded search results.
- Mark incomplete Desktop-cache Markdown pages with missing-block metadata and warnings instead of silently exporting title-only files.
- Render page and database-row properties in Markdown exports with collection schema labels when available.
- Preserve previously cached Desktop pages and blocks across opportunistic cache eviction while honoring explicit tombstones.
- Track API and Desktop provenance independently so archived API records restore live Desktop page, block, and comment payloads.
- Preserve source provenance in git-share snapshots and validate complete manifests before replacing a local archive.
- Update `crawlkit` to v0.12.2.
- API sync now tolerates Notion `restricted_resource` failures from `/users`, continues page/database discovery without user labels, and warns when API discovery returns no pages, databases, blocks, or comments. Thanks @elijahmuraoka.
- API sync now skips fetching copied synced-block children that Notion reports as `object_not_found`, while still storing the synced-block copy. Thanks @elijahmuraoka.
- Support Notion Desktop defaults and stale-directory pruning on Windows. Thanks @MrJngomonkey.

## 0.4.0 - 2026-05-18

- Move top-level CLI parsing plus `search` and `sql` argument parsing onto Kong while preserving existing help, config, and output behavior.
- Support `notcrawl search --help`, `notcrawl sql --help`, and `notcrawl search --limit N` without loading config for help output.
- Add cached release checks with `notcrawl check-update` and passive terminal
  notices when a newer OpenClaw release is available.

- Bump routine GitHub Actions dependencies.

- Add a repo-local `notcrawl` agent skill for local archive, freshness, query,
  and verification workflows.
- Document `notcrawl sql` read-only query examples in the repo-local agent
  skill so agents can do exact archive counts and inventory checks safely.
- Replace the single validation workflow with CI jobs for dependencies,
  formatting/vet, tests, CLI control-surface smoke checks, and GoReleaser
  snapshot builds.
- Add CodeQL analysis on pull requests, `main`, the crawlkit integration branch,
  weekly schedule, and manual dispatch.
- Depend on `github.com/openclaw/crawlkit v0.4.0` for shared config,
  status/control, snapshot, mirror, output, and terminal explorer mechanics.
- Keep Notion API/Desktop parsing, Markdown rendering, page/comment/database
  schemas, Notion FTS body construction, and data-source compatibility
  app-owned while the shared mechanics move to crawlkit.
- Document the gitcrawl-style document TUI shape: workspace/teamspace/page or
  database groups, page/database rows, preview/comment detail, sorting, mouse
  selection, right-click actions, and local/remote status chrome.
- Add crawlkit control metadata/status surfaces with `metadata --json`, `status --json`, and `doctor --json`.
- Report primary archive and desktop-cache SQLite inventories in status JSON for shared local control surfaces.
- Add `notcrawl tui`, a local terminal browser for archived pages and databases backed by `crawlkit/tui`.
- Render TUI rows with compact panes so page and database metadata stays in context/detail instead of crowding the row list.
- Resolve database parent names for the TUI parent pane so collection nesting is readable instead of raw IDs.
- Hide noisy block-derived Notion parent labels in the TUI by falling back to the workspace label when parent text contains raw Notion identifiers.
- Resolve block-parent pages to their owning page when possible so the TUI parent pane shows real Notion hierarchy instead of broad workspace buckets.
- Normalize workspace-level Notion parents as `Workspace: <name>` so the TUI left pane does not split the same workspace into duplicate parent groups.
- Inherit shared crawlkit TUI improvements for newest-first startup, count-header sorting, preview-first document detail panes, and gitcrawl-style metadata labels.
- Feed longer, block-shaped Notion page previews into the TUI detail pane so pages read more like documents instead of flat metadata.
- Include page comments in Notion TUI previews after block content.
- Route the TUI through read-only SQLite access and cover the JSON fallback in tests.
