package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/notcrawl/internal/store"
)

var readOnlyArchiveCommands = []string{"report", "databases", "export-md"}

func TestReadCommandsAskForSyncWhenArchiveIsMissing(t *testing.T) {
	for _, cmd := range readOnlyArchiveCommands {
		t.Run(cmd, func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "missing.db")
			err := run(context.Background(), []string{"--config", filepath.Join(dir, "missing.toml"), "--db", dbPath, cmd}, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "run sync first") {
				t.Fatalf("expected archive preparation hint, got %v", err)
			}
			if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s created a missing archive: %v", cmd, err)
			}
		})
	}
}

func TestReadCommandsAskForSyncWhenArchiveTablesAreMissing(t *testing.T) {
	for _, cmd := range readOnlyArchiveCommands {
		t.Run(cmd, func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "foreign.db")
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`create table unrelated(id text)`); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			err = run(context.Background(), []string{"--config", filepath.Join(dir, "missing.toml"), "--db", dbPath, cmd}, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "run sync first") {
				t.Fatalf("expected archive preparation hint, got %v", err)
			}
			after, err := os.ReadFile(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatalf("%s migrated an incompatible archive", cmd)
			}
		})
	}
}

func TestExportMarkdownLeavesArchiveUnchanged(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "archive.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertPage(ctx, store.Page{ID: "page", Title: "Synthetic page", Alive: true, Source: "test", SyncedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf("markdown_dir = %q\n", filepath.Join(dir, "pages"))), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := run(ctx, []string{"--config", configPath, "--db", dbPath, "export-md"}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "exported 1 pages") {
		t.Fatalf("unexpected export output: %s", stdout.String())
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("export-md modified the archive")
	}
}
