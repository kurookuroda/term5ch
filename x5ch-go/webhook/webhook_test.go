package webhook

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"x5ch-go/fivechbrowser"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "webhooks.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadWebhookURLsJSON(t *testing.T) {
	path := writeTemp(t, `["https://example.com/a", " https://example.com/b ", ""]`)
	urls := LoadWebhookURLs(path)
	if len(urls) != 2 || urls[0] != "https://example.com/a" || urls[1] != "https://example.com/b" {
		t.Errorf("got %v", urls)
	}
}

func TestLoadWebhookURLsLines(t *testing.T) {
	path := writeTemp(t, "# コメント\nhttps://example.com/a\n\nhttps://example.com/b\n")
	urls := LoadWebhookURLs(path)
	if len(urls) != 2 || urls[0] != "https://example.com/a" || urls[1] != "https://example.com/b" {
		t.Errorf("got %v", urls)
	}
}

func TestLoadWebhookURLsMissing(t *testing.T) {
	if urls := LoadWebhookURLs(filepath.Join(t.TempDir(), "none.json")); len(urls) != 0 {
		t.Errorf("missing file should give empty, got %v", urls)
	}
}

func TestFormatPost(t *testing.T) {
	got := FormatPost(fivechbrowser.Post{Num: 42, Name: "名無し", Date: "2026/01/01", Message: "本文"})
	want := "**42** : 名無し : 2026/01/01\n本文"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// recordingServer は受け取った content の一覧を記録するテスト用サーバ。
type recordingServer struct {
	mu       sync.Mutex
	contents []string
	handler  func(call int, w http.ResponseWriter)
}

func (s *recordingServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(body, &payload)
		s.mu.Lock()
		s.contents = append(s.contents, payload.Content)
		call := len(s.contents)
		s.mu.Unlock()
		if s.handler != nil {
			s.handler(call, w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSendToWebhookSplit(t *testing.T) {
	rec := &recordingServer{}
	srv := rec.start(t)

	content := strings.Repeat("あ", 4500)
	if err := SendToWebhook(srv.URL, content); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(rec.contents) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(rec.contents))
	}
	if !strings.HasSuffix(rec.contents[0], "\n(続く...)") || !strings.HasSuffix(rec.contents[1], "\n(続く...)") {
		t.Errorf("non-final chunks should end with (続く...)")
	}
	if strings.HasSuffix(rec.contents[2], "(続く...)") {
		t.Errorf("final chunk should not have (続く...)")
	}
	joined := strings.ReplaceAll(strings.Join(rec.contents, ""), "\n(続く...)", "")
	if joined != content {
		t.Errorf("joined chunks do not reproduce the original content")
	}
}

func TestSendToWebhook429Retry(t *testing.T) {
	rec := &recordingServer{handler: func(call int, w http.ResponseWriter) {
		if call == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"retry_after": 0.01}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}}
	srv := rec.start(t)

	if err := SendToWebhook(srv.URL, "hello"); err != nil {
		t.Fatalf("send should succeed after retry: %v", err)
	}
	if len(rec.contents) != 2 {
		t.Errorf("expected 2 attempts, got %d", len(rec.contents))
	}
}

func TestBroadcastPostsFailures(t *testing.T) {
	good := (&recordingServer{}).start(t)
	bad := (&recordingServer{handler: func(call int, w http.ResponseWriter) {
		w.WriteHeader(http.StatusInternalServerError)
	}}).start(t)

	posts := []fivechbrowser.Post{
		{Num: 1, Name: "a", Date: "d", Message: "m1"},
		{Num: 2, Name: "b", Date: "d", Message: "m2"},
	}
	failures := broadcastPosts([]string{good.URL, bad.URL}, posts, 0)

	if len(failures[good.URL]) != 0 {
		t.Errorf("good url should have no failures, got %v", failures[good.URL])
	}
	if len(failures[bad.URL]) != 2 || failures[bad.URL][0] != 1 || failures[bad.URL][1] != 2 {
		t.Errorf("bad url should fail posts 1 and 2, got %v", failures[bad.URL])
	}
}
