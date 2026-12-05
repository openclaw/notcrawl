package main

import (
	"fmt"
	"strings"

	"github.com/openclaw/notcrawl/internal/store"
)

// Read-only commands never create or migrate the archive; preparing it stays
// with sync. These helpers put that action in front of the user when the
// archive is missing or predates the tables a command reads.

func openArchiveForRead(path, command string) (*store.Store, error) {
	st, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, fmt.Errorf("open archive for %s (run sync first to create or upgrade an archive): %w", command, err)
	}
	return st, nil
}

func archiveReadError(command string, err error) error {
	if err == nil || !isArchiveSchemaError(err) {
		return err
	}
	return fmt.Errorf("read archive for %s (run sync first if the archive needs an upgrade): %w", command, err)
}

// isArchiveSchemaError reports SQLite errors from an archive that lacks the
// tables or columns this release reads.
func isArchiveSchemaError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no such table") || strings.Contains(msg, "no such column")
}
