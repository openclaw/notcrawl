package notionapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSyncRetainsRowProperties(t *testing.T) {
	const title = `"Name":{"type":"title","title":[{"plain_text":"Plan"}]}`
	const fields = `,"Size":{"type":"number","number":9007199254740993},"Rate":{"type":"number","number":0.1234567890123456789}`
	row := func(properties string) string {
		return `{"object":"page","id":"row","parent":{"type":"data_source_id","data_source_id":"ds"},"last_edited_time":"2026-01-01T00:00:00Z","properties":{` + properties + `}}`
	}
	for _, tc := range []struct {
		version       string
		search, query bool
		wantDetails   int
	}{
		{"2026-03-11", true, true, 0},
		{"2026-12-01", true, true, 1},
		{"2026-12-01", true, false, 1},
		{"2026-12-01", false, true, 1},
	} {
		t.Run(fmt.Sprintf("%s/search=%t/query=%t", tc.version, tc.search, tc.query), func(t *testing.T) {
			listed := row(title + fields)
			if tc.version == "2026-12-01" {
				listed = row(title)
			}
			details := 0
			detail := row(title + fields)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var result string
				switch r.URL.Path {
				case "/search":
					data, _ := io.ReadAll(r.Body)
					if strings.Contains(string(data), `"value":"data_source"`) {
						result = `{"id":"ds","object":"data_source"}`
					} else if tc.search {
						result = listed
					}
				case "/data_sources/ds/query":
					if tc.query {
						result = listed
					}
				case "/pages/row":
					details++
					_, _ = io.WriteString(w, detail)
					return
				}
				_, _ = fmt.Fprintf(w, `{"results":[%s],"has_more":false}`, result)
			}))
			defer server.Close()
			st := openTestStore(t)
			defer st.Close()
			c := Client{BaseURL: server.URL, Version: tc.version, Token: "fixture", HTTP: server.Client()}
			if _, err := c.Sync(t.Context(), st); err != nil {
				t.Fatal(err)
			}
			rows, err := st.CollectionPages(t.Context(), "ds")
			if err != nil || len(rows) != 1 {
				t.Fatalf("rows=%d err=%v", len(rows), err)
			}
			for _, raw := range []string{rows[0].PropertiesJSON, rows[0].RawJSON} {
				if !strings.Contains(raw, "9007199254740993") || !strings.Contains(raw, "0.1234567890123456789") {
					t.Errorf("lost numeric properties: %s", raw)
				}
			}
			if details != tc.wantDetails {
				t.Errorf("got %d detail requests, want %d", details, tc.wantDetails)
			}
			if tc.wantDetails > 0 {
				detail = strings.Replace(row(title), `"id":"row"`, `"id":"wrong"`, 1)
				if _, err := c.Sync(t.Context(), st); err == nil {
					t.Fatal("accepted mismatched row")
				}
				after, err := st.CollectionPages(t.Context(), "ds")
				if err != nil || len(after) != 1 || after[0].PropertiesJSON != rows[0].PropertiesJSON {
					t.Fatalf("failed detail fetch replaced archived properties: %v", err)
				}
			}
		})
	}
}

func TestRejectTrailingSuccessData(t *testing.T) {
	for _, body := range []string{`{} {}`, `{} trailing`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		}))
		c := Client{BaseURL: server.URL, HTTP: server.Client()}
		err := c.do(t.Context(), http.MethodGet, "/users", nil, new(obj))
		server.Close()
		if err == nil {
			t.Fatal("accepted trailing data")
		}
	}
}
