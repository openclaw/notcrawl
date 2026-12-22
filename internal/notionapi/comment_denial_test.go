package notionapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// commentAccessServer serves one workspace page with an empty block tree and
// answers /comments according to *commentMode: "endpoint-denied",
// "page-denied", or "allowed" (one synthetic comment).
func commentAccessServer(t *testing.T, commentMode *string, blockFetches, commentFetches *int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/users":
			fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
		case r.URL.Path == "/search":
			var body struct {
				Filter struct {
					Value string `json:"value"`
				} `json:"filter"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode search body: %v", err)
			}
			if body.Filter.Value != "page" {
				fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
				return
			}
			fmt.Fprint(w, `{"object":"list","results":[{"object":"page","id":"p1","last_edited_time":"2026-01-01T00:00:00Z","parent":{"type":"workspace","workspace":true},"properties":{}}],"has_more":false}`)
		case r.URL.Path == "/comments":
			*commentFetches++
			switch *commentMode {
			case "endpoint-denied":
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"object":"error","status":403,"code":"restricted_resource","message":"Insufficient permissions for this endpoint."}`)
			case "page-denied":
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"object":"error","status":404,"code":"object_not_found","message":"Could not find block."}`)
			default:
				fmt.Fprint(w, `{"object":"list","results":[{"id":"c1","rich_text":[{"type":"text","plain_text":"Synthetic comment","text":{"content":"Synthetic comment"}}],"created_by":{"id":"u1"},"created_time":"2026-01-01T00:00:00Z","last_edited_time":"2026-01-01T00:00:00Z"}],"has_more":false}`)
			}
		default:
			*blockFetches++
			fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestEndpointCommentDenialDoesNotSuppressNextRunProbe(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	mode, blocks, comments := "endpoint-denied", 0, 0
	server := commentAccessServer(t, &mode, &blocks, &comments)
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}

	s, err := c.Sync(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if !s.CommentAccessDenied || s.CommentsUnavailable != 0 || comments != 1 {
		t.Fatalf("run 1: denied=%v unavailable=%d comment requests=%d", s.CommentAccessDenied, s.CommentsUnavailable, comments)
	}
	if backoff, err := st.HasSyncState(ctx, SourceName, "page_comments_unavailable", "p1"); err != nil || backoff {
		t.Fatalf("endpoint denial persisted a page backoff: %v %v", backoff, err)
	}

	// The integration regains the comments capability before the next run.
	mode = "allowed"
	blocksBefore := blocks
	s, err = c.Sync(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if blocks != blocksBefore {
		t.Fatalf("run 2 refetched unchanged blocks: %d -> %d", blocksBefore, blocks)
	}
	if comments != 2 || s.Comments != 1 || s.CommentAccessDenied {
		t.Fatalf("run 2 did not probe comments: requests=%d stored=%d denied=%v", comments, s.Comments, s.CommentAccessDenied)
	}
	stored, err := st.PageComments(ctx, "p1")
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored comments=%d err=%v", len(stored), err)
	}
	if done, err := st.HasSyncState(ctx, SourceName, "page_comments", "p1"); err != nil || !done {
		t.Fatalf("comment check not recorded: %v %v", done, err)
	}
}

func TestPageCommentDenialBacksOffForADay(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	mode, blocks, comments := "page-denied", 0, 0
	server := commentAccessServer(t, &mode, &blocks, &comments)
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture"}

	s, err := c.Sync(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if s.CommentAccessDenied || s.CommentsUnavailable != 1 || comments != 1 {
		t.Fatalf("run 1: denied=%v unavailable=%d comment requests=%d", s.CommentAccessDenied, s.CommentsUnavailable, comments)
	}
	mode = "allowed"
	// Retry the block walk for the same revision, as for an unlisted child.
	if err := st.SetSyncState(ctx, SourceName, "page_blocks", "p1", "rev:"+revisionA+";nested"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(ctx, st); err != nil {
		t.Fatal(err)
	}
	if comments != 1 || blocks != 2 {
		t.Fatalf("page-level denial ignored on block retry: requests=%d blocks=%d", comments, blocks)
	}
	if err := st.SetSyncState(ctx, SourceName, "page_comments_unavailable", "p1", time.Now().Add(-25*time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	s, err = c.Sync(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if comments != 2 || s.Comments != 1 || s.CommentsUnavailable != 0 {
		t.Fatalf("expired page denial not retried: requests=%d stored=%d unavailable=%d", comments, s.Comments, s.CommentsUnavailable)
	}
}
