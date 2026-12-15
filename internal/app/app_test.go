package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/codec"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/sshgate"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
)

func TestFullTermEndToEndFlow(t *testing.T) {
	uid := 101
	online := 12
	var mu sync.Mutex
	var createdReplies []bbs.SubmissionRequest

	testNonce := strings.Repeat("01", 24)
	testSess := strings.Repeat("cc", 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth/flow":
			http.SetCookie(w, &http.Cookie{Name: "bbs_login_request", Value: testNonce, Path: "/"})
			_ = json.NewEncoder(w).Encode(bbs.AuthFlow{Token: testNonce})
		case r.URL.Path == "/api/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "bbs_session", Value: testSess, Path: "/"})
			_ = json.NewEncoder(w).Encode(bbs.AuthNext{Next: "session"})
		case r.URL.Path == "/api/session":
			_ = json.NewEncoder(w).Encode(bbs.Viewer{
				CSRF: "csrf_e2e", Stage: "bbs", UID: &uid, Nickname: "未名老友", Level: 5, PostCount: 42, Unread: 1,
			})
		case r.URL.Path == "/api/my/logins":
			_ = json.NewEncoder(w).Encode([]bbs.LoginEvent{{IP: "162.105.1.1", At: time.Now().Format(time.RFC3339)}})
		case r.URL.Path == "/api/home":
			_ = json.NewEncoder(w).Encode(bbs.HomeView{
				TopTen: []bbs.HomeTopic{{TopicID: 500, Title: "未名湖第一场雪", BoardSlug: "Triangle", BoardName: "三角地"}},
			})
		case r.URL.Path == "/api/home/hot-topics":
			_ = json.NewEncoder(w).Encode(bbs.HotTopicsView{
				Topics: []bbs.HotTopic{{
					HomeTopic: bbs.HomeTopic{TopicID: 500, Title: "未名湖第一场雪", BoardSlug: "Triangle", BoardName: "三角地"},
					Author:    bbs.AuthorView{Kind: "member", UID: &uid, Nickname: "湖畔行人"},
				}},
			})
		case r.URL.Path == "/api/boards":
			_ = json.NewEncoder(w).Encode(bbs.BoardDirectory{
				Groups: []bbs.BoardGroup{{
					Name: "默认",
					Boards: []bbs.BoardCard{
						{BoardRef: bbs.BoardRef{ID: 8, Slug: "Triangle", Name: "三角地", EngName: "Triangle"}},
						{BoardRef: bbs.BoardRef{ID: 9, Slug: "Travel", Name: "千里之行", EngName: "Travel"}},
					},
				}},
			})
		case r.URL.Path == "/api/my/favorites":
			_ = json.NewEncoder(w).Encode([]bbs.BoardCard{{
				BoardRef:  bbs.BoardRef{ID: 8, Slug: "Triangle", Name: "三角地", EngName: "Triangle"},
				PostCount: 1234, Unread: true,
			}})
		case r.URL.Path == "/api/boards/Triangle":
			bp := bbs.BoardPage{
				Board: bbs.BoardHead{
					BoardCard: bbs.BoardCard{
						BoardRef: bbs.BoardRef{ID: 8, Slug: "Triangle", Name: "三角地", EngName: "Triangle"},
					},
					Online: &online,
				},
				Mode:   "topic",
				Paging: bbs.Paging{Page: 1, Pages: 1, Total: 1, Size: 20},
				Items: []bbs.BoardListItem{{
					TopicID: 500, PostID: 5001, Seq: 1, Title: "未名湖第一场雪",
					Author:    bbs.AuthorView{Kind: "member", UID: &uid, Nickname: "湖畔行人"},
					CreatedAt: time.Now().Format(time.RFC3339), Unread: true, ReplyCount: 2,
				}},
			}
			bp.Access.Post = true
			_ = json.NewEncoder(w).Encode(bp)
		case r.URL.Path == "/api/topics/500":
			tv := bbs.TopicView{
				Topic:  bbs.TopicInfo{ID: 500, RootPostID: 5001, Title: "未名湖第一场雪", BoardSlug: "Triangle"},
				Board:  bbs.ThreadBoard{BoardRef: bbs.BoardRef{ID: 8, Slug: "Triangle", Name: "三角地"}},
				Paging: bbs.Paging{Page: 1, Pages: 1, Total: 1, Size: 20},
				Posts: []bbs.PostView{{
					ID: 5001, TopicID: 500, Floor: 1, IsTopic: true, Title: "未名湖第一场雪",
					HTML:      `<p>今天雪真大，<span style="color:#ff0000">真好看</span>！</p>`,
					Author:    bbs.AuthorView{Kind: "member", UID: &uid, Nickname: "湖畔行人", Level: 6},
					CreatedAt: time.Now().Format(time.RFC3339), IPRegion: "北京", CanReply: true,
				}},
			}
			tv.Access.Reply = true
			_ = json.NewEncoder(w).Encode(tv)
		case r.URL.Path == "/api/profile/signatures":
			_ = json.NewEncoder(w).Encode([]bbs.SignatureOption{})
		case r.URL.Path == "/api/topics/500/replies" && r.Method == http.MethodPost:
			var req bbs.SubmissionRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			createdReplies = append(createdReplies, req)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(bbs.SubmissionResult{TopicID: 500, PostID: 5002, Location: "/topics/500"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	v, err := vault.Create(filepath.Join(dir, "vault.db"), []byte("e2e-pass"))
	if err != nil {
		t.Fatalf("vault.Create: %v", err)
	}
	defer v.Close()

	cfg := config.Default()
	cfg.BaseURL = srv.URL
	cfg.DataDir = dir

	client, err := bbs.NewClient(srv.URL, "e2e", "")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.Login(context.Background(), "alice", "pw", "", true); err != nil {
		t.Fatalf("Login: %v", err)
	}
	viewer, err := client.Session(context.Background())
	if err != nil || viewer == nil {
		t.Fatalf("Session: %v", err)
	}

	cServer, cClient := net.Pipe()
	term := termio.NewTerminal(cServer, "utf-8")

	var outBuf bytes.Buffer
	var outMu sync.Mutex
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		tmp := make([]byte, 4096)
		for {
			n, err := cClient.Read(tmp)
			if n > 0 {
				outMu.Lock()
				outBuf.Write(tmp[:n])
				outMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	sessionDone := make(chan struct{})
	go func() {
		defer close(sessionDone)
		defer cServer.Close()
		Run(context.Background(), cfg, v, term, sshgate.AuthContext{
			SSHUser:      "alice",
			Contact:      "alice",
			AuthMethod:   "password",
			Client:       client,
			Viewer:       viewer,
			PreferredEnc: "utf-8",
		})
	}()

	send := func(s string) {
		_, _ = cClient.Write([]byte(s))
		time.Sleep(60 * time.Millisecond)
	}
	waitFor := func(substr string) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			outMu.Lock()
			s := codec.StripANSI(outBuf.String())
			outMu.Unlock()
			if strings.Contains(s, substr) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		outMu.Lock()
		got := outBuf.String()
		outMu.Unlock()
		t.Fatalf("timed out waiting for %q; buffer tail len=%d", substr, len(got))
	}

	// 1. Pass classic PKU gate welcome -> classic Top-10 intro -> main menu.
	waitFor("欢迎光临")
	waitFor("欢迎回到北大未名站")
	send(" ")
	waitFor("本日十大热门话题")
	send(" ")
	waitFor("★ 主选单 ★")

	// 2. Test S live Space-autocomplete board selection (Tr + Space -> shows list, i + Space -> completes Triangle, Enter -> opens board).
	send("S")
	send("\r")
	waitFor("[选择讨论区]")
	send("Tr ")
	waitFor("列表")
	send("i ")
	send("\r")
	waitFor("[三角地 (Triangle)]")
	send("\r")
	waitFor("未名湖第一场雪")

	// 3. Reply (R) -> accept default title (Enter) -> default quote mode (Enter) -> type body -> Ctrl-U select -> Ctrl-C copy -> Ctrl-V paste -> Ctrl-W -> S -> press any key.
	send("R")
	waitFor("回复 #1楼")
	send("\r")
	waitFor("引文模式")
	send("\r")
	waitFor("[按Ctrl-Q求救]")
	send("赞美未名湖！")
	// Test Ctrl-U block select backward, Ctrl-C copy, Ctrl-E end, Ctrl-V paste!
	send("\x15") // Ctrl-U mark
	send("\x1b[D\x1b[D\x1b[D")
	send("\x03") // Ctrl-C copy
	send("\x05") // Ctrl-E end
	send("\x16") // Ctrl-V paste
	send("\x17") // Ctrl-W
	waitFor("(S)发表文章")
	send("S\r")
	waitFor("回复成功")
	send(" ")

	// 4. Exit topic -> exit board -> Goodbye (G + Enter + 3 + Enter).
	send("q")
	waitFor("[三角地 (Triangle)]")
	send("q")
	waitFor("★ 主选单 ★")
	send("G")
	send("\r")
	waitFor("您真的要离开北大未名站吗")
	send("3\r")

	select {
	case <-sessionDone:
	case <-time.After(3 * time.Second):
		t.Fatal("session did not exit cleanly after goodbye")
	}
	_ = cClient.Close()
	<-readDone

	mu.Lock()
	defer mu.Unlock()
	if len(createdReplies) != 1 || !strings.Contains(createdReplies[0].HTML, "赞美未名湖！") {
		t.Fatalf("expected 1 submitted reply containing text, got %+v", createdReplies)
	}
}

func TestEditorBufferBlockCopyCutPasteAndSearch(t *testing.T) {
	ed := newEditorBuffer("hello world\nsecond line\nthird line")
	// Select "hello" using Ctrl-U style mark + move right 5 times, copy, move to end of line 1, paste.
	ed.toggleSelect()
	ed.pos = 5
	if !ed.copySelection() {
		t.Fatal("expected copySelection to succeed")
	}
	ed.moveLineEnd()
	ed.insertRunes([]rune(" "))
	ed.paste()
	if !strings.HasPrefix(ed.text(), "hello world hello\n") {
		t.Fatalf("after copy+paste got %q", ed.text())
	}

	// Select "second " on line 2 and cut it.
	ed.moveToLineCol(1, 0)
	ed.toggleSelect()
	ed.moveToLineCol(1, 7)
	if !ed.cutSelection() {
		t.Fatal("expected cutSelection to succeed")
	}
	if !strings.Contains(ed.text(), "\nline\nthird line") {
		t.Fatalf("after cut got %q", ed.text())
	}

	// Search forward and backward.
	ed.pos = 0
	if !ed.findNext("third", false) {
		t.Fatal("expected forward search to find 'third'")
	}
	r, c := ed.lineCol()
	if r != 2 || c != 0 {
		t.Fatalf("expected cursor at (2,0), got (%d,%d)", r, c)
	}
	if !ed.findNext("world", true) {
		t.Fatal("expected backward search to find 'world'")
	}

	// Overwrite mode.
	ed.insertMode = false
	ed.pos = 0
	ed.typeRune('H')
	if !strings.HasPrefix(ed.text(), "Hello") {
		t.Fatalf("overwrite mode failed: %q", ed.text())
	}
}

func TestBoardAutocompleteHelpers(t *testing.T) {
	boards := []bbs.BoardCard{
		{BoardRef: bbs.BoardRef{Slug: "Triangle", Name: "三角地"}},
		{BoardRef: bbs.BoardRef{Slug: "Travel", Name: "千里之行"}},
		{BoardRef: bbs.BoardRef{Slug: "Linux", Name: "Linux"}},
	}
	m := filterBoardsForAutocomplete(boards, "tr")
	if len(m) != 2 {
		t.Fatalf("expected 2 matches for 'tr', got %d", len(m))
	}
	if lcp := commonSlugPrefix(m); lcp != "Tr" {
		t.Fatalf("commonSlugPrefix = %q, want 'Tr'", lcp)
	}
	m2 := filterBoardsForAutocomplete(boards, "三角")
	if len(m2) != 1 || m2[0].Slug != "Triangle" {
		t.Fatalf("Chinese substring match failed: %+v", m2)
	}
}

func TestDirectModeVaultAutoResume(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/session", func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie("__Host-bbs_session")
		if err != nil || ck.Value == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"uid":       7,
			"nickname":  "DirectUser",
			"stage":     "bbs",
			"level":     3,
			"postCount": 5,
			"unread":    0,
		})
	})
	mux.HandleFunc("/api/hot/topics", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"topics": []any{}})
	})
	mux.HandleFunc("/api/home", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"topTen": []any{}})
	})
	mux.HandleFunc("/api/me/login-events", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	v, err := vault.Create(filepath.Join(tmp, "vault.db"), []byte("direct-test-vault"))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	exp := time.Now().Add(24 * time.Hour)
	if err := v.SaveSession("directuser", "directuser", 7, "DirectUser", "__Host-bbs_session", strings.Repeat("b", 32), &exp, "utf-8"); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.BaseURL = srv.URL

	cServer, cClient := net.Pipe()
	term := termio.NewTerminal(cServer, "utf-8")

	var outBuf bytes.Buffer
	var outMu sync.Mutex
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := cClient.Read(buf)
			if n > 0 {
				outMu.Lock()
				outBuf.Write(buf[:n])
				outMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cServer.Close()
		Run(context.Background(), cfg, v, term, sshgate.AuthContext{
			AuthMethod:   "direct",
			PreferredEnc: "utf-8",
		})
	}()

	waitFor := func(substr string) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			outMu.Lock()
			s := codec.StripANSI(outBuf.String())
			outMu.Unlock()
			if strings.Contains(s, substr) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %q", substr)
	}

	// Should auto-resume directly into welcome screen without password prompt!
	waitFor("欢迎回到北大未名站")
	waitFor("DirectUser")
	outMu.Lock()
	if strings.Contains(codec.StripANSI(outBuf.String()), "请输入帐号") {
		outMu.Unlock()
		t.Fatal("expected direct auto-resume to skip account login prompt")
	}
	outMu.Unlock()
	_, _ = cClient.Write([]byte(" "))
	waitFor("★ 主选单 ★")
	_, _ = cClient.Write([]byte("G\r"))
	waitFor("您真的要离开北大未名站吗")
	_, _ = cClient.Write([]byte("3\r"))

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("direct session did not exit cleanly")
	}
	_ = cClient.Close()
	<-readDone
}

func TestSearchScopePreservationErrorsAndCorpus(t *testing.T) {
	var (
		mu   sync.Mutex
		reqs []string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/boards", func(w http.ResponseWriter, r *http.Request) {
		sec := r.URL.Query().Get("section")
		if sec == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sections": []map[string]any{{"id": 1, "slug": "s1", "name": "分区"}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"groups": []map[string]any{{
				"name": "G1",
				"boards": []map[string]any{{
					"id": 1, "slug": "Travel", "name": "旅游出行",
				}},
			}},
		})
	})
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		reqs = append(reqs, q.Get("type")+"|"+q.Get("q")+"|"+q.Get("board")+"|"+q.Get("corpus"))
		mu.Unlock()
		if (q.Get("type") == "posts" || q.Get("type") == "highlights") && len([]rune(q.Get("q"))) < 2 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "请至少输入 2 个字"})
			return
		}
		if q.Get("type") == "highlights" && q.Get("board") == "" && q.Get("corpus") == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "精华区内容请在版面或个人文集内搜索"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"page": 1, "pages": 1, "total": 1, "searched": true,
			"posts":      []map[string]any{{"topicId": 1, "boardName": "旅游出行", "title": "帖子结果", "author": map[string]any{"nickname": "u"}}},
			"boards":     []map[string]any{{"id": 1, "slug": "Travel", "name": "旅游出行", "postCount": 10}},
			"highlights": []map[string]any{{"id": 9, "kind": "document", "title": "精华结果"}},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client, err := bbs.NewClient(srv.URL, "test", "")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Global search: 1-char query gets 400 (stays on search screen), switch to 2 (boards) succeeds,
	//    then press / to enter 2-char query, switch to 3 (highlights, picks Travel), switch back to 1 (posts) -> MUST have empty board!
	cServer, cClient := net.Pipe()
	term := termio.NewTerminal(cServer, "utf-8")
	var outBuf bytes.Buffer
	var outMu sync.Mutex
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := cClient.Read(buf)
			if n > 0 {
				outMu.Lock()
				outBuf.Write(buf[:n])
				outMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	s := &Session{
		ctx:       context.Background(),
		cfg:       config.Default(),
		term:      term,
		client:    client,
		viewer:    &bbs.Viewer{Nickname: "tester", Stage: "bbs"},
		loginTime: time.Now(),
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.runSearch("")
		s.runSearchScope("", 42, "highlights")
		_ = cServer.Close()
	}()

	waitFor := func(substr string) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			outMu.Lock()
			txt := codec.StripANSI(outBuf.String())
			outMu.Unlock()
			if strings.Contains(txt, substr) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %q", substr)
	}
	send := func(b string) {
		_, _ = cClient.Write([]byte(b))
		time.Sleep(40 * time.Millisecond)
	}

	waitFor("全站搜索关键字")
	send("北\r")
	waitFor("请至少输入 2 个字")
	send("2")
	waitFor("旅游出行")
	send("/")
	send("大\r") // initial was "北", appending "大" -> "北大"
	waitFor("[搜索: 北大 (版面)]")
	send("3")
	waitFor("[选择讨论区]")
	send("Travel\r")
	waitFor("精华结果")
	send("1")
	waitFor("帖子结果")
	send("q")

	// 2. Corpus search directly sends corpus=42.
	waitFor("个人文集搜索关键字")
	send("文集\r")
	waitFor("[搜索: 文集 (文集)]")
	send("q")

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("search test did not exit")
	}
	_ = cClient.Close()
	<-readDone

	mu.Lock()
	defer mu.Unlock()
	want := []string{
		"posts|北||",
		"boards|北||",
		"boards|北大||",
		"highlights|北大|Travel|",
		"posts|北大||",
		"highlights|文集||42",
	}
	if len(reqs) != len(want) {
		t.Fatalf("search requests = %v, want %v", reqs, want)
	}
	for i := range want {
		if reqs[i] != want[i] {
			t.Errorf("req[%d] = %q, want %q", i, reqs[i], want[i])
		}
	}
}
