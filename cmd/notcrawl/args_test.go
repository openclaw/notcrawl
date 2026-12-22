package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
)

func TestRegisteredArguments(t *testing.T) {
	parser, err := newParser(&cliArgs{}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var commands, values, booleans, targets, cases int
	check := func(args []string, bad, usage string) {
		t.Helper()
		cases++
		var out bytes.Buffer
		cmd, err := parseArgs(&cliArgs{}, args, &out)
		if bad != "" {
			if cmd != "" || err == nil || !strings.Contains(err.Error(), bad) || out.Len() != 0 {
				t.Errorf("%q: expected usage error naming %q, got %q, %v, %q", args, bad, cmd, err, out.String())
			}
		} else if cmd != "" || err != nil || !strings.HasPrefix(out.String(), "Usage of "+usage+":") {
			t.Errorf("%q: expected %s help, got %q, %v, %q", args, usage, cmd, err, out.String())
		}
	}
	var walk func(*kong.Node)
	walk = func(node *kong.Node) {
		if node.Hidden {
			return
		}
		path := strings.Fields(node.Path())
		args := func(suffix ...string) []string { return slices.Concat(path, suffix) }
		check(append([]string{"help"}, path...), "", node.Name)
		if node.Parent != nil {
			commands++
			if len(node.Positional) == 0 {
				check(args("extra"), node.Name, "")
			}
		}
		for _, h := range []string{"-h", "--help"} {
			check(args("sample", h), "", node.Name)
			check(append([]string{h}, path...), "", node.Name)
		}
		for _, f := range node.Flags {
			flag := "--" + f.Name
			for _, h := range []string{"-h", "--help"} {
				check(args(flag, h), "", node.Name)
				check(args(flag+"=", h), "", node.Name)
			}
			check(args(flag+"="), flag, "")
			check(args(flag+"= \t"), flag, "")
			if f.IsBool() {
				booleans++
				continue
			}
			values++
			check(args(flag), flag, "")
			check(args(flag, ""), flag, "")
			check(args(flag, " \t\u2003"), flag, "")
			check(args(flag, "--"), flag, "")
			check(args(flag, "-value"), flag, "")
			check(args("-"+f.Name+"="), flag, "")
			check(args(flag+"=", flag+"=1"), flag, "")
		}
		for _, target := range node.Positional {
			targets++
			check(args(), target.Name, "")
			check(args(""), target.Name, "")
			check(args("--", " \t"), target.Name, "")
			if target.IsCumulative() {
				check(args("first", " "), target.Name, "")
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(parser.Model.Node)
	t.Logf("%d commands plus root, %d value options, %d booleans, %d targets, %d cases", commands, values, booleans, targets, cases)
}

func TestLiteralArguments(t *testing.T) {
	parse := func(args ...string) cliArgs {
		t.Helper()
		var cli cliArgs
		cmd, err := parseArgs(&cli, args, io.Discard)
		if err != nil || cmd == "" {
			t.Fatalf("parse %q: command=%q err=%v", args, cmd, err)
		}
		return cli
	}
	if got := parse("--db=-db", "publish", "--message=--help"); got.DB != "-db" || got.Publish.Message != "--help" {
		t.Fatal("lost inline values")
	}
	if got := parse("subscribe", "-restore=f", "--", "--help"); got.Subscribe.Remote != "--help" || got.Subscribe.Import.Restore {
		t.Fatal("lost literal remote")
	}
	if got := parse("search", "-limit=3", "word", "--", "-h"); got.Search.Limit != 3 || !slices.Equal(got.Search.Query, []string{"word", "-h"}) {
		t.Fatal("lost search terms")
	}
	if got := parse("sql", "--", "SELECT", "'help'"); !slices.Equal(got.SQL.Query, []string{"SELECT", "'help'"}) {
		t.Fatal("lost SQL query")
	}
	got := parse("sync", "--source", "notion-mcp", "--query=a,b", "--query=--help", "--limit", "0")
	if !slices.Equal(got.Sync.Query, []string{"a,b", "--help"}) || got.Sync.Limit == nil || *got.Sync.Limit != 0 {
		t.Fatal("lost repeatable options or explicit zero limit")
	}
}

func TestArgumentsBeforeConfig(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "broken.toml")
	if err := os.WriteFile(cfg, []byte("[bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--db", "", "maintain", "--vacuum"}, "--db"},
		{[]string{"--config=", "status"}, "--config"},
		{[]string{"update", "--ref", "--restore"}, "--ref=VALUE"},
		{[]string{"subscribe", "--restore"}, "remote"},
		{[]string{"subscribe", "remote", "--restore"}, "before"},
		{[]string{"sync", "--page", "  ", "--page", "id"}, "--page"},
		{[]string{"export-md", "extra"}, "export-md"},
		{[]string{"export-db", "--all"}, "--dir"},
		{[]string{"export-db"}, "--database"},
	} {
		var out bytes.Buffer
		err := run(t.Context(), append([]string{"--config", cfg}, tc.args...), &out, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
			t.Errorf("%q: expected %q before loading config, got %v, %q", tc.args, tc.want, err, out.String())
		}
	}
}

func TestSQLPreservesCommentMarkers(t *testing.T) {
	db, config := seedSQLArchive(t)
	for _, query := range [][]string{
		{"SELECT 4 AS n", "--", "ORDER BY missing_column"},
		{"--", "report header\nSELECT 4 AS n"},
		{"--", "SELECT 4 AS n"},
		{"--", "WITH pages AS (VALUES (1), (2), (3), (4))\nSELECT count(*) AS n FROM pages"},
	} {
		var out bytes.Buffer
		args := append([]string{"--config", config, "--db", db, "sql"}, query...)
		if err := run(t.Context(), args, &out, io.Discard); err != nil || out.String() != "n\n4\n" {
			t.Errorf("sql %q: %v, %q", query, err, out.String())
		}
	}
}
