package termio

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
)

// Terminal provides VT100/ANSI screen primitives and live UTF-8/GB18030
// transcoding over any bidirectional stream (SSH channel, Telnet socket, or pipe).
type Terminal struct {
	rw       io.ReadWriteCloser
	kr       *KeyReader
	mu       sync.RWMutex
	rows     int
	cols     int
	encoding string
	buf      bytes.Buffer
}

// NewTerminal wraps rw as an 80x24 VT100 terminal.
func NewTerminal(rw io.ReadWriteCloser, encoding string) *Terminal {
	if encoding != codec.EncodingGB18030 {
		encoding = codec.EncodingUTF8
	}
	t := &Terminal{
		rw:       rw,
		rows:     24,
		cols:     80,
		encoding: encoding,
	}
	t.kr = NewKeyReader(rw, t.Encoding)
	return t
}

func (t *Terminal) Close() error { return t.rw.Close() }

func (t *Terminal) Size() (rows, cols int) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.rows, t.cols
}

func (t *Terminal) SetSize(rows, cols int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if rows >= 12 && rows <= 200 {
		t.rows = rows
	}
	if cols >= 40 && cols <= 300 {
		t.cols = cols
	}
}

func (t *Terminal) Encoding() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.encoding
}

func (t *Terminal) SetEncoding(enc string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if enc == codec.EncodingGB18030 {
		t.encoding = codec.EncodingGB18030
	} else {
		t.encoding = codec.EncodingUTF8
	}
}

func (t *Terminal) ToggleEncoding() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.encoding == codec.EncodingGB18030 {
		t.encoding = codec.EncodingUTF8
	} else {
		t.encoding = codec.EncodingGB18030
	}
	return t.encoding
}

// Write queues UTF-8 text (converting lone LF to CRLF) into the output buffer.
func (t *Terminal) Write(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", "\r\n")
	t.buf.WriteString(s)
}

// WriteRaw queues raw escape bytes without newline translation.
func (t *Terminal) WriteRaw(s string) {
	t.buf.WriteString(s)
}

func (t *Terminal) Clear() {
	t.buf.WriteString("\x1b[m\x1b[2J\x1b[H")
}

// Move positions the cursor at 0-based (row, col).
func (t *Terminal) Move(row, col int) {
	if row < 0 {
		row = 0
	}
	if col < 0 {
		col = 0
	}
	fmt.Fprintf(&t.buf, "\x1b[%d;%dH", row+1, col+1)
}

func (t *Terminal) ClearEOL() {
	t.buf.WriteString("\x1b[K")
}

func (t *Terminal) ClearToBottom() {
	t.buf.WriteString("\x1b[J")
}

// Flush transcodes the buffered UTF-8 screen frame into the active encoding and
// writes it to the underlying transport.
func (t *Terminal) Flush() error {
	if t.buf.Len() == 0 {
		return nil
	}
	data := codec.EncodeOutput(t.buf.Bytes(), t.Encoding())
	t.buf.Reset()
	_, err := t.rw.Write(data)
	return err
}

func (t *Terminal) ReadKey() (Key, error) {
	return t.kr.ReadKey()
}

// DrawHeadline renders the classic BDWM blue top bar on row 0.
func (t *Terminal) DrawHeadline(left, middle, right string) {
	_, cols := t.Size()
	enc := t.Encoding()
	t.Move(0, 0)
	lw := codec.StringWidthFor(left, enc)
	mw := codec.StringWidthFor(middle, enc)
	rw := codec.StringWidthFor(right, enc)

	midStart := (cols - mw) / 2
	if midStart < lw+1 {
		midStart = lw + 1
	}
	rightStart := cols - rw
	if rightStart < midStart+mw+1 {
		rightStart = midStart + mw + 1
	}

	var b strings.Builder
	b.WriteString("\x1b[1;44;33m")
	b.WriteString(codec.TruncateWidthFor(left, cols, enc))
	cur := lw
	if cur < midStart {
		b.WriteString(strings.Repeat(" ", midStart-cur))
		cur = midStart
	}
	if cur < cols {
		b.WriteString("\x1b[1;44;37m")
		midFit := codec.TruncateWidthFor(middle, cols-cur, enc)
		b.WriteString(midFit)
		cur += codec.StringWidthFor(midFit, enc)
	}
	b.WriteString("\x1b[1;44;33m")
	if cur < rightStart && rightStart < cols {
		b.WriteString(strings.Repeat(" ", rightStart-cur))
		cur = rightStart
	}
	if cur < cols && right != "" {
		rFit := codec.TruncateWidthFor(right, cols-cur, enc)
		b.WriteString(rFit)
		cur += codec.StringWidthFor(rFit, enc)
	}
	if cur < cols {
		b.WriteString(strings.Repeat(" ", cols-cur))
	}
	b.WriteString("\x1b[m")
	t.WriteRaw(b.String())
}

// DrawTailline renders a full-width blue status line on the bottom row.
func (t *Terminal) DrawTailline(content string) {
	rows, cols := t.Size()
	enc := t.Encoding()
	t.Move(rows-1, 0)
	fit := codec.TruncateWidthFor(content, cols, enc)
	w := codec.StringWidthFor(fit, enc)
	t.WriteRaw("\x1b[1;44;33m")
	t.WriteRaw(fit)
	if w < cols {
		t.WriteRaw("\x1b[1;44;33m" + strings.Repeat(" ", cols-w))
	}
	t.WriteRaw("\x1b[m")
}

// ReadLine prompts for a single line at (row, col) and returns (value, accepted, err).
// Pressing Esc or Ctrl-C cancels and returns accepted=false.
func (t *Terminal) ReadLine(row, col int, prompt, initial string, maxCols int, password bool) (string, bool, error) {
	_, cols := t.Size()
	if maxCols <= 0 || col+codec.StringWidth(prompt)+maxCols > cols {
		maxCols = cols - col - codec.StringWidth(prompt) - 1
	}
	if maxCols < 4 {
		maxCols = 4
	}
	runes := []rune(initial)

	render := func() error {
		t.Move(row, col)
		t.WriteRaw(prompt)
		var shown string
		if password {
			shown = strings.Repeat("*", len(runes))
		} else {
			shown = string(runes)
		}
		// Keep tail visible if wider than maxCols.
		for codec.StringWidth(shown) > maxCols && len(shown) > 0 {
			rs := []rune(shown)
			shown = string(rs[1:])
		}
		t.WriteRaw(shown)
		t.ClearEOL()
		return t.Flush()
	}

	if err := render(); err != nil {
		return "", false, err
	}

	for {
		k, err := t.ReadKey()
		if err != nil {
			return "", false, err
		}
		switch k.Type {
		case KeyEnter:
			return string(runes), true, nil
		case KeyEsc:
			return "", false, nil
		case KeyCtrl:
			if k.Rune == 'C' {
				return "", false, nil
			}
			if k.Rune == 'U' {
				runes = nil
				if err := render(); err != nil {
					return "", false, err
				}
			}
		case KeyBackspace:
			if len(runes) > 0 {
				runes = runes[:len(runes)-1]
				if err := render(); err != nil {
					return "", false, err
				}
			}
		case KeyRune:
			if len(runes) < 256 {
				runes = append(runes, k.Rune)
				if err := render(); err != nil {
					return "", false, err
				}
			}
		}
	}
}

// AskYesNo asks a classic BBS (Y/N) prompt on the bottom line.
func (t *Terminal) AskYesNo(prompt string, defaultYes bool) (bool, error) {
	rows, _ := t.Size()
	def := "N"
	if defaultYes {
		def = "Y"
	}
	val, ok, err := t.ReadLine(rows-1, 0, fmt.Sprintf("\x1b[1;33m%s (Y/N) [%s]: \x1b[m", prompt, def), "", 4, false)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	v := strings.ToUpper(strings.TrimSpace(val))
	if v == "" {
		return defaultYes, nil
	}
	return strings.HasPrefix(v, "Y"), nil
}

// PressAnyKey displays a bottom prompt and waits for one keystroke.
func (t *Terminal) PressAnyKey(msg string) error {
	if msg == "" {
		msg = "按任意键继续..."
	}
	t.DrawTailline("\x1b[1;44;33m  " + msg + "  ")
	if err := t.Flush(); err != nil {
		return err
	}
	_, err := t.ReadKey()
	return err
}
