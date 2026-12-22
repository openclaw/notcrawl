package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/notcrawl/internal/config"
	"github.com/openclaw/notcrawl/internal/notionmcp"
	"github.com/openclaw/notcrawl/internal/store"
)

func syncJSONAPIServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/search" {
			var body struct {
				Filter struct {
					Value string `json:"value"`
				} `json:"filter"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Filter.Value == "page" {
				fmt.Fprint(w, `{"object":"list","results":[{"object":"page","id":"api-page","last_edited_time":"2026-01-01T00:00:00Z","parent":{"type":"workspace","workspace":true},"properties":{}}],"has_more":false}`)
				return
			}
		}
		fmt.Fprint(w, `{"object":"list","results":[],"has_more":false}`)
	}))
	t.Cleanup(server.Close)
	return server
}

func syncJSONMCPServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch request.Method {
		case "initialize":
			writeMainRPCResult(w, request.ID, map[string]any{"protocolVersion": "2025-03-26"})
		case "notifications/initialized":
			w.WriteHeader(http.StatusNoContent)
		case "tools/list":
			writeMainRPCResult(w, request.ID, map[string]any{"tools": []map[string]any{
				{"name": "notion_fetch", "_meta": map[string]any{"connector_id": "test-notion", "connector_name": "Notion"}},
				{"name": "notion_search", "_meta": map[string]any{"connector_id": "test-notion", "connector_name": "Notion"}},
			}})
		case "tools/call":
			payload, _ := json.Marshal(map[string]any{
				"metadata": map[string]any{"type": "page"},
				"title":    "Fetched page",
				"url":      "https://notion.so/11111111111111111111111111111111",
				"text":     "<page><properties></properties><content>Synthetic body</content></page>",
			})
			writeMainRPCResult(w, request.ID, map[string]any{
				"isError": false,
				"content": []map[string]any{{"type": "text", "text": string(payload)}},
			})
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// requireJSONLines fails unless every stdout line is a JSON object, and
// returns the "source" of each line in order.
func requireJSONLines(t *testing.T, stdout string) []string {
	t.Helper()
	var sources []string
	scanner := bufio.NewScanner(strings.NewReader(stdout))
	for scanner.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatalf("stdout line is not JSON: %q (%v)", scanner.Text(), err)
		}
		source, _ := line["source"].(string)
		sources = append(sources, source)
	}
	return sources
}

func TestSyncJSONPrintsOneJSONLinePerSelectedSource(t *testing.T) {
	dir := t.TempDir()
	apiServer := syncJSONAPIServer(t)
	mcpServer := syncJSONMCPServer(t)
	authPath := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"tokens":{"access_token":"test-token","account_id":"test-account"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOTCRAWL_JSON_TEST_TOKEN", "fixture")
	configPath := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf(`db_path = %q
cache_dir = %q
markdown_dir = %q

[notion.desktop]
enabled = true
path = %q

[notion.api]
enabled = true
base_url = %q
token_env = "NOTCRAWL_JSON_TEST_TOKEN"

[notion.mcp]
enabled = true
base_url = %q
auth_path = %q
connector_id = "test-notion"
max_pages = 10
`, filepath.Join(dir, "archive.db"), filepath.Join(dir, "cache"), filepath.Join(dir, "pages"), filepath.Join(dir, "missing", "notion.db"), apiServer.URL, mcpServer.URL, authPath)
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	originalClientFactory := newNotionMCPClient
	newNotionMCPClient = func(cfg config.Config) notionmcp.Client {
		client := originalClientFactory(cfg)
		client.AllowUnsafeBaseURL = true
		return client
	}
	t.Cleanup(func() { newNotionMCPClient = originalClientFactory })

	for _, tc := range []struct {
		args []string
		want []string
	}{
		{args: []string{"sync", "--json"}, want: []string{"desktop", "api", "notion-mcp"}},
		{args: []string{"sync", "--source", "api", "--json"}, want: []string{"api"}},
		{args: []string{"sync", "--source", "notion-mcp", "--page", "11111111-1111-1111-1111-111111111111", "--limit", "1", "--json"}, want: []string{"notion-mcp"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := run(context.Background(), append([]string{"--config", configPath}, tc.args...), &stdout, &stderr); err != nil {
				t.Fatalf("%v\nstderr:\n%s", err, stderr.String())
			}
			got := requireJSONLines(t, stdout.String())
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("sources=%v, want %v\nstdout:\n%s", got, tc.want, stdout.String())
			}
		})
	}

	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"--config", configPath, "sync", "--json"}, &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var desktop map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(stdout.String(), "\n", 2)[0]), &desktop); err != nil {
		t.Fatal(err)
	}
	if desktop["available"] != false || desktop["skipped"] != true {
		t.Fatalf("unavailable Desktop line: %v", desktop)
	}
	if strings.Contains(stdout.String(), dir) {
		t.Fatalf("local path leaked: %s", stdout.String())
	}
}

func TestSyncCommentLimitContinuesOldestFirst(t *testing.T) {
	const revision = "2026-01-01T00:00:00Z"
	const size = 401
	var pages []map[string]any
	requests := map[string]int{}
	legacyWalks, unknownWalks := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			var body struct{ Filter struct{ Value string } }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Filter.Value == "page" {
				_ = json.NewEncoder(w).Encode(map[string]any{"results": pages, "has_more": false})
				return
			}
		case "/comments":
			requests[r.URL.Query().Get("block_id")]++
		case "/blocks/p399/children":
			unknownWalks++
		case "/blocks/p400/children":
			legacyWalks++
		case "/users":
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"results":[],"has_more":false}`)
	}))
	t.Cleanup(server.Close)
	cfgPath := syncTraceAPIConfig(t, server.URL)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	edited, _ := time.Parse(time.RFC3339, revision)
	if err := st.WithTransaction(ctx, func() error {
		for i := range size {
			id := fmt.Sprintf("p%03d", i)
			page := map[string]any{"id": id, "last_edited_time": revision}
			lastEdited := edited.UnixMilli()
			if id == "p399" {
				delete(page, "last_edited_time")
				lastEdited = 0
			}
			pages = append(pages, page)
			if err := st.UpsertPage(ctx, store.Page{ID: id, Source: "api", Alive: true, LastEditedTime: lastEdited}); err != nil {
				return err
			}
			marker := "rev:" + revision
			if id == "p400" {
				marker = "complete" // An upgrade refetch still respects the comment budget.
			}
			if err := st.SetSyncState(ctx, "api", "page_blocks", id, marker); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	syncAPI := func(extra ...string) string {
		t.Helper()
		var stdout bytes.Buffer
		args := append([]string{"--config", cfgPath, "sync", "--source", "api"}, extra...)
		if err := run(ctx, args, &stdout, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		return stdout.String()
	}
	out := syncAPI("--json")
	var health map[string]any
	if err := json.Unmarshal([]byte(out), &health); err != nil || health["comment_recheck_limit"] != float64(400) || health["comments_deferred"] != float64(1) || health["comments_pending"] != float64(1) || len(requests) != 400 {
		t.Fatalf("first run: %s requests=%d err=%v", out, len(requests), err)
	}
	if done, err := st.HasSyncState(ctx, "api", "page_comments", "p400"); err != nil || done {
		t.Fatalf("deferred page marked complete: %t %v", done, err)
	}
	// Simulate daily runs. The first 400 are already due again.
	yesterday := time.Now().Add(-25 * time.Hour)
	if _, err := st.DB().Exec("update sync_state set cursor=?, synced_at=? where entity_type='page_comments'", yesterday.Format(time.RFC3339Nano), yesterday.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	out = syncAPI("--verbose")
	if !strings.Contains(out, "400-page comment recheck limit") || !strings.Contains(out, "Deferred pages=1") || requests["p400"] != 1 {
		t.Fatalf("second run: %s, last page requests=%d", out, requests["p400"])
	}
	out = syncAPI("--json")
	if err := json.Unmarshal([]byte(out), &health); err != nil || health["comments_deferred"] != float64(0) || health["comments_pending"] != float64(0) {
		t.Fatalf("third run: %s err=%v", out, err)
	}
	if legacyWalks != 1 || unknownWalks != 3 {
		t.Fatalf("legacy walks=%d, unknown revision walks=%d", legacyWalks, unknownWalks)
	}
	for id, n := range requests {
		if (id == "p400" && n != 1) || (id != "p400" && n != 2) {
			t.Fatalf("page %s checked %d times", id, n)
		}
	}
}
