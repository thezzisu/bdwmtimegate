package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func (s *Session) openBoard(slug string) {
	mode := "topic" // "topic" or "single"
	filter := ""    // "", "marked", "attachments"
	page := 1
	pos := 0

	for {
		bp, err := s.client.BoardPage(s.ctx, slug, mode, filter, page)
		if err != nil {
			_ = s.term.PressAnyKey("无法打开版面 " + slug + ": " + err.Error())
			return
		}
		s.currentBoard = bp.Board.Slug
		if pos >= len(bp.Items) && len(bp.Items) > 0 {
			pos = len(bp.Items) - 1
		}
		if pos < 0 {
			pos = 0
		}

		reload := false
		for !reload {
			tr, tc := s.term.Size()
			pageSize := tr - 4
			if pageSize < 5 {
				pageSize = 5
			}
			offset := 0
			if len(bp.Items) > 0 {
				offset = (pos / pageSize) * pageSize
			}

			bmList := "诚征版务中"
			if len(bp.Board.Moderators) > 0 {
				var names []string
				for _, m := range bp.Board.Moderators {
					names = append(names, m.Nickname)
					if len(names) >= 2 {
						break
					}
				}
				bmList = strings.Join(names, " ")
			}
			onlineStr := ""
			if bp.Board.Online != nil {
				onlineStr = fmt.Sprintf("在线:%d", *bp.Board.Online)
			}
			modeLabel := "[主题模式]"
			if bp.Mode == "single" {
				modeLabel = "[一般模式]"
			}
			if filter == "marked" {
				modeLabel = "[保留文摘]"
			} else if filter == "attachments" {
				modeLabel = "[附件模式]"
			}

			s.term.Clear()
			s.term.DrawHeadline("版务: "+codec.TruncateWidth(bmList, 20),
				fmt.Sprintf("[%s (%s)]", bp.Board.Name, bp.Board.Slug),
				onlineStr)
			s.term.Move(1, 0)
			s.term.WriteRaw("  离开[\x1b[1;32m←,q\x1b[m] 阅读[\x1b[1;32m→,Enter\x1b[m] 发表[\x1b[1;32m^P\x1b[m] 模式[\x1b[1;32mt,^G\x1b[m] 精华[\x1b[1;32mx\x1b[m] 搜索[\x1b[1;32m/\x1b[m] 清除未读[\x1b[1;32mc\x1b[m] 帮助[\x1b[1;32mh\x1b[m]")
			s.term.Move(2, 0)
			header := fmt.Sprintf("  编号   状 刊 登 者      日 期   标  题%s",
				codec.PadLeft(fmt.Sprintf("%s %d/%d页", modeLabel, bp.Paging.Page, bp.Paging.Pages), tc-39))
			s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight(header, tc) + "\x1b[m")

			if len(bp.Items) == 0 {
				s.term.Move(4, 4)
				s.term.WriteRaw("\x1b[1;33m(本版暂无文章；按 Ctrl-P 发表新文章)\x1b[m")
			} else {
				for i := 0; i < pageSize && offset+i < len(bp.Items); i++ {
					idx := offset + i
					item := bp.Items[idx]
					cursor := " "
					if idx == pos {
						cursor = "\x1b[1;33m>\x1b[m"
					}
					seqCol := fmt.Sprintf("%5d", item.Seq)
					if item.Pinned {
						seqCol = "\x1b[1;31m[置底]\x1b[m"
					}
					flag := articleStatusFlag(item)
					markPrefix := "● "
					if item.Pinned {
						markPrefix = "\x1b[1;31m★\x1b[m "
					} else if item.IsReply {
						markPrefix = "  "
					}
					attachMark := ""
					if item.HasAttachment {
						attachMark = "\x1b[1;36m@\x1b[m"
					}
					if item.NoReply || item.Locked {
						attachMark += "\x1b[1;31m#\x1b[m"
					}
					titleText := item.Title
					if item.Highlighted {
						titleText = "\x1b[1;33m" + titleText + "\x1b[m"
					}
					replySuffix := ""
					if bp.Mode == "topic" && item.ReplyCount > 0 {
						replySuffix = fmt.Sprintf(" \x1b[0;36m(%d)\x1b[m", item.ReplyCount)
					}
					line := fmt.Sprintf("%s%s %s %s %s %s%s%s%s",
						cursor,
						seqCol,
						flag,
						codec.PadRight(item.Author.Nickname, 12),
						formatDateMonthDay(item.CreatedAt),
						attachMark,
						markPrefix,
						titleText,
						replySuffix,
					)
					s.term.Move(3+i, 0)
					s.term.WriteRaw(codec.TruncateWidth(line, tc))
				}
			}

			s.drawStatusTail()
			if len(bp.Items) > 0 {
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
				} else if page > 1 {
					page--
					pos = 999
					reload = true
				}
			case termio.KeyDown:
				if pos < len(bp.Items)-1 {
					pos++
				} else if page < bp.Paging.Pages {
					page++
					pos = 0
					reload = true
				}
			case termio.KeyPgUp:
				if pos-pageSize >= 0 {
					pos -= pageSize
				} else if page > 1 {
					page--
					pos = 0
					reload = true
				} else {
					pos = 0
				}
			case termio.KeyPgDn:
				if pos+pageSize < len(bp.Items) {
					pos += pageSize
				} else if page < bp.Paging.Pages {
					page++
					pos = 0
					reload = true
				} else if len(bp.Items) > 0 {
					pos = len(bp.Items) - 1
				}
			case termio.KeyHome:
				if page != 1 {
					page = 1
					pos = 0
					reload = true
				} else {
					pos = 0
				}
			case termio.KeyEnd:
				if page != bp.Paging.Pages {
					page = bp.Paging.Pages
					pos = 999
					reload = true
				} else if len(bp.Items) > 0 {
					pos = len(bp.Items) - 1
				}
			case termio.KeyLeft, termio.KeyEsc:
				return
			case termio.KeyEnter, termio.KeyRight:
				if len(bp.Items) > 0 {
					item := bp.Items[pos]
					if bp.Mode == "topic" {
						s.readTopic(item.TopicID, 0)
					} else {
						s.readSinglePostStream(item.PostID)
					}
					reload = true
				}
			case termio.KeyCtrl:
				switch k.Rune {
				case 'P':
					if !bp.Access.Post {
						_ = s.term.PressAnyKey("本版当前禁止发帖或您没有发帖权限")
					} else {
						if s.composeNewTopic(bp) {
							page = 1
							pos = 0
							reload = true
						}
					}
				case 'G':
					switch filter {
					case "":
						filter = "marked"
					case "marked":
						filter = "attachments"
					default:
						filter = ""
					}
					page = 1
					pos = 0
					reload = true
				case 'L':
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
					if pos < len(bp.Items)-1 {
						pos++
					}
				case 'P':
					if page > 1 {
						page--
						pos = 0
						reload = true
					}
				case 'N':
					if page < bp.Paging.Pages {
						page++
						pos = 0
						reload = true
					}
				case 'r':
					if len(bp.Items) > 0 {
						item := bp.Items[pos]
						if bp.Mode == "topic" {
							s.readTopic(item.TopicID, 0)
						} else {
							s.readSinglePostStream(item.PostID)
						}
						reload = true
					}
				case 't', 'T':
					filter = ""
					if mode == "topic" {
						mode = "single"
					} else {
						mode = "topic"
					}
					page = 1
					pos = 0
					reload = true
				case 'c', 'C':
					if err := s.client.MarkBoardRead(s.ctx, slug); err != nil {
						_ = s.term.PressAnyKey("标记已读失败: " + err.Error())
					} else {
						reload = true
					}
				case 's':
					s.promptSelectBoard()
					return
				case 'x':
					s.runBoardHighlights(bp.Board.Slug, bp.Board.Name, 0)
				case 'f':
					if res, err := s.client.ToggleFavoriteBoard(s.ctx, slug, "toggle"); err == nil {
						if res.Favorite {
							_ = s.term.PressAnyKey("已收藏本版")
						} else {
							_ = s.term.PressAnyKey("已取消收藏本版")
						}
					}
				case '/':
					s.runSearch(bp.Board.Slug)
				case 'H':
					s.runHotTopics()
				case 'n':
					// Jump to first unread item on the current page.
					for idx := pos + 1; idx < len(bp.Items); idx++ {
						if bp.Items[idx].Unread {
							pos = idx
							break
						}
					}
				case '[':
					// Jump to previous post in same thread on current page.
					if len(bp.Items) > 0 {
						tid := bp.Items[pos].TopicID
						for idx := pos - 1; idx >= 0; idx-- {
							if bp.Items[idx].TopicID == tid {
								pos = idx
								break
							}
						}
					}
				case ']':
					// Jump to next post in same thread on current page.
					if len(bp.Items) > 0 {
						tid := bp.Items[pos].TopicID
						for idx := pos + 1; idx < len(bp.Items); idx++ {
							if bp.Items[idx].TopicID == tid {
								pos = idx
								break
							}
						}
					}
				case '.':
					// Show complete unwrapped title on bottom line.
					if len(bp.Items) > 0 {
						_ = s.term.PressAnyKey("完整标题: " + bp.Items[pos].Title)
					}
				case 'h':
					s.runTextPager("文章列表帮助", helpArticleList)
				default:
					if k.Rune >= '0' && k.Rune <= '9' {
						numStr, ok, _ := s.term.ReadLine(tr-1, 0, "\x1b[1;33m跳至页内第几条 (1-based) 或页码(pN): \x1b[m", string(k.Rune), 10, false)
						if ok {
							numStr = strings.TrimSpace(numStr)
							if strings.HasPrefix(strings.ToLower(numStr), "p") {
								if p, err := strconv.Atoi(numStr[1:]); err == nil && p >= 1 && p <= bp.Paging.Pages {
									page = p
									pos = 0
									reload = true
								}
							} else if n, err := strconv.Atoi(numStr); err == nil && n >= 1 && n <= len(bp.Items) {
								pos = n - 1
							}
						}
					}
				}
			}
		}
	}
}

func articleStatusFlag(item bbs.BoardListItem) string {
	switch {
	case item.Marked && item.Unread:
		return "\x1b[1;32mM\x1b[m"
	case item.Marked:
		return "\x1b[0;32mm\x1b[m"
	case item.Unread:
		return "\x1b[1;33m*\x1b[m"
	default:
		return " "
	}
}
