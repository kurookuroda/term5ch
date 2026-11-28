package fivechbrowser

import "testing"

// 現行read.cgi形式(2026-11実測): 番号はbutton.postid、日時はtime.date、
// IDはbutton.uidとdivのdata-userid属性。span.postid等は無い。
// 名前と本文の要素にも属性(itemprop等)が増えている。
const currentFormatHTML = `
<div id="1" data-date="NG" data-userid="ID:WlZUfTFu0" data-id="1" class="clear post">
  <div class="post-header"><div>
    <button type="button" class="postid">1</button>
    <span class="postusername" itemprop="author"><b>名無しさん</b></span>
  </div><span class="post-meta"><time class="date" datetime="2026-11-18T15:37:04.44+09:00">2026/11/18(水) 15:37:04.44</time><button type="button" class="uid" disabled="">ID:WlZUfTFu0<span class="uid-count"> [1]</span></button></span></div>
  <div class="post-content" itemprop="text">初めての投稿<br>ttp://example.com/</div>
</div>
<div id="2" data-date="NG" data-userid="ID:yO2InDoo0" data-id="2" class="clear post">
  <div class="post-header"><div>
    <button type="button" class="postid">2</button>
    <span class="postusername" itemprop="author">名無しさん</span>
  </div><span class="post-meta"><time class="date" datetime="2026-11-18T16:12:47.84+09:00">2026/11/18(水) 16:12:47.84</time><button type="button" class="uid" disabled="">ID:yO2InDoo0<span class="uid-count"> [1]</span></button></span></div>
  <div class="post-content" itemprop="text">&gt;&gt;1 乙</div>
</div>
`

// 旧形式: span.postid / span.date / span.uid。
const legacyFormatHTML = `
<div class="clear post">
  <span class="postid">1</span>
  <span class="postusername"><b>名無しさん</b></span>
  <span class="date">2026/09/14(月) 10:00:00</span>
  <span class="uid">ID:abc123</span>
  <div class="post-content">初めての投稿</div>
</div>
`

func TestParsePostsCurrentFormat(t *testing.T) {
	posts := ParsePosts(currentFormatHTML)
	if len(posts) != 2 {
		t.Fatalf("expected 2 posts, got %d", len(posts))
	}
	if posts[0].Num != 1 {
		t.Errorf("num = %d, want 1", posts[0].Num)
	}
	if posts[0].Date != "2026/11/18(水) 15:37:04.44 ID:WlZUfTFu0" {
		t.Errorf("date = %q", posts[0].Date)
	}
	if posts[0].Name != "名無しさん" {
		t.Errorf("name = %q", posts[0].Name)
	}
	if posts[1].Num != 2 {
		t.Errorf("num = %d, want 2", posts[1].Num)
	}
}

func TestParsePostsLegacyFormat(t *testing.T) {
	posts := ParsePosts(legacyFormatHTML)
	if len(posts) != 1 {
		t.Fatalf("expected 1 post, got %d", len(posts))
	}
	if posts[0].Date != "2026/09/14(月) 10:00:00 ID:abc123" {
		t.Errorf("date = %q", posts[0].Date)
	}
}

func TestParsePostsForExportCurrentFormat(t *testing.T) {
	posts := ParsePostsForExport(currentFormatHTML, "5ch:test/1")
	if len(posts) != 2 {
		t.Fatalf("expected 2 posts, got %d", len(posts))
	}
	if posts[0].UserID != "WlZUfTFu0" {
		t.Errorf("user_id = %q", posts[0].UserID)
	}
	if posts[0].PostedAt != "2026-11-18T15:37:04.44+09:00" {
		t.Errorf("posted_at = %q", posts[0].PostedAt)
	}
}
