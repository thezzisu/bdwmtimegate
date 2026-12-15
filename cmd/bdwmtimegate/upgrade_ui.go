package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/thezzisu/bdwmtimegate/internal/selfupdate"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// upgradeUI renders live spinner and download progress for `bdwmtimegate upgrade`.
type upgradeUI struct {
	w         io.Writer
	isTTY     bool
	useColor  bool
	widthFn   func() int
	restoreVT func()

	mu            sync.Mutex
	stage         selfupdate.Stage
	assetName     string
	downloaded    int64
	total         int64
	dlStart       time.Time
	lastSpeedAt   time.Time
	lastSpeedByte int64
	emaSpeed      float64
	dlLoggedPlain bool
	resolvedShown bool
	spinIdx       int
	lineActive    bool
	stopped       bool
	stopCh        chan struct{}
	doneCh        chan struct{}
}

func newUpgradeUI(w *os.File, silent bool) *upgradeUI {
	if silent || w == nil {
		return &upgradeUI{w: io.Discard}
	}
	fd := int(w.Fd())
	isTTY := term.IsTerminal(fd)
	useColor := isTTY && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	var restoreVT func()
	if isTTY {
		restoreVT = enableStderrVT(fd)
	}
	ui := &upgradeUI{
		w:         w,
		isTTY:     isTTY,
		useColor:  useColor,
		restoreVT: restoreVT,
		widthFn: func() int {
			if cols, _, err := term.GetSize(fd); err == nil && cols > 0 {
				return cols
			}
			return 80
		},
	}
	if isTTY {
		ui.stopCh = make(chan struct{})
		ui.doneCh = make(chan struct{})
		go ui.tickLoop()
	}
	return ui
}

func (u *upgradeUI) Close() {
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	u.stopped = true
	stopCh := u.stopCh
	doneCh := u.doneCh
	u.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
		<-doneCh
	}

	u.mu.Lock()
	if u.isTTY && u.lineActive {
		fmt.Fprint(u.w, "\r\x1b[2K")
		u.lineActive = false
	}
	restore := u.restoreVT
	u.restoreVT = nil
	u.mu.Unlock()

	if restore != nil {
		restore()
	}
}

func (u *upgradeUI) OnProgress(ev selfupdate.ProgressEvent) {
	if u.w == io.Discard {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stopped {
		return
	}

	switch ev.Stage {
	case selfupdate.StageChecking:
		u.stage = ev.Stage
		if u.isTTY {
			u.renderTTYLocked()
		} else {
			fmt.Fprintln(u.w, "Checking for updates...")
		}

	case selfupdate.StageResolved:
		u.stage = ev.Stage
		u.assetName = ev.AssetName
		// Wait until StageChecksum before printing resolved banner so check-only /
		// up-to-date runs output only one crisp final line.

	case selfupdate.StageChecksum:
		if !u.resolvedShown && ev.TargetVersion != "" {
			u.resolvedShown = true
			u.clearLineLocked()
			u.printDoneLocked(fmt.Sprintf("Release %s %s", u.bold(ev.TargetVersion), u.dim("(current: "+ev.CurrentVersion+")")))
		}
		u.stage = ev.Stage
		u.assetName = ev.AssetName
		if u.isTTY {
			u.renderTTYLocked()
		} else {
			fmt.Fprintln(u.w, "Fetching checksums...")
		}

	case selfupdate.StageDownloading:
		now := time.Now()
		if u.stage != selfupdate.StageDownloading {
			u.stage = ev.Stage
			u.assetName = ev.AssetName
			u.dlStart = now
			u.lastSpeedAt = now
			u.lastSpeedByte = 0
			u.emaSpeed = 0
			u.dlLoggedPlain = false
		}
		u.downloaded = ev.Downloaded
		u.total = ev.Total
		if u.dlStart.IsZero() && ev.Downloaded > 0 {
			u.dlStart = now
			u.lastSpeedAt = now
		}
		if dt := now.Sub(u.lastSpeedAt).Seconds(); dt >= 0.15 {
			inst := float64(ev.Downloaded-u.lastSpeedByte) / dt
			if inst >= 0 {
				if u.emaSpeed == 0 {
					u.emaSpeed = inst
				} else {
					u.emaSpeed = 0.3*inst + 0.7*u.emaSpeed
				}
			}
			u.lastSpeedAt = now
			u.lastSpeedByte = ev.Downloaded
		}
		if u.isTTY {
			u.renderTTYLocked()
		} else if !u.dlLoggedPlain && (ev.Total > 0 || ev.Downloaded > 0) {
			u.dlLoggedPlain = true
			if ev.Total > 0 {
				fmt.Fprintf(u.w, "Downloading %s (%s)...\n", ev.AssetName, formatBytes(ev.Total))
			} else {
				fmt.Fprintf(u.w, "Downloading %s...\n", ev.AssetName)
			}
		}

	case selfupdate.StageVerifying:
		elapsed := time.Since(u.dlStart)
		u.clearLineLocked()
		dlSummary := fmt.Sprintf("Downloaded %s (%s", ev.AssetName, formatBytes(ev.Downloaded))
		if elapsed >= 100*time.Millisecond {
			avgSpeed := float64(ev.Downloaded) / elapsed.Seconds()
			dlSummary += fmt.Sprintf(" in %s, %s/s", formatDurationShort(elapsed), formatBytes(int64(avgSpeed)))
		}
		dlSummary += ")"
		u.printDoneLocked(dlSummary)
		u.stage = ev.Stage
		if u.isTTY {
			u.renderTTYLocked()
		}

	case selfupdate.StageVerified:
		u.clearLineLocked()
		u.printDoneLocked(fmt.Sprintf("Verified SHA-256 %s", u.dim("("+ev.SHA256Prefix+"...)")))
		u.stage = ev.Stage

	case selfupdate.StageInstalling:
		u.stage = ev.Stage
		if u.isTTY {
			u.renderTTYLocked()
		} else {
			fmt.Fprintln(u.w, "Installing update...")
		}
	}
}

func (u *upgradeUI) PrintResult(res selfupdate.Result, checkOnly bool) {
	u.Close()
	switch {
	case res.Updated:
		fmt.Fprintf(os.Stdout, "%s Updated bdwmtimegate: %s -> %s %s\n",
			u.okMark(), u.dim(res.CurrentVersion), u.bold(res.TargetVersion), u.dim("("+res.Executable+")"))
	case checkOnly && res.UpdateAvailable:
		fmt.Fprintf(os.Stdout, "%s Update available: %s -> %s\n",
			u.infoMark(), u.dim(res.CurrentVersion), u.bold(res.TargetVersion))
	case checkOnly:
		fmt.Fprintf(os.Stdout, "%s bdwmtimegate is up to date (%s)\n", u.okMark(), res.CurrentVersion)
	default:
		fmt.Fprintf(os.Stdout, "%s bdwmtimegate is already up to date (%s)\n", u.okMark(), res.CurrentVersion)
	}
}

func (u *upgradeUI) PrintError(err error) {
	u.Close()
	fmt.Fprintf(os.Stderr, "%s %v\n", u.errMark(), err)
}

func (u *upgradeUI) tickLoop() {
	defer close(u.doneCh)
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-u.stopCh:
			return
		case <-ticker.C:
			u.mu.Lock()
			if !u.stopped && u.stage != "" {
				u.spinIdx = (u.spinIdx + 1) % len(spinnerFrames)
				u.renderTTYLocked()
			}
			u.mu.Unlock()
		}
	}
}

func (u *upgradeUI) clearLineLocked() {
	if u.isTTY && u.lineActive {
		fmt.Fprint(u.w, "\r\x1b[2K")
		u.lineActive = false
	}
}

func (u *upgradeUI) printDoneLocked(msg string) {
	fmt.Fprintf(u.w, "%s %s\n", u.okMark(), msg)
}

func (u *upgradeUI) renderTTYLocked() {
	spin := u.cyan(spinnerFrames[u.spinIdx])
	var line string
	switch u.stage {
	case selfupdate.StageChecking:
		line = fmt.Sprintf("%s Checking for updates...", spin)
	case selfupdate.StageChecksum:
		line = fmt.Sprintf("%s Fetching checksums.txt...", spin)
	case selfupdate.StageDownloading:
		line = u.formatDownloadLineLocked(spin)
	case selfupdate.StageVerifying:
		line = fmt.Sprintf("%s Verifying SHA-256...", spin)
	case selfupdate.StageInstalling:
		line = fmt.Sprintf("%s Installing update...", spin)
	default:
		return
	}
	fmt.Fprintf(u.w, "\r\x1b[2K%s", line)
	u.lineActive = true
}

func (u *upgradeUI) formatDownloadLineLocked(spin string) string {
	cols := 80
	if u.widthFn != nil {
		cols = u.widthFn()
	}
	speed := u.emaSpeed
	if speed <= 0 && !u.dlStart.IsZero() && u.downloaded > 0 {
		if dt := time.Since(u.dlStart).Seconds(); dt > 0.05 {
			speed = float64(u.downloaded) / dt
		}
	}

	if u.total <= 0 {
		if u.downloaded <= 0 {
			return fmt.Sprintf("%s Downloading %s...", spin, u.assetName)
		}
		if speed > 0 {
			return fmt.Sprintf("%s Downloading %s  %s  %s",
				spin, u.assetName, formatBytes(u.downloaded), u.dim(formatBytes(int64(speed))+"/s"))
		}
		return fmt.Sprintf("%s Downloading %s  %s", spin, u.assetName, formatBytes(u.downloaded))
	}

	pct := float64(u.downloaded) / float64(u.total)
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}

	meta := fmt.Sprintf(" %3.0f%%  %s / %s", pct*100, formatBytes(u.downloaded), formatBytes(u.total))
	if speed > 0 {
		meta += fmt.Sprintf("  %s/s", formatBytes(int64(speed)))
		if rem := u.total - u.downloaded; rem > 0 {
			eta := time.Duration(float64(rem)/speed*float64(time.Second)) + 500*time.Millisecond
			meta += "  ETA " + formatDurationShort(eta)
		}
	}

	prefix := "Downloading "
	barWidth := cols - len(prefix) - len(meta) - 6
	if barWidth > 28 {
		barWidth = 28
	}
	if barWidth < 10 {
		return fmt.Sprintf("%s %s%s", spin, prefix, meta)
	}
	bar := u.renderBar(pct, barWidth)
	return fmt.Sprintf("%s %s%s%s", spin, prefix, bar, u.dim(meta))
}

func (u *upgradeUI) renderBar(pct float64, width int) string {
	filled := int(pct*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	left := strings.Repeat("━", filled)
	right := strings.Repeat("━", width-filled)
	if !u.useColor {
		return "[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]"
	}
	return "\x1b[36m" + left + "\x1b[90m" + right + "\x1b[0m"
}

func (u *upgradeUI) okMark() string {
	if u.useColor {
		return "\x1b[32m✓\x1b[0m"
	}
	if u.isTTY {
		return "✓"
	}
	return "ok:"
}

func (u *upgradeUI) infoMark() string {
	if u.useColor {
		return "\x1b[36m•\x1b[0m"
	}
	if u.isTTY {
		return "•"
	}
	return "info:"
}

func (u *upgradeUI) errMark() string {
	if u.useColor {
		return "\x1b[31m✗\x1b[0m"
	}
	if u.isTTY {
		return "✗"
	}
	return "error:"
}

func (u *upgradeUI) cyan(s string) string {
	if !u.useColor {
		return s
	}
	return "\x1b[36m" + s + "\x1b[0m"
}

func (u *upgradeUI) bold(s string) string {
	if !u.useColor {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}

func (u *upgradeUI) dim(s string) string {
	if !u.useColor {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatDurationShort(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%dm%02ds", mins, secs)
}
