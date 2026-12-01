package fivechbrowser

import (
	"strings"
	"testing"
)

type stubHistory struct{}

func (stubHistory) GetLastRead(boardURL, datFile string) int     { return 0 }
func (stubHistory) Exists(boardURL, datFile string) bool         { return false }
func (stubHistory) AddNewThread(title, boardURL, datFile string) {}

const findFixture = `<html><body>
<a class="list_line_link" href="//mao.5ch.io/test/read.cgi/linux/1765829109/">
<div class="list_line_link_title">テスト &amp; スレッド [862423712] (508)</div>
</a>
<a class="list_line_link" href="//egg.5ch.net/test/read.cgi/newsplus/1795000000/">
<div class="list_line_link_title">注記なしスレ</div>
</a>
</body></html>`

const ff5chFixture = `<html><body>
<a href="https://mao.5ch.net/test/read.cgi/linux/1765829109/">テストスレ (123)</a>
</body></html>`

func TestParseSearchResultsFind(t *testing.T) {
	results := parseSearchResults(findFixture, "find", stubHistory{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	r := results[0]
	if r.Title != "テスト & スレッド" {
		t.Errorf("title: got %q, want %q (実体参照の復元と[数字]注記の除去)", r.Title, "テスト & スレッド")
	}
	if r.Count != 508 {
		t.Errorf("count: got %d, want 508", r.Count)
	}
	if r.BoardURL != "https://mao.5ch.io/linux/" {
		t.Errorf("board_url: got %q", r.BoardURL)
	}
	if r.DatFile != "1765829109.dat" {
		t.Errorf("dat_file: got %q", r.DatFile)
	}
	if r.URL != "https://mao.5ch.io/test/read.cgi/linux/1765829109/" {
		t.Errorf("url: got %q", r.URL)
	}

	r2 := results[1]
	if r2.Title != "注記なしスレ" || r2.Count != 0 {
		t.Errorf("second result: got title=%q count=%d", r2.Title, r2.Count)
	}
}

func TestParseSearchResultsFF5ch(t *testing.T) {
	results := parseSearchResults(ff5chFixture, "ff5ch", stubHistory{})
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	r := results[0]
	if r.Title != "テストスレ" || r.Count != 123 {
		t.Errorf("got title=%q count=%d", r.Title, r.Count)
	}
	if r.BoardURL != "https://mao.5ch.io/linux/" {
		t.Errorf("board_url: got %q (ホストは .io に正規化される)", r.BoardURL)
	}
}

func TestSortResults(t *testing.T) {
	results := []ThreadInfo{
		{Title: "old", DatFile: "1000000000.dat", Count: 10},
		{Title: "new", DatFile: "1795000000.dat", Count: 5},
		{Title: "mid", DatFile: "1500000000.dat", Count: 99},
	}

	asis, err := SortResults(results, "asis")
	if err != nil || asis[0].Title != "old" {
		t.Errorf("asis: got %v, err %v", asis, err)
	}

	byNew, err := SortResults(results, "new")
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if got := byNew[0].Title + byNew[1].Title + byNew[2].Title; got != "newmidold" {
		t.Errorf("new order: got %q, want new,mid,old", got)
	}

	byCount, err := SortResults(results, "count")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if got := byCount[0].Title + byCount[1].Title + byCount[2].Title; got != "midoldnew" {
		t.Errorf("count order: got %q, want mid,old,new", got)
	}

	if _, err := SortResults(results, "bogus"); err == nil || !strings.Contains(err.Error(), "未知のソート方式") {
		t.Errorf("unknown mode should error, got %v", err)
	}
}

func TestSearchGlobalWithBackendUnknown(t *testing.T) {
	f := NewFetcher("test-agent")
	if _, err := SearchGlobalWithBackend(f, stubHistory{}, "keyword", "bogus"); err == nil ||
		!strings.Contains(err.Error(), "未知の検索バックエンド") {
		t.Errorf("unknown backend should error before any fetch, got %v", err)
	}
}
