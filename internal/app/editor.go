package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func (s *Session) composeNewTopic(bp *bbs.BoardPage) bool {
	s.term.Clear()
	s.term.DrawHeadline("[发表新文章]", "["+bp.Board.Name+"]", s.headlineRight())
	s.term.Move(2, 2)
	s.term.WriteRaw("\x1b[1;36m讨论区: \x1b[1;33m" + bp.Board.Name + " (" + bp.Board.Slug + ")\x1b[m")
	_ = s.term.Flush()

	title, ok, err := s.term.ReadLine(4, 2, "\x1b[1;33m标  题: \x1b[m", "", 60, false)
	if err != nil || !ok || strings.TrimSpace(title) == "" {
		return false
	}
	sigChoice := s.pickSignature(6)
	anon := false
	if bp.Access.Anonymous {
		anon, _ = s.term.AskYesNo("是否匿名发表", false)
	}
	noReply, _ := s.term.AskYesNo("是否设为不可回复", false)

	bodyANSI, saved := s.runFullScreenEditor(strings.TrimSpace(title), "")
	if !saved {
		return false
	}

	req := bbs.SubmissionRequest{
		Title:         strings.TrimSpace(title),
		HTML:          codec.ANSIToHTML(bodyANSI),
		Signature:     sigChoice,
		NotifyReplies: true,
		Anonymous:     anon,
		NoReply:       noReply,
	}
	res, err := s.client.CreateTopic(s.ctx, bp.Board.Slug, req)
	if err != nil {
		_ = s.term.PressAnyKey("发帖失败: " + err.Error())
		return false
	}
	_ = s.term.PressAnyKey(fmt.Sprintf("发表成功 (Topic #%d / Post #%d)", res.TopicID, res.PostID))
	return true
}

func (s *Session) composeReply(topicID int, topicTitle string, board bbs.ThreadBoard, parent bbs.PostView, allowAnon bool) bool {
	defTitle := topicTitle
	if !strings.HasPrefix(defTitle, "Re: ") {
		defTitle = "Re: " + defTitle
	}
	s.term.Clear()
	s.term.DrawHeadline("[回复文章]", "["+board.Name+"]", s.headlineRight())
	s.term.Move(2, 2)
	s.term.WriteRaw(fmt.Sprintf("\x1b[1;36m回复 #%d楼 \x1b[1;33m%s\x1b[m", parent.Floor, parent.Author.Nickname))
	_ = s.term.Flush()

	title, ok, err := s.term.ReadLine(4, 2, "\x1b[1;33m标  题: \x1b[m", defTitle, 60, false)
	if err != nil || !ok || strings.TrimSpace(title) == "" {
		return false
	}
	sigChoice := s.pickSignature(6)
	anon := false
	if allowAnon {
		anon, _ = s.term.AskYesNo("是否匿名回复", false)
	}

	qMode, _, _ := s.term.ReadLine(10, 2, "\x1b[1;36m引文模式 (N 仅使用新站结构化引用 / S 附带精简引文) [N]: \x1b[m", "", 4, false)
	initial := ""
	if strings.EqualFold(strings.TrimSpace(qMode), "S") && len(parent.Excerpt) > 0 {
		var qb strings.Builder
		qb.WriteString(fmt.Sprintf("\n\n【 在 %s 的大作中提到: 】\n", parent.Author.Nickname))
		for _, line := range parent.Excerpt {
			qb.WriteString(": " + line + "\n")
		}
		initial = qb.String()
	}

	bodyANSI, saved := s.runFullScreenEditor(strings.TrimSpace(title), initial)
	if !saved {
		return false
	}

	pid := parent.ID
	req := bbs.SubmissionRequest{
		Title:         strings.TrimSpace(title),
		HTML:          codec.ANSIToHTML(bodyANSI),
		ParentPostID:  &pid,
		Signature:     sigChoice,
		NotifyReplies: true,
		Anonymous:     anon,
	}
	res, err := s.client.CreateReply(s.ctx, topicID, req)
	if err != nil {
		_ = s.term.PressAnyKey("回复失败: " + err.Error())
		return false
	}
	_ = s.term.PressAnyKey(fmt.Sprintf("回复成功 (Post #%d)", res.PostID))
	return true
}

func (s *Session) composeEdit(postID int) bool {
	ed, err := s.client.EditablePost(s.ctx, postID)
	if err != nil {
		_ = s.term.PressAnyKey("无法编辑此帖: " + err.Error())
		return false
	}
	s.term.Clear()
	s.term.DrawHeadline("[编辑文章]", fmt.Sprintf("Post #%d", postID), s.headlineRight())
	_ = s.term.Flush()

	title, ok, err := s.term.ReadLine(3, 2, "\x1b[1;33m标  题: \x1b[m", ed.Title, 60, false)
	if err != nil || !ok || strings.TrimSpace(title) == "" {
		return false
	}
	initial := codec.HTMLToANSI(ed.HTML)
	bodyANSI, saved := s.runFullScreenEditor(strings.TrimSpace(title), initial)
	if !saved {
		return false
	}

	keepIDs := make([]int, 0, len(ed.Attachments))
	for _, a := range ed.Attachments {
		keepIDs = append(keepIDs, a.ID)
	}
	req := bbs.SubmissionRequest{
		Title:             strings.TrimSpace(title),
		HTML:              codec.ANSIToHTML(bodyANSI),
		KeepAttachmentIDs: keepIDs,
		EditStamp:         ed.EditStamp,
		Signature:         "keep",
		NotifyReplies:     true,
	}
	if _, err := s.client.EditPost(s.ctx, postID, req); err != nil {
		_ = s.term.PressAnyKey("保存修改失败: " + err.Error())
		return false
	}
	_ = s.term.PressAnyKey("修改已保存")
	return true
}

func (s *Session) pickSignature(row int) any {
	sigs, err := s.client.Signatures(s.ctx)
	if err != nil || len(sigs) == 0 {
		return "none"
	}
	s.term.Move(row, 2)
	var parts []string
	parts = append(parts, "0:不使用")
	for i, sig := range sigs {
		parts = append(parts, fmt.Sprintf("%d:%s", i+1, sig.Label))
	}
	s.term.WriteRaw("\x1b[0;36m签名档: " + codec.TruncateWidth(strings.Join(parts, "  "), 68) + "\x1b[m")
	_ = s.term.Flush()
	val, ok, _ := s.term.ReadLine(row+1, 2, "\x1b[1;33m选择签名档 [0]: \x1b[m", "", 6, false)
	if !ok {
		return "none"
	}
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil || n < 1 || n > len(sigs) {
		return "none"
	}
	return sigs[n-1].ID
}

// editorBuffer holds the full-screen Term editor's linear rune text, cursor,
// block-selection mark, insert/overwrite mode, clipboard, and search state.
type editorBuffer struct {
	data       []rune
	pos        int
	insertMode bool
	selecting  bool
	mark       int
	clipboard  []rune
	searchKw   string
	searchBack bool
}

func newEditorBuffer(initial string) *editorBuffer {
	initial = strings.ReplaceAll(initial, "\r\n", "\n")
	initial = strings.ReplaceAll(initial, "\r", "\n")
	return &editorBuffer{
		data:       []rune(initial),
		pos:        0,
		insertMode: true,
	}
}

func (e *editorBuffer) text() string { return string(e.data) }

func (e *editorBuffer) selectionRange() (int, int, bool) {
	if !e.selecting || e.mark == e.pos {
		return 0, 0, false
	}
	if e.mark < e.pos {
		return e.mark, e.pos, true
	}
	return e.pos, e.mark, true
}

type lineSpan struct {
	start int // inclusive rune index in data
	end   int // exclusive rune index (excluding trailing '\n')
}

func (e *editorBuffer) lineSpans() []lineSpan {
	var spans []lineSpan
	start := 0
	for i, r := range e.data {
		if r == '\n' {
			spans = append(spans, lineSpan{start: start, end: i})
			start = i + 1
		}
	}
	spans = append(spans, lineSpan{start: start, end: len(e.data)})
	return spans
}

func (e *editorBuffer) lineCol() (row, col int) {
	for i := 0; i < e.pos && i < len(e.data); i++ {
		if e.data[i] == '\n' {
			row++
			col = 0
		} else {
			col++
		}
	}
	return row, col
}

func (e *editorBuffer) moveToLineCol(targetRow, targetCol int) {
	spans := e.lineSpans()
	if targetRow < 0 {
		targetRow = 0
	}
	if targetRow >= len(spans) {
		targetRow = len(spans) - 1
	}
	sp := spans[targetRow]
	length := sp.end - sp.start
	if targetCol < 0 {
		targetCol = 0
	}
	if targetCol > length {
		targetCol = length
	}
	e.pos = sp.start + targetCol
}

func (e *editorBuffer) moveLineStart() {
	r, _ := e.lineCol()
	e.moveToLineCol(r, 0)
}

func (e *editorBuffer) moveLineEnd() {
	r, _ := e.lineCol()
	spans := e.lineSpans()
	e.pos = spans[r].end
}

func (e *editorBuffer) insertRunes(rs []rune) {
	if len(rs) == 0 {
		return
	}
	out := make([]rune, 0, len(e.data)+len(rs))
	out = append(out, e.data[:e.pos]...)
	out = append(out, rs...)
	out = append(out, e.data[e.pos:]...)
	e.data = out
	e.pos += len(rs)
}

func (e *editorBuffer) typeRune(r rune) {
	if !e.insertMode && r != '\n' && e.pos < len(e.data) && e.data[e.pos] != '\n' {
		e.data[e.pos] = r
		e.pos++
		return
	}
	e.insertRunes([]rune{r})
}

func (e *editorBuffer) deleteRange(lo, hi int) []rune {
	if lo < 0 {
		lo = 0
	}
	if hi > len(e.data) {
		hi = len(e.data)
	}
	if lo >= hi {
		return nil
	}
	removed := append([]rune(nil), e.data[lo:hi]...)
	e.data = append(e.data[:lo], e.data[hi:]...)
	e.pos = lo
	return removed
}

func (e *editorBuffer) backspace() {
	if lo, hi, ok := e.selectionRange(); ok {
		e.deleteRange(lo, hi)
		e.selecting = false
		return
	}
	if e.pos > 0 {
		e.deleteRange(e.pos-1, e.pos)
	}
}

func (e *editorBuffer) deleteChar() {
	if lo, hi, ok := e.selectionRange(); ok {
		e.deleteRange(lo, hi)
		e.selecting = false
		return
	}
	if e.pos < len(e.data) {
		e.deleteRange(e.pos, e.pos+1)
	}
}

func (e *editorBuffer) killToEOL() {
	r, _ := e.lineCol()
	sp := e.lineSpans()[r]
	if e.pos < sp.end {
		e.deleteRange(e.pos, sp.end)
	}
}

func (e *editorBuffer) killLine() {
	r, _ := e.lineCol()
	spans := e.lineSpans()
	sp := spans[r]
	end := sp.end
	if end < len(e.data) && e.data[end] == '\n' {
		end++
	} else if sp.start > 0 && r == len(spans)-1 {
		// Last line without trailing newline: remove preceding newline if line is empty.
		if sp.start == sp.end {
			e.deleteRange(sp.start-1, sp.end)
			return
		}
	}
	e.deleteRange(sp.start, end)
	e.selecting = false
}

func (e *editorBuffer) toggleSelect() {
	if e.selecting {
		e.selecting = false
	} else {
		e.selecting = true
		e.mark = e.pos
	}
}

func (e *editorBuffer) copySelection() bool {
	lo, hi, ok := e.selectionRange()
	if !ok {
		e.selecting = false
		return false
	}
	e.clipboard = append([]rune(nil), e.data[lo:hi]...)
	e.selecting = false
	return true
}

func (e *editorBuffer) cutSelection() bool {
	lo, hi, ok := e.selectionRange()
	if !ok {
		e.selecting = false
		return false
	}
	e.clipboard = e.deleteRange(lo, hi)
	e.selecting = false
	return true
}

func (e *editorBuffer) paste() {
	if len(e.clipboard) == 0 {
		return
	}
	e.selecting = false
	e.insertRunes(e.clipboard)
}

func (e *editorBuffer) findNext(kw string, backward bool) bool {
	if kw != "" {
		e.searchKw = kw
		e.searchBack = backward
	}
	if e.searchKw == "" {
		return false
	}
	needle := []rune(e.searchKw)
	n := len(needle)
	if n == 0 || n > len(e.data) {
		return false
	}
	matchAt := func(idx int) bool {
		for j := 0; j < n; j++ {
			if e.data[idx+j] != needle[j] {
				return false
			}
		}
		return true
	}
	if e.searchBack {
		start := e.pos - 1
		if start > len(e.data)-n {
			start = len(e.data) - n
		}
		for i := start; i >= 0; i-- {
			if matchAt(i) {
				e.pos = i
				return true
			}
		}
		return false
	}
	for i := e.pos + 1; i <= len(e.data)-n; i++ {
		if matchAt(i) {
			e.pos = i
			return true
		}
	}
	return false
}

func (s *Session) saveOfflineClip(slot int, content string) {
	if slot < 0 || slot > 7 {
		return
	}
	s.memClips[slot] = content
	if s.vault != nil && s.sshUser != "" {
		_ = s.vault.SetClipboard(s.sshUser, slot, content)
	}
}

func (s *Session) loadOfflineClip(slot int) string {
	if slot < 0 || slot > 7 {
		return ""
	}
	if s.vault != nil && s.sshUser != "" {
		if v, err := s.vault.GetClipboard(s.sshUser, slot); err == nil {
			s.memClips[slot] = v
			return v
		}
	}
	return s.memClips[slot]
}

// runFullScreenEditor provides an authentic 80x24 Term full-screen editor
// matching legacy EditJob: block selection (Ctrl-U), copy/cut/paste
// (Ctrl-C/Ctrl-D/Ctrl-V), insert/overwrite (Ctrl-O), doc start/end (Ctrl-S/T),
// search & goto line (Esc s/S/n/g), ANSI color insertion & preview (Esc f/b/r/c),
// and encrypted 0-7 offline clipboard slots (Esc e/i).
func (s *Session) runFullScreenEditor(title, initial string) (string, bool) {
	ed := newEditorBuffer(initial)
	topRow := 0

	render := func() error {
		rows, cols := s.term.Size()
		editRows := rows - 1
		if editRows < 4 {
			editRows = 4
		}
		spans := ed.lineSpans()
		curRow, curCol := ed.lineCol()
		if curRow < topRow {
			topRow = curRow
		}
		if curRow >= topRow+editRows {
			topRow = curRow - editRows + 1
		}
		selLo, selHi, hasSel := ed.selectionRange()

		s.term.Clear()
		for i := 0; i < editRows; i++ {
			li := topRow + i
			s.term.Move(i, 0)
			if li < len(spans) {
				sp := spans[li]
				s.term.WriteRaw(renderEditorSpan(ed.data, sp.start, sp.end, selLo, selHi, hasSel, cols))
			} else {
				s.term.WriteRaw("\x1b[0;34m~\x1b[m")
			}
			s.term.ClearEOL()
		}

		modeText := "插入"
		if ed.selecting {
			modeText = "选择"
		} else if !ed.insertMode {
			modeText = "改写"
		}
		tail := fmt.Sprintf("\x1b[1;33;44m[按\x1b[32mCtrl-Q\x1b[33m求救] [\x1b[32m%s\x1b[33m][\x1b[32m%3d,%3d\x1b[33m] ^W发表 ^U选区 Esc f/b/r/c/s/g/e/i %s",
			modeText, curRow+1, curCol+1, time.Now().Format("15:04"))
		s.term.DrawTailline(tail)

		sp := spans[curRow]
		dispCol := editorDisplayWidth(ed.data[sp.start : sp.start+curCol])
		if dispCol >= cols {
			dispCol = cols - 1
		}
		s.term.Move(curRow-topRow, dispCol)
		return s.term.Flush()
	}

	for {
		if err := render(); err != nil {
			return "", false
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return "", false
		}

		switch k.Type {
		case termio.KeyUp:
			r, c := ed.lineCol()
			if r > 0 {
				ed.moveToLineCol(r-1, c)
			}
		case termio.KeyDown:
			r, c := ed.lineCol()
			spans := ed.lineSpans()
			if r < len(spans)-1 {
				ed.moveToLineCol(r+1, c)
			}
		case termio.KeyLeft:
			if ed.pos > 0 {
				ed.pos--
			}
		case termio.KeyRight:
			if ed.pos < len(ed.data) {
				ed.pos++
			}
		case termio.KeyHome:
			ed.moveLineStart()
		case termio.KeyEnd:
			ed.moveLineEnd()
		case termio.KeyPgUp:
			r, c := ed.lineCol()
			ed.moveToLineCol(r-15, c)
		case termio.KeyPgDn:
			r, c := ed.lineCol()
			ed.moveToLineCol(r+15, c)
		case termio.KeyEnter:
			if !ed.selecting {
				ed.typeRune('\n')
			}
		case termio.KeyBackspace:
			ed.backspace()
		case termio.KeyDelete:
			ed.deleteChar()
		case termio.KeyTab:
			if !ed.selecting {
				ed.insertRunes([]rune("    "))
			}
		case termio.KeyEsc:
			rows, _ := s.term.Size()
			s.term.DrawTailline("\x1b[1;44;33m[ESC] f前景 b背景 r还原 c预览 │ s/S查找 n继续 g跳行 │ e存/i读剪贴簿(0-7)")
			_ = s.term.Flush()
			k2, err := s.term.ReadKey()
			if err != nil {
				return "", false
			}
			if k2.Type == termio.KeyRune {
				switch k2.Rune {
				case 'f', 'F':
					if !ed.selecting {
						cVal, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m前景颜色? 0黑 1红 2绿 3黄 4蓝 5紫 6青 7白 (加+高亮,如1+): \x1b[m", "", 6, false)
						if ok {
							if seq := buildColorSeq(cVal, true); seq != "" {
								ed.insertRunes([]rune(seq))
							}
						}
					}
				case 'b', 'B':
					if !ed.selecting {
						cVal, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m背景颜色? 0黑 1红 2绿 3黄 4蓝 5紫 6青 7白: \x1b[m", "", 4, false)
						if ok {
							if seq := buildColorSeq(cVal, false); seq != "" {
								ed.insertRunes([]rune(seq))
							}
						}
					}
				case 'r', 'R':
					if !ed.selecting {
						ed.insertRunes([]rune("\x1b[0m"))
					}
				case 'c', 'C':
					s.runTextPager("彩色预览: "+title, ed.text())
				case 's', 'S':
					back := k2.Rune == 'S'
					dirLabel := "向后"
					if back {
						dirLabel = "向前"
					}
					kw, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m"+dirLabel+"搜寻字串: \x1b[m", ed.searchKw, 36, false)
					if ok && kw != "" {
						if !ed.findNext(kw, back) {
							_ = s.term.PressAnyKey("未找到: " + kw)
						}
					}
				case 'n', 'N':
					if !ed.findNext("", ed.searchBack) {
						_ = s.term.PressAnyKey("没有更多匹配项")
					}
				case 'g', 'G':
					numStr, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m请问要跳到第几行: \x1b[m", "", 8, false)
					if ok {
						if n, err := strconv.Atoi(strings.TrimSpace(numStr)); err == nil && n >= 1 {
							ed.moveToLineCol(n-1, 0)
						}
					}
				case 'e', 'E':
					lo, hi, hasSel := ed.selectionRange()
					scope := "整篇文章"
					payload := ed.text()
					if hasSel {
						scope = "选定区块"
						payload = string(ed.data[lo:hi])
					}
					slotStr, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m保存"+scope+"至离线剪贴簿第几页? (0-7): \x1b[m", "", 4, false)
					if ok && len(strings.TrimSpace(slotStr)) == 1 {
						ch := strings.TrimSpace(slotStr)[0]
						if ch >= '0' && ch <= '7' {
							s.saveOfflineClip(int(ch-'0'), payload)
							ed.selecting = false
							_ = s.term.PressAnyKey(fmt.Sprintf("已保存%s至离线剪贴簿 #%c", scope, ch))
						}
					}
				case 'i', 'I':
					if !ed.selecting {
						slotStr, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m粘贴离线剪贴簿第几页? (0-7): \x1b[m", "", 4, false)
						if ok && len(strings.TrimSpace(slotStr)) == 1 {
							ch := strings.TrimSpace(slotStr)[0]
							if ch >= '0' && ch <= '7' {
								clip := s.loadOfflineClip(int(ch - '0'))
								if clip == "" {
									_ = s.term.PressAnyKey(fmt.Sprintf("离线剪贴簿 #%c 为空", ch))
								} else {
									ed.insertRunes([]rune(clip))
								}
							}
						}
					}
				}
			}
		case termio.KeyCtrl:
			switch k.Rune {
			case 'A':
				ed.moveLineStart()
			case 'E':
				ed.moveLineEnd()
			case 'S':
				ed.pos = 0
			case 'T':
				ed.pos = len(ed.data)
			case 'O':
				ed.insertMode = !ed.insertMode
			case 'U':
				ed.toggleSelect()
			case 'C':
				if ed.selecting {
					ed.copySelection()
				}
			case 'D':
				if ed.selecting {
					ed.cutSelection()
				} else {
					ed.deleteChar()
				}
			case 'V':
				ed.paste()
			case 'K':
				if !ed.selecting {
					ed.killToEOL()
				}
			case 'Y':
				if !ed.selecting {
					ed.killLine()
				}
			case 'Q':
				s.runTextPager("全屏编辑器帮助", helpEditor)
			case 'W', 'X':
				rows, _ := s.term.Size()
				ans, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m(S)发表文章 (A)取消发表 (E)继续编辑 [S]: \x1b[m", "", 4, false)
				if !ok {
					continue
				}
				v := strings.ToUpper(strings.TrimSpace(ans))
				switch v {
				case "", "S":
					content := ed.text()
					if strings.TrimSpace(codec.StripANSI(content)) == "" {
						_ = s.term.PressAnyKey("正文不能为空，请继续编辑")
						continue
					}
					return content, true
				case "A":
					return "", false
				}
			}
		case termio.KeyRune:
			if !ed.selecting {
				ed.typeRune(k.Rune)
			}
		}
	}
}

func renderEditorSpan(data []rune, start, end, selLo, selHi int, hasSel bool, maxCols int) string {
	var b strings.Builder
	w := 0
	inRev := false
	for idx := start; idx < end; idx++ {
		r := data[idx]
		wantRev := hasSel && idx >= selLo && idx < selHi
		if wantRev != inRev {
			if wantRev {
				b.WriteString("\x1b[7m")
			} else {
				b.WriteString("\x1b[m")
			}
			inRev = wantRev
		}
		if r == 0x1b {
			if w+1 > maxCols {
				break
			}
			if inRev {
				b.WriteString("\x1b[7;1;32m*\x1b[m\x1b[7m")
			} else {
				b.WriteString("\x1b[1;32m*\x1b[m")
			}
			w++
			continue
		}
		rw := codec.RuneWidth(r)
		if w+rw > maxCols {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	if inRev {
		b.WriteString("\x1b[m")
	}
	return b.String()
}

func editorDisplayWidth(rs []rune) int {
	w := 0
	for _, r := range rs {
		if r == 0x1b {
			w++
		} else {
			w += codec.RuneWidth(r)
		}
	}
	return w
}

func buildColorSeq(input string, foreground bool) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	bright := strings.HasSuffix(input, "+")
	input = strings.TrimSuffix(input, "+")
	n, err := strconv.Atoi(input)
	if err != nil || n < 0 || n > 7 {
		return ""
	}
	if foreground {
		if bright {
			return fmt.Sprintf("\x1b[1;%dm", 30+n)
		}
		return fmt.Sprintf("\x1b[0;%dm", 30+n)
	}
	return fmt.Sprintf("\x1b[%dm", 40+n)
}
