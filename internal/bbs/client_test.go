package bbs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientAuthOTPCSRFAndSessionReuse(t *testing.T) {
	const wantNonce = "0123456789abcdef0123456789abcdef0123456789abcdef"
	const wantSession = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const wantCSRF = "csrf_token_xyz"
	uid := 1001

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/flow":
			http.SetCookie(w, &http.Cookie{Name: "bbs_login_request", Value: wantNonce, Path: "/"})
			_ = json.NewEncoder(w).Encode(AuthFlow{Token: wantNonce, IAAA: true})
		case "/api/auth/login":
			if r.Header.Get("X-Login-Request") != wantNonce {
				http.Error(w, `{"message":"bad nonce"}`, http.StatusForbidden)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["contact"] == "otpuser" {
				http.SetCookie(w, &http.Cookie{Name: "bbs_login_otp", Value: "pending_otp_tok", Path: "/"})
				_ = json.NewEncoder(w).Encode(AuthNext{Next: "otp"})
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "bbs_session", Value: wantSession, Path: "/", MaxAge: 3600})
			_ = json.NewEncoder(w).Encode(AuthNext{Next: "session"})
		case "/api/auth/otp":
			if r.Header.Get("X-Login-Request") != wantNonce {
				http.Error(w, `{"message":"bad nonce"}`, http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "bbs_session", Value: wantSession, Path: "/", MaxAge: 3600})
			_ = json.NewEncoder(w).Encode(AuthNext{Next: "session"})
		case "/api/session":
			ck, err := r.Cookie("bbs_session")
			if err != nil || ck.Value != wantSession {
				w.Write([]byte("null"))
				return
			}
			_ = json.NewEncoder(w).Encode(Viewer{CSRF: wantCSRF, Stage: "bbs", UID: &uid, Nickname: "未名故人"})
		case "/api/boards/Triangle/topics":
			if r.Header.Get("X-CSRF-Token") != wantCSRF || r.Header.Get("Origin") != srvURL {
				http.Error(w, `{"message":"bad csrf"}`, http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(SubmissionResult{TopicID: 77, PostID: 88, Location: "/topics/77"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	ctx := context.Background()
	c, err := NewClient(srv.URL, "test-agent", "")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	next, err := c.Login(ctx, "otpuser", "secret", "", true)
	if err != nil || next.Next != "otp" {
		t.Fatalf("Login OTP step: next=%+v err=%v", next, err)
	}
	next, err = c.VerifyOTP(ctx, "123456")
	if err != nil || next.Next != "session" {
		t.Fatalf("VerifyOTP: next=%+v err=%v", next, err)
	}
	viewer, err := c.Session(ctx)
	if err != nil || viewer == nil || viewer.Nickname != "未名故人" {
		t.Fatalf("Session: %+v err=%v", viewer, err)
	}
	res, err := c.CreateTopic(ctx, "Triangle", SubmissionRequest{Title: "测试", HTML: "<p>内容</p>"})
	if err != nil || res.TopicID != 77 {
		t.Fatalf("CreateTopic: %+v err=%v", res, err)
	}

	// Verify exporting and re-importing session cookie works on a fresh Client.
	name, tok, _ := c.SessionCookie()
	if name != "bbs_session" || tok != wantSession {
		t.Fatalf("SessionCookie = (%q, %q)", name, tok)
	}
	c2, _ := NewClient(srv.URL, "test-agent", "")
	c2.SetSessionCookie(name, tok)
	v2, err := c2.Session(ctx)
	if err != nil || v2 == nil || v2.Nickname != "未名故人" {
		t.Fatalf("reused Session: %+v err=%v", v2, err)
	}
}

func TestUnmarshalFloatScoreAndPopularity(t *testing.T) {
	var prof PublicProfile
	if err := json.Unmarshal([]byte(`{"uid":1,"nickname":"u","level":3,"score":2.338535809923484,"articleCount":10}`), &prof); err != nil {
		t.Fatalf("PublicProfile float score unmarshal failed: %v", err)
	}
	if prof.Score < 2.33 || prof.Score > 2.34 {
		t.Fatalf("unexpected score: %v", prof.Score)
	}
	var hot HotTopic
	if err := json.Unmarshal([]byte(`{"topicId":1,"title":"t","popularity":98.75}`), &hot); err != nil {
		t.Fatalf("HotTopic float popularity unmarshal failed: %v", err)
	}
	if hot.Popularity != 98.75 {
		t.Fatalf("unexpected popularity: %v", hot.Popularity)
	}
}
