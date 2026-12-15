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

	// Note: new BBS automatically attaches structured quote for parentPostId;
	// offer optional inline quote excerpt if user prefers classic Term inline quoting.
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

// runFullScreenEditor provides a classic 80x24 Term multi-line editor supporting
// cursor editing, Ctrl-K/Ctrl-Y, Esc f/b/r ANSI color insertion, Esc c color
// preview, and Ctrl-W/Ctrl-X save confirmation.
func (s *Session) runFullScreenEditor(title, initial string) (string, bool) {
	initial = strings.ReplaceAll(initial, "\r\n", "\n")
	rawLines := strings.Split(initial, "\n")
	lines := make([][]rune, len(rawLines))
	for i, l := range rawLines {
		lines[i] = []rune(l)
	}
	if len(lines) == 0 {
		lines = [][]rune{{}}
	}

	curRow := 0
	curCol := 0
	topRow := 0

	render := func() error {
		rows, cols := s.term.Size()
		editRows := rows - 1
		if editRows < 4 {
			editRows = 4
		}
		if curRow < topRow {
			topRow = curRow
		}
		if curRow >= topRow+editRows {
			topRow = curRow - editRows + 1
		}

		s.term.Clear()
		for i := 0; i < editRows; i++ {
			li := topRow + i
			s.term.Move(i, 0)
			if li < len(lines) {
				// Display literal ESC (0x1b) as bright green '*' like legacy EditJob.
				s.term.WriteRaw(renderEditorLine(lines[li], cols))
			} else {
				s.term.WriteRaw("\x1b[0;34m~\x1b[m")
			}
			s.term.ClearEOL()
		}

		tail := fmt.Sprintf("\x1b[1;33;44m[编辑] \x1b[32m^Q\x1b[33m帮助 \x1b[32m^W\x1b[33m发表 \x1b[32mEsc f/b/r/c\x1b[33m彩色 [%d,%d] %s",
			curRow+1, curCol+1, time.Now().Format("15:04"))
		s.term.DrawTailline(tail)

		// Compute display column of cursor on curRow.
		dispCol := editorDisplayWidth(lines[curRow][:curCol])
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
			if curRow > 0 {
				curRow--
				if curCol > len(lines[curRow]) {
					curCol = len(lines[curRow])
				}
			}
		case termio.KeyDown:
			if curRow < len(lines)-1 {
				curRow++
				if curCol > len(lines[curRow]) {
					curCol = len(lines[curRow])
				}
			}
		case termio.KeyLeft:
			if curCol > 0 {
				curCol--
			} else if curRow > 0 {
				curRow--
				curCol = len(lines[curRow])
			}
		case termio.KeyRight:
			if curCol < len(lines[curRow]) {
				curCol++
			} else if curRow < len(lines)-1 {
				curRow++
				curCol = 0
			}
		case termio.KeyHome:
			curCol = 0
		case termio.KeyEnd:
			curCol = len(lines[curRow])
		case termio.KeyPgUp:
			curRow -= 15
			if curRow < 0 {
				curRow = 0
			}
			if curCol > len(lines[curRow]) {
				curCol = len(lines[curRow])
			}
		case termio.KeyPgDn:
			curRow += 15
			if curRow >= len(lines) {
				curRow = len(lines) - 1
			}
			if curCol > len(lines[curRow]) {
				curCol = len(lines[curRow])
			}
		case termio.KeyEnter:
			before := append([]rune(nil), lines[curRow][:curCol]...)
			after := append([]rune(nil), lines[curRow][curCol:]...)
			lines[curRow] = before
			lines = append(lines[:curRow+1], append([][]rune{after}, lines[curRow+1:]...)...)
			curRow++
			curCol = 0
		case termio.KeyBackspace:
			if curCol > 0 {
				lines[curRow] = append(lines[curRow][:curCol-1], lines[curRow][curCol:]...)
				curCol--
			} else if curRow > 0 {
				prevLen := len(lines[curRow-1])
				lines[curRow-1] = append(lines[curRow-1], lines[curRow]...)
				lines = append(lines[:curRow], lines[curRow+1:]...)
				curRow--
				curCol = prevLen
			}
		case termio.KeyDelete:
			if curCol < len(lines[curRow]) {
				lines[curRow] = append(lines[curRow][:curCol], lines[curRow][curCol+1:]...)
			} else if curRow < len(lines)-1 {
				lines[curRow] = append(lines[curRow], lines[curRow+1]...)
				lines = append(lines[:curRow+1], lines[curRow+2:]...)
			}
		case termio.KeyTab:
			spaces := []rune("    ")
			lines[curRow] = insertRunes(lines[curRow], curCol, spaces)
			curCol += len(spaces)
		case termio.KeyEsc:
			// Two-key Esc commands (Esc f, Esc b, Esc r, Esc c).
			rows, _ := s.term.Size()
			s.term.DrawTailline("\x1b[1;44;33m[ESC] f 前景色 │ b 背景色 │ r 还原颜色 │ c 预览彩色 │ 其他键取消")
			_ = s.term.Flush()
			k2, err := s.term.ReadKey()
			if err != nil {
				return "", false
			}
			if k2.Type == termio.KeyRune {
				switch k2.Rune {
				case 'f', 'F':
					cVal, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m前景色 (0黑 1红 2绿 3黄 4蓝 5紫 6青 7白; 加+为高亮, 如 1+): \x1b[m", "", 6, false)
					if ok {
						if seq := buildColorSeq(cVal, true); seq != "" {
							rs := []rune(seq)
							lines[curRow] = insertRunes(lines[curRow], curCol, rs)
							curCol += len(rs)
						}
					}
				case 'b', 'B':
					cVal, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m背景色 (0黑 1红 2绿 3黄 4蓝 5紫 6青 7白): \x1b[m", "", 4, false)
					if ok {
						if seq := buildColorSeq(cVal, false); seq != "" {
							rs := []rune(seq)
							lines[curRow] = insertRunes(lines[curRow], curCol, rs)
							curCol += len(rs)
						}
					}
				case 'r', 'R':
					rs := []rune("\x1b[m")
					lines[curRow] = insertRunes(lines[curRow], curCol, rs)
					curCol += len(rs)
				case 'c', 'C':
					s.runTextPager("彩色预览: "+title, joinEditorLines(lines))
				}
			}
		case termio.KeyCtrl:
			switch k.Rune {
			case 'A':
				curCol = 0
			case 'E':
				curCol = len(lines[curRow])
			case 'K':
				lines[curRow] = lines[curRow][:curCol]
			case 'Y':
				if len(lines) == 1 {
					lines[0] = nil
					curCol = 0
				} else {
					lines = append(lines[:curRow], lines[curRow+1:]...)
					if curRow >= len(lines) {
						curRow = len(lines) - 1
					}
					if curCol > len(lines[curRow]) {
						curCol = len(lines[curRow])
					}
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
					content := joinEditorLines(lines)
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
			lines[curRow] = insertRunes(lines[curRow], curCol, []rune{k.Rune})
			curCol++
		}
	}
}

func insertRunes(dst []rune, idx int, add []rune) []rune {
	out := make([]rune, 0, len(dst)+len(add))
	out = append(out, dst[:idx]...)
	out = append(out, add...)
	out = append(out, dst[idx:]...)
	return out
}

func joinEditorLines(lines [][]rune) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

func renderEditorLine(line []rune, maxCols int) string {
	var b strings.Builder
	w := 0
	for _, r := range line {
		if r == 0x1b {
			if w+1 > maxCols {
				break
			}
			b.WriteString("\x1b[1;32m*\x1b[m")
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
