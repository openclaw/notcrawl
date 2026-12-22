package notionapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The same page can show up in search and a later collection query at
// different revisions. Collection-only rows must be covered as well.
func TestIncrementalSyncTracksPageChanges(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	rev, rowRev := revisionA, revisionA
	parent, deleted, interrupt := "home", false, false
	capped := false
	fetches := map[string]int{}
	fixture := discoveryFixture{collections: true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list := func(items ...obj) {
			if items == nil {
				items = []obj{}
			}
			_ = json.NewEncoder(w).Encode(obj{"results": items, "has_more": false})
		}
		page := func(id, revision string) obj {
			p := discoveryPage(id)
			p["last_edited_time"] = revision
			p["parent"] = obj{"type": "page_id", "page_id": parent}
			return p
		}
		switch r.URL.Path {
		case "/search":
			var body obj
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.mapObj("filter").string("value") != "page" {
				list(obj{"object": "data_source", "id": "collection"})
				return
			}
			p := page("p", rev)
			p["in_trash"] = deleted
			list(p, page("stable", revisionA))
		case "/data_sources/collection/query":
			if capped {
				_ = json.NewEncoder(w).Encode(obj{"results": []obj{}, "has_more": false, "request_status": obj{"type": "incomplete"}})
				return
			}
			row := page("p", rowRev)
			if deleted || rowRev == revisionA && rev == revisionB {
				// A stale collection result disagrees with the newer search
				// result, in both the deletion and restoration directions.
				row["last_edited_time"] = revisionA
				row["in_trash"] = !deleted
			}
			list(row, page("row", revisionA))
		case "/blocks/p/children":
			fetches["p"]++
			if interrupt {
				_ = json.NewEncoder(w).Encode(obj{"results": []obj{{"id": "partial", "type": "paragraph", "paragraph": obj{}, "has_children": true}}, "has_more": false})
				return
			}
			body := max(rowRev, rev)
			list(obj{"id": "b1", "type": "paragraph", "has_children": false, "paragraph": obj{"rich_text": []obj{{"plain_text": body}}}})
		case "/blocks/partial/children":
			http.Error(w, "interruption", http.StatusTeapot)
		case "/blocks/stable/children", "/blocks/row/children":
			fetches[r.URL.Path]++
			fixture.serve(w, r)
		default:
			fixture.serve(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}
	syncPages := func(wantFetches int) {
		t.Helper()
		if _, err := client.Sync(ctx, st); err != nil {
			t.Fatal(err)
		}
		if fetches["p"] != wantFetches {
			t.Fatalf("unexpected walks: %v, want %d for p", fetches, wantFetches)
		}
	}
	syncPages(1)
	assertDiscoveryPage(t, st, "row", true)
	capped = true
	syncPages(1)
	assertDiscoveryPage(t, st, "row", true)
	capped = false
	parent = "moved"
	syncPages(1)
	if p, ok, err := st.PageForSource(ctx, "p", SourceName); err != nil || !ok || p.ParentID != parent {
		t.Fatalf("move lost: %+v %v", p, err)
	}
	rowRev = revisionB
	syncPages(2)
	if got := storedBlockText(t, st); got != revisionB {
		t.Fatalf("missed edit during sync: %s", got)
	}
	rev = revisionB
	syncPages(2)
	deleted = true
	syncPages(2)
	if got := storedBlocksMarker(t, st); got != "" {
		t.Fatalf("deleted page retained marker %q", got)
	}
	if _, ok, err := st.PageForSource(ctx, "p", SourceName); err != nil || ok {
		t.Fatalf("deleted page still live: %v %v", ok, err)
	}
	deleted, rowRev = false, revisionA
	syncPages(3)
	if got := storedBlockText(t, st); got != revisionB {
		t.Fatalf("restore lost body: %s", got)
	}
	rev, rowRev, interrupt = "2026-01-03T00:00:00Z", "2026-01-03T00:00:00Z", true
	if _, err := client.Sync(ctx, st); err == nil || storedBlocksMarker(t, st) != "" {
		t.Fatalf("interrupted sync claimed completion: %v", err)
	}
	interrupt = false
	syncPages(5)
	syncPages(5)
	if got := storedBlockText(t, st); got != rev {
		t.Fatalf("retry failed: %s", got)
	}
	if fetches["/blocks/stable/children"] != 1 || fetches["/blocks/row/children"] != 1 {
		t.Fatalf("unchanged pages refetched: %v", fetches)
	}
	client.Full = true
	syncPages(6)
	if fetches["/blocks/stable/children"] != 2 || fetches["/blocks/row/children"] != 2 {
		t.Fatalf("full refresh missed a page: %v", fetches)
	}
}

func TestIncrementalPartialRowWalkPreservesOmittedPages(t *testing.T) {
	f := &discoveryFixture{pages: []string{"omitted"}}
	client, st := newDiscoveryTest(t, f)
	ctx := context.Background()
	if _, err := client.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	f.pages, f.rows, f.collections, f.failure = nil, []string{"row"}, true, "partial-blocks"
	s, err := client.Sync(ctx, st)
	if err != nil || len(s.Warnings) == 0 {
		t.Fatalf("partial row walk: %+v, %v", s, err)
	}
	assertDiscoveryPage(t, st, "omitted", true)
	f.failure = ""
	if _, err := client.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	assertDiscoveryPage(t, st, "omitted", false)
	assertDiscoveryPage(t, st, "row", true)
}

func TestIncrementalUnlistedChildRequiresParentWalk(t *testing.T) {
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	listChild, failChild, unrelatedPartial := true, false, false
	body := "original"
	walks := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []obj{}
		switch r.URL.Path {
		case "/search":
			var request obj
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if request.mapObj("filter").string("value") == "page" {
				items = append(items, obj{"id": "p", "last_edited_time": revisionA, "in_trash": failChild})
				if listChild {
					child := obj{"id": "child", "last_edited_time": revisionB, "parent": obj{"type": "page_id", "page_id": "p"}}
					if failChild || unrelatedPartial {
						child["parent"] = obj{"type": "workspace", "workspace": true}
					}
					items = append(items, child)
				}
				if unrelatedPartial {
					items = append(items, obj{"id": "unrelated", "last_edited_time": revisionB})
				}
			}
		case "/blocks/p/children":
			walks++
			if failChild || unrelatedPartial {
				break
			}
			items = append(items, obj{"id": "child", "type": "child_page", "child_page": obj{}, "has_children": true})
		case "/blocks/unrelated/children":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(obj{"code": "validation_error", "message": "Block type not supported via the API"})
			return
		case "/blocks/child/children":
			if failChild {
				http.Error(w, "interruption", http.StatusTeapot)
				return
			}
			if !listChild {
				items = append(items, obj{"id": "removed", "type": "paragraph", "paragraph": obj{}, "has_children": false})
			}
			items = append(items, obj{"id": "b1", "type": "paragraph", "paragraph": obj{"rich_text": []obj{{"plain_text": body}}}, "has_children": false})
		}
		_ = json.NewEncoder(w).Encode(obj{"results": items, "has_more": false})
	}))
	t.Cleanup(server.Close)
	client := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}
	check := func(wantPage string, wantWalks int) {
		t.Helper()
		if _, err := client.Sync(ctx, st); err != nil {
			t.Fatal(err)
		}
		var page, text string
		err := st.DB().QueryRow("select page_id, text from blocks where id='b1' and alive=1").Scan(&page, &text)
		if err != nil || text != body || page != wantPage || walks != wantWalks {
			t.Fatalf("page=%s text=%s walks=%d err=%v", page, text, walks, err)
		}
	}
	check("child", 1)
	check("child", 1)
	listChild = false
	check("p", 2)
	body = "edited independently"
	check("p", 3)
	listChild, failChild = true, true
	if _, err := client.Sync(ctx, st); err == nil {
		t.Fatal("expected child walk to fail")
	}
	if live, err := st.RecordHasLiveSource(ctx, "block", "removed", SourceName); err != nil || !live {
		t.Fatalf("failed child walk retired a cached block: live=%t err=%v", live, err)
	}
	// An unrelated incomplete walk must not block the successful handoff.
	failChild, unrelatedPartial = false, true
	check("child", 4)
	check("child", 4)
	if live, err := st.RecordHasLiveSource(ctx, "block", "removed", SourceName); err != nil || live {
		t.Fatalf("deleted nested block survived ownership change: live=%t err=%v", live, err)
	}
}

func TestIncrementalChildRenameAndMoveRefreshParentLinks(t *testing.T) {
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	parent, title := "a", "original"
	listed, failChild := true, false
	walks := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []obj{}
		switch r.URL.Path {
		case "/search":
			var request obj
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			if request.mapObj("filter").string("value") == "page" {
				// Visit the new parent before the old one, and keep both revisions stable.
				items = append(items, obj{"id": "b", "last_edited_time": revisionA}, obj{"id": "a", "last_edited_time": revisionA},
					obj{"id": "child", "last_edited_time": revisionA, "parent": obj{"type": "page_id", "page_id": parent},
						"properties": obj{"Name": obj{"type": "title", "title": []obj{{"plain_text": title}}}}})
			}
			if !listed && len(items) > 0 {
				items = items[:2]
			}
		case "/blocks/child/children":
			if failChild {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(obj{"code": "validation_error", "message": "Block type not supported via the API"})
				return
			}
			items = append(items, obj{"id": "text", "type": "paragraph", "paragraph": obj{}, "has_children": false})
		case "/blocks/a/children", "/blocks/b/children":
			id := strings.Split(r.URL.Path, "/")[2]
			walks[id]++
			if id == parent {
				items = append(items, obj{"id": "child", "type": "child_page", "has_children": true, "child_page": obj{"title": title}})
			}
		}
		_ = json.NewEncoder(w).Encode(obj{"results": items, "has_more": false})
	}))
	t.Cleanup(server.Close)
	client := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}
	check := func(a, b int) {
		t.Helper()
		if _, err := client.Sync(ctx, st); err != nil {
			t.Fatal(err)
		}
		var owner, text, parentID string
		err := st.DB().QueryRow("select b.page_id, b.text, p.parent_id from blocks b join pages p on p.id=b.id where b.id='child' and b.alive=1").Scan(&owner, &text, &parentID)
		if err != nil || owner != parent || (listed && parentID != parent) || text != title || walks["a"] != a || walks["b"] != b {
			t.Fatalf("owner=%q parent=%q title=%q walks=%v err=%v", owner, parentID, text, walks, err)
		}
	}
	check(1, 1)
	title = "renamed"
	check(2, 1)
	parent = "b"
	check(3, 2)
	check(3, 2)
	// Search omits the child during a later move. The old link disappears
	// but neither parent revision identifies the new owner.
	listed = false
	parent = "a"
	check(4, 3)
	parent, failChild = "b", true
	for range 2 {
		if s, err := client.Sync(ctx, st); err != nil || len(s.Warnings) == 0 {
			t.Fatalf("partial child move: %+v %v", s, err)
		}
		if live, err := st.RecordHasLiveSource(ctx, "block", "text", SourceName); err != nil || !live {
			t.Fatalf("cached child lost on repeated interruption: %v %v", live, err)
		}
	}
	failChild = false
	if _, err := client.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	var owner string
	if err := st.DB().QueryRow("select page_id from blocks where id='text' and alive=1").Scan(&owner); err != nil || owner != parent {
		t.Fatalf("child move did not recover: %q %v", owner, err)
	}
}

func TestIncrementalMoveFromTopLevelWhenSearchOmitsChild(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	moved := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []obj{}
		switch r.URL.Path {
		case "/search":
			var req obj
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if req.mapObj("filter").string("value") == "page" {
				items = append(items, obj{"id": "p", "last_edited_time": revisionA})
				if !moved {
					items = append(items, obj{"id": "child", "last_edited_time": revisionA})
				}
			}
		case "/blocks/p/children":
			if moved {
				items = append(items, obj{"id": "child", "type": "child_page", "child_page": obj{}, "has_children": true})
			}
		case "/blocks/child/children":
			items = append(items, obj{"id": "b1", "type": "paragraph", "paragraph": obj{"rich_text": []obj{{"plain_text": "retained"}}}, "has_children": false})
		}
		_ = json.NewEncoder(w).Encode(obj{"results": items, "has_more": false})
	}))
	t.Cleanup(server.Close)
	client := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}
	if _, err := client.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	moved = true
	if _, err := client.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	if text := storedBlockText(t, st); text != "retained" {
		t.Fatalf("moved child lost: %s", text)
	}
}
