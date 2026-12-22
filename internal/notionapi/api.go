package notionapi

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/openclaw/notcrawl/internal/notiontext"
	"github.com/openclaw/notcrawl/internal/store"
)

const SourceName = "api"

type Client struct {
	BaseURL      string
	Version      string
	Token        string
	HTTP         *http.Client
	Trace        *slog.Logger
	Full         bool
	comments     *commentChecks
	pageIDs      map[string]bool
	revisions    map[string]pageRevision
	pendingWalks map[string]*blockWalk
	links        *childLinks
}

type Summary struct {
	Users               int
	Pages               int
	Blocks              int
	Comments            int
	Databases           int
	DatabaseRows        int
	Warnings            []string
	CommentsPending     int
	CommentsDeferred    int
	CommentsUnavailable int
	CommentAccessDenied bool
}

func (c Client) Sync(ctx context.Context, st *store.Store) (Summary, error) {
	if strings.TrimSpace(c.Token) == "" {
		return Summary{}, fmt.Errorf("missing Notion API token")
	}
	if c.BaseURL == "" {
		c.BaseURL = "https://api.notion.com/v1"
	}
	if c.Version == "" {
		c.Version = "2026-03-11"
	}
	c.HTTP = httpClientOrDefault(c.HTTP)
	var s Summary
	c.comments = &commentChecks{started: time.Now().UTC().Truncate(time.Second), due: make(map[string]commentCheck)}
	c.pageIDs = make(map[string]bool)
	c.revisions = make(map[string]pageRevision)
	c.pendingWalks = make(map[string]*blockWalk)
	complete := true
	started := time.Now()
	c.tracePhase("users", "started", started)
	users, err := c.listUsers(ctx)
	if err != nil {
		if !isRestrictedResourceError(err) {
			return s, err
		}
		s.Warnings = append(s.Warnings, "Notion API user listing is forbidden; continuing without user labels.")
	} else {
		for _, u := range users {
			raw := notiontext.MarshalRaw(u)
			if err := st.UpsertUser(ctx, store.User{
				ID: u.string("id"), Name: userName(u), Email: userEmail(u), RawJSON: raw, Source: SourceName, SyncedAt: store.NowMS(),
			}); err != nil {
				return s, err
			}
			s.Users++
		}
	}
	c.tracePhase("users", "finished", started, "users", s.Users)
	started = time.Now()
	c.tracePhase("pages", "started", started)
	pages, err := c.searchPages(ctx)
	if err != nil {
		return s, err
	}
	for _, page := range pages {
		c.pageIDs[page.string("id")] = true
	}
	c.links, err = c.indexChildLinks(ctx, st, pages)
	if err != nil {
		return s, err
	}
	for _, page := range pages {
		count, comments, warnings, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true, FetchComments: true})
		if err != nil {
			return s, err
		}
		s.Pages++
		if len(warnings) > 0 {
			complete = false
		}
		s.Blocks += count
		s.Comments += comments
		s.Warnings = append(s.Warnings, warnings...)
		c.tracePhase("pages", "progress", started, "pages", s.Pages, "blocks", s.Blocks, "comments", s.Comments)
	}
	c.tracePhase("pages", "finished", started, "pages", s.Pages, "blocks", s.Blocks, "comments", s.Comments)
	started = time.Now()
	c.tracePhase("collections", "started", started)
	collections, err := c.searchCollections(ctx)
	if err != nil {
		return s, err
	}
	discovery := collectionDiscovery{seenPages: c.pageIDs, summary: &s}
	for _, collection := range collections {
		rows, err := c.ingestCollection(ctx, st, collection, &discovery)
		if err != nil {
			return s, err
		}
		s.Databases++
		s.DatabaseRows += rows
		c.tracePhase("collections", "progress", started, "databases", s.Databases, "database_rows", s.DatabaseRows)
	}
	c.tracePhase("collections", "finished", started, "databases", s.Databases, "database_rows", s.DatabaseRows)
	for id := range c.links.unlocated {
		if c.pageIDs[id] {
			delete(c.links.unlocated, id)
		}
	}
	// A capped query cannot distinguish a missing row from a move. Keep
	// unresolved links for retry without rescanning every unchanged tree.
	if !discovery.incomplete {
		if err := c.checkUnlocatedChildren(ctx, st, &s); err != nil {
			return s, err
		}
	}
	if err := c.recheckComments(ctx, st, &s); err != nil {
		return s, err
	}
	complete = complete && !discovery.partialBlocks
	if err := c.finishPendingWalks(ctx, st, discovery.incomplete); err != nil {
		return s, err
	}
	complete = complete && len(c.pendingWalks) == 0
	switch {
	case discovery.incomplete:
		complete = false
		s.Warnings = append(s.Warnings, "Notion API collection query returned incomplete results. Keeping existing API pages.")
	case s.Pages == 0 && s.Databases == 0 && s.Blocks == 0 && s.Comments == 0:
		complete = false
		status, err := st.Status(ctx)
		if err != nil {
			return s, err
		}
		warning := "Notion API discovery returned zero pages, databases, blocks, and comments; check integration sharing and token scope."
		if status.Pages > 0 {
			warning = fmt.Sprintf("%s Existing local mirror still has %d pages.", warning, status.Pages)
		}
		s.Warnings = append(s.Warnings, warning)
	case len(c.pageIDs) == 0:
		complete = false
		s.Warnings = append(s.Warnings, "Notion API discovery returned databases but no pages or rows; keeping existing API pages.")
	}
	// Only a full, nonempty discovery can retire omitted pages. Keep the
	// source tombstones, fallback content, and search projections atomic.
	if err := writePageBatch(ctx, st, func() error {
		if complete {
			if err := st.RetireSourcePagesNotSeen(ctx, SourceName, c.pageIDs); err != nil {
				return err
			}
		}
		return st.SetSyncState(ctx, SourceName, "workspace", "default", time.Now().Format(time.RFC3339))
	}); err != nil {
		return s, err
	}
	s.CommentAccessDenied = c.comments.denied
	err = st.DB().QueryRowContext(ctx, `select
		count(*) filter (where coalesce(unixepoch(checked.cursor), 0) <= ?),
		count(denied.entity_id)
		from record_sources p
		left join sync_state checked on checked.source=p.source and checked.entity_type='page_comments' and checked.entity_id=p.record_id
		left join sync_state denied on denied.source=p.source and denied.entity_type='page_comments_unavailable' and denied.entity_id=p.record_id
		where p.record_table='page' and p.source='api' and p.alive=1`,
		c.comments.started.Add(-commentInterval).Unix()).Scan(&s.CommentsPending, &s.CommentsUnavailable)
	return s, err
}

func (c Client) listUsers(ctx context.Context) ([]obj, error) {
	var out []obj
	cursor := ""
	seen := map[string]bool{}
	for {
		path := "/users?page_size=100"
		if cursor != "" {
			path += "&start_cursor=" + url.QueryEscape(cursor)
		}
		var resp obj
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, err
		}
		for _, item := range asSlice(resp["results"]) {
			if m, ok := item.(map[string]any); ok {
				out = append(out, obj(m))
			}
		}
		next, more, err := nextListCursor(resp, seen, "Notion users/list")
		if err != nil {
			return nil, err
		}
		if !more {
			return out, nil
		}
		cursor = next
	}
}

func (c Client) searchPages(ctx context.Context) ([]obj, error) {
	return c.searchObjects(ctx, "page")
}

func (c Client) searchCollections(ctx context.Context) ([]obj, error) {
	return c.searchObjects(ctx, c.collectionSearchType())
}

func (c Client) searchObjects(ctx context.Context, objectType string) ([]obj, error) {
	var out []obj
	cursor := ""
	seen := map[string]bool{}
	for {
		body := obj{"page_size": 100, "filter": obj{"property": "object", "value": objectType}}
		if cursor != "" {
			body["start_cursor"] = cursor
		}
		var resp obj
		if err := c.do(ctx, http.MethodPost, "/search", body, &resp); err != nil {
			return nil, err
		}
		items, err := listObjects(resp, "Notion discovery")
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if typ := item.string("object"); typ != "" && typ != objectType {
				return nil, fmt.Errorf("Notion search returned an unexpected object type")
			}
			out = append(out, item)
		}
		next, more, err := nextListCursor(resp, seen, "Notion search")
		if err != nil {
			return nil, err
		}
		if !more {
			return out, nil
		}
		cursor = next
	}
}

type ingestPageOptions struct {
	CollectionID  string
	FetchBlocks   bool
	FetchComments bool
}

type pageRevision struct {
	edited         int64
	liveCollection string
}

// Since 2026-12-01 both discovery endpoints return title-only page
// properties. Retrieve the row before replacing any archived fields.
func (c Client) retrieveRow(ctx context.Context, id string, edited int64) (obj, error) {
	var row obj
	if err := c.do(ctx, http.MethodGet, "/pages/"+url.PathEscape(id), nil, &row); err != nil {
		return nil, err
	}
	parent := row.mapObj("parent")
	kind := parent.string("type")
	if row.string("object") != "page" || row.string("id") != id ||
		parseTimeMS(row.string("last_edited_time")) < edited || len(row.mapObj("properties")) == 0 ||
		kind == "" || (kind != "workspace" && parent.string(kind) == "") {
		return nil, fmt.Errorf("Notion returned an incomplete or mismatched database row")
	}
	return row, nil
}

func (c Client) ingestPage(ctx context.Context, st *store.Store, page obj, opts ingestPageOptions) (blockCount int, commentCount int, warnings []string, err error) {
	id := page.string("id")
	collectionID := opts.CollectionID
	listedParent := page.mapObj("parent").string("type")
	isRow := collectionID != "" || listedParent == "data_source_id" || listedParent == "database_id"
	if c.Version >= "2026-12-01" && isRow && !page.bool("archived") && !page.bool("in_trash") {
		edited := parseTimeMS(page.string("last_edited_time"))
		// Search and a collection query often list the same revision.
		prev := c.revisions[id]
		if collectionID != "" && prev.liveCollection == collectionID && edited > 0 && prev.edited >= edited {
			return 0, 0, nil, nil
		}
		page, err = c.retrieveRow(ctx, id, edited)
		if err != nil {
			return 0, 0, nil, err
		}
		// The page may have moved since discovery.
		collectionID = ""
	}
	raw := notiontext.MarshalRaw(page)
	props := marshalAny(page["properties"])
	parent := page.mapObj("parent")
	parentType := parent.string("type")
	parentID := parent.string(parentType)
	if parentID == "" {
		parentID = cmp.Or(parent.string("page_id"), parent.string("data_source_id"), parent.string("database_id"), parent.string("block_id"))
	}
	if collectionID == "" && (parentType == "database_id" || parentType == "data_source_id") {
		collectionID = parentID
	}
	spaceID := parent.string("workspace")
	p := store.Page{
		ID:             page.string("id"),
		SpaceID:        spaceID,
		ParentID:       parentID,
		ParentTable:    parentType,
		CollectionID:   collectionID,
		Title:          titleFromAPIPage(page),
		URL:            page.string("url"),
		PropertiesJSON: props,
		CreatedTime:    parseTimeMS(page.string("created_time")),
		LastEditedTime: parseTimeMS(page.string("last_edited_time")),
		Alive:          !page.bool("archived") && !page.bool("in_trash"),
		Source:         SourceName,
		RawJSON:        raw,
		SyncedAt:       store.NowMS(),
	}
	if p.Title == "" {
		p.Title = "Untitled"
	}
	// A tombstone removes the live API copy. Keep this run's newest
	// revision across both discovery paths, including deletions.
	if c.revisions != nil {
		if c.revisions[p.ID].edited > p.LastEditedTime {
			return 0, 0, nil, nil
		}
		revision := pageRevision{edited: p.LastEditedTime}
		if p.Alive {
			revision.liveCollection = p.CollectionID
		}
		c.revisions[p.ID] = revision
	}
	if !p.Alive {
		delete(c.pendingWalks, p.ID)
		if c.comments != nil {
			delete(c.comments.due, p.ID)
		}
		if c.links != nil {
			delete(c.links.reused, p.ID)
			if children := c.links.previous[p.ID]; len(children) > 0 {
				// A moved child may still have cached content under this
				// tombstone. Wait for its independent walk before retiring it.
				c.pendingWalks[p.ID] = &blockWalk{retire: &p, listedChildren: children}
				return 0, 0, nil, nil
			}
		}
		return 0, 0, nil, retirePage(ctx, st, p)
	}
	if pending := c.pendingWalks[p.ID]; pending != nil && pending.retire != nil {
		delete(c.pendingWalks, p.ID)
		opts.FetchBlocks, opts.FetchComments = true, true
	}
	old, ok, err := st.PageForSource(ctx, p.ID, SourceName)
	if err != nil {
		return 0, 0, nil, err
	}
	// A collection query can observe an edit after page search. Refresh the
	// body for the new revision, but never roll back a newer search result.
	if opts.CollectionID != "" && !opts.FetchBlocks {
		if !ok || old.LastEditedTime != p.LastEditedTime {
			opts.FetchBlocks, opts.FetchComments = true, true
		}
	}
	unchanged := !c.Full && ok && old.Alive && old.LastEditedTime == p.LastEditedTime
	if unchanged && opts.FetchBlocks {
		reuse, err := c.canReuseBlocks(ctx, st, p)
		if err != nil {
			return 0, 0, nil, err
		}
		opts.FetchBlocks = !reuse
		if reuse && c.links != nil && len(c.links.unlocated) > 0 {
			c.links.reused[p.ID] = true
		}
		// A block retry for the same revision must respect the independent
		// daily schedule, including page-level permission denials.
		if opts.FetchComments {
			opts.FetchComments, err = c.checkCommentsDue(ctx, st, p)
			if err != nil {
				return 0, 0, nil, err
			}
		}
	}
	if err := writePageBatch(ctx, st, func() error {
		if opts.FetchBlocks {
			delete(c.pendingWalks, p.ID)
			if c.links != nil {
				delete(c.links.reused, p.ID)
			}
			if err := st.ClearSyncState(ctx, SourceName, "page_blocks", p.ID); err != nil {
				return err
			}
		}
		// Invalidate before fetching so an interruption after the block
		// walk cannot leave the previous revision's comments fresh.
		if opts.FetchBlocks && !unchanged {
			for _, kind := range []string{"page_comments", "page_comments_unavailable"} {
				if err := st.ClearSyncState(ctx, SourceName, kind, p.ID); err != nil {
					return err
				}
			}
			if c.comments != nil {
				delete(c.comments.due, p.ID)
			}
		}
		return st.UpsertPage(ctx, p)
	}); err != nil {
		return 0, 0, nil, err
	}
	var blocks, comments int
	var blockWarnings []string
	if opts.FetchBlocks {
		blocks, blockWarnings, err = c.walkBlocks(ctx, st, p.ID, p.ID, p.SpaceID, p.LastEditedTime)
		if err != nil {
			return 0, 0, nil, err
		}
		warnings = append(warnings, blockWarnings...)
	}
	if opts.FetchComments && (c.comments == nil || !c.comments.denied) {
		comments, err = c.ingestComments(ctx, st, p.ID, p.SpaceID)
		if err != nil {
			return 0, 0, warnings, err
		}
	}
	return blocks, comments, warnings, nil
}

func retirePage(ctx context.Context, st *store.Store, p store.Page) error {
	return writePageBatch(ctx, st, func() error {
		for _, kind := range []string{"page_blocks", "page_comments", "page_comments_unavailable"} {
			if err := st.ClearSyncState(ctx, SourceName, kind, p.ID); err != nil {
				return err
			}
		}
		if err := st.UpsertPage(ctx, p); err != nil {
			return err
		}
		if _, err := st.RetireSourcePageBlocks(ctx, SourceName, p.ID); err != nil {
			return err
		}
		_, err := st.RetireSourcePageComments(ctx, SourceName, p.ID)
		return err
	})
}

// Even matching metadata can be ahead of the stored blocks in a legacy
// archive. Only a complete walk that named this revision proves coverage.
func (c Client) canReuseBlocks(ctx context.Context, st *store.Store, p store.Page) (bool, error) {
	if p.LastEditedTime <= 0 {
		return false, nil
	}
	marker, ok, err := st.SyncStateCursor(ctx, SourceName, "page_blocks", p.ID)
	if err != nil || !ok {
		return false, err
	}
	return marker == pageBlocksMarker(p.LastEditedTime) && (c.links == nil || !c.links.refresh[p.ID]), nil
}
