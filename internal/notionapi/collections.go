package notionapi

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/openclaw/notcrawl/internal/notiontext"
	"github.com/openclaw/notcrawl/internal/store"
)

type collectionDiscovery struct {
	seenPages     map[string]bool
	incomplete    bool
	partialBlocks bool
	summary       *Summary
}

func (c Client) ingestCollection(ctx context.Context, st *store.Store, collection obj, discovery *collectionDiscovery) (int, error) {
	id := collection.string("id")
	raw := notiontext.MarshalRaw(collection)
	parent := collection.mapObj("parent")
	if len(parent) == 0 {
		parent = collection.mapObj("database_parent")
	}
	parentID := cmp.Or(parent.string("database_id"), parent.string("page_id"), parent.string("block_id"), parent.string("workspace"))
	name := notiontext.Plain(collection["title"])
	if name == "" {
		name = id
	}
	if err := st.UpsertCollection(ctx, store.Collection{
		ID:          id,
		SpaceID:     parent.string("workspace"),
		ParentID:    parentID,
		ParentTable: parent.string("type"),
		Name:        name,
		SchemaJSON:  marshalAny(collection["properties"]),
		FormatJSON:  marshalAny(collection),
		RawJSON:     raw,
		Source:      SourceName,
		SyncedAt:    store.NowMS(),
	}); err != nil {
		return 0, err
	}
	if err := st.UpsertRawRecord(ctx, store.RawRecord{
		Source: SourceName, RecordTable: c.collectionSearchType(), RecordID: id, ParentID: parentID,
		SpaceID: parent.string("workspace"), RawJSON: raw, SyncedAt: store.NowMS(),
	}); err != nil {
		return 0, err
	}
	return c.queryCollection(ctx, st, id, discovery)
}

func (c Client) queryCollection(ctx context.Context, st *store.Store, collectionID string, discovery *collectionDiscovery) (int, error) {
	var count int
	cursor := ""
	seen := map[string]bool{}
	for {
		body := obj{"page_size": 100}
		if cursor != "" {
			body["start_cursor"] = cursor
		}
		var resp obj
		path := fmt.Sprintf("%s/%s/query", c.collectionQueryBasePath(), url.PathEscape(collectionID))
		if err := c.do(ctx, http.MethodPost, path, body, &resp); err != nil {
			return count, err
		}
		items, err := listObjects(resp, "Notion discovery")
		if err != nil {
			return count, err
		}
		// A capped query can still return usable rows and a next cursor.
		if resp.mapObj("request_status").string("type") == "incomplete" {
			discovery.incomplete = true
		}
		for _, item := range items {
			if itemType := item.string("object"); itemType != "" && itemType != "page" {
				if itemType == c.collectionSearchType() {
					if _, err := c.ingestCollection(ctx, st, item, discovery); err != nil {
						return count, err
					}
				} else {
					return count, fmt.Errorf("Notion collection query returned an unexpected object type")
				}
				continue
			}
			// Search can omit a visible row. Give it the same coverage as a
			// search hit, without walking shared results twice.
			id := item.string("id")
			missing := !discovery.seenPages[id]
			blocks, comments, warnings, err := c.ingestPage(ctx, st, item, ingestPageOptions{
				CollectionID: collectionID, FetchBlocks: missing, FetchComments: missing,
			})
			if err != nil {
				return count, err
			}
			discovery.seenPages[id] = true
			discovery.summary.Blocks += blocks
			discovery.summary.Comments += comments
			discovery.summary.Warnings = append(discovery.summary.Warnings, warnings...)
			discovery.partialBlocks = discovery.partialBlocks || len(warnings) != 0
			count++
		}
		next, more, err := nextListCursor(resp, seen, "Notion collection query")
		if err != nil {
			return count, err
		}
		if !more {
			return count, nil
		}
		cursor = next
	}
}

func (c Client) collectionSearchType() string {
	if c.usesDataSourceAPI() {
		return "data_source"
	}
	return "database"
}

func (c Client) collectionQueryBasePath() string {
	if c.usesDataSourceAPI() {
		return "/data_sources"
	}
	return "/databases"
}

func (c Client) usesDataSourceAPI() bool {
	return c.Version >= "2025-09-03"
}
