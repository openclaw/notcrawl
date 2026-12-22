package main

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/openclaw/crawlkit/tui"
)

type cliArgs struct {
	Config  string `help:"Config file path."`
	DB      string `name:"db" help:"Database path override."`
	Version bool   `help:"Print version and exit."`

	Help        struct{} `cmd:"" default:"1" hidden:""`
	VersionCmd  struct{} `cmd:"" name:"version" help:"Print version."`
	Metadata    jsonArgs `cmd:"" help:"Print crawlkit control metadata."`
	CheckUpdate struct {
		JSON  bool `name:"json" help:"Write JSON output."`
		Force bool `help:"Force a fresh release check."`
	} `cmd:"" help:"Check for a newer notcrawl release."`
	Init     struct{} `cmd:"" help:"Write a starter TOML config to --config or the standard notcrawl config path."`
	Doctor   jsonArgs `cmd:"" help:"Check config, database, desktop cache, and token."`
	Status   jsonArgs `cmd:"" help:"Show archive counts and database size."`
	Report   struct{} `cmd:"" help:"Show recent archive activity."`
	Maintain struct {
		Vacuum bool `help:"Run VACUUM after rebuilding and optimizing indexes."`
	} `cmd:"" help:"Rebuild FTS and optimize SQLite indexes."`
	Sync      syncArgs           `cmd:"" help:"Sync selected Notion sources."`
	Tap       struct{}           `cmd:"" help:"Alias for sync --source desktop."`
	ExportMD  struct{}           `cmd:"" name:"export-md" help:"Render normalized Markdown from SQLite."`
	Databases struct{}           `cmd:"" help:"List crawled Notion databases."`
	ExportDB  exportArgs         `cmd:"" name:"export-db" help:"Export one or all databases as CSV or TSV."`
	Search    notcrawlSearchArgs `cmd:"" help:"Search page text."`
	TUI       tuiArgs            `cmd:"" name:"tui" help:"Browse pages and databases in the terminal UI."`
	SQL       sqlArgs            `cmd:"" name:"sql" passthrough:"" help:"Run a read-only SELECT, WITH, or PRAGMA query against the local archive."`
	Publish   publishArgs        `cmd:"" help:"Export data and Markdown into a git share repo."`
	Subscribe subscribeArgs      `cmd:"" help:"Clone and merge a git share repo."`
	Update    updateArgs         `cmd:"" help:"Pull and merge current or historical git share data."`
}

type jsonArgs struct {
	JSON bool `name:"json" help:"Write JSON output."`
}

// No notcrawl option currently documents an empty value as a way to clear a field.
var allowEmpty = map[string]bool{} // keyed by command path and flag, e.g. "publish --message"

func newParser(cli *cliArgs, stdout io.Writer) (*kong.Kong, error) {
	return kong.New(cli, kong.Name("notcrawl"), kong.NoDefaultHelp(), kong.Writers(stdout, io.Discard),
		kong.HelpOptions{NoAppSummary: true})
}

func parseArgs(cli *cliArgs, args []string, stdout io.Writer) (string, error) {
	parser, err := newParser(cli, stdout)
	if err != nil {
		return "", err
	}
	args, help, err := prepareArgs(parser.Model.Node, args)
	if err != nil {
		return "", err
	}
	if help != nil {
		return "", printUsage(parser, help)
	}
	parsed, err := parser.Parse(args)
	if err != nil {
		return "", err
	}
	if cli.Version {
		return "version", nil
	}
	if parsed.Selected().Name == "help" {
		printHelp(stdout)
		return "", nil
	}
	return parsed.Selected().Name, nil
}

// Check each occurrence before Kong applies defaults or replaces repeated flags.
// Help takes precedence even over malformed arguments, up to the first "--".
func prepareArgs(node *kong.Node, args []string) ([]string, *kong.Node, error) {
	var command, operands []string
	end := slices.Index(args, "--")
	if end < 0 {
		end = len(args)
	}
	help := slices.ContainsFunc(args[:end], isHelpFlag)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if help && len(node.Children) == 0 {
			break
		}
		switch {
		case (i == end && !node.Passthrough) || (i < end && isHelpFlag(arg)):
			continue
		case i < end && arg == "help" && (node.Parent == nil || i == len(args)-1):
			help = true
		case i < end && strings.HasPrefix(arg, "-") && !node.Passthrough:
			flag, consumed, err := prepareFlag(node, args[i:end])
			if err != nil {
				if help {
					continue
				}
				return nil, nil, err
			}
			if len(operands) > 0 && !node.Positional[0].IsCumulative() {
				return nil, nil, fmt.Errorf("put flags before <%s>", node.Positional[0].Name)
			}
			command = append(command, flag)
			i += consumed - 1
		case len(node.Children) > 0:
			idx := slices.IndexFunc(node.Children, func(c *kong.Node) bool { return c.Name == arg })
			if idx < 0 || i > end {
				if help {
					continue
				}
				return nil, nil, fmt.Errorf("unknown command %q, see notcrawl --help", arg)
			}
			node = node.Children[idx]
			command = append(command, arg)
		case len(node.Positional) == 0:
			return nil, nil, fmt.Errorf("%s takes no arguments, see notcrawl %s --help", node.Name, node.Name)
		case strings.TrimSpace(arg) == "":
			return nil, nil, fmt.Errorf("%s needs a nonblank <%s>", node.Name, node.Positional[0].Name)
		default:
			operands = append(operands, arg)
		}
	}
	if help {
		return nil, node, nil
	}
	// Keep multi-word queries together even when a literal follows "--".
	if len(operands) > 0 && !node.Passthrough {
		command = append(command, "--")
	}
	return append(command, operands...), nil, nil
}

func prepareFlag(node *kong.Node, args []string) (string, int, error) {
	name, value, inline := strings.Cut(strings.TrimPrefix(args[0][1:], "-"), "=")
	idx := slices.IndexFunc(node.Flags, func(f *kong.Flag) bool { return f.Name == name })
	if idx < 0 {
		return "", 0, fmt.Errorf("unknown flag --%s, use -- before a dash-prefixed argument", name)
	}
	flag := node.Flags[idx]
	consumed := 1
	if !inline {
		if flag.IsBool() {
			return "--" + name, consumed, nil
		}
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return "", 0, fmt.Errorf("--%s needs a value. Use --%s=VALUE if it starts with a dash", name, name)
		}
		value, consumed = args[1], 2
	}
	if strings.TrimSpace(value) == "" && !(value == "" && allowEmpty[node.Path()+" --"+name]) {
		return "", 0, fmt.Errorf("--%s needs a nonblank value. Omit the option if unused", name)
	}
	// Keep the Go flag package's boolean spellings for subcommands.
	if flag.IsBool() && node.Parent != nil {
		b, err := strconv.ParseBool(value)
		if err != nil {
			return "", 0, fmt.Errorf("--%s expects true or false", name)
		}
		value = strconv.FormatBool(b)
	}
	return "--" + name + "=" + value, consumed, nil
}

func isHelpFlag(arg string) bool {
	return arg == "--help" || arg == "-h" || arg == "-help" || arg == "--h"
}

func printUsage(parser *kong.Kong, node *kong.Node) error {
	if node.Parent == nil {
		printHelp(parser.Stdout)
		return nil
	}
	ctx, err := kong.Trace(parser, strings.Fields(node.Path()))
	if err != nil {
		return err
	}
	fmt.Fprintf(parser.Stdout, "Usage of %s:\n  notcrawl [global flags] %s", node.Name, node.Path())
	if len(node.Flags) > 0 {
		fmt.Fprint(parser.Stdout, " [flags]")
	}
	for _, arg := range node.Positional {
		fmt.Fprint(parser.Stdout, " ", arg.Summary())
	}
	fmt.Fprintln(parser.Stdout)
	if err := ctx.PrintUsage(false); err != nil {
		return err
	}
	if node.Name == "tui" {
		fmt.Fprintln(parser.Stdout, tui.ControlsHelp())
	}
	return nil
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `Usage of notcrawl:
  notcrawl [global flags] <command> [args]

Use -h or --help anywhere before -- for command help.
Use --option=VALUE for dash-prefixed values and -- before literal arguments.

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
