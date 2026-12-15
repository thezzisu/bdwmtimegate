package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/thezzisu/bdwmtimegate/internal/app"
	"github.com/thezzisu/bdwmtimegate/internal/config"
	"github.com/thezzisu/bdwmtimegate/internal/selfupdate"
	"github.com/thezzisu/bdwmtimegate/internal/sshgate"
	"github.com/thezzisu/bdwmtimegate/internal/termio"
	"github.com/thezzisu/bdwmtimegate/internal/vault"
)

func main() {
	selfupdate.CleanupOld()

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "upgrade", "update":
			os.Exit(runUpgrade(os.Args[2:]))
		case "version", "--version", "-version":
			fmt.Printf("bdwmtimegate %s\n", version)
			return
		}
	}

	cfg := config.Default()
	cfg.UserAgent = fmt.Sprintf("bdwmtimegate/%s (PKU BDWM Term Gateway)", version)

	var (
		modeStr     string
		noVault     bool
		showVersion bool
	)
	flag.StringVar(&modeStr, "mode", string(cfg.Mode), "Run mode: direct (local TTY default), local (loopback SSH/Telnet gateway), or server")
	flag.StringVar(&cfg.BaseURL, "base-url", envOr("BDWMTIMEGATE_BASE_URL", cfg.BaseURL), "Upstream PKU BDWM BBS base URL")
	flag.StringVar(&cfg.Account, "account", envOr("BDWMTIMEGATE_ACCOUNT", ""), "Direct mode: preferred saved vault account to resume")
	flag.BoolVar(&cfg.SwitchAccount, "switch-account", false, "Direct mode: skip vault auto-resume and open fresh login prompt")
	flag.StringVar(&cfg.SSHAddr, "ssh", envOr("BDWMTIMEGATE_SSH_ADDR", cfg.SSHAddr), "Gateway mode SSH listen address (empty to disable)")
	flag.StringVar(&cfg.TelnetAddr, "telnet", envOr("BDWMTIMEGATE_TELNET_ADDR", cfg.TelnetAddr), "Gateway mode Telnet listen address")
	flag.BoolVar(&cfg.EnableTelnet, "enable-telnet", cfg.EnableTelnet, "Gateway mode: enable Telnet listener (loopback-only unless -allow-remote-telnet)")
	flag.BoolVar(&cfg.AllowRemoteTelnet, "allow-remote-telnet", false, "Gateway mode: allow non-loopback Telnet bind (insecure; not recommended)")
	flag.BoolVar(&cfg.LegacySSH, "legacy-ssh", cfg.LegacySSH, "Gateway mode: enable legacy SSH2 KEX/cipher compatibility for FTerm/CTerm/FQTerm/Welly")
	flag.StringVar(&cfg.DataDir, "data-dir", envOr("BDWMTIMEGATE_DATA_DIR", cfg.DataDir), "Directory for host keys and encrypted vault")
	flag.StringVar(&cfg.VaultPath, "vault", envOr("BDWMTIMEGATE_VAULT", ""), "Encrypted SQLite vault path (default: <data-dir>/vault.db)")
	flag.StringVar(&cfg.PassFile, "pass-file", envOr("BDWMTIMEGATE_PASS_FILE", ""), "Mode-0600 vault passphrase file (default: <data-dir>/vault.pass)")
	flag.BoolVar(&cfg.StorePasswords, "store-passwords", false, "Opt-in: persist BBS passwords in the encrypted SQLite vault on login")
	flag.BoolVar(&noVault, "no-vault", false, "Run statelessly without opening the encrypted SQLite vault")
	flag.StringVar(&cfg.DefaultEncoding, "encoding", envOr("BDWMTIMEGATE_ENCODING", cfg.DefaultEncoding), "Default terminal encoding: utf-8 or gb18030")
	flag.StringVar(&cfg.ExtraCookie, "extra-cookie", os.Getenv("BDWMTIMEGATE_EXTRA_COOKIE"), "Optional extra Cookie header pair(s) sent to upstream")
	flag.StringVar(&cfg.ResolveAddr, "resolve", os.Getenv("BDWMTIMEGATE_RESOLVE"), "Optional upstream TCP address override (e.g. 115.27.246.66:443) keeping strict TLS verification")
	flag.BoolVar(&cfg.SkipIntro, "skip-intro", false, "Skip classic PKU gate welcome art and Top-10 intro screens on login")
	flag.StringVar(&cfg.LogFile, "log-file", envOr("BDWMTIMEGATE_LOG_FILE", ""), "Optional log file path (direct mode silences stderr logs unless set)")
	flag.BoolVar(&showVersion, "version", false, "Print version and exit")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  bdwmtimegate [flags]           Start retro PKU BDWM Term (default: direct local terminal)")
		fmt.Fprintln(os.Stderr, "  bdwmtimegate upgrade [flags]   Upgrade bdwmtimegate in place from GitHub Releases (alias: update)")
		fmt.Fprintln(os.Stderr, "  bdwmtimegate version           Print version information")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		flag.PrintDefaults()
	}
	flag.Parse()

	if showVersion {
		fmt.Printf("bdwmtimegate %s\n", version)
		return
	}

	cfg.Mode = config.Mode(modeStr)
	if cfg.Mode == config.ModeServer && !flagPassed("enable-telnet") {
		// In server mode, default Telnet off so plaintext passwords never cross the network accidentally.
		cfg.EnableTelnet = false
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	var logCloser io.Closer
	if cfg.LogFile != "" {
		lf, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			log.Fatalf("open log file %s: %v", cfg.LogFile, err)
		}
		log.SetOutput(lf)
		logCloser = lf
	} else if cfg.Mode == config.ModeDirect {
		// Keep direct TUI screen clean by default.
		log.SetOutput(io.Discard)
	}
	if logCloser != nil {
		defer logCloser.Close()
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
				fmt.Fprintf(os.Stderr, "error: vault passphrase: %v\n", err)
				os.Exit(1)
			}
		}
		var err error
		v, err = vault.OpenOrCreate(cfg.VaultPath, pass)
		clear(pass)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: open encrypted vault %s: %v\n", cfg.VaultPath, err)
			os.Exit(1)
		}
		defer v.Close()
		log.Printf("encrypted vault ready: %s (Adiantum SQLite)", cfg.VaultPath)
	}

	if cfg.Mode == config.ModeDirect {
		if err := runDirect(cfg, v); err != nil {
			if errors.Is(err, termio.ErrNotTerminal) {
				fmt.Fprintln(os.Stderr, "error: direct mode requires an interactive terminal (use -mode local or -mode server to run as an SSH/Telnet gateway)")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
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

func runDirect(cfg config.Config, v *vault.Vault) error {
	term, cleanup, err := termio.OpenLocalTTY(cfg.DefaultEncoding)
	if err != nil {
		return err
	}
	defer cleanup()

	// Note: in raw mode, Ctrl-C delivers 0x03 to the BBS app (used by the
	// editor for block copy), while SIGTERM still terminates gracefully.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()

	app.Run(ctx, cfg, v, term, sshgate.AuthContext{
		AuthMethod:   "direct",
		PreferredEnc: cfg.DefaultEncoding,
	})
	return nil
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
