package extractor

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	BrwsrSource   = "brwsr"
	brwsrMaxChars = 16384 // The bridge's v1 read limit.
)

var brwsrSSHHost = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]*$`)

// BrwsrBackend opens disposable background tabs through the bridge. Only the
// extension may grant document access, and pre-existing tabs are never read.
type BrwsrBackend struct {
	sshHost, profile string
	call             func(context.Context, bridgeRequest) (bridgeResponse, error)
}

func NewBrwsrBackend(sshHost, profile string) *BrwsrBackend {
	b := &BrwsrBackend{sshHost: sshHost, profile: profile}
	b.call = b.callBridge
	return b
}

func (*BrwsrBackend) Name() string { return BrwsrSource }
func (b *BrwsrBackend) IsAvailable() bool {
	if b.sshHost != "" && !brwsrSSHHost.MatchString(b.sshHost) {
		return false
	}
	name, _ := b.command()
	_, err := exec.LookPath(name)
	return err == nil
}

type bridgeRequest struct {
	Version    int    `json:"version"`
	ID         string `json:"id"`
	Op         string `json:"op"`
	Profile    string `json:"profile_id,omitempty"`
	TabID      *int   `json:"tab_id,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
	MaxChars   int    `json:"max_chars,omitempty"`
	URL        string `json:"url,omitempty"`
	Label      string `json:"label,omitempty"`
}

type bridgeTab struct {
	ID         *int   `json:"tab_id"`
	DocumentID string `json:"document_id"`
	URL        string `json:"url"`
}

type bridgeResponse struct {
	Version    int         `json:"version"`
	ID         string      `json:"id"`
	Outcome    string      `json:"outcome"`
	Code       string      `json:"code"`
	DenyHint   string      `json:"deny_hint"`
	Profile    string      `json:"profile_id"`
	Tabs       []bridgeTab `json:"tabs"`
	URL        string      `json:"url"`
	Title      string      `json:"title"`
	Text       string      `json:"text"`
	TabID      *int        `json:"tab_id"`
	DocumentID string      `json:"document_id"`
	Owned      bool        `json:"owned"`
	Closed     bool        `json:"closed"`
	Access     string      `json:"access"`
}

func (b *BrwsrBackend) Extract(ctx context.Context, rawURL, format string) (result *ExtractResult, err error) {
	if !validBrwsrURL(rawURL) {
		return nil, fmt.Errorf("brwsr: expected an HTTP(S) URL without user info")
	}
	opened, err := b.call(ctx, bridgeRequest{Op: "tab_open", Profile: b.profile, URL: rawURL, Label: "scrpr"})
	if err != nil {
		return nil, fmt.Errorf("brwsr: open not confirmed (check Agent tabs before retrying): %w", err)
	}
	if !opened.Owned || opened.TabID == nil || *opened.TabID < 0 || opened.Profile == "" ||
		(b.profile != "" && opened.Profile != b.profile) {
		return nil, fmt.Errorf("brwsr: bridge did not confirm an owned tab in the expected profile")
	}
	defer func() {
		if cleanupErr := b.closeOwned(ctx, opened); cleanupErr != nil {
			if result != nil {
				result.Content += "\n[brwsr: background tab cleanup not confirmed; check the browser]\n"
			} else {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()
	if opened.Access != "control" && opened.Access != "pending" {
		return nil, fmt.Errorf("brwsr: no browser grant; enable Agent tabs in the extension's Browser access settings")
	}
	tab, err := b.waitForTab(ctx, opened)
	if err != nil {
		return nil, err
	}
	if !validBrwsrURL(tab.URL) {
		return nil, fmt.Errorf("brwsr: background tab did not settle on an HTTP(S) document")
	}
	page, err := b.call(ctx, bridgeRequest{
		Op: "read", Profile: opened.Profile, TabID: opened.TabID, DocumentID: tab.DocumentID, MaxChars: brwsrMaxChars,
	})
	if err != nil {
		return nil, err
	}
	if page.URL != tab.URL || page.Profile != opened.Profile || page.DocumentID != tab.DocumentID ||
		page.TabID == nil || *page.TabID != *opened.TabID {
		return nil, fmt.Errorf("brwsr: background document changed or the read response was mismatched")
	}
	return renderBrwsrPage(page, format), nil
}

func (b *BrwsrBackend) waitForTab(ctx context.Context, opened bridgeResponse) (bridgeTab, error) {
	for attempt := 0; attempt < 12; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return bridgeTab{}, ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		list, err := b.call(ctx, bridgeRequest{Op: "tabs", Profile: opened.Profile})
		if err != nil {
			return bridgeTab{}, err
		}
		if list.Profile != opened.Profile {
			return bridgeTab{}, fmt.Errorf("brwsr: browser profile changed while waiting for the background tab")
		}
		for _, tab := range list.Tabs {
			if tab.ID != nil && *tab.ID == *opened.TabID && tab.DocumentID != "" {
				return tab, nil
			}
		}
	}
	return bridgeTab{}, fmt.Errorf("brwsr: background tab did not receive a document grant; check Agent tabs and site permissions")
}

func validBrwsrURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func (b *BrwsrBackend) closeOwned(ctx context.Context, opened bridgeResponse) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	closed, err := b.call(ctx, bridgeRequest{Op: "tab_close", Profile: opened.Profile, TabID: opened.TabID})
	if err != nil {
		return fmt.Errorf("brwsr: background tab cleanup not confirmed: %w", err)
	}
	if !closed.Closed || closed.Profile != opened.Profile || closed.TabID == nil || *closed.TabID != *opened.TabID {
		return fmt.Errorf("brwsr: background tab cleanup not confirmed")
	}
	return nil
}

func renderBrwsrPage(page bridgeResponse, format string) *ExtractResult {
	text := strings.TrimSpace(strings.ReplaceAll(page.Text, "\r\n", "\n"))
	if format == "markdown" && text != "" {
		// Present visible text literally: it can contain Markdown links or HTML
		// that a consuming renderer must not execute or fetch as markup.
		text = "    " + strings.ReplaceAll(text, "\n", "\n    ")
	}
	if page.Outcome == "truncated" {
		text += "\n\n[brwsr: visible text truncated at the bridge limit]"
	}
	return &ExtractResult{URL: page.URL, Title: page.Title, Content: text + "\n",
		Metadata: map[string]string{"source": BrwsrSource, "url": page.URL}}
}

func (b *BrwsrBackend) command() (string, []string) {
	if b.sshHost == "" {
		return "brwsr-bridge", []string{"call"}
	}
	// No URL, profile, document ID, or caller data enters the remote shell command.
	return "ssh", []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "--", b.sshHost, "brwsr-bridge call"}
}

func (b *BrwsrBackend) callBridge(ctx context.Context, req bridgeRequest) (bridgeResponse, error) {
	if b.sshHost != "" && !brwsrSSHHost.MatchString(b.sshHost) {
		return bridgeResponse{}, fmt.Errorf("brwsr: use an SSH host alias or user@host in extraction.brwsr.ssh_host")
	}
	req.Version, req.ID = 1, rand.Text()
	payload, err := json.Marshal(req)
	if err != nil {
		return bridgeResponse{}, fmt.Errorf("brwsr: encode request: %w", err)
	}
	name, args := b.command()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout bridgeOutput
	cmd.Stdout = &stdout
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return bridgeResponse{}, fmt.Errorf("brwsr: %w", ctx.Err())
	}
	return decodeBridgeResponse(stdout.data.Bytes(), req, runErr)
}

type bridgeOutput struct{ data bytes.Buffer }

func (b *bridgeOutput) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 1024*1024 {
		return 0, fmt.Errorf("brwsr: response exceeds size limit")
	}
	return b.data.Write(p)
}

func decodeBridgeResponse(raw []byte, req bridgeRequest, runErr error) (bridgeResponse, error) {
	var res bridgeResponse
	if err := json.Unmarshal(raw, &res); err != nil || res.Version != 1 || res.ID != req.ID {
		if runErr != nil {
			return res, fmt.Errorf("brwsr: bridge did not return a valid response; check brwsr-bridge installation or SSH setup: %w", runErr)
		}
		return res, fmt.Errorf("brwsr: invalid or mismatched bridge response")
	}
	if res.Outcome != "ok" && !(req.Op == "read" && res.Outcome == "truncated") {
		if res.DenyHint != "" {
			return res, fmt.Errorf("brwsr: %s", res.DenyHint)
		}
		return res, fmt.Errorf("brwsr: %s (%s); check the connection, profile and Read grant", res.Outcome, res.Code)
	}
	if runErr != nil {
		return res, fmt.Errorf("brwsr: bridge exited unexpectedly: %w", runErr)
	}
	return res, nil
}
