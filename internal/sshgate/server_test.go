package sshgate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
	"golang.org/x/crypto/ssh"
)

func TestSSHPasswordCopyIDAndPubkeySessionReuse(t *testing.T) {
	const nonce = "0123456789abcdef0123456789abcdef0123456789abcdef"
	const sessTok = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	uid := 777

	bbsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/flow":
			http.SetCookie(w, &http.Cookie{Name: "bbs_login_request", Value: nonce, Path: "/"})
			_ = json.NewEncoder(w).Encode(bbs.AuthFlow{Token: nonce})
		case "/api/auth/login":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["password"] != "goodpass" {
				http.Error(w, `{"message":"bad credentials"}`, http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "bbs_session", Value: sessTok, Path: "/", MaxAge: 86400})
			_ = json.NewEncoder(w).Encode(bbs.AuthNext{Next: "session"})
		case "/api/session":
			ck, err := r.Cookie("bbs_session")
			if err != nil || ck.Value != sessTok {
				_, _ = w.Write([]byte("null"))
				return
			}
			_ = json.NewEncoder(w).Encode(bbs.Viewer{CSRF: "csrf1", Stage: "bbs", UID: &uid, Nickname: "燕园书生"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer bbsSrv.Close()

	dir := t.TempDir()
	v, err := vault.Create(filepath.Join(dir, "vault.db"), []byte("vault-pass"))
	if err != nil {
		t.Fatalf("vault.Create: %v", err)
	}
	defer v.Close()

	cfg := config.Default()
	cfg.BaseURL = bbsSrv.URL
	cfg.DataDir = dir

	var seenMethod string
	var seenNickname string
	srv, err := NewServer(cfg, v, func(ctx context.Context, term *termio.Terminal, auth AuthContext) {
		seenMethod = auth.AuthMethod
		if auth.Viewer != nil {
			seenNickname = auth.Viewer.Nickname
		}
		term.Write("WELCOME " + seenNickname + "\n")
		_ = term.Flush()
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, ln) }()

	// 1. Generate a client Ed25519 keypair.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("NewSignerFromKey: %v", err)
	}
	sshPub, _ := ssh.NewPublicKey(pub)
	authKeyLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " tester@host\n"

	// 2. Connect with password and run an OpenSSH ssh-copy-id style exec command.
	pwClient, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{
		User:            "alice",
		Auth:            []ssh.AuthMethod{ssh.Password("goodpass")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("ssh.Dial password: %v", err)
	}
	sess, err := pwClient.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	sess.Stdin = bytes.NewBufferString(authKeyLine)
	out, err := sess.CombinedOutput(`exec sh -c 'cd ; umask 077 ; mkdir -p .ssh && cat >> .ssh/authorized_keys'`)
	_ = sess.Close()
	_ = pwClient.Close()
	if err != nil || !strings.Contains(string(out), "installed 1 key") {
		t.Fatalf("ssh-copy-id exec failed: out=%q err=%v", string(out), err)
	}

	// 3. Connect again using ONLY the installed public key (zero password!) and
	// verify the vaulted BBS session cookie was reused seamlessly.
	pkClient, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{
		User:            "alice",
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatalf("ssh.Dial publickey: %v", err)
	}
	defer pkClient.Close()

	shSess, err := pkClient.NewSession()
	if err != nil {
		t.Fatalf("NewSession shell: %v", err)
	}
	defer shSess.Close()
	var stdout bytes.Buffer
	shSess.Stdout = &stdout
	if err := shSess.RequestPty("vt100", 24, 80, ssh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty: %v", err)
	}
	if err := shSess.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}
	if err := shSess.Wait(); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if seenMethod != "publickey" || seenNickname != "燕园书生" || !strings.Contains(stdout.String(), "WELCOME 燕园书生") {
		t.Fatalf("unexpected pubkey session reuse: method=%q nick=%q out=%q", seenMethod, seenNickname, stdout.String())
	}
}
