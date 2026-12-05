package notionapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openclaw/notcrawl/internal/store"
)

const (
	revisionA = "2026-01-01T00:00:00Z"
	revisionB = "2026-01-02T00:00:00Z"
)

// revisionBlockServer serves one paragraph block whose text is *text and
// counts block-children requests.
func revisionBlockServer(t *testing.T, text *string, blockFetches *int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/comments" {
			fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
			return
		}
		*blockFetches++
		fmt.Fprintf(w, `{"object":"list","results":[{"object":"block","id":"b1","type":"paragraph","has_children":false,"paragraph":{"rich_text":[{"plain_text":%q}]}}],"has_more":false}`, *text)
	}))
	t.Cleanup(server.Close)
	return server
}

// seedArchivedPage stores page metadata at metadataRevision, one block with
// blockText, and the given page_blocks marker ("" stores none).
func seedArchivedPage(t *testing.T, st *store.Store, metadataRevision, blockText, marker string) {
	t.Helper()
	ctx := context.Background()
	if err := st.UpsertPage(ctx, store.Page{ID: "p", Title: "Synthetic", Alive: true, Source: SourceName, LastEditedTime: parseTimeMS(metadataRevision), SyncedAt: store.NowMS()}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertBlock(ctx, store.Block{ID: "b1", PageID: "p", ParentID: "p", ParentTable: "block", Type: "paragraph", Text: blockText, Alive: true, Source: SourceName, SyncedAt: store.NowMS()}); err != nil {
		t.Fatal(err)
	}
	if marker != "" {
		if err := st.SetSyncState(ctx, SourceName, "page_blocks", "p", marker); err != nil {
			t.Fatal(err)
		}
	}
}

func storedBlockText(t *testing.T, st *store.Store) string {
	t.Helper()
	blocks, err := st.PageBlocks(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range blocks {
		if block.ID == "b1" && block.Alive {
			return block.Text
		}
	}
	t.Fatal("block b1 missing")
	return ""
}

func storedBlocksMarker(t *testing.T, st *store.Store) string {
	t.Helper()
	marker, _, err := st.SyncStateCursor(context.Background(), SourceName, "page_blocks", "p")
	if err != nil {
		t.Fatal(err)
	}
	return marker
}

func TestPageBlocksMarkerBindsReuseToFetchedRevision(t *testing.T) {
	markerA := pageBlocksMarker(parseTimeMS(revisionA))
	for _, tc := range []struct {
		name             string
		metadataRevision string
		marker           string
		incoming         string
		wantFetches      int
	}{
		{name: "legacy marker forces one refetch", metadataRevision: revisionA, marker: "complete", incoming: revisionA, wantFetches: 1},
		{name: "unversioned marker forces one refetch", metadataRevision: revisionA, marker: "done", incoming: revisionA, wantFetches: 1},
		{name: "matching revision reuses stored blocks", metadataRevision: revisionA, marker: markerA, incoming: revisionA, wantFetches: 0},
		{name: "marker from an older revision refetches", metadataRevision: revisionB, marker: markerA, incoming: revisionB, wantFetches: 1},
		{name: "changed page refetches", metadataRevision: revisionA, marker: markerA, incoming: revisionB, wantFetches: 1},
		{name: "missing marker refetches", metadataRevision: revisionA, incoming: revisionA, wantFetches: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			st := openTestStore(t)
			t.Cleanup(func() { st.Close() })
			text, fetches := "fetched", 0
			server := revisionBlockServer(t, &text, &fetches)
			seedArchivedPage(t, st, tc.metadataRevision, "stored", tc.marker)
			c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture", Incremental: true}
			page := obj{"id": "p", "last_edited_time": tc.incoming, "parent": map[string]any{"type": "workspace"}}
			// The second pass must always reuse what the first pass established.
			for pass := 0; pass < 2; pass++ {
				if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true}); err != nil {
					t.Fatal(err)
				}
				if fetches != tc.wantFetches {
					t.Fatalf("pass %d: block fetches=%d, want %d", pass+1, fetches, tc.wantFetches)
				}
			}
			if got, want := storedBlocksMarker(t, st), pageBlocksMarker(parseTimeMS(tc.incoming)); got != want {
				t.Fatalf("marker=%q, want %q", got, want)
			}
			wantText := "stored"
			if tc.wantFetches > 0 {
				wantText = "fetched"
			}
			if got := storedBlockText(t, st); got != wantText {
				t.Fatalf("block text=%q, want %q", got, wantText)
			}
		})
	}
}

func TestCompletedBlocksMarkerWaitsForTheRevisionToSettle(t *testing.T) {
	edited := parseTimeMS(revisionA)
	at := time.UnixMilli(edited)
	settled := pageBlocksMarker(edited)
	for _, tc := range []struct {
		name    string
		started time.Time
		want    string
	}{
		{name: "same minute as the edit", started: at.Add(30 * time.Second), want: settled + ";unsettled"},
		{name: "inside the skew margin", started: at.Add(revisionSettle - time.Second), want: settled + ";unsettled"},
		{name: "after the revision settled", started: at.Add(revisionSettle), want: settled},
	} {
		if got := completedBlocksMarker(edited, tc.started); got != tc.want {
			t.Fatalf("%s: marker=%q, want %q", tc.name, got, tc.want)
		}
	}
	if got := completedBlocksMarker(0, time.Now()); got != "rev:unknown" {
		t.Fatalf("unknown revision marker=%q", got)
	}
}

// Notion reports last_edited_time to the minute, so a walk that starts within
// the same minute as the edit cannot prove it saw the final content of that
// minute. Such a page is refetched on the next incremental run.
func TestFreshRevisionIsRefetchedUntilItSettles(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	text, fetches := "first body", 0
	server := revisionBlockServer(t, &text, &fetches)
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture", Incremental: true}
	fresh := time.Now().UTC().Truncate(time.Minute).Format(time.RFC3339)
	page := obj{"id": "p", "last_edited_time": fresh, "parent": map[string]any{"type": "workspace"}}
	if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true}); err != nil {
		t.Fatal(err)
	}
	// The edit lands later in the same minute; last_edited_time does not move.
	text = "same-minute edit"
	if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true}); err != nil {
		t.Fatal(err)
	}
	if fetches != 2 {
		t.Fatalf("unsettled revision was reused: fetches=%d", fetches)
	}
	if got := storedBlockText(t, st); got != "same-minute edit" {
		t.Fatalf("block text=%q", got)
	}
}

// An archive from an earlier release can hold blocks fetched at revision A,
// page metadata advanced to revision B by a collection-only refresh, and the
// unversioned "complete" marker. The first incremental sync must refetch.
func TestUpgradeRefetchesBlocksBehindAdvancedMetadata(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	t.Cleanup(func() { st.Close() })
	text, fetches := "revision B body", 0
	server := revisionBlockServer(t, &text, &fetches)
	seedArchivedPage(t, st, revisionB, "revision A body", "complete")
	c := Client{BaseURL: server.URL, HTTP: server.Client(), Token: "fixture", Incremental: true}
	page := obj{"id": "p", "last_edited_time": revisionB, "parent": map[string]any{"type": "workspace"}}
	if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true}); err != nil {
		t.Fatal(err)
	}
	if fetches != 1 {
		t.Fatalf("legacy marker reused blocks behind page metadata: fetches=%d", fetches)
	}
	if got := storedBlockText(t, st); got != "revision B body" {
		t.Fatalf("stale block text %q", got)
	}
	if got, want := storedBlocksMarker(t, st), pageBlocksMarker(parseTimeMS(revisionB)); got != want {
		t.Fatalf("marker=%q, want %q", got, want)
	}
	if _, _, _, err := c.ingestPage(ctx, st, page, ingestPageOptions{FetchBlocks: true}); err != nil {
		t.Fatal(err)
	}
	if fetches != 1 {
		t.Fatalf("versioned marker was not reused: fetches=%d", fetches)
	}
}
