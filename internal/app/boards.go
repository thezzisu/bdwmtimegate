package app

import (
	"fmt"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func (s *Session) runSectionDirectory() {
	dir, err := s.client.Boards(s.ctx, "")
	if err != nil {
		_ = s.term.PressAnyKey("加载分区失败: " + err.Error())
		return
	}

	type row struct {
		isSection bool
		sec       bbs.BoardSectionCard
		board     bbs.BoardCard
	}
	var rows []row
	for _, sec := range dir.Sections {
		rows = append(rows, row{isSection: true, sec: sec})
	}
	for _, g := range dir.Groups {
		for _, b := range g.Boards {
			rows = append(rows, row{isSection: false, board: b})
		}
	}
	if len(rows) == 0 {
		_ = s.term.PressAnyKey("暂无可读分区")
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
		s.term.DrawHeadline("[分类讨论区]", s.headlineMiddle(), s.headlineRight())
		s.term.Move(1, 0)
		s.term.WriteRaw("  主选单[\x1b[1;32m←,q\x1b[m] 进入[\x1b[1;32m→,Enter\x1b[m] 跳版[\x1b[1;32ms\x1b[m] 十大[\x1b[1;32mH\x1b[m] 搜索[\x1b[1;32m/\x1b[m] 帮助[\x1b[1;32mh\x1b[m]")
		s.term.Move(2, 0)
		s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号  类型  名称                 热门版面 / 简介", tc) + "\x1b[m")

		for i := 0; i < pageSize && offset+i < len(rows); i++ {
			idx := offset + i
			r := rows[idx]
			cursor := " "
			if idx == pos {
				cursor = "\x1b[1;33m>\x1b[m"
			}
			s.term.Move(3+i, 0)
			if r.isSection {
				var hotNames []string
				for _, h := range r.sec.Hot {
					if len(hotNames) >= 4 {
						break
					}
					hotNames = append(hotNames, h.Name)
				}
				line := fmt.Sprintf("%s %3d  \x1b[1;36m[分区]\x1b[m %-18s  %s",
					cursor, idx+1, codec.PadRight(r.sec.Name, 18), strings.Join(hotNames, " "))
				s.term.WriteRaw(codec.TruncateWidth(line, tc))
			} else {
				mark := "◇"
				if r.board.Unread {
					mark = "\x1b[1;33m◆\x1b[m"
				}
				line := fmt.Sprintf("%s %3d  %s %-16s %s",
					cursor, idx+1, mark, codec.PadRight(r.board.Slug, 16), r.board.Name)
				s.term.WriteRaw(codec.TruncateWidth(line, tc))
			}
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
			if pos < len(rows)-1 {
				pos++
			}
		case termio.KeyPgUp:
			pos -= pageSize
			if pos < 0 {
				pos = 0
			}
		case termio.KeyPgDn:
			pos += pageSize
			if pos >= len(rows) {
				pos = len(rows) - 1
			}
		case termio.KeyHome:
			pos = 0
		case termio.KeyEnd:
			pos = len(rows) - 1
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyEnter, termio.KeyRight:
			r := rows[pos]
			if r.isSection {
				s.runSectionBoards(r.sec.Slug, r.sec.Name)
			} else {
				s.openBoard(r.board.Slug)
			}
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return
			case 'k':
				if pos > 0 {
					pos--
				}
			case 'j':
				if pos < len(rows)-1 {
					pos++
				}
			case 's', 'S':
				s.promptSelectBoard()
			case 'H':
				s.runHotTopics()
			case '/':
				s.runSearch("")
			case 'h':
				s.runTextPager("讨论区列表帮助", helpBoardList)
			}
		}
	}
}

func (s *Session) runSectionBoards(sectionSlug, sectionName string) {
	dir, err := s.client.Boards(s.ctx, sectionSlug)
	if err != nil {
		_ = s.term.PressAnyKey("加载分区版面失败: " + err.Error())
		return
	}
	var boards []bbs.BoardCard
	for _, g := range dir.Groups {
		boards = append(boards, g.Boards...)
	}
	s.runBoardList("[分区: "+sectionName+"]", boards, false)
}

func (s *Session) runFavoriteBoards() {
	for {
		boards, err := s.client.FavoriteBoards(s.ctx)
		if err != nil {
			_ = s.term.PressAnyKey("加载收藏夹失败: " + err.Error())
			return
		}
		reload := s.runBoardList("[讨论区收藏]", boards, true)
		if !reload {
			return
		}
	}
}

// runBoardList renders a classic BDWM board list. Returns true if the caller
// should reload the list (e.g., after adding/removing a favorite).
func (s *Session) runBoardList(title string, boards []bbs.BoardCard, isFavorites bool) bool {
	pos := 0
	for {
		tr, tc := s.term.Size()
		pageSize := tr - 4
		if pageSize < 5 {
			pageSize = 5
		}
		if pos >= len(boards) && len(boards) > 0 {
			pos = len(boards) - 1
		}
		offset := 0
		if len(boards) > 0 {
			offset = (pos / pageSize) * pageSize
		}

		s.term.Clear()
		s.term.DrawHeadline(title, s.headlineMiddle(), s.headlineRight())
		s.term.Move(1, 0)
		favHint := "收藏[\x1b[1;32ma\x1b[m]"
		if isFavorites {
			favHint = "增删[\x1b[1;32ma,d\x1b[m]"
		}
		s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 进入[\x1b[1;32m→,Enter\x1b[m] 搜版[\x1b[1;32m/\x1b[m] 跳版[\x1b[1;32ms\x1b[m] " + favHint + " 十大[\x1b[1;32mH\x1b[m] 帮助[\x1b[1;32mh\x1b[m]")
		s.term.Move(2, 0)
		s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号 未 讨论区英文名      中 文 版 名              帖数   版务", tc) + "\x1b[m")

		if len(boards) == 0 {
			s.term.Move(4, 4)
			s.term.WriteRaw("\x1b[1;33m(当前列表为空；按 s 直接跳版，或按 a 添加收藏版面)\x1b[m")
		} else {
			for i := 0; i < pageSize && offset+i < len(boards); i++ {
				idx := offset + i
				b := boards[idx]
				cursor := " "
				if idx == pos {
					cursor = "\x1b[1;33m>\x1b[m"
				}
				unread := "◇"
				if b.Unread {
					unread = "\x1b[1;33m◆\x1b[m"
				}
				eng := b.EngName
				if eng == "" {
					eng = b.Slug
				}
				bm := "诚征版务"
				if len(b.Moderators) > 0 {
					bm = b.Moderators[0].Nickname
				}
				line := fmt.Sprintf("%s%4d %s %s %s %6d %s",
					cursor,
					idx+1,
					unread,
					codec.PadRight(eng, 16),
					codec.PadRight(b.Name, 24),
					b.PostCount,
					codec.TruncateWidth(bm, 14),
				)
				s.term.Move(3+i, 0)
				s.term.WriteRaw(codec.TruncateWidth(line, tc))
			}
		}

		s.drawStatusTail()
		if len(boards) > 0 {
			s.term.Move(3+(pos-offset), 0)
		}
		if err := s.term.Flush(); err != nil {
			return false
		}

		k, err := s.term.ReadKey()
		if err != nil {
			return false
		}
		switch k.Type {
		case termio.KeyUp:
			if pos > 0 {
				pos--
			}
		case termio.KeyDown:
			if pos < len(boards)-1 {
				pos++
			}
		case termio.KeyPgUp:
			pos -= pageSize
			if pos < 0 {
				pos = 0
			}
		case termio.KeyPgDn:
			if len(boards) > 0 {
				pos += pageSize
				if pos >= len(boards) {
					pos = len(boards) - 1
				}
			}
		case termio.KeyHome:
			pos = 0
		case termio.KeyEnd:
			if len(boards) > 0 {
				pos = len(boards) - 1
			}
		case termio.KeyLeft, termio.KeyEsc:
			return false
		case termio.KeyEnter, termio.KeyRight:
			if len(boards) > 0 {
				s.openBoard(boards[pos].Slug)
			}
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return false
			case 'k':
				if pos > 0 {
					pos--
				}
			case 'j':
				if pos < len(boards)-1 {
					pos++
				}
			case 'P':
				pos -= pageSize
				if pos < 0 {
					pos = 0
				}
			case 'N':
				if len(boards) > 0 {
					pos += pageSize
					if pos >= len(boards) {
						pos = len(boards) - 1
					}
				}
			case '/':
				kw, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m搜寻版面(英文/中文): \x1b[m", "", 30, false)
				if ok && strings.TrimSpace(kw) != "" {
					kwL := strings.ToLower(strings.TrimSpace(kw))
					for step := 1; step <= len(boards); step++ {
						cand := (pos + step) % len(boards)
						b := boards[cand]
						if strings.Contains(strings.ToLower(b.Slug), kwL) ||
							strings.Contains(strings.ToLower(b.EngName), kwL) ||
							strings.Contains(strings.ToLower(b.Name), kwL) {
							pos = cand
							break
						}
					}
				}
			case 's', 'S':
				s.promptSelectBoard()
			case 'a':
				if isFavorites {
					slug, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m输入要收藏的版面名: \x1b[m", "", 32, false)
					if ok && strings.TrimSpace(slug) != "" {
						resolved := s.resolveBoardSlug(strings.TrimSpace(slug))
						if _, err := s.client.ToggleFavoriteBoard(s.ctx, resolved, "add"); err != nil {
							_ = s.term.PressAnyKey("添加收藏失败: " + err.Error())
						} else {
							return true
						}
					}
				} else if len(boards) > 0 {
					if res, err := s.client.ToggleFavoriteBoard(s.ctx, boards[pos].Slug, "toggle"); err != nil {
						_ = s.term.PressAnyKey("收藏操作失败: " + err.Error())
					} else if res.Favorite {
						_ = s.term.PressAnyKey("已收藏版面 " + boards[pos].Name)
					} else {
						_ = s.term.PressAnyKey("已取消收藏 " + boards[pos].Name)
					}
				}
			case 'd':
				if isFavorites && len(boards) > 0 {
					yes, _ := s.term.AskYesNo("确定从收藏夹移除 "+boards[pos].Name+" 吗", false)
					if yes {
						if _, err := s.client.ToggleFavoriteBoard(s.ctx, boards[pos].Slug, "remove"); err != nil {
							_ = s.term.PressAnyKey("移除失败: " + err.Error())
						} else {
							return true
						}
					}
				}
			case 'H':
				s.runHotTopics()
			case 'M':
				s.runNotifications("unread")
			case 'L':
				s.runNotifications("all")
			case 'h':
				s.runTextPager("讨论区列表帮助", helpBoardList)
			}
		}
	}
}

func (s *Session) promptSelectBoard() {
	tr, _ := s.term.Size()
	val, ok, err := s.term.ReadLine(tr-1, 0, "\x1b[1;33m请输入讨论区名称 (空输入进当前版): \x1b[m", "", 32, false)
	if err != nil || !ok {
		return
	}
	q := strings.TrimSpace(val)
	if q == "" {
		if s.currentBoard != "" {
			s.openBoard(s.currentBoard)
		}
		return
	}
	slug := s.resolveBoardSlug(q)
	s.openBoard(slug)
}

func (s *Session) resolveBoardSlug(input string) string {
	if sug, err := s.client.Suggest(s.ctx, input); err == nil && len(sug.Boards) > 0 {
		for _, b := range sug.Boards {
			if strings.EqualFold(b.Slug, input) || strings.EqualFold(b.EngName, input) || b.Name == input {
				return b.Slug
			}
		}
		return sug.Boards[0].Slug
	}
	return input
}

func (s *Session) runHotTopics() {
	hot, err := s.client.HotTopics(s.ctx)
	if err != nil {
		// Fall back to /api/home topTen if hot-topics fails.
		home, herr := s.client.Home(s.ctx)
		if herr != nil {
			_ = s.term.PressAnyKey("加载十大热点失败: " + err.Error())
			return
		}
		hot = &bbs.HotTopicsView{}
		for _, t := range home.TopTen {
			hot.Topics = append(hot.Topics, bbs.HotTopic{HomeTopic: t})
		}
	}
	if len(hot.Topics) == 0 {
		_ = s.term.PressAnyKey("暂无热门话题")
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
		s.term.DrawHeadline("[全站十大 / 热门话题]", s.headlineMiddle(), s.headlineRight())
		s.term.Move(1, 0)
		s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 阅读主题[\x1b[1;32mEnter,→\x1b[m] 进版[\x1b[1;32mb\x1b[m]")
		s.term.Move(2, 0)
		s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  排名  版面            作者          标  题", tc) + "\x1b[m")

		for i := 0; i < pageSize && offset+i < len(hot.Topics); i++ {
			idx := offset + i
			t := hot.Topics[idx]
			cursor := " "
			if idx == pos {
				cursor = "\x1b[1;33m>\x1b[m"
			}
			line := fmt.Sprintf("%s %3d   \x1b[1;36m%s\x1b[m %s %s",
				cursor, idx+1,
				codec.PadRight(t.BoardName, 14),
				codec.PadRight(t.Author.Nickname, 12),
				t.Title,
			)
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
			if pos < len(hot.Topics)-1 {
				pos++
			}
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyEnter, termio.KeyRight:
			s.readTopic(hot.Topics[pos].TopicID, 0)
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return
			case 'k':
				if pos > 0 {
					pos--
				}
			case 'j':
				if pos < len(hot.Topics)-1 {
					pos++
				}
			case 'b', 'B':
				s.openBoard(hot.Topics[pos].BoardSlug)
			}
		}
	}
}
