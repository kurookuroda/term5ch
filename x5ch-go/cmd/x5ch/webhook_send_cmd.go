package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"x5ch-go/fivechbrowser"
	"x5ch-go/webhook"
)

// webhookEnvelope は webhook-send の出力封筒。
type webhookEnvelope struct {
	OK          bool                `json:"ok"`
	SentThreads int                 `json:"sent_threads"`
	SentPosts   int                 `json:"sent_posts"`
	Failures    map[string][]string `json:"failures"`
}

func webhookStrField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func webhookIntField(m map[string]any, key string) int {
	f, _ := m[key].(float64)
	return int(f)
}

// runWebhookSendCommand は `x5ch webhook-send <json_file|-> [--webhook-url URL ...]` を処理する。
//
// `export`/`export-batch`が出力したJSON(単一ExportResult、または
// {ok,threads,errors}形式のどちらも可)を読み込み、各スレッドのposts配列を
// 1件ずつ、指定した(または設定ファイルの)全webhook URLへブロードキャストする。
func runWebhookSendCommand(args []string) {
	var urlsOverride []string
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--webhook-url" {
			i++
			if i < len(args) {
				urlsOverride = append(urlsOverride, args[i])
			}
		} else if strings.HasPrefix(arg, "--webhook-url=") {
			urlsOverride = append(urlsOverride, strings.TrimPrefix(arg, "--webhook-url="))
		} else {
			positional = append(positional, arg)
		}
	}

	if len(positional) < 1 {
		fmt.Fprintln(os.Stderr, "使い方: x5ch webhook-send <json_file|-> [--webhook-url URL ...]")
		fmt.Fprintln(os.Stderr, "例:     x5ch export ... | x5ch webhook-send -")
		os.Exit(1)
	}

	jsonPath := positional[0]

	var raw []byte
	var err error
	if jsonPath == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(jsonPath)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ファイル読み込みエラー: %v\n", err)
		os.Exit(1)
	}

	var data any
	if err := json.Unmarshal(raw, &data); err != nil {
		fmt.Fprintf(os.Stderr, "JSON解析エラー: %v\n", err)
		os.Exit(1)
	}

	cfg := loadConfig()
	urls := urlsOverride
	if len(urls) == 0 {
		urls = webhook.LoadWebhookURLs(cfg.WebhookURLsFile)
	}
	if len(urls) == 0 {
		fmt.Fprintln(os.Stderr, "webhook URLが指定/設定されていません")
		fmt.Fprintf(os.Stderr, "--webhook-url で指定するか、%s を用意してください\n", cfg.WebhookURLsFile)
		os.Exit(1)
	}

	obj, _ := data.(map[string]any)
	var threadEntries []any
	formatOK := false
	if obj != nil {
		if v, ok := obj["threads"]; ok {
			formatOK = true
			threadEntries, _ = v.([]any)
		} else if _, ok := obj["posts"]; ok {
			formatOK = true
			threadEntries = []any{data}
		}
	}
	if !formatOK {
		fmt.Fprintln(os.Stderr, "未対応のJSON形式です(export/export-batchが出力したJSONを指定してください)")
		os.Exit(1)
	}

	totalSent := 0
	allFailures := map[string][]string{}

	for _, e := range threadEntries {
		entry, _ := e.(map[string]any)
		if entry == nil {
			continue
		}
		postsRaw, _ := entry["posts"].([]any)
		if len(postsRaw) == 0 {
			continue
		}

		threadTitle := ""
		if th, ok := entry["thread"].(map[string]any); ok {
			threadTitle = webhookStrField(th, "title")
		}

		posts := make([]fivechbrowser.Post, 0, len(postsRaw))
		for _, pr := range postsRaw {
			p, _ := pr.(map[string]any)
			if p == nil {
				p = map[string]any{}
			}
			name := webhookStrField(p, "author_name_display")
			if name == "" {
				name = "名無し"
			}
			date := webhookStrField(p, "posted_at")
			if date == "" {
				date = webhookStrField(p, "posted_at_raw")
			}
			message := webhookStrField(p, "body_display")
			if message == "" {
				message = webhookStrField(p, "body_raw")
			}
			posts = append(posts, fivechbrowser.Post{
				Num:     webhookIntField(p, "num"),
				Name:    name,
				Date:    date,
				Message: message,
			})
		}

		failures := webhook.BroadcastPosts(urls, posts)
		totalSent += len(posts)
		for url, failedNums := range failures {
			for _, n := range failedNums {
				allFailures[url] = append(allFailures[url], fmt.Sprintf("%s#%d", threadTitle, n))
			}
		}
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(webhookEnvelope{
		OK:          len(allFailures) == 0,
		SentThreads: len(threadEntries),
		SentPosts:   totalSent,
		Failures:    allFailures,
	})
	if len(allFailures) > 0 {
		os.Exit(1)
	}
}
