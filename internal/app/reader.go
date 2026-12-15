package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func formatPostANSI(boardName, boardSlug string, p bbs.PostView) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("\x1b[1;36m发信人:\x1b[m \x1b[1;33m%s\x1b[m (Lv.%d, #%d楼)  \x1b[1;36m信区:\x1b[m %s (%s)\n",
		p.Author.Nickname, p.Author.Level, p.Floor, boardName, boardSlug))
	b.WriteString(fmt.Sprintf("\x1b[1;36m标  题:\x1b[m \x1b[1;37m%s\x1b[m\n", p.Title))
	b.WriteString(fmt.Sprintf("\x1b[1;36m发信站:\x1b[m 北大未名站 (%s)", formatTimeShort(p.CreatedAt)))
	if p.EditedAt != nil && *p.EditedAt != "" {
		b.WriteString(fmt.Sprintf("  [修改于 %s]", formatTimeShort(*p.EditedAt)))
	}
	if p.IPRegion != "" {
		b.WriteString(fmt.Sprintf("  \x1b[0;36m[IP属地: %s]\x1b[m", p.IPRegion))
	}
	b.WriteString("\n\n")

	if p.Withheld && p.Notice != "" {
		b.WriteString("\x1b[1;31m[" + p.Notice + "]\x1b[m\n")
	} else {
		body := codec.HTMLToANSI(p.HTML)
		b.WriteString(body)
		b.WriteString("\n")
		if p.Truncated {
			b.WriteString("\n\x1b[1;33m[正文较长，已截断；篇尾按 f 加载全文]\x1b[m\n")
		}
	}

	if p.Quote != nil {
		b.WriteString("\n")
		if p.Quote.Notice != "" {
			b.WriteString("\x1b[0;36m: [" + p.Quote.Notice + "]\x1b[m\n")
		} else {
			if p.Quote.Author != "" {
				b.WriteString(fmt.Sprintf("\x1b[1;33m【 在 %s 的大作中提到: 】\x1b[m\n", p.Quote.Author))
			}
			for _, ql := range p.Quote.Lines {
				b.WriteString("\x1b[0;36m: " + ql + "\x1b[m\n")
			}
		}
	}

	if strings.TrimSpace(p.Signature) != "" {
		b.WriteString("\n\x1b[0;36m--\x1b[m\n")
		b.WriteString(codec.HTMLToANSI(p.Signature))
		b.WriteString("\n")
	}

	if len(p.Attachments) > 0 {
		b.WriteString(fmt.Sprintf("\n\x1b[1;32m※ 附件 (%d 个):\x1b[m\n", len(p.Attachments)))
		for i, att := range p.Attachments {
			b.WriteString(fmt.Sprintf("  [%d] %s (%d bytes)  %s\n", i+1, att.Filename, att.Size, att.URL))
		}
	}

	b.WriteString("\n\x1b[0;35m※ 来源:·北大未名站 bbs.pku.edu.cn")
	if p.IPRegion != "" {
		b.WriteString("·[属地: " + p.IPRegion + "]")
	}
	b.WriteString("\x1b[m")
	if p.ShowReactions || p.Likes > 0 || p.Dislikes > 0 {
		b.WriteString(fmt.Sprintf("   \x1b[1;32m赞:%d\x1b[m \x1b[1;31m踩:%d\x1b[m", p.Likes, p.Dislikes))
		if p.Reaction != "" {
			b.WriteString(fmt.Sprintf(" (\x1b[1;33m已%s\x1b[m)", map[string]string{"like": "赞", "dislike": "踩"}[p.Reaction]))
		}
	}
	return b.String()
}

// readTopic steps floor-by-floor through a thread with classic two-layer Term reading.
func (s *Session) readTopic(topicID int, startPostID int) {
	page := 1
	onlyPost := 0
	targetPost := startPostID
	floorIdx := 0

	for {
		tv, err := s.client.Topic(s.ctx, topicID, page, targetPost, onlyPost)
		if err != nil {
			_ = s.term.PressAnyKey("加载主题失败: " + err.Error())
			return
		}
		targetPost = 0
		if len(tv.Posts) == 0 {
			_ = s.term.PressAnyKey("该主题下暂无可见帖子")
			return
		}
		if tv.TargetPostID != nil && floorIdx == 0 {
			for i, p := range tv.Posts {
				if p.ID == *tv.TargetPostID {
					floorIdx = i
					break
				}
			}
		}
		if floorIdx >= len(tv.Posts) {
			floorIdx = len(tv.Posts) - 1
		}
		if floorIdx < 0 {
			floorIdx = 0
		}

		reload := false
		for !reload {
			post := tv.Posts[floorIdx]
			text := formatPostANSI(tv.Board.Name, tv.Board.Slug, post)
			modeTag := fmt.Sprintf("[主题 %d/%d页 #%d楼]", tv.Paging.Page, tv.Paging.Pages, post.Floor)
			if onlyPost > 0 {
				modeTag = fmt.Sprintf("[只看TA #%d楼]", post.Floor)
			}

			action := s.runArticleTwoLayer(text, modeTag, post.CanReply && tv.Access.Reply, post.CanEdit, post.CanDelete, post.Truncated)
			switch action {
			case "quit":
				return
			case "next":
				if floorIdx < len(tv.Posts)-1 {
					floorIdx++
				} else if tv.Paging.Page < tv.Paging.Pages {
					page = tv.Paging.Page + 1
					floorIdx = 0
					reload = true
				} else {
					return
				}
			case "prev":
				if floorIdx > 0 {
					floorIdx--
				} else if tv.Paging.Page > 1 {
					page = tv.Paging.Page - 1
					floorIdx = 999
					reload = true
				}
			case "reply":
				if s.composeReply(tv.Topic.ID, tv.Topic.Title, tv.Board, post, tv.Access.Anonymous) {
					page = tv.Paging.Pages
					floorIdx = 999
					reload = true
				}
			case "edit":
				if s.composeEdit(post.ID) {
					reload = true
				}
			case "delete":
				if s.confirmDeletePost(post) {
					reload = true
				}
			case "reprint":
				s.promptReprintPost(post.ID)
			case "like":
				val := "like"
				if post.Reaction == "like" {
					val = "none"
				}
				if res, err := s.client.ReactPost(s.ctx, post.ID, val); err == nil {
					tv.Posts[floorIdx].Likes = res.Likes
					tv.Posts[floorIdx].Dislikes = res.Dislikes
					tv.Posts[floorIdx].Reaction = res.Reaction
				}
			case "dislike":
				val := "dislike"
				if post.Reaction == "dislike" {
					val = "none"
				}
				if res, err := s.client.ReactPost(s.ctx, post.ID, val); err == nil {
					tv.Posts[floorIdx].Likes = res.Likes
					tv.Posts[floorIdx].Dislikes = res.Dislikes
					tv.Posts[floorIdx].Reaction = res.Reaction
				}
			case "only_author":
				if onlyPost == 0 {
					onlyPost = post.ID
				} else {
					onlyPost = 0
				}
				page = 1
				floorIdx = 0
				reload = true
			case "full":
				if sp, err := s.client.SinglePost(s.ctx, post.ID, true); err == nil {
					tv.Posts[floorIdx] = sp.Post
				}
			}
		}
	}
}

// readSinglePostStream reads posts sequentially in single-post board mode using prevPostId/nextPostId.
func (s *Session) readSinglePostStream(postID int) {
	full := false
	for postID > 0 {
		sp, err := s.client.SinglePost(s.ctx, postID, full)
		if err != nil {
			_ = s.term.PressAnyKey("读取文章失败: " + err.Error())
			return
		}
		full = false
		text := formatPostANSI(sp.Board.Name, sp.Board.Slug, sp.Post)
		action := s.runArticleTwoLayer(text, "[单帖连读]", sp.Post.CanReply && sp.Access.Reply, sp.Post.CanEdit, sp.Post.CanDelete, sp.Post.Truncated)
		switch action {
		case "quit":
			return
		case "next":
			if sp.NextPostID != nil && *sp.NextPostID > 0 {
				postID = *sp.NextPostID
			} else {
				return
			}
		case "prev":
			if sp.PrevPostID != nil && *sp.PrevPostID > 0 {
				postID = *sp.PrevPostID
			}
		case "only_author":
			// 'p' switches into thread-only reading for this post's topic!
			s.readTopic(sp.Topic.ID, sp.Post.ID)
			return
		case "reply":
			_ = s.composeReply(sp.Topic.ID, sp.Topic.Title, sp.Board, sp.Post, sp.Access.Anonymous)
		case "edit":
			_ = s.composeEdit(sp.Post.ID)
		case "delete":
			if s.confirmDeletePost(sp.Post) {
				return
			}
		case "reprint":
			s.promptReprintPost(sp.Post.ID)
		case "like":
			val := "like"
			if sp.Post.Reaction == "like" {
				val = "none"
			}
			_, _ = s.client.ReactPost(s.ctx, sp.Post.ID, val)
		case "dislike":
			val := "dislike"
			if sp.Post.Reaction == "dislike" {
				val = "none"
			}
			_, _ = s.client.ReactPost(s.ctx, sp.Post.ID, val)
		case "full":
			full = true
		}
	}
}

// runArticleTwoLayer implements the authentic BDWM MoreJob long-article pager
// followed by the end-of-article prompt layer.
func (s *Session) runArticleTwoLayer(ansiText, modeTag string, canReply, canEdit, canDelete, truncated bool) string {
	_, cols := s.term.Size()
	lines := codec.WrapANSILines(ansiText, cols)
	pos := 0
	searchKw := ""

	for {
		rows, cols := s.term.Size()
		viewRows := rows - 1
		if viewRows < 4 {
			viewRows = 4
		}
		maxPos := len(lines) - viewRows
		if maxPos < 0 {
			maxPos = 0
		}
		if pos > maxPos {
			pos = maxPos
		}
		if pos < 0 {
			pos = 0
		}

		s.term.Clear()
		for i := 0; i < viewRows && pos+i < len(lines); i++ {
			s.term.Move(i, 0)
			s.term.WriteRaw(lines[pos+i])
			s.term.ClearEOL()
		}

		atEnd := pos+viewRows >= len(lines)
		if !atEnd {
			pct := (pos + viewRows) * 100 / len(lines)
			tail := fmt.Sprintf("\x1b[1;44;32m下面还有喔 (%d%%)\x1b[33m │ 结束 ←,q │ 空格/PgDn 翻页 │ / 搜索 │ : 跳行 │ h 帮助", pct)
			s.term.DrawTailline(tail)
		} else {
			var opts []string
			if canReply {
				opts = append(opts, "回复 R")
			}
			opts = append(opts, "结束 Q,←", "上篇 ↑", "下篇 Space,↓", "主题/只看 p")
			if canEdit {
				opts = append(opts, "编辑 E")
			}
			if canDelete {
				opts = append(opts, "删 d")
			}
			opts = append(opts, "转 ^C", "+/-")
			if truncated {
				opts = append(opts, "全文 f")
			}
			tail := fmt.Sprintf("\x1b[1;44;31m%s\x1b[33m %s", modeTag, strings.Join(opts, "│"))
			s.term.DrawTailline(tail)
		}
		if err := s.term.Flush(); err != nil {
			return "quit"
		}

		k, err := s.term.ReadKey()
		if err != nil {
			return "quit"
		}

		if !atEnd {
			// Layer 1: MoreJob pager
			switch k.Type {
			case termio.KeyLeft, termio.KeyEsc:
				return "quit"
			case termio.KeyRight, termio.KeyPgDn:
				pos += viewRows - 1
			case termio.KeyPgUp:
				if pos == 0 {
					return "prev"
				}
				pos -= viewRows - 1
			case termio.KeyDown, termio.KeyEnter:
				pos++
			case termio.KeyUp:
				if pos == 0 {
					return "prev"
				}
				pos--
			case termio.KeyHome:
				pos = 0
			case termio.KeyEnd:
				pos = maxPos
			case termio.KeyRune:
				switch k.Rune {
				case 'q', 'Q':
					return "quit"
				case ' ':
					pos += viewRows - 1
				case 'j':
					pos++
				case 'k':
					if pos > 0 {
						pos--
					}
				case '/':
					kw, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m文内搜索关键字: \x1b[m", searchKw, 32, false)
					if ok && strings.TrimSpace(kw) != "" {
						searchKw = strings.TrimSpace(kw)
						for idx := pos + 1; idx < len(lines); idx++ {
							if strings.Contains(strings.ToLower(codec.StripANSI(lines[idx])), strings.ToLower(searchKw)) {
								pos = idx
								break
							}
						}
					}
				case 'n', 'N':
					if searchKw != "" {
						for idx := pos + 1; idx < len(lines); idx++ {
							if strings.Contains(strings.ToLower(codec.StripANSI(lines[idx])), strings.ToLower(searchKw)) {
								pos = idx
								break
							}
						}
					}
				case ':':
					numStr, ok, _ := s.term.ReadLine(rows-1, 0, fmt.Sprintf("\x1b[1;33m当前行 %d/%d，跳至行号: \x1b[m", pos+1, len(lines)), "", 8, false)
					if ok {
						if n, err := strconv.Atoi(strings.TrimSpace(numStr)); err == nil && n >= 1 && n <= len(lines) {
							pos = n - 1
						}
					}
				case 'h', '?':
					s.runTextPager("阅读帮助", helpReader)
				}
			}
			continue
		}

		// Layer 2: End-of-article prompt
		switch k.Type {
		case termio.KeyLeft, termio.KeyEsc:
			return "quit"
		case termio.KeyRight, termio.KeyDown, termio.KeyEnter:
			return "next"
		case termio.KeyUp:
			if pos > 0 {
				pos--
			} else {
				return "prev"
			}
		case termio.KeyPgUp:
			if pos > 0 {
				pos -= viewRows - 1
			} else {
				return "prev"
			}
		case termio.KeyHome:
			pos = 0
		case termio.KeyCtrl:
			if k.Rune == 'C' {
				return "reprint"
			}
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return "quit"
			case ' ', 'j':
				return "next"
			case 'k':
				if pos > 0 {
					pos--
				} else {
					return "prev"
				}
			case 'R', 'r':
				if canReply {
					return "reply"
				}
			case 'E':
				if canEdit {
					return "edit"
				}
			case 'd':
				if canDelete {
					return "delete"
				}
			case 'p', 'P':
				return "only_author"
			case '+':
				return "like"
			case '-':
				return "dislike"
			case 'f', 'F':
				if truncated {
					return "full"
				}
			case 'h', '?':
				s.runTextPager("阅读帮助", helpReader)
			}
		}
		_ = cols
	}
}

// runTextPager shows plain or ANSI text (such as help or a highlight doc) in a MoreJob pager.
func (s *Session) runTextPager(title, text string) {
	_, cols := s.term.Size()
	lines := codec.WrapANSILines(text, cols)
	pos := 0
	for {
		rows, _ := s.term.Size()
		viewRows := rows - 2
		if viewRows < 4 {
			viewRows = 4
		}
		maxPos := len(lines) - viewRows
		if maxPos < 0 {
			maxPos = 0
		}
		if pos > maxPos {
			pos = maxPos
		}
		if pos < 0 {
			pos = 0
		}

		s.term.Clear()
		s.term.DrawHeadline("["+title+"]", s.headlineMiddle(), s.headlineRight())
		for i := 0; i < viewRows && pos+i < len(lines); i++ {
			s.term.Move(1+i, 0)
			s.term.WriteRaw(lines[pos+i])
			s.term.ClearEOL()
		}
		pct := 100
		if len(lines) > 0 && pos+viewRows < len(lines) {
			pct = (pos + viewRows) * 100 / len(lines)
		}
		s.term.DrawTailline(fmt.Sprintf("\x1b[1;44;32m(%d%%)\x1b[33m │ 返回 ←,q │ 翻页 Space/PgUp/PgDn │ 移动 ↑/↓", pct))
		if err := s.term.Flush(); err != nil {
			return
		}
		k, err := s.term.ReadKey()
		if err != nil {
			return
		}
		switch k.Type {
		case termio.KeyLeft, termio.KeyEsc:
			return
		case termio.KeyDown, termio.KeyEnter:
			if pos < maxPos {
				pos++
			}
		case termio.KeyUp:
			if pos > 0 {
				pos--
			}
		case termio.KeyPgDn, termio.KeyRight:
			if pos+viewRows < len(lines) {
				pos += viewRows - 1
			} else {
				return
			}
		case termio.KeyPgUp:
			pos -= viewRows - 1
		case termio.KeyHome:
			pos = 0
		case termio.KeyEnd:
			pos = maxPos
		case termio.KeyRune:
			switch k.Rune {
			case 'q', 'Q':
				return
			case ' ':
				if pos+viewRows < len(lines) {
					pos += viewRows - 1
				} else {
					return
				}
			case 'j':
				if pos < maxPos {
					pos++
				}
			case 'k':
				if pos > 0 {
					pos--
				}
			}
		}
	}
}

func (s *Session) confirmDeletePost(post bbs.PostView) bool {
	yes, err := s.term.AskYesNo("确定要删除这篇帖子吗", false)
	if err != nil || !yes {
		return false
	}
	whole := false
	if post.IsTopic {
		whole, _ = s.term.AskYesNo("这是主题首帖，是否连同整个主题一起删除", false)
	}
	if err := s.client.DeletePost(s.ctx, post.ID, whole, ""); err != nil {
		_ = s.term.PressAnyKey("删除失败: " + err.Error())
		return false
	}
	_ = s.term.PressAnyKey("删除成功")
	return true
}

func (s *Session) promptReprintPost(postID int) {
	rows, _ := s.term.Size()
	target, ok, _ := s.term.ReadLine(rows-1, 0, "\x1b[1;33m转载到哪个版面 (输入版名): \x1b[m", "", 32, false)
	if !ok || strings.TrimSpace(target) == "" {
		return
	}
	slug := s.resolveBoardSlug(strings.TrimSpace(target))
	if _, err := s.client.ReprintPost(s.ctx, postID, slug); err != nil {
		_ = s.term.PressAnyKey("转载失败: " + err.Error())
		return
	}
	_ = s.term.PressAnyKey("已转载到 " + slug)
}
