package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/openclaw/notcrawl/internal/config"
	"github.com/openclaw/notcrawl/internal/markdown"
	"github.com/openclaw/notcrawl/internal/notiontext"
	"github.com/openclaw/notcrawl/internal/store"
	"github.com/openclaw/notcrawl/internal/tableexport"
)

func runExportMarkdown(ctx context.Context, stdout io.Writer, cfg config.Config) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	s, err := markdown.Exporter{Store: st, Dir: cfg.MarkdownDir}.Export(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "exported %d pages to %s", s.Pages, cfg.MarkdownDir)
	if s.IncompletePages > 0 {
		fmt.Fprintf(stdout, " (%d incomplete; %d missing block references)", s.IncompletePages, s.MissingBlockReferences)
	}
	fmt.Fprintln(stdout)
	return nil
}

func runDatabases(ctx context.Context, stdout io.Writer, cfg config.Config) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	collections, err := st.Collections(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "id\tname\tsource")
	for _, collection := range collections {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", escapeLine(collection.ID), escapeLine(collection.Name), escapeLine(collection.Source))
	}
	return nil
}

var createExportOutput = func(name string) (io.WriteCloser, error) {
	return os.Create(name)
}

// The exporter looks up the collection, rows and labels before its first
// write. Don't truncate a previous export if any of those reads fail.
type exportOutput struct {
	name string
	file io.WriteCloser
}

func (o *exportOutput) Write(p []byte) (int, error) {
	if o.file == nil {
		f, err := createExportOutput(o.name)
		if err != nil {
			return 0, err
		}
		o.file = f
	}
	return o.file.Write(p)
}

func (o *exportOutput) Close() error {
	if o.file == nil {
		return nil
	}
	return o.file.Close()
}

type exportArgs struct {
	Database string `help:"Database ID to export."`
	All      bool   `help:"Export every crawled database."`
	Dir      string `help:"Directory for --all exports."`
	Format   string `default:"csv" help:"Output format, csv or tsv."`
	Output   string `help:"Output file path, defaults to stdout."`
}

func (args exportArgs) Validate() error {
	if args.All {
		if args.Database != "" {
			return fmt.Errorf("cannot combine --all and --database")
		}
		if args.Output != "" {
			return fmt.Errorf("cannot combine --all and --output")
		}
		if args.Dir == "" {
			return fmt.Errorf("--all requires --dir")
		}
	} else if args.Database == "" {
		return fmt.Errorf("supply --database or use --all with --dir")
	}
	return tableexport.ValidateFormat(tableexport.Format(args.Format))
}

func runExportDatabase(ctx context.Context, stdout io.Writer, cfg config.Config, args exportArgs) error {
	formatValue := tableexport.Format(args.Format)
	if args.All {
		return runExportAllDatabases(ctx, stdout, cfg, formatValue, args.Dir)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	var out io.Writer = stdout
	var file *exportOutput
	if args.Output != "" {
		outputPath, err := config.ExpandPath(args.Output)
		if err != nil {
			return err
		}
		file = &exportOutput{name: outputPath}
		out = file
	}
	s, exportErr := tableexport.Exporter{Store: st}.Export(ctx, args.Database, formatValue, out)
	if file != nil {
		closeErr := file.Close()
		if exportErr != nil {
			return exportErr
		}
		if closeErr != nil {
			return closeErr
		}
		fmt.Fprintf(stdout, "exported %d rows and %d columns from %s to %s\n", s.Rows, s.Columns, s.Database, file.name)
		return nil
	}
	return exportErr
}

func runExportAllDatabases(ctx context.Context, stdout io.Writer, cfg config.Config, format tableexport.Format, dir string) error {
	ext, err := exportExtension(format)
	if err != nil {
		return err
	}
	dir, err = config.ExpandPath(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	collections, err := st.Collections(ctx)
	if err != nil {
		return err
	}
	var index bytes.Buffer
	indexWriter := csv.NewWriter(&index)
	indexWriter.Comma = '\t'
	if err := indexWriter.Write([]string{"id", "name", "source", "rows", "columns", "file"}); err != nil {
		return err
	}
	exporter := tableexport.Exporter{Store: st}
	used := map[string]bool{}
	var databases, rows int
	for _, collection := range collections {
		name := exportDatabaseFilename(collection, ext, used)
		path := filepath.Join(dir, name)
		file := &exportOutput{name: path}
		s, exportErr := exporter.Export(ctx, collection.ID, format, file)
		closeErr := file.Close()
		if exportErr != nil {
			return exportErr
		}
		if closeErr != nil {
			return closeErr
		}
		databases++
		rows += s.Rows
		if err := indexWriter.Write([]string{collection.ID, collection.Name, collection.Source, fmt.Sprint(s.Rows), fmt.Sprint(s.Columns), name}); err != nil {
			return err
		}
	}
	indexWriter.Flush()
	if err := indexWriter.Error(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "index.tsv"), index.Bytes(), 0o666); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "exported %d databases and %d rows to %s\n", databases, rows, dir)
	return nil
}

func exportExtension(format tableexport.Format) (string, error) {
	switch format {
	case "", tableexport.FormatCSV:
		return "csv", nil
	case tableexport.FormatTSV:
		return "tsv", nil
	default:
		return "", fmt.Errorf("unsupported format %q", format)
	}
}

func exportDatabaseFilename(collection store.Collection, ext string, used map[string]bool) string {
	baseName := collection.Name
	if strings.TrimSpace(baseName) == "" {
		baseName = collection.ID
	}
	base := notiontext.Slug(baseName) + "-" + notiontext.ShortID(collection.ID)
	name := base + "." + ext
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d.%s", base, i, ext)
	}
	used[name] = true
	return name
}
