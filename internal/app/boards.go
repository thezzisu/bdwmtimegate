package app

import (
	"fmt"
	"sort"
	"strings"
	"sync"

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
					if slug, ok := s.pickBoardAutocomplete("请输入要收藏的讨论区名称", false); ok {
						if _, err := s.client.ToggleFavoriteBoard(s.ctx, slug, "add"); err != nil {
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

func (s *Session) ensureAllBoardsLoaded() []bbs.BoardCard {
	if s.allBoardsLoaded {
		return s.allBoards
	}
	root, err := s.client.Boards(s.ctx, "")
	if err != nil {
		return nil
	}
	seen := make(map[string]bbs.BoardCard)
	for _, g := range root.Groups {
		for _, b := range g.Boards {
			seen[strings.ToLower(b.Slug)] = b
		}
	}

	// Fetch all sections concurrently (capped to avoid burst) so 700+ boards load in ~100ms.
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, sec := range root.Sections {
		secSlug := sec.Slug
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if sub, err := s.client.Boards(s.ctx, secSlug); err == nil {
				mu.Lock()
				for _, g := range sub.Groups {
					for _, b := range g.Boards {
						seen[strings.ToLower(b.Slug)] = b
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	list := make([]bbs.BoardCard, 0, len(seen))
	for _, b := range seen {
		list = append(list, b)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Slug) < strings.ToLower(list[j].Slug)
	})
	s.allBoards = list
	s.allBoardsLoaded = true
	return s.allBoards
}

func filterBoardsForAutocomplete(boards []bbs.BoardCard, query string) []bbs.BoardCard {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return boards
	}
	var prefixMatches []bbs.BoardCard
	var subMatches []bbs.BoardCard
	for _, b := range boards {
		sl := strings.ToLower(b.Slug)
		el := strings.ToLower(b.EngName)
		nl := strings.ToLower(b.Name)
		if strings.HasPrefix(sl, q) || (el != "" && strings.HasPrefix(el, q)) {
			prefixMatches = append(prefixMatches, b)
		} else if strings.Contains(sl, q) || strings.Contains(nl, q) {
			subMatches = append(subMatches, b)
		}
	}
	if len(prefixMatches) > 0 {
		return prefixMatches
	}
	return subMatches
}

func commonSlugPrefix(boards []bbs.BoardCard) string {
	if len(boards) == 0 {
		return ""
	}
	p := boards[0].Slug
	for _, b := range boards[1:] {
		maxLen := len(p)
		if len(b.Slug) < maxLen {
			maxLen = len(b.Slug)
		}
		i := 0
		for i < maxLen && strings.EqualFold(p[i:i+1], b.Slug[i:i+1]) {
			i++
		}
		p = p[:i]
		if p == "" {
			break
		}
	}
	return p
}

// pickBoardAutocomplete implements the classic legacy BoardAutoCompleteJob:
// Space/Tab extends to the longest common prefix and renders a multi-column
// candidate list below a classic inverted "===== 列表 =====" bar; "#" searches
// boards by Chinese name/description.
func (s *Session) pickBoardAutocomplete(promptLabel string, allowEmptyCurrent bool) (string, bool) {
	boards := s.ensureAllBoardsLoaded()
	var query []rune
	showList := false
	statusMsg := ""

	for {
		tr, tc := s.term.Size()
		qStr := string(query)
		matches := filterBoardsForAutocomplete(boards, qStr)

		s.term.Clear()
		s.term.DrawHeadline("[选择讨论区]", s.headlineMiddle(), s.headlineRight())
		s.term.Move(1, 0)
		prompt := fmt.Sprintf("\x1b[1;33m%s: \x1b[m", promptLabel)
		s.term.WriteRaw(prompt + qStr)
		s.term.ClearEOL()

		s.term.Move(2, 0)
		hint := "\x1b[0;36m<按空格键自动补全并列出候选版面，输入 # 回车按中文搜索，Esc 取消>\x1b[m"
		if allowEmptyCurrent && s.currentBoard != "" {
			hint = fmt.Sprintf("\x1b[0;36m<空格补全/列候选，空回车进 [%s]，# 按中文搜，Esc 取消>\x1b[m", s.currentBoard)
		}
		s.term.WriteRaw(codec.TruncateWidth(hint, tc))

		if showList {
			s.term.Move(3, 0)
			bar := strings.Repeat("=", (tc-6)/2) + " 列表 " + strings.Repeat("=", tc-6-(tc-6)/2)
			s.term.WriteRaw("\x1b[47;30m" + codec.TruncateWidth(bar, tc) + "\x1b[m")

			availRows := tr - 5
			if availRows < 1 {
				availRows = 1
			}
			if len(matches) == 0 {
				s.term.Move(4, 2)
				s.term.WriteRaw("\x1b[1;31m(没有匹配的讨论区)\x1b[m")
			} else {
				// Multi-column layout matching legacy autocompletejob.cc
				colWidth := 26
				if tc < 54 {
					colWidth = tc
				}
				numCols := tc / colWidth
				if numCols < 1 {
					numCols = 1
				}
				shown := 0
				for c := 0; c < numCols && shown < len(matches); c++ {
					for r := 0; r < availRows && shown < len(matches); r++ {
						b := matches[shown]
						label := b.Slug
						if b.Name != "" && !strings.EqualFold(b.Name, b.Slug) {
							label = fmt.Sprintf("%-14s\x1b[0;36m%s\x1b[m", codec.TruncateWidth(b.Slug, 14), codec.TruncateWidth(b.Name, 10))
						}
						s.term.Move(4+r, c*colWidth)
						s.term.WriteRaw(codec.TruncateWidth(label, colWidth-1))
						shown++
					}
				}
				if shown < len(matches) {
					s.term.DrawTailline(fmt.Sprintf(" -- 还有 (已显示 %d / 共 %d 个匹配，请继续输入缩小范围) --", shown, len(matches)))
				} else {
					s.term.DrawTailline(fmt.Sprintf(" 共匹配 %d 个讨论区 · 空格补全 · 回车进入 · Esc 取消", len(matches)))
				}
			}
		} else if statusMsg != "" {
			s.term.DrawTailline(" \x1b[1;31m" + statusMsg + "\x1b[m")
		} else {
			s.term.DrawTailline(fmt.Sprintf(" 已索引 %d 个可读版面 · 匹配 %d 个 · 按空格键自动补全", len(boards), len(matches)))
		}

		// Keep cursor right at the end of the input on row 1.
		cursorCol := codec.StringWidth(prompt) + codec.StringWidth(qStr)
		if cursorCol >= tc {
			cursorCol = tc - 1
		}
		s.term.Move(1, cursorCol)
		if err := s.term.Flush(); err != nil {
			return "", false
		}

		k, err := s.term.ReadKey()
		if err != nil {
			return "", false
		}
		statusMsg = ""

		switch k.Type {
		case termio.KeyEsc:
			return "", false
		case termio.KeyCtrl:
			if k.Rune == 'C' {
				return "", false
			}
			if k.Rune == 'U' {
				query = nil
				showList = false
			}
		case termio.KeyBackspace:
			if len(query) > 0 {
				query = query[:len(query)-1]
			}
		case termio.KeyTab:
			// Treat Tab identically to Space autocomplete.
			if len(matches) > 0 {
				lcp := commonSlugPrefix(matches)
				if len(lcp) > len(qStr) && strings.HasPrefix(strings.ToLower(lcp), strings.ToLower(qStr)) {
					query = []rune(lcp)
				}
			}
			showList = true
		case termio.KeyEnter:
			trimmed := strings.TrimSpace(qStr)
			if trimmed == "" {
				if allowEmptyCurrent && s.currentBoard != "" {
					return s.currentBoard, true
				}
				return "", false
			}
			if trimmed == "#" {
				kw, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m按中文名称/简介搜寻版面: \x1b[m", "", 30, false)
				if ok && strings.TrimSpace(kw) != "" {
					kwL := strings.ToLower(strings.TrimSpace(kw))
					var found []bbs.BoardCard
					for _, b := range boards {
						if strings.Contains(strings.ToLower(b.Name), kwL) ||
							strings.Contains(strings.ToLower(b.Slug), kwL) ||
							strings.Contains(strings.ToLower(b.Description), kwL) {
							found = append(found, b)
						}
					}
					if len(found) == 1 {
						return found[0].Slug, true
					}
					if len(found) > 1 {
						s.runBoardList("[搜版结果: "+strings.TrimSpace(kw)+"]", found, false)
						return "", false
					}
					statusMsg = "未找到包含该关键字的版面"
				}
				continue
			}
			for _, b := range matches {
				if strings.EqualFold(b.Slug, trimmed) || strings.EqualFold(b.EngName, trimmed) || b.Name == trimmed {
					return b.Slug, true
				}
			}
			if len(matches) == 1 {
				return matches[0].Slug, true
			}
			if resolved := s.resolveBoardSlug(trimmed); resolved != "" {
				return resolved, true
			}
			statusMsg = "未找到匹配的讨论区，请按空格查看候选"
			showList = true
		case termio.KeyRune:
			if k.Rune == ' ' {
				if len(matches) > 0 {
					lcp := commonSlugPrefix(matches)
					if len(lcp) > len(qStr) && strings.HasPrefix(strings.ToLower(lcp), strings.ToLower(qStr)) {
						query = []rune(lcp)
					}
				}
				showList = true
				continue
			}
			if len(query) < 40 {
				query = append(query, k.Rune)
			}
		}
	}
}

func (s *Session) promptSelectBoard() {
	if slug, ok := s.pickBoardAutocomplete("请输入讨论区名称", true); ok {
		s.openBoard(slug)
	}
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
