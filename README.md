# notcrawl 🗞️ — Your Notion memory, on disk

[![CI](https://img.shields.io/github/actions/workflow/status/openclaw/notcrawl/ci.yml?branch=main&style=flat-square&label=ci)](https://github.com/openclaw/notcrawl/actions/workflows/ci.yml)
[![GitHub release](https://img.shields.io/github/v/release/openclaw/notcrawl?style=flat-square)](https://github.com/openclaw/notcrawl/releases/latest)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-blue?style=flat-square)](https://github.com/openclaw/notcrawl/releases/latest)
[![License](https://img.shields.io/github/license/openclaw/notcrawl?style=flat-square)](LICENSE)
[![Homebrew](https://img.shields.io/badge/Homebrew-openclaw%2Ftap-orange?style=flat-square&logo=homebrew)](https://github.com/openclaw/homebrew-tap/blob/main/Formula/notcrawl.rb)

<img src="docs/notcrawl_banner.jpg" alt="notcrawl banner"/>

`notcrawl` mirrors a Notion workspace into local SQLite and normalized Markdown. It is for people and agents that need to search, query, diff, or share workspace history without depending on the Notion UI.

SQLite is the canonical archive. Markdown is the durable human-readable export.

## Install

Homebrew is the smallest install path on macOS and Linux:

```sh
brew install openclaw/tap/notcrawl
```

GitHub Releases also provide signed and notarized macOS archives (macOS 13.0 or newer), Linux archives, and `.deb` and `.rpm` packages. Download the appropriate file from the [latest release](https://github.com/openclaw/notcrawl/releases/latest).

## Quick start

With Notion Desktop installed and opened at least once:

```sh
notcrawl sync --source desktop
notcrawl search "launch plan"
notcrawl export-md
```

The sync reads a snapshot of Notion's local cache. Search uses the SQLite FTS5 index, and `export-md` writes the normalized archive under `~/.notcrawl/pages`.

An explicit `sync --source desktop` (or `tap`) fails when `notion.db` is missing and points you to `notcrawl doctor`, so a wrong path no longer looks like an empty workspace. The default all-source `sync` prints a notice and continues with the other enabled sources.

## Choose a source

| Source | Use it for | Setup |
|---|---|---|
| `desktop` | Fast, local ingestion of pages Notion Desktop has cached | None beyond Notion Desktop |
| `api` | Pages, blocks, users, comments, databases, and rows shared with an integration | Set `NOTION_TOKEN` |
| `notion-mcp` | Targeted repair of incomplete pages through the Notion app connected in Codex | Configure the experimental connector in `config.toml` |

The official API is the stable remote integration:

```sh
export NOTION_TOKEN="secret_..."
notcrawl sync --source api
```

For a slow or stalled sync, add `--verbose` to that invocation:

```sh
notcrawl sync --source api --verbose
```

Verbose diagnostics go to stderr and report source phases, elapsed time, and counts. Official API sync also reports request attempts, endpoint classes, numeric HTTP statuses, and retry delays. No credentials, headers, request/response bodies, raw URLs, cursors, page identifiers, or upstream error text are logged. Warnings become counts and failures use a fixed message in verbose mode. Normal stdout is unchanged and may still contain local paths; without `--verbose`, the existing progress, warnings, and errors are unchanged. Desktop and MCP sync report source phases and counts, not per-request API traces.

The default Notion API version (`2026-03-11`) returns all row properties in listings. If you set `version = "2026-12-01"` under `[notion.api]`, listings include only titles. Sync then retrieves individual database rows to preserve the other properties. This costs an extra request per row even on incremental runs.

Official API requests have a 60-second timeout. Read-only requests retry transient failures, including request timeouts, up to four total attempts while the sync context remains active. Sync honors `Retry-After` on rate limits and HTTP 529 overload responses. It stops immediately when Notion reports blocked API access, the sync is canceled, or its caller deadline expires.

API sync is incremental by default. It still runs page search and collection queries on every sync to check for moves and deletions. A complete block tree can be reused only for the same page revision. The first sync after upgrading refetches each page once because older archives have no revision on their completion markers. Notion rounds edit times to the minute, so sync rechecks a page fetched within two minutes of its last edit. Run `notcrawl sync --source api --full` to refetch all blocks and comments.

If a page disappears from discovery and its previous location, sync may need to revisit every cached tree to find a move. This extra block check leaves the comment schedule intact. After granting access or restoring a page, run `notcrawl sync --source api --full` if a child is missing. Notion can omit the child from search and collection results without changing its parent’s revision. When the archive has no live copy or link for that child, incremental sync has no way to detect the change.

New and changed pages get immediate comment checks. Sync rechecks unchanged pages daily, up to 400 per run, oldest first. If it reaches the limit with work left, it reports the deferred page count and continues on the next run. A page-level denial is retried daily. If the integration lacks comment access altogether, sync stops requesting comments for that run and tries again on the next run.

Use `sync --json` for one JSON line per selected source, including a skipped Desktop cache. API output includes `comment_recheck_limit`, `comments_deferred` (pages delayed by the cap), `comments_pending` (pages without a successful check in the past day), `comments_unavailable` and `comment_access_denied`.

When Notion marks a collection query incomplete, such as when a data source
query hits Notion's 10,000-row limit, sync warns about the partial results,
imports the returned rows, and keeps existing API pages that were not returned.

Notion MCP can repair known incomplete pages, fetch a page by ID or URL, or run a bounded workspace search:

```sh
notcrawl sync --source notion-mcp --page PAGE_ID
notcrawl sync --source notion-mcp --query "launch plan" --limit 25
```

Without `--page` or `--query`, the MCP source retries known Desktop pages with missing cached content and API pages with incomplete block sync. It does not enumerate the entire workspace. Empty connector responses leave archived content unchanged and remain eligible for retry. The transport uses Codex authentication through the experimental ChatGPT apps gateway. Targeted repair retries gateway HTTP 429/503 responses up to five times, honoring `Retry-After` with a 60-second maximum delay and stopping when the sync context is canceled.

MCP sync selects the connector's named `search` and `fetch` actions, preferring the shortest qualified name when auxiliary variants are also advertised. Descriptions mentioning search or fetch do not make a tool a page action.

## Work with the archive

`notcrawl tui` opens a three-pane terminal browser for workspaces, teamspaces, pages, and databases. It supports keyboard and mouse navigation, filtering, sorting, local refresh, opening or copying the selected Notion URL, and local/remote state in the footer.

Markdown exports preserve archived HTTP(S) destinations for bookmarks, embeds, link previews, tweets, and videos, alongside available text or captions. Existing archives can be re-exported without resyncing. These blocks remain links; export does not fetch third-party page or media content.

API simple tables render as Markdown tables from their archived cell values. Tables without column headers receive an empty Markdown header; cell whitespace is normalized. Existing archives can export these tables without resyncing. Run `notcrawl maintain` to rebuild search entries for previously archived table cells.

API text preserves word and punctuation boundaries across inline formatting changes. Run `notcrawl sync --source api --full` and then `notcrawl export-md` to repair text previously archived with extra spaces between formatted spans.

API code blocks retain indentation and line breaks, with Markdown fences that safely contain embedded backticks. The same resync and export commands repair previously flattened code blocks.

Database rows can be exported separately from the Markdown archive:

```sh
notcrawl databases
notcrawl export-db --database DATABASE_ID --format csv --output roadmap.csv
notcrawl export-db --all --dir exports/csv
```

Markdown, CSV, and TSV exports preserve numeric property literals from the archive,
including large integers and precise decimals. If an older API sync rounded values or
omitted properties, run `notcrawl sync --source api` and repeat the export.
A failed database lookup leaves an existing `--output` file intact. A write
failure can still leave partial output.

The main commands are:

| Command | Purpose |
|---|---|
| `init` | Write a starter config |
| `doctor` | Check config, SQLite, the desktop cache, and token presence |
| `status` | Show archive counts, last sync time, and database/WAL size |
| `report` | Summarize recent page, database, space, and comment activity |
| `maintain` | Rebuild FTS, optimize indexes, and optionally run `VACUUM` |
| `sync` | Ingest `desktop`, `api`, `notion-mcp`, or all enabled sources |
| `tap` | Alias for `sync --source desktop` |
| `export-md` | Render normalized Markdown from SQLite |
| `databases` / `export-db` | List and export crawled Notion databases |
| `search` | Search page and comment text through FTS5 |
| `tui` | Browse archived pages and databases |
| `sql` | Run read-only SQL against the archive |
| `publish` | Export SQLite tables and Markdown into a git share repository |
| `subscribe` / `update` | Merge current or historical git share snapshots |
| `metadata` / `status --json` / `doctor --json` | Emit crawlkit control data for automation |

Run `notcrawl --help` for the command summary or `notcrawl help COMMAND` for command usage. Anywhere before `--`, `--help` or `-h` shows help without loading the config or running the command, even after a target or in place of a missing value.

Put global options such as `--config` and `--db` before the command. Supply nonblank values and targets. Omit unused options instead of passing empty strings. Use `--message=--help` for a value starting with a dash, or `--` before a literal positional argument, as in `notcrawl search -- help`.

`sql` accepts one SELECT, WITH, or PRAGMA statement and opens the archive read-only. Leading comments, multiline queries, and quoted punctuation are supported. For a leading SQL line comment, include the comment marker inside the quoted query. A separate `--` before a complete query is a CLI separator. It never creates or migrates the archive; run `sync` first to prepare a new archive or upgrade an older schema.

Text output shows control characters in titles and page text as codes such as `\u001b`. SQL values keep tabs and line breaks. Markdown, CSV and TSV exports keep the original values.

## Share an archive

Git share mode publishes compressed JSONL table snapshots and normalized Markdown. Another machine can subscribe and search the archive without Notion credentials.

Pass the remote explicitly to `notcrawl subscribe [flags] REMOTE`, even if you have configured `share.remote`. Automation metadata omits `subscribe` because it cannot supply the remote. To refresh an existing checkout, use `notcrawl update`. Omit `--ref` for the current snapshot or supply a nonblank tag, commit, or branch for a historical snapshot.

`publish --tag NAME` creates an immutable checkpoint. `subscribe` and `update` merge snapshots without deleting local-only rows by default; `--restore` requests exact replacement, and `--retain-revisions` saves replaced local payloads. Snapshot imports preserve signed 64-bit integer literals exactly, including ordering values above 2^53; out-of-range integer literals fail the import without changing the archive. Decimal and exponent notation retain floating-point behavior.

An archive with no Markdown pages can still be published and subscribed to.

Secrets are not included in Markdown or git share snapshots.
Structured signed-file URL credentials are removed from these outgoing
projections; ordinary link parameters and private local raw recovery payloads
are retained.

### Troubleshooting export failures

`export-md` and `publish` stop with an error if protected provider JSON is
malformed or a signed file URL cannot be safely sanitized. They do not skip
the record or remove its raw payload from the local archive.

Before investigating, stop archive writers and make a consistent, private
SQLite backup, including any uncheckpointed WAL data. Keep the original
archive and backup unchanged. Use read-only queries on the backup to inspect
JSON validity and record counts; do not print or share raw payloads, signed
URLs, or credentials in diagnostics or issue reports.

If the source is still available, use a separate configuration with new
`db_path`, `cache_dir`, `markdown_dir`, and `[share].repo_path` locations to
reimport it. Select the intended source explicitly. Desktop cache coverage is
limited, and a normal resync is not guaranteed to repair historical records.
Preserve the original archive for records the source can no longer supply.

A failed export can leave partial or stale files in the Markdown or share
directory; output changes are not rolled back atomically. Do not manually
commit, push, or distribute that output. Retry into separate output locations
after resolving the source problem, and require a successful export before
using the result.

## Configuration

`notcrawl init` writes `~/.notcrawl/config.toml`. The default data paths are:

| Data | Path |
|---|---|
| SQLite archive | `~/.notcrawl/notcrawl.db` |
| Desktop snapshots | `~/.notcrawl/cache` |
| Markdown archive | `~/.notcrawl/pages` |
| Git share checkout | `~/.notcrawl/share` |

See [`config.example.toml`](config.example.toml) for every setting.

To limit future Desktop ingestion to selected workspaces, set `space_ids` under
`[notion.desktop]` in your config:

```toml
[notion.desktop]
enabled = true
space_ids = ["01234567-89ab-cdef-0123-456789abcdef"]
```

An empty list (the default) includes all cached workspaces. IDs match regardless
of case or UUID hyphens. Find known IDs with
`notcrawl sql "SELECT id, name FROM spaces"` in an existing archive. The filter
applies to `sync --source desktop`, `tap`, and the Desktop phase of `sync`.
Rows without a workspace ID are skipped when a list is set.

The list filters workspace content, not the complete archive: existing rows and
their Markdown remain, shared user metadata is still imported, and cache
snapshots still contain the complete local Notion database. API and MCP sync
are unaffected. For a new Desktop-only archive, use separate `db_path`,
`cache_dir`, and `markdown_dir` settings and disable the API and MCP sources.

Interactive terminal runs and `notcrawl check-update` reuse the daily release
check. Run `notcrawl check-update --force` to bypass the cache. Set
`NOTCRAWL_NO_UPDATE_CHECK=1` or `CRAWLKIT_NO_UPDATE_CHECK=1` to disable the
passive check.

## Safety model

Desktop mode is read-only. It snapshots Notion's local SQLite database before reading it and never writes to Notion application storage. Cache coverage is opportunistic, so missing rows are not treated as deletions; explicit Notion tombstones still retire records. Markdown marks pages whose bodies were not cached so the API or MCP source can fill them later.

API mode uses the official Notion API and stores raw payloads alongside normalized rows so exports can improve without another crawl.

A successful, nonempty full API discovery retires API pages omitted from both
page search and database/data-source queries, along with their API blocks and
comments. Retired pages leave normal queries, search, and the next Markdown
export; live Desktop or MCP copies remain available. Rediscovery restores API
content. Discovery with no pages or rows (even if databases are found), failed
or cancelled syncs, incomplete block walks, and targeted syncs do not retire
unseen pages. This is a mirror-retention
policy: Notion search can temporarily omit accessible pages, so retirement
does not prove permanent deletion. Tombstones and local recovery rows remain
in SQLite. Database containers themselves are not retired by omission.

Notion MCP mode is read-only and targeted. It reads the Codex bearer credential at request time, never stores it, resolves only the connected Notion search and fetch tools, and strips signed URL credentials before persisting connector Markdown. Credentials are sent only to the configured HTTPS ChatGPT apps gateway. The gateway and Codex auth-file format are experimental contracts.

## Architecture

`notcrawl` uses [`crawlkit`](https://github.com/openclaw/crawlkit) for config paths, SQLite helpers, snapshot packing and import, git-backed sharing, output formatting, status payloads, and the terminal explorer. Notion API and Desktop parsing, schemas, Markdown rendering, and FTS content remain in this repository.

See [`SPEC.md`](SPEC.md) for the data model and archive contracts. Maintainers can find release packaging and verification in [`docs/distribution.md`](docs/distribution.md).

## Development

Go 1.27.1 or newer is required. Builds and CI select the patched Go 1.27.5 toolchain through `go.mod`.

```sh
make build
make test
make check
```

`make check` runs the dependency, formatting, vet, dead-code, test, smoke, release-config, and snapshot gates used by CI. See [`CONTRIBUTING.md`](CONTRIBUTING.md) before sending a change.

## License

MIT. See [`LICENSE`](LICENSE).
