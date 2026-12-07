# scrpr

A fast CLI tool for extracting main content from websites. Supports multiple
extraction backends (local readability, Tavily, Jina Reader), browser cookie
integration, and UNIX pipe operations.

## Features

- **Multiple extraction backends** - local readability (default), Tavily Extract API, Jina Reader API
- **Clean content extraction** using readability algorithms with intelligent newline cleaning
- **Pipe-friendly** - full UNIX pipe support, pairs with `sx` for search-to-content pipelines
- **Multiple output formats** - text or Markdown
- **Batch processing** - process multiple URLs with progress, rate limiting, and error resilience
- **Directory output** - save each URL to its own file with `-o dir/`
- **Browser cookie integration** - extract cookies from Chrome, Firefox, Safari, Zen
- **Quiet mode** - `-q` suppresses all non-content output for clean piping
- **Granular exit codes** - 0=ok, 1=network, 2=parse, 3=input, 4=config, 5=io, 6=partial

## Installation

```bash
git clone https://github.com/byteowlz/scrpr.git
cd scrpr
go build -o scrpr ./cmd/scrpr
```

## Quick Start

```bash
# Extract content from a URL
scrpr https://example.com

# Output as Markdown
scrpr https://example.com --format markdown

# Use Jina Reader for JS-heavy sites (no API key needed)
scrpr https://example.com -B jina

# Pipe from sx search
sx "query" -L -n 5 | scrpr --format markdown
```

## xlatch

This repository includes `xlatch_adapter.py` and `xlatch-manifest.json` for registering scrpr as a normal URL-to-Markdown capability. It can be invoked directly or selected in the xlatch iOS app as this device's optional **Save for Later** preparation action. xlatch itself does not depend on scrpr; every client may select any compatible granted action.

After changing the adapter, update the manifest's `execution.sha256`, register the manifest, and approve/grant its exact revision through the normal xlatch flow.

## Extraction Backends

Some commonly used extraction backends:

| Backend | Flag | Auth | Best For |
|---------|------|------|----------|
| **readability** (default) | `-B readability` | None | Fast, local, most sites |
| **tavily** | `-B tavily` | API key | JS-heavy sites, better quality |
| **jina** | `-B jina` | Optional | Free, no auth needed, decent quality |
| **arcticshift** | `-B arcticshift` | None | Archived Reddit posts and comments (auto-routed by default) |
| **brwsr** | `-B brwsr` | brwsr Agent tabs grant | Rendered text from an explicitly chosen browser |

### Readability (Default)

Local extraction using go-readability. No API key needed. Works for most sites.

If readability drops most of the page's section headings (common on sites whose
CSS-module class names contain words like `Header` or `Footer`), scrpr re-runs
it on the `<main>`/`<article>` element with class names stripped and keeps the
result if more headings survive.

```bash
scrpr https://example.com
```

### Tavily Extract API

Cloud-based extraction that handles JavaScript-heavy sites better.
Requires an API key ([free tier: 1,000 credits/month](https://tavily.com/)).

```bash
# Via config
# [extraction.tavily]
# api_key = "tvly-xxx"

# Via env var
export TAVILY_API_KEY="tvly-xxx"

scrpr https://js-heavy-site.com -B tavily --format markdown
```

### Jina Reader API

Free extraction via `r.jina.ai`. Works without an API key (rate limited).
Optional key for higher limits.

```bash
scrpr https://example.com -B jina --format markdown
```

### Browser extension (opt-in)

Install `brwsr-bridge` and connect its Chromium extension on the browser host.
Use `brwsr-bridge status` there to check the connection and find profile IDs.
In the extension, enable **Agent tabs** in **Browser access** for the browser
profile you want scrpr to use. This workspace can read sites signed in with
that profile; choose a separate profile if you want to limit its access.

```bash
scrpr -B brwsr --format markdown 'https://example.com/'
```

scrpr opens an inactive tab labeled `scrpr` (a new workspace group is named
`brwsr: scrpr`; an existing brwsr group is reused), waits for a document
grant, reads at most 16,384 units of rendered text, and closes its own tab.
The bridge refuses to close a tab you are using. The browser handles redirects;
scrpr reads only the resulting granted document. There is no cookie export,
automatic fallback to this backend, or external extractor fallback from it.

Local is the default. To use a remote browser, add this to scrpr's TOML config:

```toml
[extraction.brwsr]
ssh_host = "my-browser"  # SSH alias or user@host, or "" for local
profile = ""             # set a brwsr profile ID if multiple profiles are connected
```

SSH uses existing noninteractive authentication and a known host key; the
remote user's PATH must contain `brwsr-bridge`. Use `--config` to select
between browser configurations. Optional: set `backend = "brwsr"` under
`[extraction]` in a dedicated config to use that backend without `-B`.

## Usage

### Basic

```bash
# Single URL
scrpr https://example.com

# Multiple URLs
scrpr https://a.com https://b.com

# From file
scrpr -f urls.txt

# From pipe
echo "https://example.com" | scrpr
cat urls.txt | scrpr --format markdown
```

### Output Options

```bash
# Save to file
scrpr https://example.com -o article.md --format markdown

# Save each URL to its own file in a directory
scrpr https://a.com https://b.com -o articles/

# Include metadata
scrpr https://example.com --include-metadata
```

### Batch Processing

```bash
# Rate limiting
scrpr -f urls.txt --delay 0.5

# Continue on error
scrpr -f urls.txt --continue-on-error

# Progress indicator
scrpr -f urls.txt --progress

# Quiet mode (content only, no stderr)
scrpr -f urls.txt -q
```

### Pipelines with sx

```bash
# Search and extract content
sx "rust error handling" -L -n 5 | scrpr --format markdown

# Save to directory
sx "query" -L -n 5 | scrpr --format markdown -o articles/

# Use Jina for JS-heavy results
sx "query" -L -n 5 | scrpr -B jina --format markdown

# With rate limiting and error resilience
sx "query" -L -n 10 | scrpr --delay 0.5 --continue-on-error

# Quiet pipeline
sx "query" -L -n 5 | scrpr -q --format markdown > output.md
```

### Reddit archive

In automatic mode, Reddit post and comment permalinks (including Old Reddit
and `redd.it` post links) are read from [Arctic Shift](https://arctic-shift.photon-reddit.com).
No Reddit account, cookies, or API key are needed. An archive miss does not
fall back to Reddit. For opaque `/s/` share links, copy the full permalink.

```bash
# Read an archived post and up to 50 comments, oldest first (flat, with parent IDs)
scrpr https://redd.it/7cff0b --format markdown
scrpr https://redd.it/7cff0b --no-thread            # post only
scrpr https://redd.it/7cff0b --reddit-comments 100  # optional limit, 0 to 100

# Search titles and post bodies in a subreddit for a time window
scrpr reddit search --subreddit golang --after 2024-01-01 --before 2024-02-01 --format json compiler

# List/search comments under a post; a full comment permalink reads just that comment
scrpr reddit search --kind comments --thread 7cff0b --format json

# Feed result permalinks back to scrpr
scrpr reddit search --subreddit golang --limit 5 --format urls | scrpr --no-thread
```

Search returns one page of up to 100 entries ordered by creation time
(`--sort asc|desc`), not score or relevance. Keyword search requires a
subreddit or author; comments also support keywords scoped to a thread.
If JSON reports `limit_reached`, narrow the time window and deduplicate
overlapping results by ID. JSON includes archive provenance, canonical
`reddit_url` values, and snapshot fields when available.
The archive can be hours or more behind and miss records altogether; scores
and comment counts are archived snapshots, not a measure of what's hot now.

### X/Twitter Threads

Tweet URLs are auto-routed to the fxtwitter backend (no API key needed) and
return the entire unrolled thread by default — numbered and separated per
post. Works with any tweet ID in the thread: the full thread is returned from
its first post. Threads with a single post render as plain tweet text.

Quoted posts are fetched too: if any post in the thread quotes another tweet,
the quoted tweet (or the quoted thread, if the quote is part of one) is
appended as a labelled section (depth 1, deduplicated, capped at 5 quotes;
deleted quotes are skipped silently).

```bash
# Entire thread + quoted content (default)
scrpr https://x.com/user/status/123 --format markdown

# Focal tweet only
scrpr --no-thread https://x.com/user/status/123

# Thread without quote expansion
scrpr --no-quotes https://x.com/user/status/123

# Thread with metadata header
scrpr --include-metadata https://x.com/user/status/123
```

For the fxtwitter/vxtwitter backends, if the thread fetch fails, scrpr falls
back to the single tweet. Thread and quote output includes the full text of
attached X Articles when FxTwitter supplies it. `thread_posts` and
`quoted_threads` counts are added to the metadata.

### All Flags

```
Flags:
  -B, --extract-backend string   override auto-routing (see scrpr --help for backends)
      --thread                   include X/Twitter threads and archived Reddit comments (default)
      --no-thread                extract only the linked post or comment
      --reddit-comments int      maximum archived comments per Reddit post (default 50)
      --quotes                   also fetch quoted posts/threads for tweet URLs (default)
      --no-quotes                do not fetch quoted posts/threads
  -f, --file string              read URLs from file
  -o, --output string            output to file or directory
      --format string            text or markdown (default "text")
      --separator string         separator for multiple URLs (default "---")
      --null-separator           null byte separator (for xargs -0)
  -c, --concurrency int          max concurrent requests (default 5)
      --batch-size int           process in batches of N
      --progress                 show progress for batch processing
  -b, --browser string           browser for cookies (chrome/firefox/safari/zen)
      --javascript               force JS rendering
      --no-js                    disable JS rendering
      --skip-banners             skip cookie banners (default true)
      --timeout int              request timeout in seconds (default 30)
      --include-metadata         include page metadata
      --user-agent string        custom user agent
      --ua string                alias for --user-agent
      --browser-agent string     browser agent type
      --continue-on-error        continue on URL failures
      --no-follow-redirects      disable HTTP redirects
      --delay float              seconds between requests
  -v, --verbose                  verbose output
  -q, --quiet                    suppress non-content output
      --config string            config file path
```

## Configuration

Config at `$XDG_CONFIG_HOME/scrpr/config.toml` (auto-created on first run).

### Bot UA Fallback

When the readability backend receives a blocking status (401/402/403/429/999)
and no explicit `--user-agent` was set, scrpr automatically retries with
well-known AI crawler user agents (`Claude-User`, `OpenAI File Downloader`,
`XaiImageApiFetch/1.0`, Googlebot). Many sites whitelist these agents while
blocking generic traffic. Set an explicit `--user-agent` to disable this.

The working UA per domain is remembered in
`$XDG_STATE_HOME/scrpr/ua-memory.json` (fallback `~/.local/state`) so future
requests to that domain start with the known-good agent.

```toml
[extraction]
backend = ""                     # auto; choose a backend to override routing
min_content_length = 100
remove_ads = true

[extraction.tavily]
api_key = ""                     # or set TAVILY_API_KEY env var
extract_depth = "basic"          # basic or advanced

[extraction.jina]
api_key = ""                     # optional, for higher rate limits

[output]
default_format = "text"
preserve_links = true

[network]
timeout = 30
browser_agent = "auto"
follow_redirects = true
delay = 0

[parallel]
max_concurrency = 5
show_progress = true
fail_fast = false
```

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Network error |
| 2 | Parse/extraction error |
| 3 | Invalid input |
| 4 | Config error |
| 5 | File I/O error |
| 6 | Partial success (some URLs failed) |

## License

MIT License
