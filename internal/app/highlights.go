package app

import (
	"fmt"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func (s *Session) openBoardHighlightsPicker() {
	if s.currentBoard != "" {
		s.runBoardHighlights(s.currentBoard, s.currentBoard, 0)
		return
	}
	if slug, ok := s.pickBoardAutocomplete("请输入要浏览精华区的版名", false); ok {
		s.runBoardHighlights(slug, slug, 0)
	}
}

func (s *Session) runBoardHighlights(slug, boardName string, dirID int) {
	page := 1
	pos := 0
	for {
		hv, err := s.client.BoardHighlights(s.ctx, slug, dirID, page)
		if err != nil {
			_ = s.term.PressAnyKey("加载精华区失败: " + err.Error())
			return
		}
		title := fmt.Sprintf("[精华区: %s]", hv.Board.Name)
		if hv.Title != "" {
			title = fmt.Sprintf("[精华: %s / %s]", hv.Board.Name, hv.Title)
		}
		if pos >= len(hv.Entries) && len(hv.Entries) > 0 {
			pos = len(hv.Entries) - 1
		}
		act, nextPos, nextPage := s.showHighlightList(title, hv.Entries, hv.Paging, pos)
		pos = nextPos
		switch act {
		case "quit":
			return
		case "page":
			page = nextPage
			pos = 0
		case "open":
			if len(hv.Entries) > 0 {
				e := hv.Entries[pos]
				if e.Kind == "directory" {
					s.runBoardHighlights(slug, hv.Board.Name, e.ID)
				} else {
					s.readHighlightDoc(e.ID)
				}
			}
		case "search":
			s.runSearchScope(slug, 0, "highlights")
		}
	}
}

func (s *Session) runMyCorpus() {
	if s.viewer == nil || s.viewer.UID == nil {
		return
	}
	s.runUserCorpus(*s.viewer.UID, 0)
}

func (s *Session) runUserCorpus(uid, dirID int) {
	page := 1
	pos := 0
	for {
		cv, err := s.client.UserCorpus(s.ctx, uid, dirID, page)
		if err != nil {
			_ = s.term.PressAnyKey("加载个人文集失败: " + err.Error())
			return
		}
		if cv.Corpus == nil {
			_ = s.term.PressAnyKey("该用户尚未开通个人文集")
			return
		}
		title := fmt.Sprintf("[文集: %s]", cv.Corpus.Title)
		if cv.Title != "" && cv.Title != cv.Corpus.Title {
			title = fmt.Sprintf("[文集: %s / %s]", cv.Owner.Nickname, cv.Title)
		}
		if pos >= len(cv.Entries) && len(cv.Entries) > 0 {
			pos = len(cv.Entries) - 1
		}
		act, nextPos, nextPage := s.showHighlightList(title, cv.Entries, cv.Paging, pos)
		pos = nextPos
		switch act {
		case "quit":
			return
		case "page":
			page = nextPage
			pos = 0
		case "open":
			if len(cv.Entries) > 0 {
				e := cv.Entries[pos]
				if e.Kind == "directory" {
					s.runUserCorpus(uid, e.ID)
				} else {
					s.readHighlightDoc(e.ID)
				}
			}
		case "search":
			s.runSearchScope("", uid, "highlights")
		}
	}
}

func (s *Session) showHighlightList(title string, entries []bbs.HighlightEntry, paging bbs.Paging, pos int) (string, int, int) {
	for {
		tr, tc := s.term.Size()
		pageSize := tr - 4
		if pageSize < 5 {
			pageSize = 5
		}
		offset := 0
		if len(entries) > 0 {
			offset = (pos / pageSize) * pageSize
		}

		s.term.Clear()
		s.term.DrawHeadline(title, s.headlineMiddle(), fmt.Sprintf("%d/%d页", paging.Page, paging.Pages))
		s.term.Move(1, 0)
		s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 进入/阅读[\x1b[1;32m→,Enter\x1b[m] 搜索[\x1b[1;32m/\x1b[m] 翻页[\x1b[1;32mP,N\x1b[m]")
		s.term.Move(2, 0)
		s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号  类型   标  题                                       更新日期", tc) + "\x1b[m")

		if len(entries) == 0 {
			s.term.Move(4, 4)
			s.term.WriteRaw("\x1b[1;33m(当前目录为空)\x1b[m")
		} else {
			for i := 0; i < pageSize && offset+i < len(entries); i++ {
				idx := offset + i
				e := entries[idx]
				cursor := " "
				if idx == pos {
					cursor = "\x1b[1;33m>\x1b[m"
				}
				kindTag := "\x1b[0;37m[文件]\x1b[m"
				if e.Kind == "directory" {
					kindTag = "\x1b[1;36m[目录]\x1b[m"
				}
				line := fmt.Sprintf("%s %4d  %s %s %s",
					cursor, e.Index, kindTag, codec.PadRight(e.Title, 46), formatDateMonthDay(e.UpdatedAt))
				s.term.Move(3+i, 0)
				s.term.WriteRaw(codec.TruncateWidth(line, tc))
			}
		}
		s.drawStatusTail()
		if len(entries) > 0 {
			s.term.Move(3+(pos-offset), 0)
		}
		if err := s.term.Flush(); err != nil {
			return "quit", pos, paging.Page
		}

		k, err := s.term.ReadKey()
		if err != nil {
			return "quit", pos, paging.Page
		}
		switch k.Type {
		case termio.KeyUp:
			if pos > 0 {
				pos--
			}
		case termio.KeyDown:
			if pos < len(entries)-1 {
				pos++
			}
		case termio.KeyPgUp:
			if paging.Page > 1 {
				return "page", 0, paging.Page - 1
			}
		case termio.KeyPgDn:
			if paging.Page < paging.Pages {
				return "page", 0, paging.Page + 1
			}
		case termio.KeyLeft, termio.KeyEsc:
			return "quit", pos, paging.Page
		case termio.KeyEnter, termio.KeyRight:
			return "open", pos, paging.Page
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return "quit", pos, paging.Page
			case 'k':
				if pos > 0 {
					pos--
				}
			case 'j':
				if pos < len(entries)-1 {
					pos++
				}
			case '/':
				return "search", pos, paging.Page
			case 'P':
				if paging.Page > 1 {
					return "page", 0, paging.Page - 1
				}
			case 'N':
				if paging.Page < paging.Pages {
					return "page", 0, paging.Page + 1
				}
			}
		}
	}
}

func (s *Session) readHighlightDoc(id int) {
	doc, err := s.client.HighlightDocument(s.ctx, id, false)
	if err != nil {
		_ = s.term.PressAnyKey("加载精华文档失败: " + err.Error())
		return
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("\x1b[1;36m标  题:\x1b[m \x1b[1;37m%s\x1b[m\n", doc.Title))
	if doc.Author != nil {
		b.WriteString(fmt.Sprintf("\x1b[1;36m作  者:\x1b[m %s  \x1b[1;36m更新:\x1b[m %s\n", doc.Author.Nickname, formatTimeShort(doc.UpdatedAt)))
	}
	b.WriteString("\n")
	b.WriteString(codec.HTMLToANSI(doc.HTML))
	if len(doc.Media) > 0 {
		b.WriteString("\n\n\x1b[1;32m※ 附件:\x1b[m\n")
		for i, m := range doc.Media {
			b.WriteString(fmt.Sprintf("  [%d] %s  %s\n", i+1, m.Filename, m.URL))
		}
	}
	s.runTextPager("精华: "+doc.Title, b.String())
}

func (s *Session) runHighlightFavorites() {
	favs, err := s.client.HighlightFavorites(s.ctx)
	if err != nil {
		_ = s.term.PressAnyKey("加载精华收藏失败: " + err.Error())
		return
	}
	if len(favs) == 0 {
		_ = s.term.PressAnyKey("暂无精华区收藏")
		return
	}
	pos := 0
	for {
		tr, tc := s.term.Size()
		pageSize := tr - 4
		if pageSize < 5 {
			pageSize = 5
		}
		offset := (pos / pageSize) * pageSize
		s.term.Clear()
		s.term.DrawHeadline("[精华区收藏]", s.headlineMiddle(), s.headlineRight())
		s.term.Move(1, 0)
		s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 打开[\x1b[1;32mEnter,→\x1b[m]")
		s.term.Move(2, 0)
		s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号  标  题                                    位置", tc) + "\x1b[m")
		for i := 0; i < pageSize && offset+i < len(favs); i++ {
			idx := offset + i
			f := favs[idx]
			cursor := " "
			if idx == pos {
				cursor = "\x1b[1;33m>\x1b[m"
			}
			line := fmt.Sprintf("%s %3d   %s  \x1b[0;36m%s\x1b[m", cursor, idx+1, codec.PadRight(f.Title, 40), f.Place)
			s.term.Move(3+i, 0)
			s.term.WriteRaw(codec.TruncateWidth(line, tc))
		}
		s.drawStatusTail()
		s.term.Move(3+(pos-offset), 0)
		if err := s.term.Flush(); err != nil {
			return
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return
		}
		switch k.Type {
		case termio.KeyUp:
			if pos > 0 {
				pos--
			}
		case termio.KeyDown:
			if pos < len(favs)-1 {
				pos++
			}
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyEnter, termio.KeyRight:
			s.readHighlightDoc(favs[pos].TargetID)
		case termio.KeyRune:
			if k.Rune == 'q' || k.Rune == 'Q' {
				return
			}
			if k.Rune == 'k' && pos > 0 {
				pos--
			}
			if k.Rune == 'j' && pos < len(favs)-1 {
				pos++
			}
		}
	}
}
