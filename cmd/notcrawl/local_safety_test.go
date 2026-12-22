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

func TestSyncDesktopUnavailableFailsOnlyWhenExplicit(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.toml")
	body := fmt.Sprintf("db_path = %q\n[notion.desktop]\nenabled = true\npath = %q\n[notion.api]\nenabled = false\n[notion.mcp]\nenabled = false\n",
		filepath.Join(dir, "archive.db"), filepath.Join(dir, "missing", "notion.db"))
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"sync", "--source", "desktop"}, {"tap"}, {"sync", "--source", "desktop", "--verbose"}} {
		stderr.Reset()
		err := run(context.Background(), append([]string{"--config", configPath}, args...), &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "desktop source unavailable") {
			t.Fatalf("%v must fail on a missing notion.db, got %v", args, err)
		}
		if args[len(args)-1] == "--verbose" && strings.Contains(stderr.String()+err.Error(), dir) {
			t.Fatal("verbose diagnostics exposed the Desktop path")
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
