package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/openclaw/crawlkit/releasecheck"
	"github.com/openclaw/notcrawl/internal/config"
)

const notcrawlUpgradeHint = "brew upgrade openclaw/tap/notcrawl"

func notcrawlReleaseCheckOptions(force bool) releasecheck.Options {
	cfg := config.Default()
	return releasecheck.Options{
		AppName:        "notcrawl",
		Owner:          "openclaw",
		Repo:           "notcrawl",
		CurrentVersion: version,
		CacheDir:       cfg.CacheDir,
		Force:          force,
		Client:         &http.Client{Timeout: 5 * time.Second},
	}
}

func maybeNotifyRelease(ctx context.Context, stderr io.Writer, args []string) {
	_, _ = releasecheck.Notify(ctx, releasecheck.NotifyOptions{
		Options:     notcrawlReleaseCheckOptions(false),
		Stderr:      stderr,
		InstallHint: notcrawlUpgradeHint,
		Args:        args,
		IsTerminal:  releasecheck.StderrIsTerminal(),
	})
}

func runCheckUpdate(ctx context.Context, stdout io.Writer, jsonOut, force bool) error {
	result, err := releasecheck.Check(ctx, notcrawlReleaseCheckOptions(force))
	if err != nil && !errors.Is(err, releasecheck.ErrSkipped) {
		return err
	}
	if jsonOut {
		return writeJSON(stdout, result)
	}
	_, err = fmt.Fprint(stdout, releasecheck.StatusText("notcrawl", notcrawlUpgradeHint, result))
	return err
}
