package sshgate

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/thezzisu/bdwmtimegate/internal/bbs"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
	"golang.org/x/crypto/ssh"
)

// AuthContext carries pre-authenticated state from the SSH handshake into the
// interactive Term session.
type AuthContext struct {
	SSHUser        string
	Contact        string
	AuthMethod     string // "password", "publickey", "telnet"
	Client         *bbs.Client
	Viewer         *bbs.Viewer
	PendingOTP     bool
	VaultedPass    string
	PreferredEnc   string
	KeyFingerprint string
}

// SessionHandler runs one interactive terminal session.
type SessionHandler func(ctx context.Context, term *termio.Terminal, auth AuthContext)

// Server is the SSH2 gateway supporting password login against the new BBS HTTP
// API, encrypted-vault public key login with session reuse, ssh-copy-id, and
// optional legacy SSH2 cipher/KEX compatibility for vintage BBS terminals.
type Server struct {
	cfg       config.Config
	vault     *vault.Vault
	handler   SessionHandler
	sshConfig *ssh.ServerConfig

	mu      sync.Mutex
	pending map[string]*AuthContext // keyed by hex session ID
}

// NewServer builds an SSH gateway server with persistent host keys.
func NewServer(cfg config.Config, v *vault.Vault, handler SessionHandler) (*Server, error) {
	signers, err := LoadOrCreateHostKeys(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:     cfg,
		vault:   v,
		handler: handler,
		pending: make(map[string]*AuthContext),
	}

	sc := &ssh.ServerConfig{
		ServerVersion:               "SSH-2.0-bdwmtimegate_0.1",
		PasswordCallback:            s.passwordCallback,
		KeyboardInteractiveCallback: s.keyboardInteractiveCallback,
		PublicKeyCallback:           s.publicKeyCallback,
		AuthLogCallback: func(conn ssh.ConnMetadata, method string, err error) {
			if err != nil {
				log.Printf("ssh auth %s user=%q from=%s: %v", method, conn.User(), conn.RemoteAddr(), err)
			} else {
				log.Printf("ssh auth %s user=%q from=%s: ok", method, conn.User(), conn.RemoteAddr())
			}
		},
	}
	if cfg.LegacySSH {
		// Append vintage SSH2 algorithms alongside Go's modern defaults so older
		// FTerm/CTerm/FQTerm/Welly builds can complete handshake cleanly.
		sc.Config.SetDefaults()
		sc.KeyExchanges = appendUnique(sc.KeyExchanges,
			"diffie-hellman-group14-sha256",
			"diffie-hellman-group14-sha1",
			"diffie-hellman-group1-sha1",
		)
		sc.Ciphers = appendUnique(sc.Ciphers,
			"aes128-ctr", "aes256-ctr", "aes128-cbc", "3des-cbc",
		)
		sc.MACs = appendUnique(sc.MACs, "hmac-sha2-256", "hmac-sha1")
	}
	for _, sig := range signers {
		sc.AddHostKey(sig)
	}
	s.sshConfig = sc
	return s, nil
}

func appendUnique(base []string, extra ...string) []string {
	seen := make(map[string]struct{}, len(base))
	for _, v := range base {
		seen[v] = struct{}{}
	}
	for _, v := range extra {
		if _, ok := seen[v]; !ok {
			base = append(base, v)
			seen[v] = struct{}{}
		}
	}
	return base
}

func (s *Server) storeAuth(sessionID []byte, ac *AuthContext) {
	s.mu.Lock()
	s.pending[string(sessionID)] = ac
	s.mu.Unlock()
}

func (s *Server) takeAuth(sessionID []byte) *AuthContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	ac := s.pending[string(sessionID)]
	delete(s.pending, string(sessionID))
	return ac
}

func (s *Server) passwordCallback(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sshUser := conn.User()
	contact := sshUser
	prefEnc := s.cfg.DefaultEncoding
	if s.vault != nil {
		if acc, err := s.vault.GetAccount(sshUser); err == nil {
			if acc.Contact != "" {
				contact = acc.Contact
			}
			if acc.Encoding != "" {
				prefEnc = acc.Encoding
			}
		}
	}

	client, err := bbs.NewClient(s.cfg.BaseURL, s.cfg.UserAgent, s.cfg.ExtraCookie, s.cfg.ResolveAddr)
	if err != nil {
		return nil, err
	}
	next, err := client.Login(ctx, contact, string(password), "", true)
	if err != nil {
		return nil, fmt.Errorf("BBS login failed: %w", err)
	}

	ac := &AuthContext{
		SSHUser:      sshUser,
		Contact:      contact,
		AuthMethod:   "password",
		Client:       client,
		PreferredEnc: prefEnc,
	}

	if next.Next == "otp" {
		ac.PendingOTP = true
		if s.cfg.StorePasswords {
			ac.VaultedPass = string(password)
		}
		s.storeAuth(conn.SessionID(), ac)
		return &ssh.Permissions{Extensions: map[string]string{"auth": "password-otp"}}, nil
	}

	viewer, err := client.Session(ctx)
	if err != nil || viewer == nil {
		return nil, errors.New("BBS session verification failed")
	}
	ac.Viewer = viewer

	if s.vault != nil {
		cName, cTok, cExp := client.SessionCookie()
		uid := 0
		if viewer.UID != nil {
			uid = *viewer.UID
		}
		_ = s.vault.SaveSession(sshUser, contact, uid, viewer.Nickname, cName, cTok, cExp, prefEnc)
		if s.cfg.StorePasswords {
			_ = s.vault.SetStoredPassword(sshUser, contact, string(password))
		}
	}

	s.storeAuth(conn.SessionID(), ac)
	return &ssh.Permissions{Extensions: map[string]string{"auth": "password"}}, nil
}

func (s *Server) keyboardInteractiveCallback(conn ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	sshUser := conn.User()
	contact := sshUser
	prefEnc := s.cfg.DefaultEncoding
	if s.vault != nil {
		if acc, err := s.vault.GetAccount(sshUser); err == nil {
			if acc.Contact != "" {
				contact = acc.Contact
			}
			if acc.Encoding != "" {
				prefEnc = acc.Encoding
			}
		}
	}

	answers, err := challenge(sshUser, "PKU BDWM BBS Login", []string{"Password: "}, []bool{false})
	if err != nil || len(answers) != 1 || answers[0] == "" {
		return nil, errors.New("password required")
	}
	password := answers[0]

	client, err := bbs.NewClient(s.cfg.BaseURL, s.cfg.UserAgent, s.cfg.ExtraCookie, s.cfg.ResolveAddr)
	if err != nil {
		return nil, err
	}
	next, err := client.Login(ctx, contact, password, "", true)
	if err != nil {
		return nil, fmt.Errorf("BBS login failed: %w", err)
	}

	if next.Next == "otp" {
		otpAns, err := challenge(sshUser, "", []string{"Two-step Verification Code (6-digit TOTP): "}, []bool{false})
		if err != nil || len(otpAns) != 1 || otpAns[0] == "" {
			return nil, errors.New("TOTP code required")
		}
		if _, err := client.VerifyOTP(ctx, otpAns[0]); err != nil {
			return nil, fmt.Errorf("BBS TOTP verification failed: %w", err)
		}
	}

	viewer, err := client.Session(ctx)
	if err != nil || viewer == nil {
		return nil, errors.New("BBS session verification failed")
	}

	ac := &AuthContext{
		SSHUser:      sshUser,
		Contact:      contact,
		AuthMethod:   "password",
		Client:       client,
		Viewer:       viewer,
		PreferredEnc: prefEnc,
	}
	if s.vault != nil {
		cName, cTok, cExp := client.SessionCookie()
		uid := 0
		if viewer.UID != nil {
			uid = *viewer.UID
		}
		_ = s.vault.SaveSession(sshUser, contact, uid, viewer.Nickname, cName, cTok, cExp, prefEnc)
		if s.cfg.StorePasswords {
			_ = s.vault.SetStoredPassword(sshUser, contact, password)
		}
	}
	s.storeAuth(conn.SessionID(), ac)
	return &ssh.Permissions{Extensions: map[string]string{"auth": "keyboard-interactive"}}, nil
}

func (s *Server) publicKeyCallback(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
	if s.vault == nil {
		return nil, errors.New("vault disabled")
	}
	matched, err := s.vault.MatchAuthorizedKey(conn.User(), key)
	if err != nil {
		return nil, errors.New("unknown public key")
	}

	ac := &AuthContext{
		SSHUser:        conn.User(),
		Contact:        conn.User(),
		AuthMethod:     "publickey",
		PreferredEnc:   s.cfg.DefaultEncoding,
		KeyFingerprint: matched.Fingerprint,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := bbs.NewClient(s.cfg.BaseURL, s.cfg.UserAgent, s.cfg.ExtraCookie, s.cfg.ResolveAddr)
	if err == nil {
		if acc, err := s.vault.GetAccount(conn.User()); err == nil {
			if acc.Contact != "" {
				ac.Contact = acc.Contact
			}
			if acc.Encoding != "" {
				ac.PreferredEnc = acc.Encoding
			}
			if acc.StoredPassword != "" {
				ac.VaultedPass = acc.StoredPassword
			}
			// 1. Try reusing the vaulted BBS session cookie first (zero password / zero OTP).
			if acc.SessionToken != "" {
				client.SetSessionCookie(acc.SessionCookieName, acc.SessionToken)
				if viewer, verr := client.Session(ctx); verr == nil && viewer != nil && viewer.Stage == "bbs" {
					ac.Client = client
					ac.Viewer = viewer
				}
			}
			// 2. If session expired and password is stored in the encrypted vault, re-authenticate.
			if ac.Viewer == nil && acc.StoredPassword != "" {
				if next, lerr := client.Login(ctx, ac.Contact, acc.StoredPassword, "", true); lerr == nil {
					ac.Client = client
					if next.Next == "otp" {
						ac.PendingOTP = true
					} else if viewer, verr := client.Session(ctx); verr == nil && viewer != nil {
						ac.Viewer = viewer
						cName, cTok, cExp := client.SessionCookie()
						uid := 0
						if viewer.UID != nil {
							uid = *viewer.UID
						}
						_ = s.vault.SaveSession(conn.User(), ac.Contact, uid, viewer.Nickname, cName, cTok, cExp, ac.PreferredEnc)
					}
				}
			}
		}
	}

	s.storeAuth(conn.SessionID(), ac)
	return &ssh.Permissions{
		Extensions: map[string]string{
			"auth":        "publickey",
			"fingerprint": matched.Fingerprint,
		},
	}, nil
}

// Serve accepts incoming SSH connections on ln until ctx is cancelled or ln closes.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handleConn(ctx, conn)
	}
}

func (s *Server) handleConn(parentCtx context.Context, raw net.Conn) {
	defer raw.Close()
	sshConn, chans, reqs, err := ssh.NewServerConn(raw, s.sshConfig)
	if err != nil {
		return
	}
	defer sshConn.Close()
	go ssh.DiscardRequests(reqs)

	auth := s.takeAuth(sshConn.SessionID())
	if auth == nil {
		auth = &AuthContext{
			SSHUser:      sshConn.User(),
			Contact:      sshConn.User(),
			AuthMethod:   "ssh",
			PreferredEnc: s.cfg.DefaultEncoding,
		}
	}

	connCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "only session channels are supported")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSessionChannel(connCtx, ch, requests, *auth)
	}
}

func (s *Server) handleSessionChannel(ctx context.Context, ch ssh.Channel, reqs <-chan *ssh.Request, auth AuthContext) {
	defer ch.Close()

	rows, cols := 24, 80
	var termMu sync.Mutex
	var activeTerm *termio.Terminal

	for req := range reqs {
		switch req.Type {
		case "pty-req":
			if len(req.Payload) >= 4 {
				termLen := int(binary.BigEndian.Uint32(req.Payload[:4]))
				off := 4 + termLen
				if len(req.Payload) >= off+8 {
					cols = int(binary.BigEndian.Uint32(req.Payload[off : off+4]))
					rows = int(binary.BigEndian.Uint32(req.Payload[off+4 : off+8]))
				}
			}
			_ = req.Reply(true, nil)

		case "window-change":
			if len(req.Payload) >= 8 {
				c := int(binary.BigEndian.Uint32(req.Payload[0:4]))
				r := int(binary.BigEndian.Uint32(req.Payload[4:8]))
				termMu.Lock()
				rows, cols = r, c
				if activeTerm != nil {
					activeTerm.SetSize(r, c)
				}
				termMu.Unlock()
			}
			if req.WantReply {
				_ = req.Reply(true, nil)
			}

		case "env":
			if req.WantReply {
				_ = req.Reply(true, nil)
			}

		case "exec":
			if len(req.Payload) < 4 {
				_ = req.Reply(false, nil)
				return
			}
			cmdLen := int(binary.BigEndian.Uint32(req.Payload[:4]))
			if len(req.Payload) < 4+cmdLen {
				_ = req.Reply(false, nil)
				return
			}
			cmd := string(req.Payload[4 : 4+cmdLen])
			_ = req.Reply(true, nil)
			code := s.handleExec(ch, auth, cmd)
			sendExitStatus(ch, code)
			return

		case "shell":
			_ = req.Reply(true, nil)
			term := termio.NewTerminal(ch, auth.PreferredEnc)
			term.SetSize(rows, cols)
			termMu.Lock()
			activeTerm = term
			termMu.Unlock()
			go func() {
				defer func() {
					sendExitStatus(ch, 0)
					_ = ch.Close()
				}()
				s.handler(ctx, term, auth)
			}()

		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

func sendExitStatus(ch ssh.Channel, code uint32) {
	var payload [4]byte
	binary.BigEndian.PutUint32(payload[:], code)
	_, _ = ch.SendRequest("exit-status", false, payload[:])
}
