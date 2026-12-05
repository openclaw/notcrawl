package notionapi

import (
	"context"
	"fmt"
	"github.com/openclaw/notcrawl/internal/store"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIncrementalCommentsRetryAndIndependentExpiry(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	blocks, comments := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/comments" {
			comments++
			if comments == 1 {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"code":"validation_error","message":"synthetic failure"}`)
				return
			}
		} else {
			blocks++
		}
		fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture", Incremental: true}
	page := obj{"id": "p1", "last_edited_time": "2026-01-01T00:00:00Z", "parent": map[string]any{"type": "workspace"}}
	opts := ingestPageOptions{FetchBlocks: true, FetchComments: true}
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err == nil {
		t.Fatal("must fail first comment request")
	}
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err != nil {
		t.Fatal(err)
	}
	if blocks != 1 || comments != 2 {
		t.Fatalf("retry: blocks=%d comments=%d", blocks, comments)
	}
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err != nil {
		t.Fatal(err)
	}
	if blocks != 1 || comments != 2 {
		t.Fatal("fresh unchanged content fetched again")
	}
	if err := st.SetSyncState(ctx, SourceName, "page_comments", "p1", time.Now().Add(-25*time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err != nil {
		t.Fatal(err)
	}
	if blocks != 1 || comments != 3 {
		t.Fatal("comment-only changes cannot be discovered")
	}
	page["last_edited_time"] = "2026-01-02T00:00:00Z"
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err != nil {
		t.Fatal(err)
	}
	if blocks != 2 || comments != 4 {
		t.Fatal("changed page must refetch content")
	}
	page["last_edited_time"] = "2026-01-03T00:00:00Z"
	if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{CollectionID: "db1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.ingestPage(ctx, st, page, opts); err != nil {
		t.Fatal(err)
	}
	if blocks != 3 || comments != 5 {
		t.Fatal("collection metadata hid a changed block revision")
	}
}

func TestIncrementalBudgetDoesNotMarkDeferredCommentsComplete(t *testing.T) {
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	p := store.Page{ID: "p", Alive: true, Source: SourceName, LastEditedTime: parseTimeMS("2026-01-01T00:00:00Z"), SyncedAt: store.NowMS()}
	if err := st.UpsertPage(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncState(ctx, SourceName, "page_blocks", p.ID, pageBlocksMarker(p.LastEditedTime)); err != nil {
		t.Fatal(err)
	}
	budget := 0
	c := Client{Incremental: true, commentBudget: &budget}
	if _, _, _, err := c.ingestPage(ctx, st, obj{"id": "p", "last_edited_time": "2026-01-01T00:00:00Z"}, ingestPageOptions{FetchBlocks: true, FetchComments: true}); err != nil {
		t.Fatal(err)
	}
	done, err := st.HasSyncState(ctx, SourceName, "page_comments", "p")
	if err != nil || done {
		t.Fatal("deferred comments falsely complete")
	}
}

func TestEndpointCommentPermissionDenialAvoidsRepeatedCalls(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	requests := 0
	denied := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/comments" {
			requests++
			w.WriteHeader(403)
			fmt.Fprint(w, `{"code":"restricted_resource","message":"Insufficient permissions for this endpoint."}`)
			return
		}
		fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture", commentsEndpointDenied: &denied}
	for _, id := range []string{"a", "b"} {
		if _, _, _, err := c.ingestPage(ctx, st, obj{"id": id}, ingestPageOptions{FetchComments: true}); err != nil {
			t.Fatal(err)
		}
		done, err := st.HasSyncState(ctx, SourceName, "page_comments", id)
		if err != nil || done {
			t.Fatal("denied comments marked complete")
		}
		backoff, err := st.HasSyncState(ctx, SourceName, "page_comments_unavailable", id)
		if err != nil || backoff {
			t.Fatal("endpoint denial persisted a daily page backoff")
		}
	}
	if requests != 1 || !denied {
		t.Fatalf("requests=%d denied=%v", requests, denied)
	}
}
