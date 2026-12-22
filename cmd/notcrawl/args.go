package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/alecthomas/kong"
)

type notcrawlRootArgs struct {
	Config  string   `help:"Config file path."`
	DB      string   `name:"db" help:"Database path override."`
	Version bool     `help:"Print version and exit."`
	Args    []string `arg:"" optional:"" passthrough:"partial" name:"command" help:"Command and arguments."`
}

func parseKongArgs(target any, args []string, name string, stdout, stderr io.Writer) error {
	parser, err := kong.New(target,
		kong.Name(name),
		kong.NoDefaultHelp(),
		kong.Writers(stdout, stderr),
		kong.Exit(func(int) {}),
	)
	if err != nil {
		return err
	}
	_, err = parser.Parse(args)
	return err
}

func rootHelpRequested(args []string, valueFlags ...string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--help" || arg == "-h" || (arg == "help" && i == len(args)-1) {
			return true
		}
		if !strings.HasPrefix(arg, "-") {
			return false
		}
		if name, ok := strings.CutPrefix(arg, "--"); ok && slices.Contains(valueFlags, name) {
			i++
		}
	}
	return false
}

func hasHelpArg(args []string) bool {
	for _, arg := range args {
		if arg == "help" || arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

func normalizeSingleDashLongFlags(args []string, names ...string) []string {
	out := slices.Clone(args)
	for i, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		if name, ok := strings.CutPrefix(flag, "-"); ok && slices.Contains(names, name) {
			out[i] = "-" + arg
		}
	}
	return out
}

// Mirror flag.FlagSet before loading config. A value such as --message
// "--help" belongs to its option, and parsing ends at the first positional.
func commandHelpRequested(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" || arg == "--" {
			return false
		}
		if strings.Contains(arg, "=") {
			continue
		}
		switch strings.TrimPrefix(arg[1:], "-") {
		case "help", "h":
			return true
		case "json", "force", "vacuum", "all", "full", "verbose", "push", "no-commit", "restore", "retain-revisions":
		default:
			i++
		}
	}
	return false
}

func parseFlags(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	if commandHelpRequested(args) {
		fs.SetOutput(stdout)
	}
	return fs.Parse(args)
}

func printInitUsage(stdout io.Writer) {
	fmt.Fprint(stdout, `Usage of init:
  notcrawl [global flags] init

Writes a starter TOML config to --config or the standard notcrawl config path.
`)
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `Usage of notcrawl:
  notcrawl [global flags] <command> [args]

Global flags:
  --config PATH   config file path
  --db PATH       database path override
  --version       print version and exit

Commands:
  metadata                  Print crawlkit control metadata
  check-update              Check for a newer notcrawl release
  version                   Print version
  init                      Write a starter config
  doctor                    Check config, database, desktop cache, and token
  status                    Show archive counts and database size
  report                    Show recent archive activity
  maintain [--vacuum]       Rebuild FTS and optimize SQLite indexes
  sync --source desktop     Ingest Notion Desktop cache
  sync --source api         Sync changed API pages (--full refetches all)
  sync --source notion-mcp  Repair known pages through the Codex Notion connector
  sync --source all         Run enabled sources (--json for per-source summaries)
  tap                       Legacy-friendly alias for sync --source desktop
  export-md                 Render normalized Markdown from SQLite
  databases                 List crawled Notion databases
  export-db --database ID   Export a database as CSV or TSV
  export-db --all --dir DIR Export every database as CSV or TSV
  search [--limit N] QUERY  Search page text
  tui                       Browse pages and databases in the terminal UI
  sql QUERY                 Run read-only SQL
  publish [--push] [--tag NAME]
                            Export data and Markdown into a git share repo
  subscribe [--restore] [--retain-revisions] REMOTE
                            Clone and merge a git share repo
  update [--ref REF] [--restore] [--retain-revisions]
                            Pull and merge current or historical git share data
`)
}
