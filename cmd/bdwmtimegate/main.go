package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/thezzisu/bdwmtimegate/internal/app"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/sshgate"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
)

func main() {
	cfg := config.Default()

	var (
		modeStr string
		noVault bool
	)
	flag.StringVar(&modeStr, "mode", string(cfg.Mode), "Deployment mode: local (loopback-only default) or server")
	flag.StringVar(&cfg.BaseURL, "base-url", envOr("BDWMTIMEGATE_BASE_URL", cfg.BaseURL), "Upstream PKU BDWM BBS base URL")
	flag.StringVar(&cfg.SSHAddr, "ssh", envOr("BDWMTIMEGATE_SSH_ADDR", cfg.SSHAddr), "SSH listen address (empty to disable)")
	flag.StringVar(&cfg.TelnetAddr, "telnet", envOr("BDWMTIMEGATE_TELNET_ADDR", cfg.TelnetAddr), "Telnet listen address")
	flag.BoolVar(&cfg.EnableTelnet, "enable-telnet", cfg.EnableTelnet, "Enable Telnet listener (loopback-only unless -allow-remote-telnet)")
	flag.BoolVar(&cfg.AllowRemoteTelnet, "allow-remote-telnet", false, "Allow non-loopback Telnet bind (insecure; not recommended)")
	flag.BoolVar(&cfg.LegacySSH, "legacy-ssh", cfg.LegacySSH, "Enable legacy SSH2 KEX/cipher compatibility for FTerm/CTerm/FQTerm/Welly")
	flag.StringVar(&cfg.DataDir, "data-dir", envOr("BDWMTIMEGATE_DATA_DIR", cfg.DataDir), "Directory for host keys and encrypted vault")
	flag.StringVar(&cfg.VaultPath, "vault", envOr("BDWMTIMEGATE_VAULT", ""), "Encrypted SQLite vault path (default: <data-dir>/vault.db)")
	flag.StringVar(&cfg.PassFile, "pass-file", envOr("BDWMTIMEGATE_PASS_FILE", ""), "Mode-0600 vault passphrase file (default: <data-dir>/vault.pass)")
	flag.BoolVar(&cfg.StorePasswords, "store-passwords", false, "Opt-in: persist BBS passwords in the encrypted SQLite vault on SSH password login")
	flag.BoolVar(&noVault, "no-vault", false, "Run statelessly without opening the encrypted SQLite vault (disables pubkey/ssh-copy-id)")
	flag.StringVar(&cfg.DefaultEncoding, "encoding", envOr("BDWMTIMEGATE_ENCODING", cfg.DefaultEncoding), "Default terminal encoding: utf-8 or gb18030")
	flag.StringVar(&cfg.ExtraCookie, "extra-cookie", os.Getenv("BDWMTIMEGATE_EXTRA_COOKIE"), "Optional extra Cookie header pair(s) sent to upstream (e.g. staging gate)")
	flag.StringVar(&cfg.ResolveAddr, "resolve", os.Getenv("BDWMTIMEGATE_RESOLVE"), "Optional upstream TCP address override (e.g. 115.27.246.66:443) keeping strict TLS verification")
	flag.BoolVar(&cfg.SkipIntro, "skip-intro", false, "Skip classic PKU gate welcome art and Top-10 intro screens on login")
	flag.Parse()

	cfg.Mode = config.Mode(modeStr)
	if cfg.Mode == config.ModeServer && !flagPassed("enable-telnet") {
		// In server mode, default Telnet off so plaintext passwords never cross the network accidentally.
		cfg.EnableTelnet = false
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	var v *vault.Vault
	if !noVault {
		var pass []byte
		if envPass := os.Getenv("BDWMTIMEGATE_VAULT_PASSPHRASE"); envPass != "" {
			pass = []byte(envPass)
		} else {
			var err error
			pass, err = vault.LoadOrCreatePassFile(cfg.PassFile)
			if err != nil {
				log.Fatalf("vault passphrase: %v", err)
			}
		}
		var err error
		v, err = vault.OpenOrCreate(cfg.VaultPath, pass)
		clear(pass)
		if err != nil {
			log.Fatalf("open encrypted vault %s: %v", cfg.VaultPath, err)
		}
		defer v.Close()
		log.Printf("encrypted vault ready: %s (Adiantum SQLite)", cfg.VaultPath)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sessionHandler := func(sctx context.Context, term *termio.Terminal, auth sshgate.AuthContext) {
		app.Run(sctx, cfg, v, term, auth)
	}

	errCh := make(chan error, 2)
	started := 0

	if cfg.SSHAddr != "" {
		sshSrv, err := sshgate.NewServer(cfg, v, sessionHandler)
		if err != nil {
			log.Fatalf("init SSH server: %v", err)
		}
		ln, err := net.Listen("tcp", cfg.SSHAddr)
		if err != nil {
			log.Fatalf("listen SSH %s: %v", cfg.SSHAddr, err)
		}
		started++
		log.Printf("SSH gateway listening on %s (mode=%s, legacy-ssh=%v, upstream=%s)", cfg.SSHAddr, cfg.Mode, cfg.LegacySSH, cfg.BaseURL)
		go func() {
			errCh <- sshSrv.Serve(ctx, ln)
		}()
	}

	if cfg.EnableTelnet && cfg.TelnetAddr != "" {
		ln, err := net.Listen("tcp", cfg.TelnetAddr)
		if err != nil {
			log.Fatalf("listen Telnet %s: %v", cfg.TelnetAddr, err)
		}
		started++
		log.Printf("Telnet gateway listening on %s (mode=%s, upstream=%s)", cfg.TelnetAddr, cfg.Mode, cfg.BaseURL)
		go func() {
			errCh <- serveTelnet(ctx, ln, cfg, sessionHandler)
		}()
	}

	if started == 0 {
		log.Fatal("no listeners started")
	}

	select {
	case <-ctx.Done():
		log.Printf("shutting down...")
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server error: %v", err)
		}
	}
}

func serveTelnet(ctx context.Context, ln net.Listener, cfg config.Config, handler sshgate.SessionHandler) error {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go func(c net.Conn) {
			defer c.Close()
			var term *termio.Terminal
			tc := termio.NewTelnetConn(c, func(rows, cols int) {
				if term != nil {
					term.SetSize(rows, cols)
				}
			})
			term = termio.NewTerminal(tc, cfg.DefaultEncoding)
			handler(ctx, term, sshgate.AuthContext{
				AuthMethod:   "telnet",
				PreferredEnc: cfg.DefaultEncoding,
			})
		}(conn)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func flagPassed(name string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

var _ = fmt.Sprint
