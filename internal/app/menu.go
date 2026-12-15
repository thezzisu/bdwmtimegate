package app

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

type menuItem struct {
	key    rune
	label  string
	action func() bool // returns true to exit main loop
}

func (s *Session) runMainMenu() {
	items := []menuItem{
		{key: '0', label: "0) 本站精华区", action: func() bool { s.openBoardHighlightsPicker(); return false }},
		{key: 'X', label: "X) 分类讨论区", action: func() bool { s.runSectionDirectory(); return false }},
		{key: 'F', label: "F) 讨论区收藏", action: func() bool { s.runFavoriteBoards(); return false }},
		{key: 'S', label: "S) 选择讨论区", action: func() bool { s.promptSelectBoard(); return false }},
		{key: 'D', label: "D) 精华区收藏", action: func() bool { s.runHighlightFavorites(); return false }},
		{key: 'M', label: "M) 站内通知箱", action: func() bool { s.runNotifications("all"); return false }},
		{key: 'T', label: "T) 好友与网友", action: func() bool { s.runSocialMenu(); return false }},
		{key: 'I', label: "I) 个人工具箱", action: func() bool { s.runToolboxMenu(); return false }},
		{key: 'H', label: "H) GB<==>UTF-8", action: func() bool { s.toggleEncoding(); return false }},
		{key: 'P', label: "P) 个人文集区", action: func() bool { s.runMyCorpus(); return false }},
		{key: 'V', label: "V) 十大与搜索", action: func() bool { s.runServiceMenu(); return false }},
		{key: 'G', label: "G) 离开北大未名", action: func() bool { return s.confirmGoodbye() }},
	}

	pos := 1 // Default cursor on X) 分类讨论区
	var topHeadline string
	if home, err := s.client.Home(s.ctx); err == nil && len(home.TopTen) > 0 {
		t0 := home.TopTen[0]
		topHeadline = fmt.Sprintf("🔥 十大头条: [%s] %s", t0.BoardName, t0.Title)
	}

	render := func() error {
		s.term.Clear()
		s.term.DrawHeadline("★ 主选单 ★", s.headlineMiddle(), s.headlineRight())

		// Row 2: Top ten / notice banner (analogous to notepad marquee).
		s.term.Move(2, 0)
		if topHeadline != "" {
			s.term.WriteRaw("\x1b[1;33m" + codec.Center(topHeadline, 80) + "\x1b[m")
		} else {
			s.term.WriteRaw("\x1b[1;36m" + codec.Center("欢迎来到北大未名站 · 按 ↑↓ 选择，字母定位，回车进入", 80) + "\x1b[m")
		}

		// Right-hand PKU West Gate ASCII art (rows 5..16, col 24).
		for i, art := range pkuGateArt {
			s.term.Move(5+i, 24)
			s.term.WriteRaw(art)
		}

		// Left-hand TOPMENU items (rows 5..16, col 4).
		for i, item := range items {
			s.term.Move(5+i, 4)
			if i == pos {
				s.term.WriteRaw("\x1b[1;33m> \x1b[1;37m" + item.label + "\x1b[m")
			} else {
				s.term.WriteRaw("  \x1b[0;37m" + item.label + "\x1b[m")
			}
		}

		s.term.Move(19, 4)
		s.term.WriteRaw("\x1b[0;36m提示: 字母键定位，Enter/→ 进入，H 切换 GB18030/UTF-8，Ctrl-L 重绘\x1b[m")
		s.drawStatusTail()
		s.term.Move(5+pos, 5)
		return s.term.Flush()
	}

	for {
		if err := render(); err != nil {
			return
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return
		}
		switch k.Type {
		case termio.KeyUp:
			pos = (pos - 1 + len(items)) % len(items)
		case termio.KeyDown:
			pos = (pos + 1) % len(items)
		case termio.KeyPgUp, termio.KeyHome:
			pos = 0
		case termio.KeyPgDn, termio.KeyEnd:
			pos = len(items) - 1
		case termio.KeyCtrl:
			if k.Rune == 'L' {
				s.refreshViewer()
				continue
			}
		case termio.KeyEnter, termio.KeyRight:
			if items[pos].action() {
				return
			}
			s.refreshViewer()
		case termio.KeyRune:
			up := unicode.ToUpper(k.Rune)
			for i, item := range items {
				if item.key == up {
					pos = i
					break
				}
			}
		}
	}
}

func (s *Session) toggleEncoding() {
	enc := s.term.ToggleEncoding()
	if s.vault != nil && s.sshUser != "" {
		_ = s.vault.SetEncoding(s.sshUser, enc)
	}
}

func (s *Session) confirmGoodbye() bool {
	s.term.Clear()
	s.term.DrawHeadline("★ 离开北大未名 ★", "北大未名站", s.headlineRight())
	s.term.Move(4, 6)
	s.term.Write("\x1b[1;33m您真的要离开北大未名站吗？\x1b[m\n\n")
	s.term.Write("        \x1b[1;36m(1)\x1b[m 退出并注销 BBS 网页会话（下次需重新登录）\n")
	s.term.Write("        \x1b[1;36m(2)\x1b[m 按错了啦，我还要玩\n")
	s.term.Write("        \x1b[1;36m(3)\x1b[m 暂时离开（保留加密 Vault 中的会话，直连/SSH 公钥可免密重连）[默认]\n")
	s.drawStatusTail()
	_ = s.term.Flush()

	val, ok, err := s.term.ReadLine(11, 8, "\x1b[1;33m请选择 [3]: \x1b[m", "", 4, false)
	if err != nil {
		return true
	}
	if !ok {
		return false
	}
	choice := strings.TrimSpace(val)
	switch choice {
	case "2":
		return false
	case "1":
		_ = s.client.Logout(s.ctx)
		if s.vault != nil && s.sshUser != "" {
			_ = s.vault.ClearSession(s.sshUser)
		}
		s.term.Clear()
		s.term.Write("\n\x1b[1;36m会话已注销。期待与您再次相逢在未名湖畔！\x1b[m\n\n")
		_ = s.term.Flush()
		return true
	default:
		s.term.Clear()
		s.term.Write("\n\x1b[1;36m未名湖是个海洋，诗人都藏在水底。祝您愉快，再见！\x1b[m\n\n")
		_ = s.term.Flush()
		return true
	}
}

func (s *Session) runServiceMenu() {
	items := []menuItem{
		{key: 'H', label: "H) 全站十大 / 热门话题", action: func() bool { s.runHotTopics(); return false }},
		{key: 'S', label: "S) 全站搜索 (文章/版面/精华/用户)", action: func() bool { s.runSearch(""); return false }},
		{key: 'E', label: "E) 回到主选单", action: func() bool { return true }},
	}
	s.runSubMenu("★ 特别服务区 ★", items)
}

func (s *Session) runSubMenu(title string, items []menuItem) {
	pos := 0
	for {
		s.term.Clear()
		s.term.DrawHeadline(title, s.headlineMiddle(), s.headlineRight())
		for i, item := range items {
			s.term.Move(5+i, 8)
			if i == pos {
				s.term.WriteRaw("\x1b[1;33m> \x1b[1;37m" + item.label + "\x1b[m")
			} else {
				s.term.WriteRaw("  \x1b[0;37m" + item.label + "\x1b[m")
			}
		}
		s.drawStatusTail()
		s.term.Move(5+pos, 9)
		if err := s.term.Flush(); err != nil {
			return
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return
		}
		switch k.Type {
		case termio.KeyUp:
			pos = (pos - 1 + len(items)) % len(items)
		case termio.KeyDown:
			pos = (pos + 1) % len(items)
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyEnter, termio.KeyRight:
			if items[pos].action() {
				return
			}
		case termio.KeyRune:
			if k.Rune == 'q' || k.Rune == 'Q' {
				return
			}
			up := unicode.ToUpper(k.Rune)
			for i, item := range items {
				if item.key == up {
					pos = i
					break
				}
			}
		}
	}
}
