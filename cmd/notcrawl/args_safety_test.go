package main

import (
	"bytes"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/notcrawl/internal/config"
	"github.com/openclaw/notcrawl/internal/store"
)

func TestArgumentSafety(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("NOTCRAWL_CONFIG", "")
	t.Setenv("NOTCRAWL_NO_UPDATE_CHECK", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "missing.gitconfig"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")

	// A real local snapshot makes both accidental exact restores destructive.
	remote := filepath.Join(dir, "synthetic.git")
	if err := run(t.Context(), []string{"--db", "source.db", "publish", "--repo", remote}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args    []string
		badFlag string
	}{
		{[]string{"subscribe", "--repo", "share", "--restore", "./synthetic.git", "--help"}, ""},
		{[]string{"update", "--repo", "share", "--restore", "--ref", ""}, "--ref"},
		{[]string{"publish", "--repo", "share", "--no-commit", "--message", "--help"}, ""},
		{[]string{"export-db", "--all", "--dir", "--help"}, ""},
		{[]string{"--db", "", "maintain", "--vacuum"}, "--db"},
		{[]string{"maintain", "sample", "--help"}, ""},
		{[]string{"export-md", "sample", "--help"}, ""},
		{[]string{"report", "sample", "--help"}, ""},
		{[]string{"tui", "--kind", "", "--json"}, "--kind"},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			if tc.args[0] == "update" {
				if err := run(t.Context(), []string{"subscribe", "--repo", "share", remote}, io.Discard, io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			st, err := store.Open(config.Default().DBPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertPage(t.Context(), store.Page{ID: "local-only", Title: "Sentinel", Alive: true, Source: "test"}); err != nil {
				t.Fatal(err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			before := fixtureFiles(t, dir)
			var out, diag bytes.Buffer
			err = run(t.Context(), tc.args, &out, &diag)
			if tc.badFlag == "" {
				if err != nil || !strings.HasPrefix(out.String(), "Usage of "+tc.args[0]+":") || diag.Len() != 0 {
					t.Errorf("expected help, got %v, %q, %q", err, out.String(), diag.String())
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.badFlag) || out.Len() != 0 {
				t.Errorf("expected usage error for %s, got %v, %q", tc.badFlag, err, out.String())
			}
			if !maps.Equal(before, fixtureFiles(t, dir)) {
				t.Error("command changed the archive, share checkout or exported files")
			}
		})
	}
}

func fixtureFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
