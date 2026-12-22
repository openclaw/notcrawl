package main

import (
	"cmp"
	"context"
	"fmt"
	"io"

	"github.com/openclaw/notcrawl/internal/config"
	"github.com/openclaw/notcrawl/internal/markdown"
	"github.com/openclaw/notcrawl/internal/share"
	"github.com/openclaw/notcrawl/internal/store"
)

type shareArgs struct {
	Repo   string `help:"Share repo path."`
	Branch string `help:"Share branch."`
}

type publishArgs struct {
	Share    shareArgs `embed:""`
	Remote   string    `help:"Git remote."`
	Message  string    `default:"archive: notcrawl snapshot" help:"Commit message."`
	Tag      string    `help:"Immutable snapshot tag."`
	Push     bool      `help:"Push after commit."`
	NoCommit bool      `help:"Write snapshot without committing."`
}

type importArgs struct {
	Share           shareArgs `embed:""`
	Restore         bool      `help:"Replace the local archive exactly, removing rows absent from the snapshot."`
	RetainRevisions bool      `help:"Save replaced local rows in record_revisions."`
}

type subscribeArgs struct {
	Import importArgs `embed:""`
	Remote string     `arg:"" help:"Git remote to subscribe to."`
}

type updateArgs struct {
	Import importArgs `embed:""`
	Ref    string     `help:"Historical tag, commit, or branch."`
}

func runPublish(ctx context.Context, stdout io.Writer, cfg config.Config, args publishArgs) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := (markdown.Exporter{Store: st, Dir: cfg.MarkdownDir}).Export(ctx); err != nil {
		return err
	}
	repo := cmp.Or(args.Share.Repo, cfg.Share.RepoPath)
	s, err := share.Publish(ctx, st, share.PublishOptions{
		RepoPath: repo, MarkdownDir: cfg.MarkdownDir,
		Remote: cmp.Or(args.Remote, cfg.Share.Remote), Branch: cmp.Or(args.Share.Branch, cfg.Share.Branch),
		Message: args.Message, Push: args.Push, Commit: !args.NoCommit, Tag: args.Tag,
	})
	if err != nil {
		return err
	}
	if s.Tag == "" {
		fmt.Fprintf(stdout, "published %d tables to %s committed=%t pushed=%t\n", len(s.Manifest.Tables), repo, s.Committed, s.Pushed)
	} else {
		fmt.Fprintf(stdout, "published %d tables to %s committed=%t pushed=%t tag=%s\n", len(s.Manifest.Tables), repo, s.Committed, s.Pushed, s.Tag)
	}
	return nil
}

func runSubscribe(ctx context.Context, stdout io.Writer, cfg config.Config, args subscribeArgs) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	repo := cmp.Or(args.Import.Share.Repo, cfg.Share.RepoPath)
	branch := cmp.Or(args.Import.Share.Branch, cfg.Share.Branch)
	result, err := share.SubscribeWithOptions(ctx, st, args.Remote, repo, branch, share.ImportOptions{
		Restore: args.Import.Restore, RetainRevisions: args.Import.RetainRevisions,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "subscribed %s mode=%s revisions=%d tables=%d generated_at=%s\n",
		args.Remote, result.Mode, result.Revisions, len(result.Manifest.Tables), result.Manifest.GeneratedAt)
	return nil
}

func runUpdate(ctx context.Context, stdout io.Writer, cfg config.Config, args updateArgs) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	repo := cmp.Or(args.Import.Share.Repo, cfg.Share.RepoPath)
	branch := cmp.Or(args.Import.Share.Branch, cfg.Share.Branch)
	result, resolvedRef, err := share.UpdateAtWithOptions(ctx, st, cfg.Share.Remote, repo, branch, args.Ref, share.ImportOptions{
		Restore: args.Import.Restore, RetainRevisions: args.Import.RetainRevisions,
	})
	if err != nil {
		return err
	}
	if resolvedRef == "" {
		fmt.Fprintf(stdout, "updated mode=%s revisions=%d tables=%d generated_at=%s\n",
			result.Mode, result.Revisions, len(result.Manifest.Tables), result.Manifest.GeneratedAt)
	} else {
		fmt.Fprintf(stdout, "updated ref=%s mode=%s revisions=%d tables=%d generated_at=%s\n",
			resolvedRef, result.Mode, result.Revisions, len(result.Manifest.Tables), result.Manifest.GeneratedAt)
	}
	return nil
}
