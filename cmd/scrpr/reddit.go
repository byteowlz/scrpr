package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/byteowlz/scrpr/internal/extractor"
	"github.com/spf13/cobra"
)

func archiveBackend() extractor.Backend {
	if !thread || noThread {
		return extractor.NewArcticShiftBackend(0)
	}
	return extractor.NewArcticShiftBackend(redditComments)
}

func newRedditCommand(search func(context.Context, extractor.RedditSearchQuery) (extractor.RedditSearchResult, error)) *cobra.Command {
	redditCmd := &cobra.Command{Use: "reddit", Short: "Read the public Arctic Shift Reddit archive"}
	var query extractor.RedditSearchQuery
	var format string
	var requestTimeout time.Duration

	searchCmd := &cobra.Command{
		Use:   "search [keywords]",
		Short: "Search archived Reddit posts or comments (not live results)",
		Long: `Search public posts and comments archived by Arctic Shift.
Keyword queries require a subreddit or author (or a thread for comments).
Results are ordered by creation time, not relevance or popularity.
Use narrower --after/--before windows if the limit is reached.`,
		Example: `  scrpr reddit search --subreddit golang --after 2024-01-01 --before 2024-02-01 compiler
  scrpr reddit search --kind comments --thread 7cff0b --format json
  scrpr reddit search --subreddit golang --limit 5 --format urls | scrpr --no-thread`,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch format {
			case "text", "markdown", "json", "urls":
			default:
				return exitError(ExitInvalidInput, "--format must be text, markdown, json, or urls")
			}
			if requestTimeout <= 0 {
				return exitError(ExitInvalidInput, "--timeout must be positive")
			}
			query.Keywords = strings.Join(args, " ")
			ctx, cancel := context.WithTimeout(cmd.Context(), requestTimeout)
			defer cancel()
			result, err := search(ctx, query)
			if err != nil {
				return exitError(ExitProcessError, "Reddit archive search: %v", err)
			}
			if err := writeRedditSearch(cmd, result, format); err != nil {
				return exitError(ExitFileIOError, "write Reddit search results: %v", err)
			}
			return nil
		},
	}
	flags := searchCmd.Flags()
	flags.StringVar(&query.Kind, "kind", "posts", "archive record type (posts|comments)")
	flags.StringVar(&query.Subreddit, "subreddit", "", "subreddit (name or r/name)")
	flags.StringVar(&query.Author, "author", "", "author (name or u/name)")
	flags.StringVar(&query.Thread, "thread", "", "post ID (comment search only)")
	flags.StringVar(&query.After, "after", "", "posted after this date (YYYY-MM-DD, RFC3339, Unix seconds, or e.g. 7d)")
	flags.StringVar(&query.Before, "before", "", "posted before this date (same formats as --after)")
	flags.IntVar(&query.Limit, "limit", 25, "maximum results (1–100)")
	flags.StringVar(&query.Sort, "sort", "desc", "creation time order (asc|desc)")
	flags.StringVar(&format, "format", "text", "output format (text|markdown|json|urls)")
	flags.DurationVar(&requestTimeout, "timeout", 30*time.Second, "request timeout (e.g. 15s)")
	redditCmd.AddCommand(searchCmd)
	return redditCmd
}

func writeRedditSearch(cmd *cobra.Command, result extractor.RedditSearchResult, format string) error {
	out := cmd.OutOrStdout()
	switch format {
	case "json":
		return json.NewEncoder(out).Encode(result)
	case "urls":
		for _, entry := range result.Results {
			if _, err := fmt.Fprintln(out, entry.RedditURL); err != nil {
				return err
			}
		}
		if result.LimitReached {
			fmt.Fprintf(cmd.ErrOrStderr(), "Arctic Shift: reached the %d-result limit; use narrower time windows to look for more.\n", result.Limit)
		}
	default:
		_, err := fmt.Fprint(out, result.Render(format))
		return err
	}
	return nil
}
