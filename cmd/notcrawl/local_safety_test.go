package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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
