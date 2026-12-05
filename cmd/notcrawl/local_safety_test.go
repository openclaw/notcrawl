package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpAndInvalidNoArgCommandsDoNotTouchMissingConfig(t *testing.T) {
	for _, cmd := range []string{"export-md", "databases", "tap", "maintain", "sync", "publish", "subscribe", "update", "report", "status", "doctor", "init"} {
		t.Run(cmd, func(t *testing.T) {
			dir := t.TempDir()
			cfg := filepath.Join(dir, "absent.toml")
			var out bytes.Buffer
			if err := run(context.Background(), []string{"--config", cfg, cmd, "--help"}, &out, &out); err != nil {
				t.Fatal(err)
			}
			if out.Len() == 0 {
				t.Fatal("no help")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatal("help wrote state")
			}
		})
	}
	for _, cmd := range []string{"export-md", "databases", "tap", "report", "init"} {
		var out bytes.Buffer
		if err := run(context.Background(), []string{cmd, "--unknown-fixture"}, &out, &out); err == nil {
			t.Fatalf("%s ignored unknown flag", cmd)
		}
	}
}

func TestMetadataAcceptsJSONFlagOnly(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"metadata", "--json"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatalf("metadata --json: %v", err)
	}
	if !strings.Contains(out.String(), `"schema_version"`) {
		t.Fatalf("metadata --json missing schema_version:\n%s", out.String())
	}
	for _, args := range [][]string{{"metadata", "extra"}, {"metadata", "--json", "extra"}, {"metadata", "--unknown-fixture"}} {
		if err := run(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatalf("%v was accepted", args)
		}
	}
}

func TestSyncDesktopUnavailableFailsOnlyWhenExplicit(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("db_path = %q\n[notion.desktop]\nenabled = true\npath = %q\n[notion.api]\nenabled = false\n[notion.mcp]\nenabled = false\n",
		filepath.Join(dir, "archive.db"), filepath.Join(dir, "missing", "notion.db"))
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"sync", "--source", "desktop"}, {"tap"}} {
		err := run(context.Background(), append([]string{"--config", configPath}, args...), &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "desktop source unavailable") {
			t.Fatalf("%v must fail on a missing notion.db, got %v", args, err)
		}
		if !strings.Contains(err.Error(), "run notcrawl doctor") {
			t.Fatalf("%v error lacks the doctor guidance: %v", args, err)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if err := run(context.Background(), []string{"--config", configPath, "sync"}, &stdout, &stderr); err != nil {
		t.Fatalf("default sync must skip a missing notion.db: %v", err)
	}
	if !strings.Contains(stderr.String(), "notion.db not found, skipped") {
		t.Fatalf("missing skip notice: %s", stderr.String())
	}
	if strings.Contains(stderr.String(), dir) {
		t.Fatalf("local path leaked: %s", stderr.String())
	}
}
