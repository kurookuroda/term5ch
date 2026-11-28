package fivechbrowser

import (
	"regexp"
	"strings"

	htmlpkg "html"

	"github.com/dlclark/regexp2"
)

var postChunkSplitPattern = regexp.MustCompile(
	`<div\s+[^>]*class=["'][^"']*clear post[^"']*["'][^>]*>`,
)

var (
	// 現行read.cgiでは postid は button要素、date は time要素、uid は button要素に
	// 移り、span.postusername / div.post-content にも属性が増えた。要素種別と
	// 追加属性を決め打ちせず、class名で探す (Python/Rust版の修正と同じ方針)。
	postIDPattern       = regexp.MustCompile(`<[a-zA-Z]+[^>]*class="postid"[^>]*>\s*(\d+)`)
	postUsernamePattern = regexp.MustCompile(`(?s)<span\s+[^>]*class="postusername"[^>]*>(.+?)</span>`)
	postDatePattern     = regexp.MustCompile(`<[a-zA-Z]+[^>]*class="date"[^>]*>([^<]+)`)
	postUIDPattern      = regexp.MustCompile(`<[a-zA-Z]+[^>]*class="uid"[^>]*>\s*(ID:[^\s<]+)`)
	postContentPattern  = regexp.MustCompile(`(?s)<div\s+[^>]*class="post-content"[^>]*>(.*?)</div>`)
	postContentFallback = regexp.MustCompile(`(?s)<div\s+[^>]*class="post-content"[^>]*>(.*)`)
	trailingDivPattern  = regexp.MustCompile(`</div>\s*$`)

	dataIDAttrPattern     = regexp.MustCompile(`data-id="(\d+)"`)
	idAttrPattern         = regexp.MustCompile(`\sid="(\d+)"`)
	dataUserIDAttrPattern = regexp.MustCompile(`data-userid="([^"]+)"`)
)

// postChunks はHTMLをレス単位に切り分け、開始タグ(div.clear.post)と
// その中身を組にして返す。Splitだけでは開始タグが捨てられ、
// data-id / data-userid 属性が読めなくなるため、タグも一緒に保持する。
func postChunks(html string) [][2]string {
	tags := postChunkSplitPattern.FindAllString(html, -1)
	chunks := postChunkSplitPattern.Split(html, -1)
	if len(chunks) > 0 {
		chunks = chunks[1:]
	}
	pairs := make([][2]string, 0, len(chunks))
	for i, chunk := range chunks {
		tag := ""
		if i < len(tags) {
			tag = tags[i]
		}
		pairs = append(pairs, [2]string{tag, chunk})
	}
	return pairs
}

// postNum はレス番号を取り出す (Python版 parse.py の post_num に対応)。
// 要素から取れない場合は開始タグの data-id / id 属性を使う。0は「取れない」。
func postNum(openTag, chunk string) int {
	if m := postIDPattern.FindStringSubmatch(chunk); m != nil {
		return atoiSafe(m[1])
	}
	if m := dataIDAttrPattern.FindStringSubmatch(openTag); m != nil {
		return atoiSafe(m[1])
	}
	if m := idAttrPattern.FindStringSubmatch(openTag); m != nil {
		return atoiSafe(m[1])
	}
	return 0
}

// postDateText は投稿日時文字列を取り出す (post_date_text に対応)。
func postDateText(chunk string) string {
	if m := postDatePattern.FindStringSubmatch(chunk); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// postUIDText は "ID:xxxx" 形式の投稿者IDを取り出す (post_uid_text に対応)。
// 現行では開始タグの data-userid 属性が最も確実。無い場合は .uid 要素の
// 先頭にあるIDトークンを抜く (現行の button.uid には末尾に投稿数
// カウンタが付くが、先頭のトークンだけ取るので影響しない)。
func postUIDText(openTag, chunk string) string {
	if m := dataUserIDAttrPattern.FindStringSubmatch(openTag); m != nil {
		return strings.TrimSpace(m[1])
	}
	if m := postUIDPattern.FindStringSubmatch(chunk); m != nil {
		return m[1]
	}
	return ""
}

var hRestorePattern = regexp2.MustCompile(`(?<!h)(ttps?://)`, 0)

func ParsePosts(html string) []Post {
	var posts []Post
	for _, pair := range postChunks(html) {
		openTag, chunk := pair[0], pair[1]
		num := postNum(openTag, chunk)
		if num == 0 {
			continue
		}

		name := "名無し"
		if m := postUsernamePattern.FindStringSubmatch(chunk); m != nil {
			name = strings.TrimSpace(htmlTagPattern.ReplaceAllString(m[1], ""))
		}

		date := postDateText(chunk) + " " + postUIDText(openTag, chunk)

		message := ""
		if m := postContentPattern.FindStringSubmatch(chunk); m != nil {
			message = m[1]
		} else if m := postContentFallback.FindStringSubmatch(chunk); m != nil {
			message = trailingDivPattern.ReplaceAllString(m[1], "")
		}

		rawMsg := message
		rawMsg = strings.ReplaceAll(rawMsg, "<br>", "\n")
		rawMsg = htmlTagPattern.ReplaceAllString(rawMsg, " ")
		rawMsg = htmlpkg.UnescapeString(rawMsg)
		rawMsg = strings.TrimSpace(rawMsg)

		cleanMessage, err := hRestorePattern.Replace(rawMsg, "h$1", -1, -1)
		if err != nil {
			cleanMessage = rawMsg
		}

		posts = append(posts, Post{
			Num:     num,
			Name:    name,
			Date:    date,
			Message: cleanMessage,
		})
	}

	return posts
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
