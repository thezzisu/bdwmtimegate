package app

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

var topicURLRe = regexp.MustCompile(`/topics/(\d+)(?:.*[?&]post=(\d+))?`)

func (s *Session) runNotifications(filter string) {
	page := 1
	pos := 0
	for {
		list, err := s.client.Notifications(s.ctx, filter, page)
		if err != nil {
			_ = s.term.PressAnyKey("加载站内通知失败: " + err.Error())
			return
		}
		if pos >= len(list.Items) && len(list.Items) > 0 {
			pos = len(list.Items) - 1
		}
		reload := false
		for !reload {
			tr, tc := s.term.Size()
			pageSize := tr - 4
			if pageSize < 5 {
				pageSize = 5
			}
			offset := 0
			if len(list.Items) > 0 {
				offset = (pos / pageSize) * pageSize
			}

			s.term.Clear()
			s.term.DrawHeadline(fmt.Sprintf("[站内通知 (%s)]", filter), fmt.Sprintf("未读: %d", list.Unread), fmt.Sprintf("%d/%d页", list.Paging.Page, list.Paging.Pages))
			s.term.Move(1, 0)
			s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 查看/跳转[\x1b[1;32mEnter\x1b[m] 全部已读[\x1b[1;32mc\x1b[m] 筛选[\x1b[1;32m1\x1b[m全部 \x1b[1;32m2\x1b[m未读] (注:新版无私信模块)")
			s.term.Move(2, 0)
			s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号 未 类型       时间         内容摘要", tc) + "\x1b[m")

			if len(list.Items) == 0 {
				s.term.Move(4, 4)
				s.term.WriteRaw("\x1b[1;33m(暂无通知)\x1b[m")
			} else {
				for i := 0; i < pageSize && offset+i < len(list.Items); i++ {
					idx := offset + i
					n := list.Items[idx]
					cursor := " "
					if idx == pos {
						cursor = "\x1b[1;33m>\x1b[m"
					}
					mark := " "
					if n.Unread {
						mark = "\x1b[1;33m*\x1b[m"
					}
					line := fmt.Sprintf("%s %3d %s %-10s %s %s",
						cursor, idx+1, mark, codec.PadRight(n.Label, 10), formatTimeShort(n.CreatedAt), n.Summary)
					s.term.Move(3+i, 0)
					s.term.WriteRaw(codec.TruncateWidth(line, tc))
				}
			}
			s.drawStatusTail()
			if len(list.Items) > 0 {
				s.term.Move(3+(pos-offset), 0)
			}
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
				if pos < len(list.Items)-1 {
					pos++
				}
			case termio.KeyLeft, termio.KeyEsc:
				return
			case termio.KeyEnter, termio.KeyRight:
				if len(list.Items) > 0 {
					n := list.Items[pos]
					_ = s.client.MarkNotificationRead(s.ctx, n.ID)
					if tgt, err := s.client.OpenNotification(s.ctx, n.ID); err == nil && tgt != nil && tgt.Target != nil {
						if m := topicURLRe.FindStringSubmatch(*tgt.Target); len(m) >= 2 {
							tid, _ := strconv.Atoi(m[1])
							pid := 0
							if len(m) >= 3 && m[2] != "" {
								pid, _ = strconv.Atoi(m[2])
							}
							if tid > 0 {
								s.readTopic(tid, pid)
								reload = true
								continue
							}
						}
					}
					s.runTextPager("通知详情", fmt.Sprintf("类型: %s\n时间: %s\n\n%s\n", n.Label, formatTimeShort(n.CreatedAt), n.Summary))
					reload = true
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
					if pos < len(list.Items)-1 {
						pos++
					}
				case 'c', 'C':
					_ = s.client.MarkAllNotificationsRead(s.ctx)
					reload = true
				case '1':
					filter, page, pos, reload = "all", 1, 0, true
				case '2':
					filter, page, pos, reload = "unread", 1, 0, true
				case 'P':
					if page > 1 {
						page--
						pos = 0
						reload = true
					}
				case 'N':
					if page < list.Paging.Pages {
						page++
						pos = 0
						reload = true
					}
				}
			}
		}
	}
}

func (s *Session) runSocialMenu() {
	items := []menuItem{
		{key: 'F', label: "F) 我的关注 (含在线状态)", action: func() bool { s.runFriendList("follow", "我的关注"); return false }},
		{key: 'O', label: "O) 互相关注 (好友)", action: func() bool { s.runFriendList("friend", "互相关注"); return false }},
		{key: 'R', label: "R) 我的粉丝", action: func() bool { s.runFriendList("fan", "我的粉丝"); return false }},
		{key: 'B', label: "B) 黑名单", action: func() bool { s.runFriendList("reject", "黑名单"); return false }},
		{key: 'Q', label: "Q) 查询网友资料", action: func() bool { s.promptQueryUser(); return false }},
		{key: 'E', label: "E) 回到主选单", action: func() bool { return true }},
	}
	s.runSubMenu("★ 好友与网友 ★", items)
}

func (s *Session) runFriendList(mode, title string) {
	page := 1
	pos := 0
	for {
		fl, err := s.client.Friends(s.ctx, mode, page)
		if err != nil {
			_ = s.term.PressAnyKey("加载名单失败: " + err.Error())
			return
		}
		if pos >= len(fl.Items) && len(fl.Items) > 0 {
			pos = len(fl.Items) - 1
		}
		reload := false
		for !reload {
			tr, tc := s.term.Size()
			pageSize := tr - 4
			if pageSize < 5 {
				pageSize = 5
			}
			offset := 0
			if len(fl.Items) > 0 {
				offset = (pos / pageSize) * pageSize
			}
			onlineHint := ""
			if fl.Online != nil {
				onlineHint = fmt.Sprintf("在线: %d", *fl.Online)
			}
			s.term.Clear()
			s.term.DrawHeadline("["+title+"]", onlineHint, fmt.Sprintf("%d/%d页", fl.Paging.Page, fl.Paging.Pages))
			s.term.Move(1, 0)
			s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 查看说明档[\x1b[1;32mEnter\x1b[m] 翻页[\x1b[1;32mP,N\x1b[m]")
			s.term.Move(2, 0)
			s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号  UID      昵称              状态     备注", tc) + "\x1b[m")

			if len(fl.Items) == 0 {
				s.term.Move(4, 4)
				s.term.WriteRaw("\x1b[1;33m(列表为空)\x1b[m")
			} else {
				for i := 0; i < pageSize && offset+i < len(fl.Items); i++ {
					idx := offset + i
					f := fl.Items[idx]
					cursor := " "
					if idx == pos {
						cursor = "\x1b[1;33m>\x1b[m"
					}
					st := "[--]"
					if f.Online != nil {
						if *f.Online {
							st = "\x1b[1;32m[在线]\x1b[m"
						} else {
							st = "\x1b[0;37m[离线]\x1b[m"
						}
					}
					line := fmt.Sprintf("%s %3d   %-7d  %s  %s  %s",
						cursor, idx+1, f.UID, codec.PadRight(f.Author.Nickname, 16), st, f.Note)
					s.term.Move(3+i, 0)
					s.term.WriteRaw(codec.TruncateWidth(line, tc))
				}
			}
			s.drawStatusTail()
			if len(fl.Items) > 0 {
				s.term.Move(3+(pos-offset), 0)
			}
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
				if pos < len(fl.Items)-1 {
					pos++
				}
			case termio.KeyLeft, termio.KeyEsc:
				return
			case termio.KeyEnter, termio.KeyRight:
				if len(fl.Items) > 0 {
					s.showUserProfile(fl.Items[pos].UID)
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
					if pos < len(fl.Items)-1 {
						pos++
					}
				case 'P':
					if page > 1 {
						page--
						pos = 0
						reload = true
					}
				case 'N':
					if page < fl.Paging.Pages {
						page++
						pos = 0
						reload = true
					}
				}
			}
		}
	}
}

func (s *Session) promptQueryUser() {
	tr, _ := s.term.Size()
	val, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m请输入用户 UID 或昵称关键字: \x1b[m", "", 32, false)
	if !ok || strings.TrimSpace(val) == "" {
		return
	}
	q := strings.TrimSpace(val)
	if uid, err := strconv.Atoi(q); err == nil && uid > 0 {
		s.showUserProfile(uid)
		return
	}
	if sug, err := s.client.Suggest(s.ctx, q); err == nil && len(sug.Users) > 0 {
		s.showUserProfile(sug.Users[0].UID)
		return
	}
	_ = s.term.PressAnyKey("未找到匹配用户: " + q)
}

func (s *Session) showUserProfile(uid int) {
	p, err := s.client.UserProfile(s.ctx, uid)
	if err != nil {
		_ = s.term.PressAnyKey("无法读取用户资料: " + err.Error())
		return
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("\x1b[1;33m%s\x1b[m (UID: %d)  Lv.%d  积分: %d  文章数: %d\n",
		p.Nickname, p.UID, p.Level, p.Score, p.ArticleCount))
	b.WriteString(fmt.Sprintf("性别: %s  星座: %s  IP属地: %s  上站次数: %d\n",
		emptyDash(p.Gender), emptyDash(p.Horoscope), emptyDash(p.IPRegion), p.Activity.Visits))
	if p.Activity.LastLoginAt != nil {
		b.WriteString("最近上站: " + formatTimeShort(*p.Activity.LastLoginAt) + "\n")
	}
	if len(p.ManagedBoards) > 0 {
		var bs []string
		for _, mb := range p.ManagedBoards {
			bs = append(bs, mb.Name+"("+mb.Slug+")")
		}
		b.WriteString("担任版务: " + strings.Join(bs, ", ") + "\n")
	}
	b.WriteString("\n\x1b[1;36m【个人说明档】\x1b[m\n")
	if strings.TrimSpace(p.Bio) == "" {
		b.WriteString("(没有个人说明档)\n")
	} else {
		b.WriteString(codec.HTMLToANSI(p.Bio) + "\n")
	}
	s.runTextPager("网友资料: "+p.Nickname, b.String())
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "保密"
	}
	return s
}

func (s *Session) runToolboxMenu() {
	items := []menuItem{
		{key: 'I', label: "I) 查看我的个人资料", action: func() bool {
			if s.viewer != nil && s.viewer.UID != nil {
				s.showUserProfile(*s.viewer.UID)
			}
			return false
		}},
		{key: 'L', label: "L) 上站记录与密码错误记录", action: func() bool { s.showLoginHistory(); return false }},
		{key: 'K', label: "K) SSH 公钥与加密 Vault 会话管理", action: func() bool { s.runVaultKeyManager(); return false }},
		{key: 'H', label: "H) 切换终端编码 (GB18030 <-> UTF-8)", action: func() bool { s.toggleEncoding(); return false }},
		{key: 'E', label: "E) 回到主选单", action: func() bool { return true }},
	}
	s.runSubMenu("★ 个人工具箱 ★", items)
}

func (s *Session) showLoginHistory() {
	logins, err := s.client.LoginEvents(s.ctx, "login")
	if err != nil {
		_ = s.term.PressAnyKey("获取上站记录失败: " + err.Error())
		return
	}
	errs, _ := s.client.LoginEvents(s.ctx, "passerr")
	var b strings.Builder
	b.WriteString("\x1b[1;36m【最近上站记录】\x1b[m\n")
	for i, ev := range logins {
		b.WriteString(fmt.Sprintf("  %2d. %s   %s\n", i+1, formatTimeShort(ev.At), ev.IP))
	}
	b.WriteString("\n\x1b[1;31m【最近密码错误记录】\x1b[m\n")
	if len(errs) == 0 {
		b.WriteString("  (无)\n")
	}
	for i, ev := range errs {
		b.WriteString(fmt.Sprintf("  %2d. %s   %s\n", i+1, formatTimeShort(ev.At), ev.IP))
	}
	s.runTextPager("上站记录", b.String())
}

func (s *Session) runVaultKeyManager() {
	if s.vault == nil || s.sshUser == "" {
		_ = s.term.PressAnyKey("加密 Vault 未启用或当前会话无 SSH 用户名")
		return
	}
	for {
		keys, _ := s.vault.ListAuthorizedKeys(s.sshUser)
		acc, _ := s.vault.GetAccount(s.sshUser)

		s.term.Clear()
		s.term.DrawHeadline("[SSH 公钥与加密 Vault 管理]", "用户: "+s.sshUser, "Adiantum-SQLite")
		s.term.Move(2, 2)
		hasSess := "无"
		hasPass := "未保存"
		if acc != nil {
			if acc.SessionToken != "" {
				hasSess = "已保存 (SSH 公钥登录可直接复用)"
			}
			if acc.StoredPassword != "" {
				hasPass = "已加密保存 (会话过期时可自动重登)"
			}
		}
		s.term.Write(fmt.Sprintf("\x1b[1;36m会话 Cookie:\x1b[m %s\n", hasSess))
		s.term.Write(fmt.Sprintf("  \x1b[1;36m托管密码:  \x1b[m %s\n", hasPass))
		s.term.Write("  \x1b[0;37m提示: 也可直接在客户端执行 ssh-copy-id -p <端口> " + s.sshUser + "@<网关地址>\x1b[m\n\n")
		s.term.Write("  \x1b[1;33m已登记 SSH 公钥:\x1b[m\n")
		if len(keys) == 0 {
			s.term.Write("    (暂无公钥)\n")
		} else {
			for i, k := range keys {
				if i >= 10 {
					s.term.Write(fmt.Sprintf("    ... 还有 %d 条\n", len(keys)-10))
					break
				}
				s.term.Write(fmt.Sprintf("    [#%d] %s %s %s\n", k.ID, k.KeyType, k.Fingerprint, k.Comment))
			}
		}
		s.term.DrawTailline("  [a]添加公钥 │ [d]删除公钥 │ [p]保存/清除托管密码 │ [c]清除已存会话 │ [q/←]返回")
		if err := s.term.Flush(); err != nil {
			return
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return
		}
		tr, _ := s.term.Size()
		switch k.Type {
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return
			case 'a', 'A':
				line, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m粘贴 OpenSSH 公钥行: \x1b[m", "", 60, false)
				if ok && strings.TrimSpace(line) != "" {
					if _, _, err := s.vault.AddAuthorizedKey(s.sshUser, line); err != nil {
						_ = s.term.PressAnyKey("公钥格式无效: " + err.Error())
					} else {
						_ = s.term.PressAnyKey("公钥已写入加密 Vault")
					}
				}
			case 'd', 'D':
				idStr, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m输入要删除的公钥 #ID: \x1b[m", "", 12, false)
				if ok {
					if id, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64); err == nil && id > 0 {
						if removed, err := s.vault.DeleteAuthorizedKey(s.sshUser, id, ""); err == nil && removed {
							_ = s.term.PressAnyKey("已删除公钥")
						} else {
							_ = s.term.PressAnyKey("未找到该公钥 ID")
						}
					}
				}
			case 'p', 'P':
				if acc != nil && acc.StoredPassword != "" {
					yes, _ := s.term.AskYesNo("确定清除 Vault 中加密保存的 BBS 密码吗", true)
					if yes {
						_ = s.vault.SetStoredPassword(s.sshUser, s.contact, "")
						_ = s.term.PressAnyKey("已清除保存的密码")
					}
				} else {
					pw, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m输入要加密托管的 BBS 站内密码: \x1b[m", "", 48, true)
					if ok && pw != "" {
						_ = s.vault.SetStoredPassword(s.sshUser, s.contact, pw)
						_ = s.term.PressAnyKey("密码已加密保存到 Adiantum SQLite Vault")
					}
				}
			case 'c', 'C':
				_ = s.vault.ClearSession(s.sshUser)
				_ = s.term.PressAnyKey("已清除 Vault 中缓存的 BBS 会话")
			}
		}
	}
}
