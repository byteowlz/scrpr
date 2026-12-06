package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/byteowlz/scrpr/internal/config"
	"github.com/byteowlz/scrpr/internal/extractor"
)

func TestRedditSearchCommandOutput(t *testing.T) {
	const link = "https://www.reddit.com/comments/abc/"
	for _, format := range []string{"json", "urls", "markdown"} {
		t.Run(format, func(t *testing.T) {
			cmd := newRedditCommand(func(ctx context.Context, q extractor.RedditSearchQuery) (extractor.RedditSearchResult, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("search request lacks deadline")
				}
				if q.Subreddit != "test" || q.Keywords != "foo bar" || q.Limit != 1 || q.Kind != "posts" || q.Sort != "desc" {
					t.Errorf("unexpected search query: %+v", q)
				}
				return extractor.RedditSearchResult{Source: extractor.ArcticShiftSource, Limit: 1, LimitReached: true,
					Results: []extractor.RedditArchiveEntry{{ID: "abc", Title: "A search result", RedditURL: link}}}, nil
			})
			var out, diagnostics bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&diagnostics)
			cmd.SetArgs([]string{"search", "--format", format, "--subreddit", "test", "--limit", "1", "foo", "bar"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			switch format {
			case "json":
				var result extractor.RedditSearchResult
				if err := json.Unmarshal(out.Bytes(), &result); err != nil || !result.LimitReached || result.Source != "arcticshift" || len(result.Results) != 1 {
					t.Fatalf("unexpected JSON output: %s (%v)", out.String(), err)
				}
			case "urls":
				if out.String() != link+"\n" || !strings.Contains(diagnostics.String(), "limit") {
					t.Fatalf("pipe output: %q, diagnostics: %q", out.String(), diagnostics.String())
				}
			case "markdown":
				if !strings.Contains(out.String(), "## A search result") {
					t.Fatalf("unexpected Markdown output: %s", out.String())
				}
			}
		})
	}
}

func TestRootStillAcceptsURLArguments(t *testing.T) {
	const input = "https://example.com/article"
	cmd, args, err := rootCmd.Find([]string{input, "--no-thread"})
	if err != nil || cmd != rootCmd || len(args) != 2 || args[0] != input {
		t.Fatalf("root URL was lost with the addition of a subcommand: %v, %v", args, err)
	}
}

func TestRedditAutoRouteDoesNotFallBack(t *testing.T) {
	_, err := processURL("https://www.reddit.com/r/golang/s/opaque", config.Default())
	if err == nil || !strings.Contains(err.Error(), "use a Reddit post/comment permalink") {
		t.Fatalf("wanted actionable archive error, got %v", err)
	}
}
