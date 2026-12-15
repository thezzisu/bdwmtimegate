package bbs

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client talks to the new PKU BDWM BBS exclusively through its standard HTTP API.
type Client struct {
	baseURL    *url.URL
	origin     string
	userAgent  string
	httpClient *http.Client
	jar        *cookiejar.Jar

	mu               sync.RWMutex
	csrf             string
	loginToken       string
	lastCookieName   string
	lastCookieValue  string
	lastCookieExpiry *time.Time
	extraCookies     []*http.Cookie
}

// NewClient constructs a BBS HTTP client with an isolated cookie jar.
// Optional resolveAddr overrides the dialed TCP address (e.g. "115.27.246.66:443")
// while preserving strict TLS SNI and certificate verification for baseURL's host.
func NewClient(baseURL, userAgent, extraCookie string, resolveAddr ...string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid BBS base URL %q", baseURL)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if len(resolveAddr) > 0 && strings.TrimSpace(resolveAddr[0]) != "" {
		override := strings.TrimSpace(resolveAddr[0])
		dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, override)
		}
	}
	c := &Client{
		baseURL: u,
		origin:  u.Scheme + "://" + u.Host,
		userAgent: func() string {
			if userAgent != "" {
				return userAgent
			}
			return "bdwmtimegate/0.1"
		}(),
		jar: jar,
		httpClient: &http.Client{
			Jar:       jar,
			Transport: transport,
			Timeout:   25 * time.Second,
		},
	}
	if strings.TrimSpace(extraCookie) != "" {
		for _, pair := range strings.Split(extraCookie, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
			if ok && strings.TrimSpace(k) != "" {
				ck := &http.Cookie{
					Name:  strings.TrimSpace(k),
					Value: strings.TrimSpace(v),
					Path:  "/",
				}
				c.extraCookies = append(c.extraCookies, ck)
			}
		}
		if len(c.extraCookies) > 0 {
			c.jar.SetCookies(u, c.extraCookies)
		}
	}
	return c, nil
}

// BaseURL returns the configured BBS origin URL.
func (c *Client) BaseURL() string {
	return c.origin
}

// SetSessionCookie injects a vaulted session cookie into the client's jar.
func (c *Client) SetSessionCookie(name, value string) {
	if name == "" {
		name = "__Host-bbs_session"
	}
	if value == "" {
		return
	}
	c.mu.Lock()
	c.lastCookieName = name
	c.lastCookieValue = value
	c.mu.Unlock()
	c.jar.SetCookies(c.baseURL, []*http.Cookie{{
		Name:   name,
		Value:  value,
		Path:   "/",
		Secure: c.baseURL.Scheme == "https",
	}})
}

// SessionCookie returns the current active BBS session cookie name, value, and expiry.
func (c *Client) SessionCookie() (name, value string, expiresAt *time.Time) {
	c.mu.RLock()
	name = c.lastCookieName
	value = c.lastCookieValue
	if c.lastCookieExpiry != nil {
		t := *c.lastCookieExpiry
		expiresAt = &t
	}
	c.mu.RUnlock()
	if value != "" {
		return name, value, expiresAt
	}
	for _, ck := range c.jar.Cookies(c.baseURL) {
		if strings.Contains(ck.Name, "bbs_session") && ck.Value != "" {
			return ck.Name, ck.Value, expiresAt
		}
	}
	return "", "", nil
}

func (c *Client) captureSessionCookies(resp *http.Response) {
	for _, ck := range resp.Cookies() {
		if strings.Contains(ck.Name, "bbs_session") {
			c.mu.Lock()
			if ck.MaxAge < 0 || ck.Value == "" {
				c.lastCookieValue = ""
				c.lastCookieExpiry = nil
			} else {
				c.lastCookieName = ck.Name
				c.lastCookieValue = ck.Value
				if !ck.Expires.IsZero() {
					t := ck.Expires.UTC()
					c.lastCookieExpiry = &t
				} else if ck.MaxAge > 0 {
					t := time.Now().UTC().Add(time.Duration(ck.MaxAge) * time.Second)
					c.lastCookieExpiry = &t
				}
			}
			c.mu.Unlock()
		}
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any, extraHeaders map[string]string) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Referer", c.origin+"/")
		c.mu.RLock()
		csrf := c.csrf
		c.mu.RUnlock()
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	c.captureSessionCookies(resp)

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errPayload struct {
			StatusMessage string `json:"statusMessage"`
			Message       string `json:"message"`
			Data          struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"data"`
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &errPayload)
		msg := errPayload.Data.Message
		if msg == "" {
			msg = errPayload.Message
		}
		if msg == "" {
			msg = errPayload.StatusMessage
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		code := errPayload.Data.Code
		if code == "" {
			code = errPayload.Code
		}
		return &APIError{Status: resp.StatusCode, Code: code, Message: msg}
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// AuthFlow fetches the pre-login nonce and sets the bbs_login_request cookie.
func (c *Client) AuthFlow(ctx context.Context) (*AuthFlow, error) {
	var flow AuthFlow
	if err := c.doJSON(ctx, http.MethodGet, "/api/auth/flow", nil, &flow, nil); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.loginToken = flow.Token
	c.mu.Unlock()
	return &flow, nil
}

// Login authenticates with contact (phone/email/old username), password, and optional OTP.
func (c *Client) Login(ctx context.Context, contact, password, otp string, remember bool) (*AuthNext, error) {
	c.mu.RLock()
	token := c.loginToken
	c.mu.RUnlock()
	if token == "" {
		flow, err := c.AuthFlow(ctx)
		if err != nil {
			return nil, err
		}
		token = flow.Token
	}
	payload := map[string]any{
		"contact":  contact,
		"password": password,
		"remember": remember,
	}
	if otp != "" {
		payload["otp"] = otp
	}
	var next AuthNext
	err := c.doJSON(ctx, http.MethodPost, "/api/auth/login", payload, &next, map[string]string{
		"X-Login-Request": token,
	})
	if err != nil {
		return nil, err
	}
	return &next, nil
}

// VerifyOTP completes a pending second-factor login.
func (c *Client) VerifyOTP(ctx context.Context, otp string) (*AuthNext, error) {
	c.mu.RLock()
	token := c.loginToken
	c.mu.RUnlock()
	var next AuthNext
	err := c.doJSON(ctx, http.MethodPost, "/api/auth/otp", map[string]string{"otp": otp}, &next, map[string]string{
		"X-Login-Request": token,
	})
	if err != nil {
		return nil, err
	}
	return &next, nil
}

// Session retrieves the current Viewer (and refreshes the CSRF token). Returns (nil, nil) if logged out.
func (c *Client) Session(ctx context.Context) (*Viewer, error) {
	var v Viewer
	if err := c.doJSON(ctx, http.MethodGet, "/api/session", nil, &v, nil); err != nil {
		return nil, err
	}
	if v.CSRF == "" && v.Stage == "" {
		return nil, nil
	}
	c.mu.Lock()
	c.csrf = v.CSRF
	c.mu.Unlock()
	return &v, nil
}

// Logout terminates the current BBS session on the server.
func (c *Client) Logout(ctx context.Context) error {
	err := c.doJSON(ctx, http.MethodPost, "/api/auth/logout", map[string]any{}, nil, nil)
	c.mu.Lock()
	c.csrf = ""
	c.lastCookieValue = ""
	c.lastCookieExpiry = nil
	c.mu.Unlock()
	return err
}

func (c *Client) Home(ctx context.Context) (*HomeView, error) {
	var out HomeView
	if err := c.doJSON(ctx, http.MethodGet, "/api/home", nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) HotTopics(ctx context.Context) (*HotTopicsView, error) {
	var out HotTopicsView
	if err := c.doJSON(ctx, http.MethodGet, "/api/home/hot-topics", nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Boards(ctx context.Context, sectionSlug string) (*BoardDirectory, error) {
	path := "/api/boards"
	if sectionSlug != "" {
		path += "?section=" + url.QueryEscape(sectionSlug)
	}
	var out BoardDirectory
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) FavoriteBoards(ctx context.Context) ([]BoardCard, error) {
	var out []BoardCard
	if err := c.doJSON(ctx, http.MethodGet, "/api/my/favorites", nil, &out, nil); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ToggleFavoriteBoard(ctx context.Context, slug, action string) (*FavoriteResult, error) {
	if action == "" {
		action = "toggle"
	}
	var out FavoriteResult
	err := c.doJSON(ctx, http.MethodPost, "/api/boards/"+url.PathEscape(slug)+"/favorite", map[string]string{"action": action}, &out, nil)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) BoardPage(ctx context.Context, slug, mode, filter string, page int) (*BoardPage, error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	if mode != "" {
		q.Set("mode", mode)
	}
	if filter != "" {
		q.Set("view", filter)
	}
	var out BoardPage
	err := c.doJSON(ctx, http.MethodGet, "/api/boards/"+url.PathEscape(slug)+"?"+q.Encode(), nil, &out, nil)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) MarkBoardRead(ctx context.Context, slug string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/boards/"+url.PathEscape(slug)+"/read", map[string]any{}, nil, nil)
}

func (c *Client) Topic(ctx context.Context, topicID, page, postID, onlyPost int) (*TopicView, error) {
	q := url.Values{}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if postID > 0 {
		q.Set("post", strconv.Itoa(postID))
	}
	if onlyPost > 0 {
		q.Set("only_post", strconv.Itoa(onlyPost))
	}
	path := fmt.Sprintf("/api/topics/%d", topicID)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out TopicView
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SinglePost(ctx context.Context, postID int, full bool) (*SinglePostView, error) {
	path := fmt.Sprintf("/api/posts/%d", postID)
	if full {
		path += "?full=1"
	}
	var out SinglePostView
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) EditablePost(ctx context.Context, postID int) (*EditablePost, error) {
	var out EditablePost
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/content/posts/%d", postID), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func newSubmissionKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tg_" + hex.EncodeToString(b)
}

func (c *Client) CreateTopic(ctx context.Context, slug string, req SubmissionRequest) (*SubmissionResult, error) {
	if req.SubmissionKey == "" {
		req.SubmissionKey = newSubmissionKey()
	}
	if req.Signature == nil {
		req.Signature = "none"
	}
	var out SubmissionResult
	if err := c.doJSON(ctx, http.MethodPost, "/api/boards/"+url.PathEscape(slug)+"/topics", req, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateReply(ctx context.Context, topicID int, req SubmissionRequest) (*SubmissionResult, error) {
	if req.SubmissionKey == "" {
		req.SubmissionKey = newSubmissionKey()
	}
	if req.Signature == nil {
		req.Signature = "none"
	}
	var out SubmissionResult
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/topics/%d/replies", topicID), req, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) EditPost(ctx context.Context, postID int, req SubmissionRequest) (*SubmissionResult, error) {
	if req.SubmissionKey == "" {
		req.SubmissionKey = newSubmissionKey()
	}
	if req.Signature == nil {
		req.Signature = "keep"
	}
	var out SubmissionResult
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/posts/%d/revisions", postID), req, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeletePost(ctx context.Context, postID int, whole bool, note string) error {
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/posts/%d/delete", postID), map[string]any{
		"note":  note,
		"whole": whole,
	}, nil, nil)
}

func (c *Client) ReprintPost(ctx context.Context, postID int, targetBoard string) (*SubmissionResult, error) {
	var out SubmissionResult
	err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/posts/%d/reprint", postID), map[string]any{
		"board":         targetBoard,
		"submissionKey": newSubmissionKey(),
	}, &out, nil)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReactPost(ctx context.Context, postID int, value string) (*ReactionResult, error) {
	var out ReactionResult
	err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/posts/%d/reaction", postID), map[string]string{
		"value": value,
	}, &out, nil)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Signatures(ctx context.Context) ([]SignatureOption, error) {
	var out []SignatureOption
	if err := c.doJSON(ctx, http.MethodGet, "/api/profile/signatures", nil, &out, nil); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) BoardHighlights(ctx context.Context, slug string, directoryID int, page int) (*HighlightDirectoryView, error) {
	q := url.Values{}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if directoryID > 0 {
		q.Set("directory", strconv.Itoa(directoryID))
	}
	path := "/api/boards/" + url.PathEscape(slug) + "/highlights"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out HighlightDirectoryView
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) HighlightDocument(ctx context.Context, id int, full bool) (*HighlightDocumentView, error) {
	path := fmt.Sprintf("/api/highlights/%d", id)
	if full {
		path += "?full=1"
	}
	var out HighlightDocumentView
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) HighlightFavorites(ctx context.Context) ([]HighlightFavoriteItem, error) {
	var out []HighlightFavoriteItem
	if err := c.doJSON(ctx, http.MethodGet, "/api/highlights/favorites", nil, &out, nil); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) UserCorpus(ctx context.Context, uid, directoryID, page int) (*CorpusView, error) {
	q := url.Values{}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if directoryID > 0 {
		q.Set("directory", strconv.Itoa(directoryID))
	}
	path := fmt.Sprintf("/api/users/%d/corpus", uid)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out CorpusView
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Notifications(ctx context.Context, filter string, page int) (*NotificationList, error) {
	q := url.Values{}
	if filter != "" {
		q.Set("filter", filter)
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	q.Set("size", "20")
	var out NotificationList
	if err := c.doJSON(ctx, http.MethodGet, "/api/notifications?"+q.Encode(), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) MarkNotificationRead(ctx context.Context, id int) error {
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/notifications/%d/read", id), map[string]any{}, nil, nil)
}

func (c *Client) OpenNotification(ctx context.Context, id int) (*NotificationTarget, error) {
	var out NotificationTarget
	if err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/notifications/%d/open", id), map[string]any{}, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) MarkAllNotificationsRead(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/api/notifications/read-all", map[string]any{}, nil, nil)
}

// SearchOptions configures a /api/search request.
type SearchOptions struct {
	Query     string
	Type      string // "posts", "boards", "highlights", "users"
	BoardSlug string
	Author    string
	CorpusUID int
	Page      int
}

func (c *Client) SearchWithOptions(ctx context.Context, opts SearchOptions) (*SearchResults, error) {
	q := url.Values{}
	q.Set("q", opts.Query)
	if opts.Type != "" {
		q.Set("type", opts.Type)
	}
	if opts.BoardSlug != "" {
		q.Set("board", opts.BoardSlug)
	}
	if opts.Author != "" {
		q.Set("author", opts.Author)
	}
	if opts.CorpusUID > 0 {
		q.Set("corpus", strconv.Itoa(opts.CorpusUID))
	}
	if opts.Page > 1 {
		q.Set("page", strconv.Itoa(opts.Page))
	}
	var out SearchResults
	if err := c.doJSON(ctx, http.MethodGet, "/api/search?"+q.Encode(), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Search(ctx context.Context, query, searchType, boardSlug, author string, page int) (*SearchResults, error) {
	return c.SearchWithOptions(ctx, SearchOptions{
		Query:     query,
		Type:      searchType,
		BoardSlug: boardSlug,
		Author:    author,
		Page:      page,
	})
}

func (c *Client) Suggest(ctx context.Context, query string) (*SearchSuggestions, error) {
	var out SearchSuggestions
	if err := c.doJSON(ctx, http.MethodGet, "/api/search/suggest?q="+url.QueryEscape(query), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Friends(ctx context.Context, mode string, page int) (*FriendList, error) {
	q := url.Values{}
	if mode != "" {
		q.Set("mode", mode)
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	var out FriendList
	if err := c.doJSON(ctx, http.MethodGet, "/api/friends?"+q.Encode(), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UserProfile(ctx context.Context, uid int) (*PublicProfile, error) {
	var out PublicProfile
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/users/%d", uid), nil, &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) LoginEvents(ctx context.Context, kind string) ([]LoginEvent, error) {
	if kind != "passerr" {
		kind = "login"
	}
	var out []LoginEvent
	if err := c.doJSON(ctx, http.MethodGet, "/api/my/logins?type="+kind, nil, &out, nil); err != nil {
		return nil, err
	}
	return out, nil
}
