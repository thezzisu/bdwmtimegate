package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/thezzisu/bdwmtimegate/internal/selfupdate"
)

func TestFormatHelpers(t *testing.T) {
	if got := formatBytes(512); got != "512 B" {
		t.Errorf("formatBytes(512) = %q", got)
	}
	if got := formatBytes(2048); got != "2.0 KB" {
		t.Errorf("formatBytes(2048) = %q", got)
	}
	if got := formatBytes(5 * 1024 * 1024); got != "5.0 MB" {
		t.Errorf("formatBytes(5MB) = %q", got)
	}
	if got := formatDurationShort(250 * time.Millisecond); got != "250ms" {
		t.Errorf("formatDurationShort(250ms) = %q", got)
	}
	if got := formatDurationShort(2500 * time.Millisecond); got != "2.5s" {
		t.Errorf("formatDurationShort(2.5s) = %q", got)
	}
	if got := formatDurationShort(95 * time.Second); got != "1m35s" {
		t.Errorf("formatDurationShort(95s) = %q", got)
	}
}

func TestUpgradeUIPlainAndTTYRender(t *testing.T) {
	var plain bytes.Buffer
	ui := &upgradeUI{w: &plain, isTTY: false, useColor: false}
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageChecking})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageChecksum, CurrentVersion: "v1.0.0", TargetVersion: "v1.0.1", AssetName: "a.tar.gz"})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageDownloading, AssetName: "a.tar.gz", Downloaded: 0, Total: 1024 * 1024})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageDownloading, AssetName: "a.tar.gz", Downloaded: 512 * 1024, Total: 1024 * 1024})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageVerifying, AssetName: "a.tar.gz", Downloaded: 1024 * 1024, Total: 1024 * 1024})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageVerified, SHA256Prefix: "abcdef123456"})
	ui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageInstalling})
	ui.Close()

	out := plain.String()
	for _, want := range []string{"Checking for updates...", "Release v1.0.1", "Downloading a.tar.gz (1.0 MB)...", "Verified SHA-256 (abcdef123456...)", "Installing update..."} {
		if !strings.Contains(out, want) {
			t.Errorf("plain output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("plain non-TTY output must not contain ANSI escapes:\n%q", out)
	}

	var tty bytes.Buffer
	tui := &upgradeUI{w: &tty, isTTY: true, useColor: true, widthFn: func() int { return 90 }}
	tui.OnProgress(selfupdate.ProgressEvent{Stage: selfupdate.StageDownloading, AssetName: "a.tar.gz", Downloaded: 512 * 1024, Total: 1024 * 1024})
	if !strings.Contains(tty.String(), "50%") || !strings.Contains(tty.String(), "━") {
		t.Errorf("TTY progress bar missing expected elements: %q", tty.String())
	}
}
