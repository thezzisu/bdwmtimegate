package codec

import (
	"bytes"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	EncodingUTF8    = "utf-8"
	EncodingGB18030 = "gb18030"
)

var (
	cjkCondition  = &runewidth.Condition{EastAsianWidth: true}
	utf8Condition = &runewidth.Condition{EastAsianWidth: false}
)

func conditionFor(encoding string) *runewidth.Condition {
	if encoding == EncodingGB18030 {
		return cjkCondition
	}
	return utf8Condition
}

// RuneWidthFor returns the terminal column width of r under encoding.
func RuneWidthFor(r rune, encoding string) int {
	if r == '\t' {
		return 4
	}
	if r < 0x20 || r == 0x7f {
		return 0
	}
	w := conditionFor(encoding).RuneWidth(r)
	if w < 0 {
		return 0
	}
	return w
}

// RuneWidth returns the terminal column width of a rune using standard UTF-8
// Unicode width rules.
func RuneWidth(r rune) int {
	return RuneWidthFor(r, EncodingUTF8)
}

// StringWidthFor returns the visible column width of s under encoding, ignoring
// ANSI CSI SGR escape sequences.
func StringWidthFor(s, encoding string) int {
	w := 0
	inEsc := false
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			inEsc = true
			i += 2
			continue
		}
		if inEsc {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				inEsc = false
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		w += RuneWidthFor(r, encoding)
		i += sz
	}
	return w
}

// StringWidth returns the visible column width of s, ignoring ANSI CSI SGR
// escape sequences.
func StringWidth(s string) int {
	return StringWidthFor(s, EncodingUTF8)
}

// TruncateWidthFor truncates s (which may contain ANSI CSI sequences) so that its
// visible display width under encoding does not exceed maxCols.
func TruncateWidthFor(s string, maxCols int, encoding string) string {
	if maxCols <= 0 {
		return ""
	}
	var out strings.Builder
	w := 0
	inEsc := false
	usedEsc := false
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			inEsc = true
			usedEsc = true
			out.WriteString("\x1b[")
			i += 2
			continue
		}
		if inEsc {
			out.WriteByte(s[i])
			if s[i] >= 0x40 && s[i] <= 0x7e {
				inEsc = false
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		rw := RuneWidthFor(r, encoding)
		if w+rw > maxCols {
			if usedEsc {
				out.WriteString("\x1b[m")
			}
			return out.String()
		}
		out.WriteString(s[i : i+sz])
		w += rw
		i += sz
	}
	return out.String()
}

// TruncateWidth truncates s (which may contain ANSI CSI sequences) so that its
// visible display width does not exceed maxCols, preserving ANSI sequences and
// appending a reset if truncated inside an escape state.
func TruncateWidth(s string, maxCols int) string {
	return TruncateWidthFor(s, maxCols, EncodingUTF8)
}

// PadRight truncates or right-pads s with spaces to exactly width columns.
func PadRight(s string, width int) string {
	t := TruncateWidth(s, width)
	w := StringWidth(t)
	if w < width {
		return t + strings.Repeat(" ", width-w)
	}
	return t
}

// PadLeft truncates or left-pads s with spaces to exactly width columns.
func PadLeft(s string, width int) string {
	t := TruncateWidth(s, width)
	w := StringWidth(t)
	if w < width {
		return strings.Repeat(" ", width-w) + t
	}
	return t
}

// Center centers s inside width columns.
func Center(s string, width int) string {
	t := TruncateWidth(s, width)
	w := StringWidth(t)
	if w >= width {
		return t
	}
	left := (width - w) / 2
	right := width - w - left
	return strings.Repeat(" ", left) + t + strings.Repeat(" ", right)
}

// WrapANSILines wraps text containing ANSI SGR sequences into physical lines of
// at most cols display columns. Active SGR state is re-emitted at the start of
// wrapped continuation lines.
func WrapANSILines(text string, cols int) []string {
	if cols < 2 {
		cols = 80
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	activeSGR := ""

	for _, line := range rawLines {
		if line == "" {
			if activeSGR != "" {
				out = append(out, activeSGR+"\x1b[m")
			} else {
				out = append(out, "")
			}
			continue
		}
		var cur strings.Builder
		if activeSGR != "" {
			cur.WriteString(activeSGR)
		}
		w := 0
		for i := 0; i < len(line); {
			if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
				j := i + 2
				for j < len(line) && !(line[j] >= 0x40 && line[j] <= 0x7e) {
					j++
				}
				if j < len(line) {
					seq := line[i : j+1]
					cur.WriteString(seq)
					if line[j] == 'm' {
						if seq == "\x1b[m" || seq == "\x1b[0m" {
							activeSGR = ""
						} else {
							activeSGR = seq
						}
					}
					i = j + 1
					continue
				}
			}
			r, sz := utf8.DecodeRuneInString(line[i:])
			if r == '\t' {
				spaces := 4 - (w % 4)
				if w+spaces > cols {
					if activeSGR != "" {
						cur.WriteString("\x1b[m")
					}
					out = append(out, cur.String())
					cur.Reset()
					if activeSGR != "" {
						cur.WriteString(activeSGR)
					}
					w = 0
					spaces = 4
				}
				cur.WriteString(strings.Repeat(" ", spaces))
				w += spaces
				i += sz
				continue
			}
			rw := RuneWidth(r)
			if w+rw > cols && w > 0 {
				if activeSGR != "" {
					cur.WriteString("\x1b[m")
				}
				out = append(out, cur.String())
				cur.Reset()
				if activeSGR != "" {
					cur.WriteString(activeSGR)
				}
				w = 0
			}
			cur.WriteString(line[i : i+sz])
			w += rw
			i += sz
		}
		if activeSGR != "" {
			cur.WriteString("\x1b[m")
		}
		out = append(out, cur.String())
	}
	return out
}

// StripANSI removes ANSI CSI escape sequences from s.
func StripANSI(s string) string {
	var out strings.Builder
	inEsc := false
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			inEsc = true
			i++
			continue
		}
		if inEsc {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				inEsc = false
			}
			continue
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// EncodeOutput converts UTF-8 bytes into the requested terminal encoding.
func EncodeOutput(utf8Bytes []byte, encoding string) []byte {
	if encoding != EncodingGB18030 {
		return utf8Bytes
	}
	enc := simplifiedchinese.GB18030.NewEncoder()
	r := transform.NewReader(bytes.NewReader(utf8Bytes), enc)
	out, err := io.ReadAll(r)
	if err != nil {
		// Fall back rune-by-rune replacing unencodable sequences with '?'.
		var buf bytes.Buffer
		for len(utf8Bytes) > 0 {
			rn, sz := utf8.DecodeRune(utf8Bytes)
			chunk := utf8Bytes[:sz]
			utf8Bytes = utf8Bytes[sz:]
			if b, _, e := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), chunk); e == nil {
				buf.Write(b)
			} else if rn < 0x80 {
				buf.WriteByte(byte(rn))
			} else {
				buf.WriteByte('?')
			}
		}
		return buf.Bytes()
	}
	return out
}

// DecodeGB18030 converts a GB18030 byte slice into UTF-8.
func DecodeGB18030(b []byte) string {
	dec := simplifiedchinese.GB18030.NewDecoder()
	out, _, err := transform.Bytes(dec, b)
	if err != nil {
		return string(b)
	}
	return string(out)
}
