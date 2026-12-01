// Package webhook は Discord Webhook 送信を担当する。
// discord パッケージ (Bot API方式) とは独立した、より簡易な送信経路。
//
// Botトークンもスレッド作成も不要で、指定したチャンネルのWebhook URLへ直接
// メッセージをPOSTするだけ。複数URLを指定した場合は全URLへ同一内容を
// ブロードキャストする。
// (Rust版 webhook.rs / Python版 webhook.py と同一仕様)
package webhook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"x5ch-go/fivechbrowser"
)

// MessageInterval は投稿と投稿の間の送信間隔。
var MessageInterval = time.Second

const (
	maxContentRunes = 2000 // Discord のメッセージ上限
	chunkRunes      = 1900 // 分割送信時の1チャンクの文字数
	chunkInterval   = 500 * time.Millisecond
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// LoadWebhookURLs は webhook URL一覧を読み込む。JSON配列・改行区切りテキストの
// どちらにも対応する (`#`始まりの行はコメントとして無視)。
// ファイルが無ければ空リストを返す。
func LoadWebhookURLs(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var asArray []any
	if err := json.Unmarshal([]byte(text), &asArray); err == nil && asArray != nil {
		var urls []string
		for _, u := range asArray {
			s := strings.TrimSpace(fmt.Sprintf("%v", u))
			if s != "" {
				urls = append(urls, s)
			}
		}
		return urls
	}

	var urls []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			urls = append(urls, line)
		}
	}
	return urls
}

// FormatPost は1レスを送信文面に整形する (Bot API版と同じフォーマット)。
func FormatPost(post fivechbrowser.Post) string {
	return fmt.Sprintf("**%d** : %s : %s\n%s", post.Num, post.Name, post.Date, post.Message)
}

func postOnce(url string, content string) error {
	body, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		return err
	}

	for {
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests {
			retryAfter := 1.0
			var parsed struct {
				RetryAfter float64 `json:"retry_after"`
			}
			if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.RetryAfter > 0 {
				retryAfter = parsed.RetryAfter
			}
			time.Sleep(time.Duration(retryAfter * float64(time.Second)))
			continue
		}

		if resp.StatusCode >= 400 {
			return fmt.Errorf("Webhook送信エラー: %d %s", resp.StatusCode, string(respBody))
		}

		return nil
	}
}

// SendToWebhook は1件のメッセージを1つのURLへ送信する (2000字超は自動分割)。
func SendToWebhook(url string, content string) error {
	if runeLen(content) <= maxContentRunes {
		return postOnce(url, content)
	}

	parts := splitByRunes(content, chunkRunes)
	for i, part := range parts {
		chunk := part
		if i < len(parts)-1 {
			chunk += "\n(続く...)"
		}
		if err := postOnce(url, chunk); err != nil {
			return err
		}
		time.Sleep(chunkInterval)
	}
	return nil
}

// BroadcastPost は1件の投稿を全URLへブロードキャストする。
// 送信に失敗したURLの一覧を返す。
func BroadcastPost(urls []string, post fivechbrowser.Post) []string {
	content := FormatPost(post)
	var failed []string
	for _, url := range urls {
		if err := SendToWebhook(url, content); err != nil {
			failed = append(failed, url)
		}
	}
	return failed
}

// BroadcastPosts は複数の投稿を、1件ずつ全URLへ順にブロードキャストする。
// 戻り値は {webhook_url: [送信失敗したpost.numのリスト]} の形。
func BroadcastPosts(urls []string, posts []fivechbrowser.Post) map[string][]int {
	return broadcastPosts(urls, posts, MessageInterval)
}

func broadcastPosts(urls []string, posts []fivechbrowser.Post, interval time.Duration) map[string][]int {
	failures := make(map[string][]int, len(urls))
	for _, u := range urls {
		failures[u] = []int{}
	}
	for _, post := range posts {
		for _, u := range BroadcastPost(urls, post) {
			failures[u] = append(failures[u], post.Num)
		}
		time.Sleep(interval)
	}
	return failures
}

func runeLen(s string) int {
	return len([]rune(s))
}

func splitByRunes(s string, n int) []string {
	r := []rune(s)
	var chunks []string
	for i := 0; i < len(r); i += n {
		end := i + n
		if end > len(r) {
			end = len(r)
		}
		chunks = append(chunks, string(r[i:end]))
	}
	return chunks
}
