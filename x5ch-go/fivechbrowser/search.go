package fivechbrowser

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 検索バックエンドは2つある。
//   - find: 公式 find.5ch.io のスレタイ検索。拾う範囲が広いが並びは勢い順で緩い。
//   - ff5ch: ff5ch.syoboi.jp のスレタイ検索。題名一致の精度は高いが件数は少ない。
//
// 既定の backend="auto" は find を主、ff5ch を副とし、find がエラーになるか
// 0件だった場合に ff5ch へ自動で切り替える。
// どちらも結果HTMLから read.cgi リンクを抜く方式で、得られる情報は同等。
// (Rust版 search.rs / Python版 search.py と同一仕様)

const searchBaseURL = "https://ff5ch.syoboi.jp/?q="

const findSearchBaseURL = "https://find.5ch.io/search?q="

var searchResultPattern = regexp.MustCompile(
	`(?i)<a\s+[^>]*href="(https?://[^.]+\.5ch\.(?:net|io)/test/read\.cgi/[^/]+/\d+/?)"[^>]*>(.+?)</a>`,
)

// find.5ch.io の結果は <a class="list_line_link" href="//host/test/read.cgi/...">
// の中に <div class="list_line_link_title">題名 (件数)</div> が入る形。
var findResultPattern = regexp.MustCompile(
	`(?is)<a\s+class="list_line_link"\s+href="(//[^.]+\.5ch\.(?:net|io)/test/read\.cgi/[^/]+/\d+/?)"[^>]*>\s*<div class="list_line_link_title">(.*?)</div>`,
)

var threadURLPattern = regexp.MustCompile(
	`https?://([^.]+)\.5ch\.(?:net|io)/test/read\.cgi/([^/]+)/(\d+)/?`,
)

var findThreadURLPattern = regexp.MustCompile(
	`^(?:https?:)?//([^.]+)\.5ch\.(?:net|io)/test/read\.cgi/([^/]+)/(\d+)/?`,
)

var titleCountPattern = regexp.MustCompile(`^(.*)\((\d+)\)$`)

// find は題名の末尾に [数字] の注記を付けることがある (例: "...購入www [862423712] (508)")。
var findTitleNotePattern = regexp.MustCompile(`\s*\[\d+\]$`)

var htmlTagPattern = regexp.MustCompile(`<[^>]+>`)

// cleanTitle は結果HTMLから抜いた生の題名を整形し、(題名, レス数) を返す。
// unescape / stripNote は find バックエンドの結果に対してのみ有効にする。
func cleanTitle(rawTitle string, unescape bool, stripNote bool) (string, int) {
	title := strings.TrimSpace(htmlTagPattern.ReplaceAllString(rawTitle, ""))
	if unescape {
		title = html.UnescapeString(title)
	}
	count := 0
	if cm := titleCountPattern.FindStringSubmatch(title); cm != nil {
		title = strings.TrimSpace(cm[1])
		if n, err := strconv.Atoi(cm[2]); err == nil {
			count = n
		}
	}
	if stripNote {
		title = strings.TrimSpace(findTitleNotePattern.ReplaceAllString(title, ""))
	}
	return title, count
}

func collectResults(matches [][]string, threadPattern *regexp.Regexp, history HistoryStore, unescape bool, stripNote bool) []ThreadInfo {
	var results []ThreadInfo
	for _, m := range matches {
		fullURL := m[1]
		rawTitle := m[2]

		urlParts := threadPattern.FindStringSubmatch(fullURL)
		if urlParts == nil {
			continue
		}
		server := urlParts[1]
		boardName := urlParts[2]
		datNum := urlParts[3]

		title, count := cleanTitle(rawTitle, unescape, stripNote)

		boardURL := fmt.Sprintf("https://%s.5ch.io/%s/", server, boardName)
		datFile := datNum + ".dat"
		lastRead := history.GetLastRead(boardURL, datFile)

		results = append(results, ThreadInfo{
			Title:    title,
			Count:    count,
			Ikioi:    0,
			BoardURL: boardURL,
			DatFile:  datFile,
			URL:      fmt.Sprintf("https://%s.5ch.io/test/read.cgi/%s/%s/", server, boardName, datNum),
			LastRead: lastRead,
		})
	}
	return results
}

// parseSearchResults は検索結果HTMLを ThreadInfo の列に変換する。
// backend は "find" か "ff5ch" のどちらか。
func parseSearchResults(htmlText string, backend string, history HistoryStore) []ThreadInfo {
	if backend == "find" {
		matches := findResultPattern.FindAllStringSubmatch(htmlText, -1)
		return collectResults(matches, findThreadURLPattern, history, true, true)
	}
	matches := searchResultPattern.FindAllStringSubmatch(htmlText, -1)
	return collectResults(matches, threadURLPattern, history, false, false)
}

func searchWithBackend(f *Fetcher, history HistoryStore, keyword string, backend string) ([]ThreadInfo, error) {
	var searchURL string
	switch backend {
	case "ff5ch":
		searchURL = searchBaseURL + url.QueryEscape(keyword)
	case "find":
		searchURL = findSearchBaseURL + url.QueryEscape(keyword)
	default:
		return nil, fmt.Errorf("未知の検索バックエンド: %s", backend)
	}

	body, _, err := f.Fetch(searchURL)
	if err != nil {
		return nil, fmt.Errorf("検索エラー: %w", err)
	}

	return parseSearchResults(toValidUTF8(body), backend, history), nil
}

// SearchGlobal は既定バックエンド("auto")で検索する。対話メニューとCLIで同じ検索経路を使う
// (Rust版・Python版は facade の既定が auto で、TUIからも auto で検索する)。
func SearchGlobal(f *Fetcher, history HistoryStore, keyword string) ([]ThreadInfo, error) {
	return SearchGlobalWithBackend(f, history, keyword, "auto")
}

// SearchGlobalWithBackend は backend ("auto" / "find" / "ff5ch") を指定して検索する。
// "auto" は find を主にし、エラーになるか0件だった場合に ff5ch へ切り替える。
func SearchGlobalWithBackend(f *Fetcher, history HistoryStore, keyword string, backend string) ([]ThreadInfo, error) {
	if backend != "auto" {
		return searchWithBackend(f, history, keyword, backend)
	}

	results, err := searchWithBackend(f, history, keyword, "find")
	if err == nil && len(results) > 0 {
		return results, nil
	}
	return searchWithBackend(f, history, keyword, "ff5ch")
}

// SortResults は検索結果を並べ替える。
//   - "asis": バックエンドが返した順のまま (find なら勢い順)。
//   - "new": スレ立て時刻の新しい順。dat番号 (UNIX時刻) の降順で代用する。
//   - "count": レス数の多い順。
func SortResults(results []ThreadInfo, mode string) ([]ThreadInfo, error) {
	switch mode {
	case "asis":
		return results, nil
	case "new":
		out := make([]ThreadInfo, len(results))
		copy(out, results)
		sort.SliceStable(out, func(i, j int) bool {
			return datNumber(out[i].DatFile) > datNumber(out[j].DatFile)
		})
		return out, nil
	case "count":
		out := make([]ThreadInfo, len(results))
		copy(out, results)
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Count > out[j].Count
		})
		return out, nil
	default:
		return nil, fmt.Errorf("未知のソート方式: %s", mode)
	}
}

func datNumber(datFile string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(datFile, ".dat"))
	if err != nil {
		return 0
	}
	return n
}

func toValidUTF8(body []byte) string {
	if utf8.Valid(body) {
		return string(body)
	}
	return strings.ToValidUTF8(string(body), "\uFFFD")
}
