# notcrawl Spec

## Goals

- build a local-first Notion crawler
- mirror Notion pages, blocks, databases, comments, and workspace metadata
- store normalized records in SQLite
- preserve raw source records for future re-rendering
- render normalized Markdown blobs into an organized file tree
- support fast text search and raw SQL
- support one-shot backfill and incremental repair
- publish and subscribe private git-backed snapshots

## Product Summary

`notcrawl` is a Go CLI that turns Notion workspace memory into a local
SQLite archive plus normalized Markdown files.

V1 scope:

- macOS Notion Desktop cache discovery
- read-only desktop snapshot ingestion
- official Notion API sync
- targeted repair through a preconfigured Codex Notion MCP app
- pages and blocks
- databases/data sources as collections, including current data-source API endpoints
- database rows as pages linked to their collection
- comments where available
- users and spaces/workspaces
- FTS5 search over rendered page/comment text
- raw SQL access
- archive status, activity reporting, and SQLite maintenance commands
- Markdown export
- CSV/TSV export for database rows
- git-backed archive publishing and subscription

Out of scope for V1:

- write-back actions
- modifying Notion local storage
- bypassing workspace permissions
- full attachment blob mirroring by default
- public integration Marketplace hardening

## Data Sources

### Desktop Source

Default macOS path:

```text
~/Library/Application Support/Notion/notion.db
```

Desktop sync must:

1. locate Notion Desktop storage
2. snapshot `notion.db` into the cache dir
3. open the snapshot read-only
4. ingest supported tables into the local archive
5. record unsupported source records in `raw_records`

Desktop cache coverage is opportunistic. It only includes what Notion has
cached, downloaded, or recently touched locally.

`notion.desktop.space_ids` optionally limits future Desktop ingestion to listed
workspace IDs (case-insensitive, with or without UUID hyphens). An absent or
empty list preserves all-workspace ingestion. The filter covers spaces, teams,
collections, pages, blocks, raw block records, and comments, including explicit
tombstones. With a nonempty list, records without a workspace ID are skipped.
Excluded existing archive rows are retained unchanged, remain searchable, and
remain eligible for Markdown export. Shared users and complete source snapshots
are not filtered. API and MCP coverage is unchanged; this is not an archive
cleanup or access-control feature.

### API Source

API sync uses `NOTION_TOKEN` by default. It must:

1. search/list pages and data sources visible to the integration
2. recursively fetch block children for new, changed, restored or incomplete pages
3. fetch users
4. fetch comments where the integration has access
5. obey `Retry-After` on rate limits
6. store raw JSON plus normalized rows
7. after a successful, nonempty full discovery, retire API page sources absent from both page search and all collection query results

Every API sync discovers pages and collection rows, including rows missing from
page search. Metadata and parent links refresh even when blocks are reused.
An API block walk writes a `page_blocks` cursor of `rev:<last_edited_time>`
on completion. Reuse requires matching live API metadata, incoming revision and
marker. Missing revisions, legacy `complete` cursors and walks started within
two minutes of the edit require another fetch. Invalidate completion before
fetching so interrupted walks are retried. A newer revision discovered in a
collection query refreshes the body even after page search has processed it.
Recheck parent trees containing child pages missing from search because
the parent revision alone cannot establish the freshness of those bodies.
If a cached page disappears from discovery and its old location, check reused
trees for a move before retiring the old copy. An incomplete child walk
protects cached blocks under both current and previous parents.
Discovery is limited to what the API reports. A child with no live archived
record or link, omitted from discovery under an unchanged parent, requires
rediscovery, a parent change or a `--full` walk to become visible.

Check comments immediately for new, changed or restored pages. For unchanged pages, retry
after 24 hours, oldest checks first, up to 400 pages per run. Deferred pages
retain their previous check time. Report the cap and deferred count in text
when work remains and in `sync --json` as `comment_recheck_limit` and
`comments_deferred`. A denied page is unavailable until the daily retry.
An endpoint-wide denial stops requests for the run without a daily backoff.
`--full` bypasses revision reuse and the daily comment schedule.

`sync --json` emits one JSON object per completed source on stdout. A missing
Desktop cache yields a skipped source in all-source mode. Explicit Desktop
sync and `tap` fail with guidance to run `notcrawl doctor`.

Omission reconciliation records `complete-authoritative-enumeration` on the
API page source, retires its API blocks and comments with `parent-delete-event`,
and clears API page-block completion. Source retirement, fallback promotion,
and FTS updates commit together. Other live sources survive; rediscovered API
records clear their tombstones. Canonical and raw recovery rows are retained.
Discovery with no pages or rows (including database-only results), malformed
discovery responses, errors, cancellation, incomplete block walks, incomplete
collection queries, and targeted ingestion never trigger omission reconciliation.
If any collection query page reports `request_status.type: incomplete`, sync
warns and still ingests returned rows from all available pages. Restricted user
listing does not prevent complete page discovery. Collection rows participate,
but database containers do not have omission tombstones. This mirror policy
treats omission as unavailable API coverage, not proof of deletion; Notion
search does not guarantee an exhaustive inventory.

Official API requests retain a 60-second client timeout and a four-attempt limit. Request-local timeouts, including response-body stalls, may retry only for replay-safe reads (GET/HEAD, search, and database/data-source queries) while the caller context is active. Retry HTTP 500 and 529 for those same reads. Honor `Retry-After` and back off on HTTP 429 or 529 without a delay. A blocked connection (`public_api_request_blocked`), caller cancellation or deadline expiry stops retries.

Official API success responses are limited to 8 MiB per HTTP response; oversized bodies fail without retrying and incomplete pages remain eligible for repair. This limit does not apply to whole-page Notion MCP responses.

Official API pagination treats cursors as opaque values and rejects repeated cursors within each listing, without imposing a fixed page-count limit. Pagination failures must not mark an incomplete page sync complete or retire cached blocks that were not reached. Error messages identify the operation without including cursor values.

Block listings at every depth and pagination step must contain a boolean
`has_more`, a `results` array, and objects with nonempty string IDs. Each block
must have a nonempty string `type`, an object under that type's key, and a
boolean `has_children`. When present, `archived` and `in_trash` must also be
booleans. Empty type bodies and unknown block types remain accepted.
Incomplete or malformed blocks fail sync before any block in their batch is
written, preserving cached content and descendants. Invalid listings do not
retire unseen blocks or pages or mark the page complete; previously committed
batches remain searchable and exportable. A valid empty final listing still
permits retirement after the whole walk succeeds.

`sync --verbose` enables per-invocation stderr diagnostics for source phases and counts, with official API request attempts, endpoint classes, elapsed time, numeric HTTP statuses, and retry delays. Diagnostics use fixed labels and numeric fields, never credentials, headers, payloads, raw URLs, cursors, page identifiers, or upstream error text. Verbose mode replaces warning text with counts and sanitizes sync failures; stdout and non-verbose behavior remain unchanged.

New configs use `2026-03-11` to retain full properties in bulk listings. On
`2026-12-01` and later, retrieve live database rows before storing them because
search and data source queries return title-only properties. Reuse the same
row revision across both discovery paths within a sync. A failed or mismatched
retrieval must leave archived properties intact. Preserve JSON numeric literals
from API responses through storage and export. Existing configs pinned to
legacy `2022-06-28` must continue using deprecated database query endpoints.

### Notion MCP Source

Notion MCP sync uses the Notion app already connected in Codex through the
ChatGPT apps gateway. It must:

1. read Codex auth at request time without persisting or logging the bearer token
2. dynamically resolve read-only Notion `search` and `fetch` tools
3. fetch explicit page IDs/URLs or bounded targeted search results
4. automatically repair incomplete known Desktop pages and API pages whose block sync did not complete
5. preserve connector enhanced Markdown, including properties, without lossy block reconstruction
6. strip signed URL credentials before storing or exporting content
7. avoid claiming complete workspace enumeration or incremental coverage

The Codex gateway transport is experimental and OpenAI-specific. Official API
sync remains the stable integration path.

## SQLite Archive

SQLite is canonical. Markdown is generated output.

When several sources cover a record, the archive keeps fallback copies.
A missing copy permits normal discovery. A SQLite error while reading a copy
stops the operation so the stored payload can be recovered.

Store startup must enable WAL, foreign keys, a busy timeout, normal
synchronous writes, in-memory temp storage, and the crawler query indexes needed
for common page, collection, comment, raw-record, and sync-state lookups.

`report` must provide a SQL-free archive summary: total records, recent edited
page/comment windows, top databases, top spaces, and recently edited pages.

`sql` opens an existing archive read-only, without creating tables or migrating its schema. SQLite enforces write rejection; the CLI accepts only one SELECT, WITH, or PRAGMA statement so input cannot disable connection safeguards and execute further statements. Quoted strings, identifiers, and comments retain SQLite syntax. Run `sync` to initialize or upgrade an archive before querying newer fields.

Core tables:

- `spaces`
- `users`
- `teams`
- `pages`
- `blocks`
- `collections`
- `comments`
- `raw_records`
- `record_sources`
- `record_revisions`
- `sync_state`
- `page_fts`
- `comment_fts`

## Markdown Archive

Markdown export writes deterministic Unicode-safe paths. Path components keep
readable letters, numbers, and CJK text while replacing emoji, filesystem path
separators, and unsafe punctuation with dashes:

```text
pages/<space-slug>/<team-slug>/<page-title>-<short-id>.md
```

The team slug is omitted when no teamspace can be resolved.

Each export removes stale generated `.md` files under the Markdown root while
leaving unrelated Markdown and non-Markdown sidecar files alone. Cleanup recognizes
only files beginning with notcrawl's generated front matter and a closing delimiter;
quoting the ownership marker in a document body does not make that file generated.

Each file starts with YAML front matter. String values are double-quoted with
backslashes, quotes, control characters, and Unicode line separators escaped.
Ordinary newline characters in metadata are folded to spaces.

Numeric property values in page bodies retain their archived precision and
notation, including numbers, numeric formulas, numeric rollups, and unique IDs.

Example fields:

```yaml
---
id: ...
space_id: ...
title: ...
source: desktop
notion_url: ...
created_time: ...
last_edited_time: ...
---
```

The body renders blocks into normalized Markdown. Unsupported blocks should be
represented with concise placeholders, not silently dropped. API simple tables use archived `table_row.cells`, sibling order, `table_width`, and `has_column_header` to render GFM tables. Tables without column headers get an empty header row. Cells use normalized plain text with Markdown/HTML escaping; row-header styling and rich-text formatting are not preserved. Invalid table shapes fall back to visible placeholders and available row text. New API ingestion indexes cell text; FTS rebuilds also recover cells from older archives with empty block text.

## Git Share

Git share mode exports:

```text
manifest.json
data/*.jsonl.gz
pages/**/*.md
```

`publish` writes a snapshot and optionally commits/pushes it. `--tag` attaches
an immutable Git checkpoint to the resulting commit.

`subscribe REMOTE` requires an explicit remote and fetches the selected branch
into the share checkout. It imports the snapshot into SQLite without requiring
Notion credentials. Command-line overrides apply to that invocation. Set
`[share]` in the config to persist the checkout and branch settings. The
configured remote still applies to `publish` and `update`.

`update` pulls the latest snapshot and imports it. `update --ref REF` reads the
manifest and table objects at a tag, commit, or branch without changing the
share checkout.

## Database Export

API sync discovers databases/data sources visible to the integration, stores
metadata in `collections`, queries each collection for row pages, and links
those pages through `pages.collection_id`.

`export-db` renders row properties into delimited text:

```text
notcrawl export-db --database <database-id> --format csv --output rows.csv
notcrawl export-db --database <database-id> --format tsv --output rows.tsv
notcrawl export-db --all --dir exports/csv
```

Open output files only after loading the collection, pages and reference labels.
Write the bulk export index after all database exports succeed. This does not
guarantee atomic replacement on write failure.

The first columns are stable metadata:

- `page_id`
- `page_title`
- `url`

Remaining columns come from the database schema, with any extra row properties
appended alphabetically. Properties whose keys match `page_id`, `page_title`, or
`url` remain separate from the fixed metadata columns. Duplicate column names
are ordered by property key and disambiguated with that key. Desktop title
inference prefers `title`, `Name`, then `name`; other properties are considered
in key order so repeated exports choose the same fallback title and path.

Numeric property literals retain their archived precision and notation in CSV
and TSV, including number, numeric formula, numeric rollup, and unique-ID fields.
