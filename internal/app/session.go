package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/sshgate"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
)

// Session owns one connected user's interactive Term state.
type Session struct {
	ctx             context.Context
	cfg             config.Config
	vault           *vault.Vault
	term            *termio.Terminal
	client          *bbs.Client
	viewer          *bbs.Viewer
	sshUser         string
	contact         string
	authMethod      string
	loginTime       time.Time
	currentBoard    string
	allBoards       []bbs.BoardCard
	allBoardsLoaded bool
	memClips        [8]string
}

// Run executes the complete lifecycle of one Term connection from welcome/auth
// through TOPMENU to graceful goodbye.
func Run(ctx context.Context, cfg config.Config, v *vault.Vault, term *termio.Terminal, auth sshgate.AuthContext) {
	s := &Session{
		ctx:        ctx,
		cfg:        cfg,
		vault:      v,
		term:       term,
		client:     auth.Client,
		viewer:     auth.Viewer,
		sshUser:    auth.SSHUser,
		contact:    auth.Contact,
		authMethod: auth.AuthMethod,
		loginTime:  time.Now(),
	}
	if auth.PreferredEnc != "" {
		term.SetEncoding(auth.PreferredEnc)
	}
	if err := s.ensureAuthenticated(auth); err != nil {
		return
	}
	if !s.cfg.SkipIntro {
		s.showLoginSummary()
		s.showTopTenIntro()
	}
	s.runMainMenu()
}

func (s *Session) ensureAuthenticated(auth sshgate.AuthContext) error {
	// Case 1: SSH password or pubkey already authenticated with a pending 2FA OTP step.
	if s.client != nil && auth.PendingOTP {
		s.term.Clear()
		s.term.Write(welcomeBanner)
		s.term.Write("\n\x1b[1;33m该账号已启用动态口令 (TOTP)，请输入 6 位验证码完成登录。\x1b[m\n\n")
		_ = s.term.Flush()
		if err := s.promptOTP(auth.VaultedPass); err != nil {
			return err
		}
		return s.checkStage()
	}

	// Case 2: SSH password or vaulted session reuse already produced an active Viewer.
	if s.client != nil && s.viewer != nil {
		return s.checkStage()
	}

	// Case 3: Direct TTY, Telnet, or SSH pubkey whose vaulted session expired without a stored password.
	var err error
	if s.client == nil {
		s.client, err = bbs.NewClient(s.cfg.BaseURL, s.cfg.UserAgent, s.cfg.ExtraCookie, s.cfg.ResolveAddr)
		if err != nil {
			s.term.Write("\x1b[1;31m初始化 HTTP 客户端失败: " + err.Error() + "\x1b[m\n")
			_ = s.term.Flush()
			return err
		}
	}

	// Direct local TTY mode: try seamless encrypted-vault session resume first
	// unless -switch-account was requested.
	if s.authMethod == "direct" && s.vault != nil && !s.cfg.SwitchAccount {
		if resumed, prefill := s.tryDirectVaultResume(); resumed {
			return s.checkStage()
		} else if prefill != "" && s.contact == "" {
			s.contact = prefill
		}
	}

	for attempt := 1; attempt <= 3; attempt++ {
		s.term.Clear()
		s.term.Write(welcomeBanner)
		for _, line := range pkuGateArt[:8] {
			s.term.Write("        " + line + "\n")
		}
		encLabel := "UTF-8"
		otherEnc := "GB18030"
		if s.term.Encoding() == codec.EncodingGB18030 {
			encLabel = "GB18030"
			otherEnc = "UTF-8"
		}
		s.term.Write(fmt.Sprintf("\n\x1b[1;32m当前编码: [\x1b[36m%s\x1b[32m]  输入 \x1b[1;33m.\x1b[32m 切换为 %s  ·  上游: \x1b[36m%s\x1b[m\n", encLabel, otherEnc, s.cfg.BaseURL))
		s.term.Write("\x1b[0;37m提示: 支持手机号 / 邮箱 / 旧版用户名 + 站内密码（纯 IAAA 账号请先在网页设置站内密码）\x1b[m\n")
		_ = s.term.Flush()

		rows, _ := s.term.Size()
		promptRow := rows - 5
		if promptRow < 14 {
			promptRow = 14
		}

		initialContact := s.contact
		if initialContact == "" {
			initialContact = s.sshUser
		}
		contact, ok, err := s.term.ReadLine(promptRow, 0, "\x1b[1;33m请输入帐号: \x1b[m", initialContact, 48, false)
		if err != nil || !ok {
			return fmt.Errorf("login cancelled")
		}
		contact = strings.TrimSpace(contact)
		if contact == "." {
			s.term.ToggleEncoding()
			attempt--
			continue
		}
		if contact == "" {
			continue
		}
		if strings.EqualFold(contact, "guest") {
			s.term.Move(promptRow+2, 0)
			s.term.Write("\x1b[1;31m新版未名 BBS 不支持 guest 游客浏览，请使用已认证账号登录。\x1b[m")
			_ = s.term.PressAnyKey("按任意键重新输入...")
			continue
		}

		password, ok, err := s.term.ReadLine(promptRow+1, 0, "\x1b[1;37m请输入密码: \x1b[m", "", 48, true)
		if err != nil || !ok {
			return fmt.Errorf("login cancelled")
		}
		if password == "" {
			continue
		}

		s.term.Move(promptRow+2, 0)
		s.term.Write("\x1b[1;36m正在经由标准 HTTP 登录 bbs.pku.edu.cn...\x1b[m")
		s.term.ClearEOL()
		_ = s.term.Flush()

		next, lerr := s.client.Login(s.ctx, contact, password, "", true)
		if lerr != nil {
			s.term.Move(promptRow+2, 0)
			s.term.Write("\x1b[1;31m登录失败: " + lerr.Error() + "\x1b[m")
			s.term.ClearEOL()
			_ = s.term.PressAnyKey("按任意键重试...")
			continue
		}

		s.contact = contact
		if s.sshUser == "" {
			s.sshUser = contact
		}
		if next.Next == "otp" {
			s.term.Move(promptRow+2, 0)
			s.term.Write("\x1b[1;33m请输入 6 位动态口令 (TOTP):\x1b[m")
			s.term.ClearEOL()
			_ = s.term.Flush()
			storePass := ""
			if s.cfg.StorePasswords {
				storePass = password
			}
			if err := s.promptOTP(storePass); err != nil {
				continue
			}
			return s.checkStage()
		}

		viewer, serr := s.client.Session(s.ctx)
		if serr != nil || viewer == nil {
			s.term.Move(promptRow+2, 0)
			s.term.Write("\x1b[1;31m无法获取登录会话状态。\x1b[m")
			_ = s.term.PressAnyKey("按任意键重试...")
			continue
		}
		s.viewer = viewer
		storePass := ""
		if s.cfg.StorePasswords {
			storePass = password
		}
		s.persistSession(storePass)
		return s.checkStage()
	}

	s.term.Clear()
	s.term.Write("\n\x1b[1;31m连续登录失败，连接关闭。\x1b[m\n")
	_ = s.term.Flush()
	return fmt.Errorf("too many login attempts")
}

func (s *Session) tryDirectVaultResume() (resumed bool, prefillContact string) {
	var candidates []vault.Account
	if acctName := strings.TrimSpace(s.cfg.Account); acctName != "" {
		if a, err := s.vault.GetAccount(acctName); err == nil && a != nil {
			candidates = append(candidates, *a)
		} else {
			prefillContact = acctName
		}
	} else if accts, err := s.vault.ListAccounts(); err == nil {
		candidates = accts
	}

	now := time.Now()
	for _, a := range candidates {
		if prefillContact == "" {
			if a.Contact != "" {
				prefillContact = a.Contact
			} else {
				prefillContact = a.SSHUser
			}
		}
		if a.SessionToken == "" {
			continue
		}
		if a.SessionExpiresAt != nil && now.After(*a.SessionExpiresAt) {
			continue
		}
		probe, err := bbs.NewClient(s.cfg.BaseURL, s.cfg.UserAgent, s.cfg.ExtraCookie, s.cfg.ResolveAddr)
		if err != nil {
			continue
		}
		probe.SetSessionCookie(a.SessionCookieName, a.SessionToken)
		viewer, err := probe.Session(s.ctx)
		if err != nil || viewer == nil || viewer.Stage != "bbs" {
			continue
		}
		s.client = probe
		s.viewer = viewer
		s.sshUser = a.SSHUser
		if a.Contact != "" {
			s.contact = a.Contact
		} else {
			s.contact = a.SSHUser
		}
		s.authMethod = "direct-vault"
		if a.Encoding != "" {
			s.term.SetEncoding(a.Encoding)
		}
		s.persistSession("")
		return true, prefillContact
	}
	return false, prefillContact
}

func (s *Session) promptOTP(passwordToStore string) error {
	rows, _ := s.term.Size()
	row := rows - 3
	if row < 10 {
		row = 10
	}
	for attempt := 1; attempt <= 3; attempt++ {
		code, ok, err := s.term.ReadLine(row, 0, "\x1b[1;33mTwo-step Verification Code (6位数字): \x1b[m", "", 10, true)
		if err != nil || !ok {
			return fmt.Errorf("otp cancelled")
		}
		code = strings.TrimSpace(code)
		if _, err := s.client.VerifyOTP(s.ctx, code); err != nil {
			s.term.Move(row+1, 0)
			s.term.Write("\x1b[1;31m动态口令错误: " + err.Error() + "\x1b[m")
			s.term.ClearEOL()
			_ = s.term.Flush()
			continue
		}
		viewer, err := s.client.Session(s.ctx)
		if err != nil || viewer == nil {
			return fmt.Errorf("failed to load session after otp")
		}
		s.viewer = viewer
		s.persistSession(passwordToStore)
		return nil
	}
	return fmt.Errorf("otp failed")
}

func (s *Session) checkStage() error {
	if s.viewer == nil {
		return fmt.Errorf("missing viewer")
	}
	if s.viewer.Stage != "bbs" {
		s.term.Clear()
		s.term.Write(welcomeBanner)
		s.term.Write(fmt.Sprintf("\n\x1b[1;31m当前账号处于引导/受限阶段 (%s)，请先在网页端完成实名/须知/账号确认后再使用 Term 网关。\x1b[m\n", s.viewer.Stage))
		_ = s.term.PressAnyKey("按任意键退出...")
		return fmt.Errorf("account stage %s not ready", s.viewer.Stage)
	}
	return nil
}

func (s *Session) persistSession(passwordToStore string) {
	if s.vault == nil || s.sshUser == "" || s.viewer == nil {
		return
	}
	cName, cTok, cExp := s.client.SessionCookie()
	uid := 0
	if s.viewer.UID != nil {
		uid = *s.viewer.UID
	}
	_ = s.vault.SaveSession(s.sshUser, s.contact, uid, s.viewer.Nickname, cName, cTok, cExp, s.term.Encoding())
	if passwordToStore != "" {
		_ = s.vault.SetStoredPassword(s.sshUser, s.contact, passwordToStore)
	}
}

func (s *Session) showLoginSummary() {
	s.term.Clear()
	for i, line := range classicWelcomeGateArt {
		s.term.Move(i, 0)
		s.term.WriteRaw(line)
	}
	uid := 0
	if s.viewer.UID != nil {
		uid = *s.viewer.UID
	}
	s.term.Move(14, 0)
	s.term.WriteRaw("\x1b[1;35m欢迎光临\x1b[1;40;33m【 北大未名站 】\x1b[m  \x1b[0;36mBDWM TimeGate · 标准 HTTP 怀旧网关\x1b[m")

	s.term.Move(16, 0)
	s.term.WriteRaw(fmt.Sprintf("\x1b[1;36m☆ 欢迎回到北大未名站，\x1b[1;33m%s\x1b[1;36m (UID: %d, Lv.%d, 文章数: %d)\x1b[m",
		s.viewer.Nickname, uid, s.viewer.Level, s.viewer.PostCount))

	var authDesc string
	switch s.authMethod {
	case "direct-vault":
		authDesc = "本地终端直连（复用加密 Vault 会话）"
	case "direct":
		authDesc = "本地终端直连"
	case "publickey":
		authDesc = "SSH 公钥认证（复用加密 Vault 会话）"
	case "password":
		authDesc = "SSH 密码认证"
	case "telnet":
		authDesc = "本地 Telnet 登录"
	}
	row := 17
	if authDesc != "" {
		s.term.Move(row, 0)
		s.term.WriteRaw(fmt.Sprintf("\x1b[1;32m☆ 接入方式: \x1b[37m%s\x1b[32m  编码: \x1b[36m%s\x1b[m", authDesc, strings.ToUpper(s.term.Encoding())))
		row++
	}
	if s.viewer.Unread > 0 {
		s.term.Move(row, 0)
		s.term.WriteRaw(fmt.Sprintf("\x1b[1;33m☆ 您有 \x1b[1;31m%d\x1b[1;33m 条未读站内通知，可在主选单按 M 查看。\x1b[m", s.viewer.Unread))
		row++
	}
	if logins, err := s.client.LoginEvents(s.ctx, "login"); err == nil && len(logins) > 0 {
		idx := 0
		if len(logins) >= 2 {
			idx = 1
		}
		s.term.Move(row, 0)
		s.term.WriteRaw(fmt.Sprintf("\x1b[1;36m☆ 上次连线时间为 \x1b[33m%s\x1b[36m  来自 \x1b[33m%s\x1b[m",
			formatTimeShort(logins[idx].At), logins[idx].IP))
		row++
	}
	if errs, err := s.client.LoginEvents(s.ctx, "passerr"); err == nil && len(errs) > 0 && row < 22 {
		s.term.Move(row, 0)
		s.term.WriteRaw(fmt.Sprintf("\x1b[1;31m☆ 注意: 最近有 %d 条密码错误记录，可在 I 个人工具箱查看。\x1b[m", len(errs)))
	}

	_ = s.term.PressAnyKey("欢迎 " + s.viewer.Nickname + " 上站！按任意键继续...")
}

// showTopTenIntro renders the classic "-----===== 本日十大热门话题 =====-----"
// login intro screen populated live from the new BBS API.
func (s *Session) showTopTenIntro() {
	var topics []bbs.HotTopic
	if hot, err := s.client.HotTopics(s.ctx); err == nil && len(hot.Topics) > 0 {
		topics = hot.Topics
	} else if home, err := s.client.Home(s.ctx); err == nil && len(home.TopTen) > 0 {
		for _, t := range home.TopTen {
			topics = append(topics, bbs.HotTopic{HomeTopic: t})
		}
	}
	if len(topics) == 0 {
		return
	}
	if len(topics) > 10 {
		topics = topics[:10]
	}

	_, cols := s.term.Size()
	s.term.Clear()
	s.term.Move(0, 0)
	s.term.WriteRaw("\x1b[1;33m" + codec.Center("-----===== 本日十大热门话题 =====-----", cols) + "\x1b[m")

	for i, t := range topics {
		r := 2 + i*2
		if r+1 >= 23 {
			break
		}
		boardLabel := t.BoardName
		if t.BoardSlug != "" {
			boardLabel = t.BoardName + "(" + t.BoardSlug + ")"
		}
		author := t.Author.Nickname
		if author == "" {
			author = "-"
		}
		line1 := fmt.Sprintf(" \x1b[1;37m第\x1b[1;31m%2d\x1b[1;37m名\x1b[m  信区: \x1b[1;36m%s\x1b[m  作者: \x1b[1;32m%s\x1b[m",
			i+1, codec.PadRight(boardLabel, 24), codec.TruncateWidth(author, 16))
		if t.CreatedAt != "" {
			line1 += "  \x1b[0;37m[" + formatTimeShort(t.CreatedAt) + "]\x1b[m"
		}
		line2 := fmt.Sprintf("        标  题: \x1b[1;33m%s\x1b[m", t.Title)
		s.term.Move(r, 0)
		s.term.WriteRaw(codec.TruncateWidth(line1, cols))
		s.term.Move(r+1, 0)
		s.term.WriteRaw(codec.TruncateWidth(line2, cols))
	}

	s.term.DrawTailline("  按 1-9/0 直接阅读对应十大话题，或按其他任意键进入主选单...  ")
	if err := s.term.Flush(); err != nil {
		return
	}
	k, err := s.term.ReadKey()
	if err != nil {
		return
	}
	if k.Type == termio.KeyRune {
		idx := -1
		if k.Rune >= '1' && k.Rune <= '9' {
			idx = int(k.Rune - '1')
		} else if k.Rune == '0' {
			idx = 9
		}
		if idx >= 0 && idx < len(topics) {
			s.readTopic(topics[idx].TopicID, 0)
		}
	}
}

func (s *Session) refreshViewer() {
	if v, err := s.client.Session(s.ctx); err == nil && v != nil {
		s.viewer = v
	}
}

func (s *Session) drawStatusTail() {
	stay := time.Since(s.loginTime)
	hours := int(stay.Hours())
	mins := int(stay.Minutes()) % 60
	enc := "UTF8"
	if s.term.Encoding() == codec.EncodingGB18030 {
		enc = "GB"
	}
	nowStr := time.Now().Format("Mon Jan 02 15:04")
	nick := ""
	if s.viewer != nil {
		nick = s.viewer.Nickname
	}
	tail := fmt.Sprintf("[\x1b[36m%s\x1b[33m][编码:\x1b[36m%s\x1b[33m] 帐号[\x1b[36m%s\x1b[33m] 停留[\x1b[36m%02d:%02d\x1b[33m]",
		nowStr, enc, codec.TruncateWidth(nick, 16), hours, mins)
	s.term.DrawTailline(tail)
}

func (s *Session) headlineMiddle() string {
	if s.viewer != nil && s.viewer.Unread > 0 {
		return fmt.Sprintf("[您有 %d 条新通知，按 M 查看]", s.viewer.Unread)
	}
	return "北大未名站"
}

func (s *Session) headlineRight() string {
	if s.currentBoard != "" {
		return "讨论区 [" + s.currentBoard + "]"
	}
	return "BDWM TimeGate"
}

func formatTimeShort(iso string) string {
	if iso == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, iso); err == nil {
			return t.Local().Format("01-02 15:04")
		}
	}
	if len(iso) >= 16 {
		return iso[5:16]
	}
	return iso
}

func formatDateMonthDay(iso string) string {
	if iso == "" {
		return "      "
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, iso); err == nil {
			return t.Local().Format("Jan 02")
		}
	}
	return "      "
}
