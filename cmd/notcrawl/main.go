package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/openclaw/notcrawl/internal/config"
)

var version = "dev"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "notcrawl:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var cli cliArgs
	cmd, err := parseArgs(&cli, args, stdout)
	if err != nil || cmd == "" {
		return err
	}
	switch cmd {
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "check-update":
		return runCheckUpdate(ctx, stdout, cli.CheckUpdate.JSON, cli.CheckUpdate.Force)
	case "metadata":
		return runMetadata(stdout)
	case "init":
		path, err := config.WriteStarter(cli.Config)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "wrote %s\n", path)
		return nil
	}
	maybeNotifyRelease(ctx, stderr, args)
	cfg, err := config.Load(cli.Config)
	if err != nil {
		return err
	}
	if cli.DB != "" {
		cfg.DBPath, err = config.ExpandPath(cli.DB)
		if err != nil {
			return err
		}
	}
	switch cmd {
	case "doctor":
		return runDoctor(ctx, stdout, cfg)
	case "status":
		return runStatus(ctx, stdout, cfg, cli.Status.JSON)
	case "report":
		return runReport(ctx, stdout, cfg)
	case "maintain":
		return runMaintain(ctx, stdout, cfg, cli.Maintain.Vacuum)
	case "sync":
		return runSync(ctx, stdout, stderr, cfg, cli.Sync)
	case "tap":
		return runSync(ctx, stdout, stderr, cfg, syncArgs{Source: "desktop"})
	case "export-md":
		return runExportMarkdown(ctx, stdout, cfg)
	case "databases":
		return runDatabases(ctx, stdout, cfg)
	case "export-db":
		return runExportDatabase(ctx, stdout, cfg, cli.ExportDB)
	case "search":
		return runSearch(ctx, stdout, cfg, cli.Search)
	case "tui":
		return runTUI(ctx, stdout, cfg, cli.TUI)
	case "sql":
		return runSQL(ctx, stdout, cfg, cli.SQL.Query)
	case "publish":
		return runPublish(ctx, stdout, cfg, cli.Publish)
	case "subscribe":
		return runSubscribe(ctx, stdout, cfg, cli.Subscribe)
	case "update":
		return runUpdate(ctx, stdout, cfg, cli.Update)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
