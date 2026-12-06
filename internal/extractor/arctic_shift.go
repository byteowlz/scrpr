package extractor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ArcticShiftSource = "arcticshift"
	RedditArchiveNote = "Source: Arctic Shift (Reddit archive; coverage is incomplete and activity counts are snapshots)."
	MaxRedditResults  = 100

	postFields    = "id,subreddit,author,created_utc,retrieved_on,score,title,selftext,num_comments,url"
	commentFields = "id,subreddit,author,created_utc,retrieved_on,score,body,link_id,parent_id"
)

// ArcticShiftBackend reads public, archived Reddit posts and comments without contacting Reddit.
type ArcticShiftBackend struct {
	baseURL      string
	client       *http.Client
	commentLimit int
}

func NewArcticShiftBackend(commentLimit int) *ArcticShiftBackend {
	return &ArcticShiftBackend{
		baseURL:      "https://arctic-shift.photon-reddit.com/api",
		commentLimit: commentLimit,
		client: &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (*ArcticShiftBackend) Name() string      { return ArcticShiftSource }
func (*ArcticShiftBackend) IsAvailable() bool { return true }

// RedditArchiveEntry contains the fields scrpr needs from posts or comments. The
// archive does not always have counters or a retrieval timestamp for each entry.
type RedditArchiveEntry struct {
	ID          string `json:"id"`
	Subreddit   string `json:"subreddit,omitempty"`
	Author      string `json:"author,omitempty"`
	CreatedUTC  int64  `json:"created_utc,omitempty"`
	RetrievedOn int64  `json:"retrieved_on,omitempty"`
	Score       *int64 `json:"score,omitempty"`
	Title       string `json:"title,omitempty"`
	SelfText    string `json:"selftext,omitempty"`
	NumComments *int64 `json:"num_comments,omitempty"`
	OutboundURL string `json:"url,omitempty"`
	Body        string `json:"body,omitempty"`
	LinkID      string `json:"link_id,omitempty"`
	ParentID    string `json:"parent_id,omitempty"`
	RedditURL   string `json:"reddit_url"`
}

var (
	redditIDPattern   = regexp.MustCompile(`^[a-z0-9]+$`)
	redditNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
)

// parseRedditID accepts bare IDs and the matching Reddit fullname prefix.
func parseRedditID(id, prefix string) string {
	id = strings.TrimPrefix(strings.ToLower(id), prefix)
	if redditIDPattern.MatchString(id) {
		return id
	}
	return ""
}

func redditURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	switch strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") {
	case "reddit.com", "www.reddit.com", "old.reddit.com", "new.reddit.com", "np.reddit.com", "m.reddit.com", "redd.it", "www.redd.it":
		return u
	default:
		return nil
	}
}

// IsRedditURL detects Reddit site URLs, including unsupported paths where the
// default dispatcher should not silently fall through to a live-site scraper.
func IsRedditURL(raw string) bool { return redditURL(raw) != nil }

func redditPermalinkIDs(u *url.URL) (post, comment string) {
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) == 1 && strings.HasSuffix(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), "redd.it") {
		return parseRedditID(p[0], "t3_"), ""
	}
	if len(p) >= 3 && p[0] == "r" && redditNamePattern.MatchString(p[1]) {
		p = p[2:]
	}
	if len(p) == 2 && p[0] == "gallery" {
		return parseRedditID(p[1], "t3_"), ""
	}
	if len(p) < 2 || len(p) > 4 || p[0] != "comments" {
		return "", ""
	}
	post = parseRedditID(p[1], "t3_")
	if len(p) == 3 && (strings.HasPrefix(p[1], "t3_") || strings.HasPrefix(p[2], "t1_")) {
		comment = parseRedditID(p[2], "t1_")
		if comment == "" {
			return "", ""
		}
	}
	if len(p) == 4 {
		comment = parseRedditID(p[3], "t1_")
		if comment == "" {
			return "", ""
		}
	}
	return post, comment
}

func (a *ArcticShiftBackend) Extract(ctx context.Context, rawURL, format string) (*ExtractResult, error) {
	u := redditURL(rawURL)
	if u == nil {
		return nil, fmt.Errorf("arcticshift: not a Reddit URL")
	}
	postID, commentID := redditPermalinkIDs(u)
	if postID == "" {
		return nil, fmt.Errorf("arcticshift: use a Reddit post/comment permalink or redd.it post link; for subreddit listings use 'scrpr reddit search --subreddit NAME'")
	}
	if commentID != "" {
		comment, err := a.lookup(ctx, "comments", commentID, commentFields)
		if err != nil {
			return nil, err
		}
		if parseRedditID(comment.LinkID, "t3_") != postID {
			return nil, fmt.Errorf("arcticshift: comment %s does not belong to post %s", commentID, postID)
		}
		return redditExtractResult(comment, format), nil
	}
	if a.commentLimit < 0 || a.commentLimit > MaxRedditResults {
		return nil, fmt.Errorf("arcticshift: --reddit-comments must be between 0 and %d", MaxRedditResults)
	}
	post, err := a.lookup(ctx, "posts", postID, postFields)
	if err != nil {
		return nil, err
	}
	result := redditExtractResult(post, format)
	if a.commentLimit > 0 {
		comments, err := a.Search(ctx, RedditSearchQuery{Kind: "comments", Thread: postID, Limit: a.commentLimit, Sort: "asc"})
		if err != nil {
			return nil, fmt.Errorf("could not read archived comments (use --no-thread for the post alone): %w", err)
		}
		result.Content += renderRedditComments(comments, format)
	}
	return result, nil
}

func (a *ArcticShiftBackend) lookup(ctx context.Context, kind, id, fields string) (RedditArchiveEntry, error) {
	entries, err := a.fetch(ctx, kind+"/ids", url.Values{"ids": {id}, "fields": {fields}})
	if err != nil {
		return RedditArchiveEntry{}, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.ID, id) {
			return entry, nil
		}
	}
	return RedditArchiveEntry{}, fmt.Errorf("arcticshift: %s ID %s not found in the archive", kind, id)
}

// RedditSearchQuery describes one bounded archive query, not a live Reddit search.
type RedditSearchQuery struct {
	Kind, Subreddit, Author, Thread, Keywords, After, Before, Sort string
	Limit                                                          int
}

// Params validates the query before a request is attempted and maps it to the
// archive's distinct post and comment search endpoints.
func (q RedditSearchQuery) params() (url.Values, error) {
	if q.Kind != "posts" && q.Kind != "comments" {
		return nil, fmt.Errorf("--kind must be posts or comments")
	}
	if q.Sort != "asc" && q.Sort != "desc" {
		return nil, fmt.Errorf("--sort must be asc or desc (creation time)")
	}
	if q.Limit < 1 || q.Limit > MaxRedditResults {
		return nil, fmt.Errorf("--limit must be between 1 and %d", MaxRedditResults)
	}
	if q.Thread != "" && (q.Kind != "comments" || parseRedditID(q.Thread, "t3_") == "") {
		return nil, fmt.Errorf("--thread requires --kind comments and a Reddit post ID")
	}
	if q.Subreddit == "" && q.Author == "" && q.Thread == "" {
		if strings.TrimSpace(q.Keywords) != "" {
			return nil, fmt.Errorf("keyword search requires --subreddit, --author, or (for comments) --thread")
		}
		if q.After == "" && q.Before == "" {
			return nil, fmt.Errorf("provide a subreddit, author, thread ID, or time filter")
		}
	}

	fields, keyword := postFields, "query"
	if q.Kind == "comments" {
		fields, keyword = commentFields, "body"
	}
	params := url.Values{"sort": {q.Sort}, "limit": {strconv.Itoa(q.Limit)}, "fields": {fields}}
	for key, value := range map[string]string{
		"subreddit": q.Subreddit, "author": q.Author, "after": q.After, "before": q.Before,
		keyword: strings.TrimSpace(q.Keywords),
	} {
		if value != "" {
			params.Set(key, value)
		}
	}
	if q.Thread != "" {
		params.Set("link_id", "t3_"+parseRedditID(q.Thread, "t3_"))
	}
	return params, nil
}

// RedditSearchResult keeps archive provenance and page limits with JSON output.
type RedditSearchResult struct {
	Source       string               `json:"source"`
	Kind         string               `json:"kind"`
	Limit        int                  `json:"limit"`
	LimitReached bool                 `json:"limit_reached"`
	Results      []RedditArchiveEntry `json:"results"`
}

func (a *ArcticShiftBackend) Search(ctx context.Context, q RedditSearchQuery) (RedditSearchResult, error) {
	params, err := q.params()
	if err != nil {
		return RedditSearchResult{}, err
	}
	entries, err := a.fetch(ctx, q.Kind+"/search", params)
	if err != nil {
		return RedditSearchResult{}, err
	}
	return RedditSearchResult{
		Source: a.Name(), Kind: q.Kind, Limit: q.Limit, LimitReached: len(entries) >= q.Limit, Results: entries,
	}, nil
}

func (a *ArcticShiftBackend) fetch(ctx context.Context, endpoint string, params url.Values) ([]RedditArchiveEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/"+endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("arcticshift: invalid request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "scrpr (https://github.com/byteowlz/scrpr)")
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("arcticshift: failed to fetch %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	return decodeRedditResponse(resp)
}

func decodeRedditResponse(resp *http.Response) ([]RedditArchiveEntry, error) {
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("arcticshift: HTTP error 429 (rate limited; retry later)")
	}
	const maxBody = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("arcticshift: failed to fetch response body: %w", err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("arcticshift: response too large; lower the result limit")
	}
	var payload struct {
		Data  []RedditArchiveEntry `json:"data"`
		Error string               `json:"error"`
	}
	err = json.Unmarshal(body, &payload)
	if resp.StatusCode != http.StatusOK {
		if payload.Error != "" {
			return nil, fmt.Errorf("arcticshift: HTTP error %d: %s", resp.StatusCode, payload.Error)
		}
		return nil, fmt.Errorf("arcticshift: HTTP error %d", resp.StatusCode)
	}
	if err != nil {
		return nil, fmt.Errorf("arcticshift: invalid JSON response: %w", err)
	}
	if payload.Error != "" || payload.Data == nil {
		return nil, fmt.Errorf("arcticshift: missing results (archive error: %q)", payload.Error)
	}
	for i := range payload.Data {
		entry := &payload.Data[i]
		entry.RedditURL = entry.permalink()
		if entry.RedditURL == "" {
			return nil, fmt.Errorf("arcticshift: invalid ID in archive results")
		}
	}
	return payload.Data, nil
}

func (e RedditArchiveEntry) permalink() string {
	base := "https://www.reddit.com"
	if redditNamePattern.MatchString(e.Subreddit) {
		base += "/r/" + e.Subreddit
	}
	if e.LinkID != "" {
		post, comment := parseRedditID(e.LinkID, "t3_"), parseRedditID(e.ID, "t1_")
		if post != "" && comment != "" {
			return base + "/comments/" + post + "/_/" + comment + "/"
		}
	} else if post := parseRedditID(e.ID, "t3_"); post != "" {
		return base + "/comments/" + post + "/"
	}
	return ""
}

func redditArchiveTime(epoch int64) string {
	if epoch <= 0 {
		return ""
	}
	return time.Unix(epoch, 0).UTC().Format(time.RFC3339)
}
