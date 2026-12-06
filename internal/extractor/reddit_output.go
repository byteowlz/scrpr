package extractor

import (
	"fmt"
	"strconv"
	"strings"
)

func redditExtractResult(entry RedditArchiveEntry, format string) *ExtractResult {
	md := map[string]string{
		"source": ArcticShiftSource, "url": entry.RedditURL, "subreddit": entry.Subreddit,
		"author": entry.Author, "created_at": redditArchiveTime(entry.CreatedUTC),
		"retrieved_on": redditArchiveTime(entry.RetrievedOn), "parent_id": entry.ParentID,
	}
	if entry.Score != nil {
		md["archived_score"] = strconv.FormatInt(*entry.Score, 10)
	}
	if entry.NumComments != nil {
		md["archived_comments"] = strconv.FormatInt(*entry.NumComments, 10)
	}
	title := redditEntryTitle(entry)
	return &ExtractResult{
		URL: entry.RedditURL, Title: title, Metadata: md,
		Content: RedditArchiveNote + "\n\n" + renderRedditEntry(entry, format, 1),
	}
}

func redditEntryTitle(entry RedditArchiveEntry) string {
	if entry.LinkID != "" {
		return "Comment " + entry.ID
	}
	if strings.TrimSpace(entry.Title) == "" {
		return "Post " + entry.ID
	}
	return strings.Join(strings.Fields(entry.Title), " ")
}

func renderRedditEntry(entry RedditArchiveEntry, format string, headingLevel int) string {
	var out strings.Builder
	out.WriteString(redditHeading(redditEntryTitle(entry), format, headingLevel))
	out.WriteString(entry.RedditURL + "\n")
	if entry.Author != "" {
		fmt.Fprintf(&out, "Author: %s\n", entry.Author)
	}
	if posted := redditArchiveTime(entry.CreatedUTC); posted != "" {
		fmt.Fprintf(&out, "Posted: %s\n", posted)
	}
	if entry.ParentID != "" {
		fmt.Fprintf(&out, "Parent: %s\n", entry.ParentID)
	}
	if body := strings.TrimSpace(entry.SelfText + entry.Body); body != "" {
		fmt.Fprintf(&out, "\n%s\n", body)
	}
	if entry.OutboundURL != "" && !IsRedditURL(entry.OutboundURL) {
		fmt.Fprintf(&out, "\nPost link: %s\n", entry.OutboundURL)
	}
	return out.String()
}

func redditHeading(title, format string, level int) string {
	if format == "markdown" {
		return strings.Repeat("#", level) + " " + title + "\n\n"
	}
	return title + "\n\n"
}

func renderRedditComments(result RedditSearchResult, format string) string {
	var out strings.Builder
	out.WriteString("\n" + redditHeading("Archived comments (oldest first)", format, 2))
	if len(result.Results) == 0 {
		out.WriteString("No comments found in the archive.\n")
		return out.String()
	}
	if result.LimitReached {
		fmt.Fprintf(&out, "Showing the first %d archived comments; use 'scrpr reddit search --kind comments --thread %s' with time filters to look for more.\n\n",
			result.Limit, parseRedditID(result.Results[0].LinkID, "t3_"))
	}
	out.WriteString(result.renderEntries(format, 3))
	return out.String()
}

// Render formats one search page. JSON and URL-only output are CLI concerns.
func (r RedditSearchResult) Render(format string) string {
	var out strings.Builder
	out.WriteString(RedditArchiveNote + "\n\n")
	if len(r.Results) == 0 {
		out.WriteString("No matches in the archive.\n")
		return out.String()
	}
	if r.LimitReached {
		fmt.Fprintf(&out, "Reached the %d-result limit; use narrower time windows to look for more.\n\n", r.Limit)
	}
	out.WriteString(r.renderEntries(format, 2))
	return out.String()
}

func (r RedditSearchResult) renderEntries(format string, headingLevel int) string {
	var out strings.Builder
	for _, entry := range r.Results {
		out.WriteString(renderRedditEntry(entry, format, headingLevel) + "\n")
	}
	return out.String()
}
