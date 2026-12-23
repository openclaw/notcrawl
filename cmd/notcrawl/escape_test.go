package main

import (
	"bytes"
	"io"
	"testing"
)

func TestTextOutputShowsControlCharactersAsCodes(t *testing.T) {
	if got, want := searchField("ti\atle\x1b[1m\n\u009b\u2028 👋🏽 שלום"), `ti\u0007tle\u001b[1m \u009b\u2028 👋🏽 שלום`; got != want {
		t.Fatalf("search field = %q, want %q", got, want)
	}
	if got, want := escapeLine("a\tb\nc\u2028"), `a\u0009b\u000ac\u2028`; got != want {
		t.Fatalf("label = %q, want %q", got, want)
	}

	db, config := seedSQLArchive(t)
	var out bytes.Buffer
	if err := run(t.Context(), []string{"--db", db, "--config", config, "sql",
		"SELECT 'one' || char(10) || 'two' || char(7, 127, 155) AS body, x'1b5b316dff' AS [da\nta]"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "body\tda\\u000ata\none\ntwo\\u0007\\u007f\\u009b\t\\u001b[1m\\xff\n"; got != want {
		t.Fatalf("query output = %q, want %q", got, want)
	}
}
