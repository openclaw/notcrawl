package notionapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/openclaw/notcrawl/internal/notiontext"
	"github.com/openclaw/notcrawl/internal/store"
)

// pageBlocksMarker is the page_blocks cursor written after a complete block
// walk. It names the page revision (last_edited_time) that the walk fetched, so
// incremental sync can reuse a stored tree only for that exact revision.
// Archives written before this marker was versioned store "complete", which
// names no revision and is never trusted for reuse. Readers that only need to
// know that a complete walk happened keep checking for the marker's presence.
func pageBlocksMarker(lastEditedMS int64) string {
	if lastEditedMS <= 0 {
		return "rev:unknown"
	}
	return "rev:" + time.UnixMilli(lastEditedMS).UTC().Format(time.RFC3339Nano)
}

// revisionSettle is how long after a page's last_edited_time a block walk has to
// start before its marker may be reused. Notion reports last_edited_time to the
// minute, so an edit made later in that same minute leaves the revision
// unchanged; the second minute absorbs clock skew between Notion and this host.
const revisionSettle = 2 * time.Minute

// completedBlocksMarker is the marker for a complete walk that started at
// startedAt. A walk that began before its revision settled still proves the
// tree is complete, but the marker is flagged unsettled so incremental sync
// fetches the page once more instead of reusing it.
func completedBlocksMarker(lastEditedMS int64, startedAt time.Time) string {
	marker := pageBlocksMarker(lastEditedMS)
	if lastEditedMS > 0 && startedAt.Before(time.UnixMilli(lastEditedMS).Add(revisionSettle)) {
		return marker + ";unsettled"
	}
	return marker
}

// walkBlocks fetches the block tree of pageID. revision is the page's
// last_edited_time as enumerated for this fetch; a complete walk records it in
// the page_blocks marker.
func (c Client) walkBlocks(ctx context.Context, st *store.Store, pageID, parentID, spaceID string, revision int64) (int, []string, error) {
	startedAt := time.Now()
	syncedAt, err := st.NextSourceSyncAt(ctx, "block", SourceName)
	if err != nil {
		return 0, nil, err
	}
	count, warnings, err := c.walkBlocksAt(ctx, st, pageID, parentID, spaceID, syncedAt)
	if err != nil {
		return count, warnings, err
	}
	// A partial walk (some children batch was skipped, e.g. an unsupported
	// block type) must not retire blocks this run never got a chance to
	// re-fetch — otherwise a page that previously synced cleanly loses its
	// existing content the moment it gains one unfetchable block.
	if len(warnings) == 0 {
		if err := writePageBatch(ctx, st, func() error {
			if _, err := st.RetireSourcePageBlocksNotSyncedAt(ctx, SourceName, pageID, syncedAt); err != nil {
				return err
			}
			return st.SetSyncState(ctx, SourceName, "page_blocks", pageID, completedBlocksMarker(revision, startedAt))
		}); err != nil {
			return count, warnings, err
		}
	}
	return count, warnings, nil
}

// Each committed API batch includes its search projection; network requests
// and recursive traversal must remain outside this transaction.
func writePageBatch(ctx context.Context, st *store.Store, write func() error) error {
	return st.WithTransaction(ctx, func() error {
		return st.DeferPageFTS(ctx, write)
	})
}

func (c Client) walkBlocksAt(ctx context.Context, st *store.Store, pageID, parentID, spaceID string, syncedAt int64) (int, []string, error) {
	var count int
	var warnings []string
	cursor := ""
	seen := map[string]bool{}
	var displayOrder int64
	for {
		path := fmt.Sprintf("/blocks/%s/children?page_size=100", url.PathEscape(parentID))
		if cursor != "" {
			path += "&start_cursor=" + url.QueryEscape(cursor)
		}
		var resp obj
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			if isUnsupportedBlockChildrenError(err) {
				warnings = append(warnings, fmt.Sprintf(
					"Skipped children of block %s on page %s: %v", parentID, pageID, err))
				return count, warnings, nil
			}
			return count, warnings, err
		}
		var batch []store.Block
		var children []string
		items, err := listObjects(resp, "Notion block children")
		if err != nil {
			return count, warnings, err
		}
		for _, block := range items {
			typ := block.string("type")
			if strings.TrimSpace(typ) == "" {
				return count, warnings, fmt.Errorf("Notion block children returned an incomplete block: type must be a nonempty string")
			}
			typeBody := block[typ]
			if _, ok := typeBody.(map[string]any); !ok {
				return count, warnings, fmt.Errorf("Notion block children returned an incomplete block: type body must be an object")
			}
			if _, ok := block["has_children"].(bool); !ok {
				return count, warnings, fmt.Errorf("Notion block children returned an incomplete block: has_children must be a boolean")
			}
			for _, field := range []string{"archived", "in_trash"} {
				if value, exists := block[field]; exists {
					if _, ok := value.(bool); !ok {
						return count, warnings, fmt.Errorf("Notion block children returned an incomplete block: %s must be a boolean", field)
					}
				}
			}
			text := notiontext.Plain(typeBody)
			if typ == "code" {
				text = notiontext.CodeText(typeBody)
			}
			raw := notiontext.MarshalRaw(block)
			displayOrder++
			batch = append(batch, store.Block{
				ID:             block.string("id"),
				PageID:         pageID,
				SpaceID:        spaceID,
				ParentID:       parentID,
				ParentTable:    "block",
				Type:           typ,
				Text:           text,
				PropertiesJSON: marshalAny(typeBody),
				DisplayOrder:   displayOrder,
				CreatedTime:    parseTimeMS(block.string("created_time")),
				LastEditedTime: parseTimeMS(block.string("last_edited_time")),
				Alive:          !block.bool("archived") && !block.bool("in_trash"),
				Source:         SourceName,
				RawJSON:        raw,
				SyncedAt:       syncedAt,
			})
			if shouldFetchBlockChildren(block) {
				children = append(children, block.string("id"))
			}
		}
		if err := writePageBatch(ctx, st, func() error {
			for _, block := range batch {
				if err := st.UpsertBlock(ctx, block); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return count, warnings, err
		}
		count += len(batch)
		for _, childID := range children {
			n, childWarnings, err := c.walkBlocksAt(ctx, st, pageID, childID, spaceID, syncedAt)
			warnings = append(warnings, childWarnings...)
			if err != nil {
				return count, warnings, err
			}
			count += n
		}
		next, more, err := nextListCursor(resp, seen, "Notion block children")
		if err != nil {
			return count, warnings, err
		}
		if !more {
			return count, warnings, nil
		}
		cursor = next
	}
}

func shouldFetchBlockChildren(block obj) bool {
	if !block.bool("has_children") {
		return false
	}
	return !isSyncedBlockCopy(block)
}

func isSyncedBlockCopy(block obj) bool {
	if block.string("type") != "synced_block" {
		return false
	}
	body := block.mapObj("synced_block")
	if len(body) == 0 {
		return false
	}
	return len(body.mapObj("synced_from")) > 0
}

func (c Client) ingestComments(ctx context.Context, st *store.Store, pageID, spaceID string) (int, error) {
	var count int
	cursor := ""
	seen := map[string]bool{}
	for {
		path := "/comments?block_id=" + url.QueryEscape(pageID) + "&page_size=100"
		if cursor != "" {
			path += "&start_cursor=" + url.QueryEscape(cursor)
		}
		var resp obj
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			if isCommentEndpointDenied(err) {
				// Endpoint capability, not page sharing: stop comment calls for the
				// rest of this run only. Nothing is persisted, so the next run probes
				// again and a restored capability takes effect immediately.
				if c.commentsEndpointDenied != nil {
					*c.commentsEndpointDenied = true
				}
				return count, nil
			}
			if isIgnoredCommentError(err) {
				// A page-level denial or missing page is retried daily.
				return count, st.SetSyncState(ctx, SourceName, "page_comments_unavailable", pageID, time.Now().Format(time.RFC3339Nano))
			}
			return count, err
		}
		for _, item := range asSlice(resp["results"]) {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			comment := obj(m)
			createdBy := comment.mapObj("created_by")
			if err := st.UpsertComment(ctx, store.Comment{
				ID:             comment.string("id"),
				PageID:         pageID,
				SpaceID:        spaceID,
				ParentID:       pageID,
				Text:           notiontext.Plain(comment["rich_text"]),
				CreatedByID:    createdBy.string("id"),
				CreatedTime:    parseTimeMS(comment.string("created_time")),
				LastEditedTime: parseTimeMS(comment.string("last_edited_time")),
				Alive:          true,
				RawJSON:        notiontext.MarshalRaw(comment),
				Source:         SourceName,
				SyncedAt:       store.NowMS(),
			}); err != nil {
				return count, err
			}
			count++
		}
		next, more, err := nextListCursor(resp, seen, "Notion comments/list")
		if err != nil {
			return count, err
		}
		if !more {
			if err := st.ClearSyncState(ctx, SourceName, "page_comments_unavailable", pageID); err != nil {
				return count, err
			}
			return count, st.SetSyncState(ctx, SourceName, "page_comments", pageID, time.Now().Format(time.RFC3339Nano))
		}
		cursor = next
	}
}
