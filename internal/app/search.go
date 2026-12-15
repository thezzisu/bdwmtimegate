package app

import (
	"fmt"
	"strings"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
)

func (s *Session) runSearch(boardSlug string) {
	tr, _ := s.term.Size()
	prompt := "\x1b[1;33m全站搜索关键字: \x1b[m"
	if boardSlug != "" {
		prompt = fmt.Sprintf("\x1b[1;33m版内(%s)搜索关键字: \x1b[m", boardSlug)
	}
	kw, ok, err := s.term.ReadLine(tr-1, 0, prompt, "", 40, false)
	if err != nil || !ok || strings.TrimSpace(kw) == "" {
		return
	}
	kw = strings.TrimSpace(kw)

	searchType := "posts"
	page := 1
	pos := 0

	for {
		res, err := s.client.Search(s.ctx, kw, searchType, boardSlug, "", page)
		if err != nil {
			_ = s.term.PressAnyKey("搜索失败: " + err.Error())
			return
		}

		count := 0
		switch searchType {
		case "posts":
			count = len(res.Posts)
		case "boards":
			count = len(res.Boards)
		case "highlights":
			count = len(res.Highlights)
		case "users":
			count = len(res.Users)
		}
		if pos >= count && count > 0 {
			pos = count - 1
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
			if count > 0 {
				offset = (pos / pageSize) * pageSize
			}

			s.term.Clear()
			s.term.DrawHeadline(fmt.Sprintf("[搜索: %s (%s)]", kw, searchType), s.headlineMiddle(), fmt.Sprintf("%d/%d页", res.Page, res.Pages))
			s.term.Move(1, 0)
			s.term.WriteRaw("  返回[\x1b[1;32m←,q\x1b[m] 打开[\x1b[1;32mEnter\x1b[m] 切换类型[\x1b[1;32m1\x1b[m帖子 \x1b[1;32m2\x1b[m版面 \x1b[1;32m3\x1b[m精华 \x1b[1;32m4\x1b[m用户] 翻页[\x1b[1;32mP,N\x1b[m]")
			s.term.Move(2, 0)
			s.term.WriteRaw("\x1b[1;44;37m" + codec.PadRight("  编号  结果列表", tc) + "\x1b[m")

			if count == 0 {
				s.term.Move(4, 4)
				s.term.WriteRaw("\x1b[1;33m(没有匹配的搜索结果)\x1b[m")
			} else {
				for i := 0; i < pageSize && offset+i < count; i++ {
					idx := offset + i
					cursor := " "
					if idx == pos {
						cursor = "\x1b[1;33m>\x1b[m"
					}
					var line string
					switch searchType {
					case "posts":
						p := res.Posts[idx]
						line = fmt.Sprintf("%s %3d  \x1b[1;36m[%s]\x1b[m %-12s %s",
							cursor, idx+1, codec.PadRight(p.BoardName, 12), codec.PadRight(p.Author.Nickname, 12), p.Title)
					case "boards":
						b := res.Boards[idx]
						line = fmt.Sprintf("%s %3d  %-16s %s (%d帖)", cursor, idx+1, codec.PadRight(b.Slug, 16), b.Name, b.PostCount)
					case "highlights":
						h := res.Highlights[idx]
						line = fmt.Sprintf("%s %3d  [%s] %s", cursor, idx+1, h.Kind, h.Title)
					case "users":
						u := res.Users[idx]
						uid := 0
						if u.Author.UID != nil {
							uid = *u.Author.UID
						}
						line = fmt.Sprintf("%s %3d  UID:%-7d %s (Lv.%d)", cursor, idx+1, uid, u.Author.Nickname, u.Author.Level)
					}
					s.term.Move(3+i, 0)
					s.term.WriteRaw(codec.TruncateWidth(line, tc))
				}
			}
			s.drawStatusTail()
			if count > 0 {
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
				if pos < count-1 {
					pos++
				}
			case termio.KeyLeft, termio.KeyEsc:
				return
			case termio.KeyEnter, termio.KeyRight:
				if count > 0 {
					switch searchType {
					case "posts":
						p := res.Posts[pos]
						startPost := 0
						if len(p.Hits) > 0 {
							startPost = p.Hits[0].PostID
						}
						s.readTopic(p.TopicID, startPost)
					case "boards":
						s.openBoard(res.Boards[pos].Slug)
					case "highlights":
						h := res.Highlights[pos]
						if h.Kind == "document" {
							s.readHighlightDoc(h.ID)
						}
					case "users":
						if res.Users[pos].Author.UID != nil {
							s.showUserProfile(*res.Users[pos].Author.UID)
						}
					}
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
					if pos < count-1 {
						pos++
					}
				case '1':
					searchType, page, pos, reload = "posts", 1, 0, true
				case '2':
					searchType, page, pos, reload = "boards", 1, 0, true
				case '3':
					if boardSlug == "" {
						if s.currentBoard != "" {
							boardSlug = s.currentBoard
						} else if picked, ok := s.pickBoardAutocomplete("搜索精华区讨论区", false); ok && picked != "" {
							boardSlug = picked
						} else {
							break
						}
					}
					searchType, page, pos, reload = "highlights", 1, 0, true
				case '4':
					searchType, page, pos, reload = "users", 1, 0, true
				case 'P':
					if page > 1 {
						page--
						pos = 0
						reload = true
					}
				case 'N':
					if page < res.Pages {
						page++
						pos = 0
						reload = true
					}
				}
			}
		}
	}
}
