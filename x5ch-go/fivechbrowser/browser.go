package fivechbrowser

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrThreadGone = errors.New("スレッドはdat落ちしています")

// BrowserError はBrowser層での失敗を表す。URLには「実際に失敗した(組み立てた/取得しようと
// した)URL」を可能な限り持たせる。ThreadInfo.URLはfetch成功後にしか更新されないため、
// 失敗時のURLを示すには使えない — エラー自体に持たせることで、呼び出し側は常に
// 「今回の失敗の対象URL」を正確に取得できる。
type BrowserError struct {
	Msg string
	URL string
	Err error
}

func (e *BrowserError) Error() string { return e.Msg }
func (e *BrowserError) Unwrap() error { return e.Err }

type cachedThreads struct {
	data []ThreadInfo
	time time.Time
}

type Browser struct {
	fetcher     *Fetcher
	history     HistoryStore
	cacheExpire time.Duration

	menuMu    sync.Mutex
	menuCache []Category

	threadMu    sync.Mutex
	threadCache map[string]cachedThreads
}

func NewBrowser(userAgent string, history HistoryStore, cacheExpire time.Duration) *Browser {
	return &Browser{
		fetcher:     NewFetcher(userAgent),
		history:     history,
		cacheExpire: cacheExpire,
		threadCache: make(map[string]cachedThreads),
	}
}

func (b *Browser) GetMenu() ([]Category, error) {
	b.menuMu.Lock()
	defer b.menuMu.Unlock()

	if b.menuCache != nil {
		return b.menuCache, nil
	}

	cats, err := GetMenu(b.fetcher)
	if err != nil {
		return nil, err
	}
	b.menuCache = cats
	return cats, nil
}

func (b *Browser) GetThreads(board *Board, forceReload bool) ([]ThreadInfo, error) {
	b.threadMu.Lock()
	if !forceReload {
		if cached, ok := b.threadCache[board.URL]; ok && time.Since(cached.time) < b.cacheExpire {
			b.threadMu.Unlock()
			return cached.data, nil
		}
	}
	staleCache, hasStale := b.threadCache[board.URL]
	b.threadMu.Unlock()

	threads, err := GetThreads(b.fetcher, b.history, board)
	if err != nil {
		if hasStale {
			return staleCache.data, nil
		}
		return nil, err
	}

	b.threadMu.Lock()
	b.threadCache[board.URL] = cachedThreads{data: threads, time: time.Now()}
	b.threadMu.Unlock()

	return threads, nil
}

func (b *Browser) SearchGlobal(keyword string) ([]ThreadInfo, error) {
	return SearchGlobal(b.fetcher, b.history, keyword)
}

func (b *Browser) SearchGlobalWithBackend(keyword string, backend string) ([]ThreadInfo, error) {
	return SearchGlobalWithBackend(b.fetcher, b.history, keyword, backend)
}

func (b *Browser) GetThreadData(t *ThreadInfo) ([]Post, error) {
	readURL, err := buildReadURL(t.BoardURL, t.DatFile)
	if err != nil {
		return nil, err
	}

	body, finalURL, err := b.fetcher.Fetch(readURL)
	if err != nil {
		return nil, &BrowserError{Msg: fmt.Sprintf("スレッド取得に失敗しました: %v", err), URL: readURL, Err: err}
	}

	html, err := decodeToUTF8(body)
	if err != nil {
		return nil, &BrowserError{Msg: fmt.Sprintf("エンコーディング変換エラー: %v", err), URL: readURL, Err: err}
	}

	if strings.Contains(html, "dat落ち") {
		return nil, ErrThreadGone
	}

	posts := ParsePosts(html)
	t.URL = finalURL

	DetectAndAddNextThread(b.fetcher, b.history, posts, *t)

	return posts, nil
}

func buildReadURL(boardURL, datFile string) (string, error) {
	u, err := url.Parse(boardURL)
	if err != nil {
		return "", &BrowserError{Msg: fmt.Sprintf("board_urlの解析に失敗: %v", err), URL: boardURL, Err: err}
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) == 0 || segments[len(segments)-1] == "" {
		return "", &BrowserError{Msg: fmt.Sprintf("board_urlから板名を特定できません: %s", boardURL), URL: boardURL}
	}
	boardName := segments[len(segments)-1]

	datNum := strings.TrimSuffix(datFile, ".dat")
	if _, err := strconv.Atoi(datNum); err != nil {
		return "", &BrowserError{Msg: fmt.Sprintf("不正なdat_file: %s", datFile), URL: boardURL}
	}

	return u.Scheme + "://" + u.Host + "/test/read.cgi/" + boardName + "/" + datNum + "/", nil
}

// ExportThreadData はアーカイブ用の完全なJSON構造でスレッドを取得する。
// sinceNum が0より大きい場合、その番号以下のレスは posts から除外する
// (thread.post_count は除外前の総レス数のまま)。
func (b *Browser) ExportThreadData(boardURL, datFile string, sinceNum int) (*ExportResult, error) {
	readURL, err := buildReadURL(boardURL, datFile)
	if err != nil {
		return nil, err
	}

	body, finalURL, err := b.fetcher.Fetch(readURL)
	if err != nil {
		return nil, &BrowserError{Msg: fmt.Sprintf("スレッド取得に失敗しました: %v", err), URL: readURL, Err: err}
	}

	htmlStr, err := decodeToUTF8(body)
	if err != nil {
		return nil, &BrowserError{Msg: fmt.Sprintf("エンコーディング変換エラー: %v", err), URL: readURL, Err: err}
	}

	if strings.Contains(htmlStr, "dat落ち") {
		return nil, ErrThreadGone
	}

	u, err := url.Parse(boardURL)
	if err != nil {
		return nil, &BrowserError{Msg: fmt.Sprintf("board_urlの解析に失敗: %v", err), URL: boardURL, Err: err}
	}
	datNum := strings.TrimSuffix(datFile, ".dat")
	threadExternalID := fmt.Sprintf("5ch:%s%s%s", u.Host, u.Path, datNum)

	allPosts := ParsePostsForExport(htmlStr, threadExternalID)

	title := ""
	if m := titleTagPattern.FindStringSubmatch(htmlStr); m != nil {
		title = strings.TrimSpace(titleSuffixPattern.ReplaceAllString(strings.TrimSpace(m[1]), ""))
	}

	posts := allPosts
	if sinceNum > 0 {
		var filtered []ExportPost
		for _, p := range allPosts {
			if p.Num > sinceNum {
				filtered = append(filtered, p)
			}
		}
		posts = filtered
	}

	return &ExportResult{
		Source: ExportSource{
			Provider:  "5ch",
			BoardURL:  boardURL,
			DatFile:   datFile,
			ThreadURL: finalURL,
			ScrapedAt: time.Now().UTC().Format(time.RFC3339),
		},
		Thread: ExportThread{
			ExternalID: threadExternalID,
			Title:      title,
			BoardName:  extractBoardName(htmlStr),
			CreatedAt:  datTimestampToRFC3339(datFile),
			PostCount:  len(allPosts),
		},
		Posts: posts,
	}, nil
}
