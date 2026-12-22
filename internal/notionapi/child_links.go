package notionapi

import (
	"context"

	"github.com/openclaw/notcrawl/internal/store"
)

type childLinks struct {
	refresh   map[string]bool
	previous  map[string][]string
	unlocated map[string]bool
	reused    map[string]bool
}

// A child's title and location can change without advancing its parent's
// revision. Compare both sides before any walk can move the cached link.
func (c Client) indexChildLinks(ctx context.Context, st *store.Store, pages []obj) (*childLinks, error) {
	links := make(map[string]obj)
	for _, page := range pages {
		parent := page.mapObj("parent")
		if !page.bool("archived") && !page.bool("in_trash") && (parent.string("page_id") != "" || parent.string("block_id") != "") {
			links[page.string("id")] = page
		}
	}
	index := &childLinks{
		refresh: make(map[string]bool), previous: make(map[string][]string),
		unlocated: make(map[string]bool), reused: make(map[string]bool),
	}
	rows, err := st.DB().QueryContext(ctx, `select id, page_id, parent_id, coalesce(text,'') from blocks
		where source = ? and alive = 1 and type = 'child_page'`, SourceName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, owner, parentID, title string
		if err := rows.Scan(&id, &owner, &parentID, &title); err != nil {
			return nil, err
		}
		index.previous[owner] = append(index.previous[owner], id)
		if !c.pageIDs[id] {
			index.unlocated[id] = true
		}
		page, found := links[id]
		parent := page.mapObj("parent")
		if !found || (parent.string("page_id") != parentID && parent.string("block_id") != parentID) {
			// Missing children must be walked under the parent until
			// independent discovery covers them again.
			index.refresh[owner] = true
			continue
		}
		if titleFromAPIPage(page) != title {
			index.refresh[owner] = true
		}
		delete(links, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, page := range links {
		parent := page.mapObj("parent")
		owner := parent.string("page_id")
		if owner == "" {
			if err := st.DB().QueryRowContext(ctx, `select coalesce(max(page_id),'') from blocks where id=? and source=? and alive=1`,
				parent.string("block_id"), SourceName).Scan(&owner); err != nil {
				return nil, err
			}
		}
		if owner != "" {
			index.refresh[owner] = true
		} else {
			// Search names the containing block but not its page. A move
			// under a new block requires checking cached destinations too.
			index.unlocated[parent.string("block_id")] = true
		}
	}
	// Partial moves can commit a link under its new owner while descendants
	// remain under the former one. Recover that dependency on every retry.
	edges, err := st.DB().QueryContext(ctx, `select distinct b.page_id, p.page_id
		from blocks b join blocks p on p.id=b.parent_id
		where b.source='api' and p.source='api' and b.alive=1 and p.alive=1
		and b.page_id<>b.parent_id and b.page_id<>p.page_id`)
	if err != nil {
		return nil, err
	}
	defer edges.Close()
	for edges.Next() {
		var old, current string
		if err := edges.Scan(&old, &current); err != nil {
			return nil, err
		}
		index.previous[old] = append(index.previous[old], current)
		index.refresh[old], index.refresh[current] = true, true
	}
	if err := edges.Err(); err != nil {
		return nil, err
	}
	// A former top-level page may have moved under a cached page without
	// appearing in search. Collection discovery may still locate it.
	live, err := st.DB().QueryContext(ctx, `select record_id from record_sources
		where record_table='page' and source='api' and alive=1`)
	if err != nil {
		return nil, err
	}
	defer live.Close()
	for live.Next() {
		var id string
		if err := live.Scan(&id); err != nil {
			return nil, err
		}
		if !c.pageIDs[id] {
			index.unlocated[id] = true
		}
	}
	return index, live.Err()
}

// If a cached page disappears from both its old parent and
// discovery, a move and a deletion look identical. Check the trees that
// would otherwise be reused before retiring the old parent's copy.
func (c Client) checkUnlocatedChildren(ctx context.Context, st *store.Store, s *Summary) error {
	for id := range c.links.reused {
		if len(c.links.unlocated) == 0 {
			break
		}
		p, ok, err := st.PageForSource(ctx, id, SourceName)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := writePageBatch(ctx, st, func() error {
			return st.ClearSyncState(ctx, SourceName, "page_blocks", id)
		}); err != nil {
			return err
		}
		n, warnings, err := c.walkBlocks(ctx, st, id, id, p.SpaceID, p.LastEditedTime)
		if err != nil {
			return err
		}
		s.Blocks += n
		s.Warnings = append(s.Warnings, warnings...)
	}
	return nil
}
