package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/openclaw/notcrawl/internal/config"
	"github.com/openclaw/notcrawl/internal/store"
)

func runSearch(ctx context.Context, stdout io.Writer, cfg config.Config, parsed notcrawlSearchArgs) error {
	if parsed.Limit <= 0 {
		return fmt.Errorf("search --limit must be positive")
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	results, err := st.Search(ctx, strings.Join(parsed.Query, " "), parsed.Limit)
	if err != nil {
		return err
	}
	for _, r := range results {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", searchField(r.Kind), searchField(r.ID), searchField(r.Title), searchField(r.Text))
	}
	return nil
}

type notcrawlSearchArgs struct {
	Limit int      `default:"20" help:"Maximum results."`
	Query []string `arg:"" name:"query" help:"Search query."`
}

func searchField(s string) string {
	return strings.Join(strings.Fields(escapeText(s)), " ")
}
