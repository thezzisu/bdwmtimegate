package codec

import (
	"strings"
	"testing"
)

func TestHTMLToANSIAndRoundTrip(t *testing.T) {
	in := `<p>第一行 <span style="color:#ff0000">红色字</span> <a href="https://bbs.pku.edu.cn">未名</a></p><blockquote><p>引文内容</p></blockquote><pre><code>fmt.Println("hi")</code></pre>`
	ansi := HTMLToANSI(in)
	if !strings.Contains(ansi, "\x1b[0;1;31m红色字") {
		t.Fatalf("expected bright red ANSI in %q", ansi)
	}
	if !strings.Contains(ansi, ": ") || !strings.Contains(ansi, "引文内容") {
		t.Fatalf("expected quote prefix in %q", ansi)
	}
	if !strings.Contains(ansi, "https://bbs.pku.edu.cn") {
		t.Fatalf("expected link URL in %q", ansi)
	}

	termText := "普通文字\x1b[1;31m亮红\x1b[m\n  缩进\x1b[32;44m绿字蓝底\x1b[m"
	htmlOut := ANSIToHTML(termText)
	if !strings.Contains(htmlOut, `color:#ff0000`) || !strings.Contains(htmlOut, `background-color:#0000cc`) {
		t.Fatalf("unexpected ANSIToHTML output: %s", htmlOut)
	}
	if !strings.Contains(htmlOut, "&nbsp;&nbsp;缩进") {
		t.Fatalf("expected preserved leading spaces in %s", htmlOut)
	}
}

func TestGB18030AndWidthWrapping(t *testing.T) {
	src := "北大未名 BBS 测试 123"
	gb := EncodeOutput([]byte(src), EncodingGB18030)
	if string(gb) == src {
		t.Fatalf("expected GB18030 bytes to differ from UTF-8")
	}
	if got := DecodeGB18030(gb); got != src {
		t.Fatalf("round-trip mismatch: got %q want %q", got, src)
	}

	if w := StringWidth("\x1b[1;33m北大\x1b[mAB"); w != 6 {
		t.Fatalf("StringWidth = %d, want 6", w)
	}
	wrapped := WrapANSILines("\x1b[1;32m一二三四五六\x1b[m", 6)
	if len(wrapped) != 2 {
		t.Fatalf("expected 2 wrapped lines, got %d: %q", len(wrapped), wrapped)
	}
}
