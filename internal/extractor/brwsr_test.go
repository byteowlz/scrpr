package extractor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestBrwsrOwnedBackgroundLifecycle(t *testing.T) {
	b := NewBrwsrBackend("", "chosen")
	var ops []string
	owned, unrelated := 7, 9
	finalURL := "https://destination.example/rendered"
	b.call = func(_ context.Context, req bridgeRequest) (bridgeResponse, error) {
		ops = append(ops, req.Op)
		if req.Profile != "chosen" {
			t.Fatalf("unexpected profile: %+v", req)
		}
		switch req.Op {
		case "tab_open":
			if req.URL != "https://example.com/start" || req.Label != "scrpr" {
				t.Fatalf("open URL or group label missing: %+v", req)
			}
			return bridgeResponse{Profile: "chosen", Owned: true, TabID: &owned, Access: "pending"}, nil
		case "tabs":
			return bridgeResponse{Profile: "chosen", Tabs: []bridgeTab{
				{ID: &unrelated, URL: finalURL, DocumentID: "different-doc"},
				{ID: &owned, URL: finalURL, DocumentID: "owned-doc"},
			}}, nil
		case "read":
			if req.TabID == nil || *req.TabID != owned || req.DocumentID != "owned-doc" || req.MaxChars != brwsrMaxChars {
				t.Fatalf("not pinned to the owned document: %+v", req)
			}
			return bridgeResponse{Profile: "chosen", TabID: &owned, DocumentID: "owned-doc", URL: finalURL, Outcome: "truncated",
				Text: "Rendered text\n![this is literal](https://example.test/)"}, nil
		case "tab_close":
			if req.TabID == nil || *req.TabID != owned {
				t.Fatalf("trying to close wrong tab: %+v", req)
			}
			return bridgeResponse{Profile: "chosen", TabID: &owned, Closed: true}, nil
		default:
			t.Fatalf("unexpected operation: %+v", req)
			return bridgeResponse{}, nil
		}
	}
	got, err := b.Extract(t.Context(), "https://example.com/start", "markdown")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != finalURL || !strings.Contains(got.Content, "\n    ![this is literal]") ||
		!strings.Contains(got.Content, "visible text truncated") || !slices.Equal(ops, []string{"tab_open", "tabs", "read", "tab_close"}) {
		t.Fatalf("result=%+v operations=%v", got, ops)
	}
}

func TestBrwsrNotGrantedClosesWithoutReading(t *testing.T) {
	b := NewBrwsrBackend("", "")
	var ops []string
	owned := 3
	b.call = func(_ context.Context, req bridgeRequest) (bridgeResponse, error) {
		ops = append(ops, req.Op)
		switch req.Op {
		case "tab_open":
			return bridgeResponse{Profile: "selected", Owned: true, TabID: &owned, Access: "none"}, nil
		case "tab_close":
			if req.Profile != "selected" || req.TabID == nil || *req.TabID != owned {
				t.Fatalf("unpinned cleanup: %+v", req)
			}
			return bridgeResponse{Profile: "selected", TabID: &owned, Closed: true}, nil
		default:
			t.Fatalf("unexpected operation: %+v", req)
			return bridgeResponse{}, nil
		}
	}
	_, err := b.Extract(t.Context(), "https://example.test/", "text")
	if err == nil || !strings.Contains(err.Error(), "enable Agent tabs") || !slices.Equal(ops, []string{"tab_open", "tab_close"}) {
		t.Fatalf("err=%v ops=%v", err, ops)
	}
}

func TestBrwsrStaleStillCleansUpAfterCancellation(t *testing.T) {
	b := NewBrwsrBackend("", "")
	owned := 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cleaned := false
	b.call = func(ctx context.Context, req bridgeRequest) (bridgeResponse, error) {
		switch req.Op {
		case "tab_open":
			return bridgeResponse{Profile: "selected", Owned: true, TabID: &owned, Access: "control"}, nil
		case "tabs":
			return bridgeResponse{Profile: "selected", Tabs: []bridgeTab{{ID: &owned, DocumentID: "doc", URL: "https://example.test/"}}}, nil
		case "read":
			cancel()
			return bridgeResponse{}, fmt.Errorf("document_changed")
		case "tab_close":
			cleaned = ctx.Err() == nil && req.TabID != nil && *req.TabID == owned && req.Profile == "selected"
			return bridgeResponse{Profile: "selected", TabID: &owned, Closed: true}, nil
		default:
			t.Fatalf("unexpected operation: %+v", req)
			return bridgeResponse{}, nil
		}
	}
	if _, err := b.Extract(ctx, "https://example.test/", "text"); err == nil || !strings.Contains(err.Error(), "document_changed") || !cleaned {
		t.Fatalf("cleanup=%v err=%v", cleaned, err)
	}
}

func TestBrwsrUncertainOpenIsNeverReplayed(t *testing.T) {
	b := NewBrwsrBackend("", "")
	calls := 0
	b.call = func(_ context.Context, req bridgeRequest) (bridgeResponse, error) {
		calls++
		if req.Op != "tab_open" {
			t.Fatalf("unexpected operation: %s", req.Op)
		}
		return bridgeResponse{}, fmt.Errorf("uncertain")
	}
	if _, err := b.Extract(t.Context(), "file:///private", "text"); err == nil || calls != 0 {
		t.Fatalf("invalid input ran a browser action: err=%v calls=%d", err, calls)
	}
	if _, err := b.Extract(t.Context(), "https://example.test/", "text"); err == nil || calls != 1 {
		t.Fatalf("uncertain open was retried: err=%v calls=%d", err, calls)
	}
}

func TestBrwsrResponseAndTransport(t *testing.T) {
	req := bridgeRequest{ID: "r1", Op: "read"}
	denied := []byte(`{"version":1,"id":"r1","outcome":"permission_denied","deny_hint":"Enable Agent tabs first."}`)
	if _, err := decodeBridgeResponse(denied, req, fmt.Errorf("exit 1")); err == nil || !strings.Contains(err.Error(), "Enable Agent tabs first.") {
		t.Fatalf("missing bridge refusal: %v", err)
	}
	if _, err := decodeBridgeResponse([]byte(`{"version":1,"id":"r2","outcome":"ok"}`), req, nil); err == nil {
		t.Fatal("accepted a response with a mismatched request ID")
	}
	b := NewBrwsrBackend("user@browser", "chosen")
	name, args := b.command()
	want := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "--", "user@browser", "brwsr-bridge call"}
	if name != "ssh" || !slices.Equal(args, want) {
		t.Fatalf("unexpected remote transport: %s %v", name, args)
	}
	if _, err := NewBrwsrBackend("-oBad", "").callBridge(t.Context(), req); err == nil || !strings.Contains(err.Error(), "SSH host alias") {
		t.Fatalf("accepted unsafe SSH host: %v", err)
	}
}
