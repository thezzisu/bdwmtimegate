package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Mode selects the deployment posture of the gateway.
type Mode string

const (
	// ModeDirect attaches directly to the current interactive terminal (raw TTY)
	// without opening any network port or requiring an SSH client hop.
	ModeDirect Mode = "direct"
	// ModeLocal binds loopback addresses by default so HTTP traffic originates
	// directly from the user's own machine and IP address (for vintage SSH/Telnet clients).
	ModeLocal Mode = "local"
	// ModeServer allows non-loopback SSH listeners for multi-user or remote
	// self-hosted gateways. Telnet stays disabled unless explicitly forced.
	ModeServer Mode = "server"
)

// Config holds runtime settings for bdwmtimegate.
type Config struct {
	Mode              Mode
	BaseURL           string
	SSHAddr           string
	TelnetAddr        string
	EnableTelnet      bool
	LegacySSH         bool
	AllowRemoteTelnet bool
	DataDir           string
	VaultPath         string
	PassFile          string
	VaultPassphrase   string
	StorePasswords    bool
	DefaultEncoding   string
	UserAgent         string
	ExtraCookie       string
	ResolveAddr       string // optional host:port dial override while keeping strict TLS SNI/cert checks
	SkipIntro         bool   // skip classic nostalgia gate welcome & Top-10 intro screens
	Account           string // optional saved vault account name for direct TTY auto-resume
	SwitchAccount     bool   // skip direct TTY vault auto-resume and open fresh login prompt
	LogFile           string // optional log output path (direct mode discards stderr logs by default)
}

// DefaultDataDir returns the XDG/user data directory for bdwmtimegate.
func DefaultDataDir() string {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "bdwmtimegate")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".bdwmtimegate"
	}
	return filepath.Join(home, ".local", "share", "bdwmtimegate")
}

// Default returns safe standalone direct-TTY defaults.
func Default() Config {
	dataDir := DefaultDataDir()
	return Config{
		Mode:            ModeDirect,
		BaseURL:         "https://bbs.pku.edu.cn",
		SSHAddr:         "127.0.0.1:2222",
		TelnetAddr:      "127.0.0.1:2323",
		EnableTelnet:    true,
		LegacySSH:       true,
		DataDir:         dataDir,
		VaultPath:       filepath.Join(dataDir, "vault.db"),
		PassFile:        filepath.Join(dataDir, "vault.pass"),
		StorePasswords:  false,
		DefaultEncoding: "utf-8",
		UserAgent:       "bdwmtimegate/1.0 (PKU BDWM Term Gateway)",
	}
}

// Validate checks configuration consistency and refuses unsafe combinations.
func (c *Config) Validate() error {
	if c.Mode != ModeDirect && c.Mode != ModeLocal && c.Mode != ModeServer {
		return fmt.Errorf("invalid mode %q: expected direct, local, or server", c.Mode)
	}
	u, err := url.Parse(strings.TrimRight(c.BaseURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid base URL %q", c.BaseURL)
	}
	c.BaseURL = strings.TrimRight(u.String(), "/")

	enc := strings.ToLower(strings.TrimSpace(c.DefaultEncoding))
	switch enc {
	case "", "utf-8", "utf8":
		c.DefaultEncoding = "utf-8"
	case "gb18030", "gbk", "gb2312":
		c.DefaultEncoding = "gb18030"
	default:
		return fmt.Errorf("unsupported default encoding %q (use utf-8 or gb18030)", c.DefaultEncoding)
	}

	if c.Mode != ModeDirect {
		if c.SSHAddr == "" && !c.EnableTelnet {
			return errors.New("at least one listener (SSH or Telnet) must be enabled")
		}
		if c.Mode == ModeLocal {
			if c.SSHAddr != "" && !IsLoopbackAddr(c.SSHAddr) {
				return fmt.Errorf("local mode refuses non-loopback SSH address %q (use --mode server if intentional)", c.SSHAddr)
			}
		}
		if c.EnableTelnet && c.TelnetAddr != "" && !IsLoopbackAddr(c.TelnetAddr) && !c.AllowRemoteTelnet {
			return fmt.Errorf("plaintext Telnet refuses non-loopback address %q without --allow-remote-telnet", c.TelnetAddr)
		}
	}
	if c.DataDir == "" {
		c.DataDir = DefaultDataDir()
	}
	if c.VaultPath == "" {
		c.VaultPath = filepath.Join(c.DataDir, "vault.db")
	}
	if c.PassFile == "" {
		c.PassFile = filepath.Join(c.DataDir, "vault.pass")
	}
	return nil
}

// IsLoopbackAddr reports whether addr binds strictly to a loopback interface.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
