package extractor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedditPermalinks(t *testing.T) {
	tests := []struct{ url, post, comment string }{
		{"https://redd.it/abc123?utm_source=share", "abc123", ""},
		{"https://www.reddit.com/comments/abc123/", "abc123", ""},
		{"https://old.reddit.com/r/golang/comments/abc123/a_title/def456/?context=3", "abc123", "def456"},
		{"https://www.reddit.com/r/golang/comments/t3_abc123/def456", "abc123", "def456"},
		{"https://www.reddit.com/gallery/AbC123", "abc123", ""},
		{"https://www.reddit.com/r/golang/s/opaque", "", ""},
		{"https://www.reddit.com/r/golang/comments/abc123/title/!bad!", "", ""},
		{"https://www.reddit.com/r/golang/", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			u := redditURL(tt.url)
			if u == nil {
				t.Fatal("expected Reddit host")
			}
			if post, comment := redditPermalinkIDs(u); post != tt.post || comment != tt.comment {
				t.Fatalf("got %q %q, want %q %q", post, comment, tt.post, tt.comment)
			}
		})
	}
	for _, raw := range []string{"https://reddit.com.example.org/comments/abc", "https://reddit.com@example.org/comments/abc", "file://reddit.com/comments/abc"} {
		if IsRedditURL(raw) {
			t.Errorf("unexpected Reddit route for %s", raw)
		}
	}
}

func testArcticShift(t *testing.T, limit int, handler http.HandlerFunc) *ArcticShiftBackend {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	a := NewArcticShiftBackend(limit)
	a.baseURL = server.URL
	return a
}

func TestRedditExtractThread(t *testing.T) {
	a := testArcticShift(t, 1, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/posts/ids":
			if q.Get("ids") != "abc" || q.Get("fields") != postFields {
				t.Errorf("bad lookup: %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[{"id":"abc","subreddit":"test","title":"Archived post","selftext":"Post body","score":0,"num_comments":2}]}`)
		case "/comments/search":
			if q.Get("link_id") != "t3_abc" || q.Get("limit") != "1" || q.Get("sort") != "asc" {
				t.Errorf("bad thread request: %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[{"id":"def","link_id":"t3_abc","parent_id":"t3_abc","body":"First reply","subreddit":"test"}]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	post, err := a.Extract(t.Context(), "https://redd.it/abc", "markdown")
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"Arctic Shift", "# Archived post", "Post body", "Archived comments (oldest first)", "first 1 archived comments", "First reply", "/comments/abc/_/def/"} {
		if !strings.Contains(post.Content, fragment) {
			t.Errorf("missing %q in %s", fragment, post.Content)
		}
	}
	if post.Metadata["archived_score"] != "0" || post.Metadata["archived_comments"] != "2" {
		t.Errorf("snapshot metadata: %#v", post.Metadata)
	}
}

func TestRedditLinkedCommentAndPostOnly(t *testing.T) {
	a := testArcticShift(t, 0, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/comments/ids" && r.URL.Query().Get("ids") == "def":
			fmt.Fprint(w, `{"data":[{"id":"def","link_id":"t3_abc","body":"Focused reply"}]}`)
		case r.URL.Path == "/posts/ids" && r.URL.Query().Get("ids") == "abc":
			fmt.Fprint(w, `{"data":[{"id":"abc","title":"Only the post"}]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	for path, want := range map[string]string{"abc/_/def/": "Focused reply", "abc/": "Only the post"} {
		got, err := a.Extract(t.Context(), "https://www.reddit.com/comments/"+path, "text")
		if err != nil || !strings.Contains(got.Content, want) || strings.Contains(got.Content, "Archived comments") {
			t.Errorf("%s: %v, %v", path, got, err)
		}
	}
	if _, err := a.Extract(t.Context(), "https://www.reddit.com/comments/999/_/def/", "text"); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Errorf("wrong thread: %v", err)
	}
}

func TestRedditSearchFilters(t *testing.T) {
	a := testArcticShift(t, 0, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/comments/search" || q.Get("body") != "a + b&c" || q.Get("link_id") != "t3_abc" ||
			q.Get("after") != "2024-01-01" || q.Get("before") != "2024-02-01" || q.Get("limit") != "2" ||
			q.Get("subreddit") != "r/test" || q.Get("author") != "u/test" || q.Get("sort") != "asc" {
			t.Errorf("wrong request: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[]}`)
	})
	ctx := t.Context()
	result, err := a.Search(ctx, RedditSearchQuery{
		Kind: "comments", Thread: "t3_abc", Keywords: "a + b&c", After: "2024-01-01", Before: "2024-02-01",
		Limit: 2, Sort: "asc", Subreddit: "r/test", Author: "u/test",
	})
	if err != nil || result.Source != ArcticShiftSource || result.Results == nil || len(result.Results) != 0 || result.LimitReached {
		t.Fatalf("search result: %+v, %v", result, err)
	}
	if _, err := a.Search(ctx, RedditSearchQuery{Kind: "posts", Limit: 5, Sort: "desc", Keywords: "unscoped"}); err == nil {
		t.Fatal("accepted unscoped keyword query")
	}
}

func TestRedditArchiveErrors(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
		code             int
	}{
		{"missing entry", `{"data":[]}`, "not found in the archive", 200},
		{"rate limit", "", "retry later", 429},
		{"query rejected", `{"data":null,"error":"Timeout. Maybe slow down a bit"}`, "Timeout", 422},
		{"malformed", `<html>not an archive response</html>`, "invalid JSON", 200},
		{"no data", `{"data":null}`, "missing results", 200},
		{"redirect", "", "HTTP error 302", 302},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := testArcticShift(t, 0, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/posts/ids" {
					t.Errorf("unexpected request: %s", r.URL)
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tt.code)
				fmt.Fprint(w, tt.body)
			})
			_, err := a.Extract(t.Context(), "https://redd.it/abc", "text")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRedditSearchHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a := testArcticShift(t, 0, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	if _, err := a.Search(ctx, RedditSearchQuery{Kind: "posts", Sort: "desc", Limit: 1, Subreddit: "test"}); err == nil {
		t.Fatal("expected cancellation error")
	}
}
