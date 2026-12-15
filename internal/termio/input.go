package termio

import (
	"bufio"
	"io"
	"time"
	"unicode/utf8"

	"github.com/thezzisu/bdwmtimegate/internal/codec"
)

// KeyType identifies a parsed terminal keystroke.
type KeyType int

const (
	KeyNone KeyType = iota
	KeyRune
	KeyEnter
	KeyBackspace
	KeyTab
	KeyEsc
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyDelete
	KeyCtrl // Rune holds uppercase letter 'A'..'Z'
	KeyEOF
)

// Key represents one parsed terminal input event.
type Key struct {
	Type KeyType
	Rune rune
}

// IsChar reports whether k is the exact rune r.
func (k Key) IsChar(r rune) bool {
	return k.Type == KeyRune && k.Rune == r
}

// IsCtrl reports whether k is Ctrl-<letter> (case-insensitive).
func (k Key) IsCtrl(letter rune) bool {
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	return k.Type == KeyCtrl && k.Rune == letter
}

type byteEvent struct {
	b   byte
	err error
}

// KeyReader reads terminal bytes from an io.Reader in a background goroutine so
// escape sequence timeouts work reliably on SSH channels and pipes alike.
type KeyReader struct {
	ch       chan byteEvent
	encoding func() string
	pending  []byte
}

// NewKeyReader starts reading raw bytes from r. encodingFn returns the current
// encoding ("utf-8" or "gb18030").
func NewKeyReader(r io.Reader, encodingFn func() string) *KeyReader {
	kr := &KeyReader{
		ch:       make(chan byteEvent, 256),
		encoding: encodingFn,
	}
	go func() {
		br := bufio.NewReaderSize(r, 256)
		for {
			b, err := br.ReadByte()
			if err != nil {
				kr.ch <- byteEvent{err: err}
				return
			}
			kr.ch <- byteEvent{b: b}
		}
	}()
	return kr
}

func (kr *KeyReader) readByte() (byte, error) {
	if len(kr.pending) > 0 {
		b := kr.pending[0]
		kr.pending = kr.pending[1:]
		return b, nil
	}
	ev := <-kr.ch
	return ev.b, ev.err
}

func (kr *KeyReader) readByteTimeout(d time.Duration) (byte, bool, error) {
	if len(kr.pending) > 0 {
		b := kr.pending[0]
		kr.pending = kr.pending[1:]
		return b, true, nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case ev := <-kr.ch:
		return ev.b, true, ev.err
	case <-t.C:
		return 0, false, nil
	}
}

func (kr *KeyReader) unread(b byte) {
	kr.pending = append([]byte{b}, kr.pending...)
}

// ReadKey reads and decodes the next logical key event.
func (kr *KeyReader) ReadKey() (Key, error) {
	for {
		b, err := kr.readByte()
		if err != nil {
			return Key{Type: KeyEOF}, err
		}

		switch b {
		case '\r':
			// Swallow optional LF or NUL right after CR (Telnet CRLF/CRNUL).
			if nb, ok, nerr := kr.readByteTimeout(10 * time.Millisecond); ok && nerr == nil {
				if nb != '\n' && nb != 0 {
					kr.unread(nb)
				}
			}
			return Key{Type: KeyEnter}, nil
		case '\n':
			return Key{Type: KeyEnter}, nil
		case '\t':
			return Key{Type: KeyTab}, nil
		case 0x7f, 0x08:
			return Key{Type: KeyBackspace}, nil
		case 0x1b:
			return kr.readEscape()
		}

		if b >= 1 && b <= 26 {
			return Key{Type: KeyCtrl, Rune: rune('A' + b - 1)}, nil
		}
		if b < 0x20 {
			continue
		}
		if b < 0x80 {
			return Key{Type: KeyRune, Rune: rune(b)}, nil
		}

		// Multibyte character in either UTF-8 or GB18030.
		if kr.encoding != nil && kr.encoding() == codec.EncodingGB18030 {
			return kr.readGB18030(b)
		}
		return kr.readUTF8(b)
	}
}

func (kr *KeyReader) readEscape() (Key, error) {
	b1, ok, err := kr.readByteTimeout(40 * time.Millisecond)
	if err != nil {
		return Key{Type: KeyEsc}, nil
	}
	if !ok {
		return Key{Type: KeyEsc}, nil
	}
	if b1 != '[' && b1 != 'O' {
		kr.unread(b1)
		return Key{Type: KeyEsc}, nil
	}
	b2, ok, err := kr.readByteTimeout(40 * time.Millisecond)
	if err != nil || !ok {
		return Key{Type: KeyEsc}, nil
	}
	if b1 == 'O' {
		switch b2 {
		case 'A':
			return Key{Type: KeyUp}, nil
		case 'B':
			return Key{Type: KeyDown}, nil
		case 'C':
			return Key{Type: KeyRight}, nil
		case 'D':
			return Key{Type: KeyLeft}, nil
		case 'H':
			return Key{Type: KeyHome}, nil
		case 'F':
			return Key{Type: KeyEnd}, nil
		}
		return Key{Type: KeyEsc}, nil
	}

	// CSI sequence: ESC [ ...
	switch b2 {
	case 'A':
		return Key{Type: KeyUp}, nil
	case 'B':
		return Key{Type: KeyDown}, nil
	case 'C':
		return Key{Type: KeyRight}, nil
	case 'D':
		return Key{Type: KeyLeft}, nil
	case 'H':
		return Key{Type: KeyHome}, nil
	case 'F':
		return Key{Type: KeyEnd}, nil
	}

	// Numeric CSI sequence such as ESC [ 5 ~ (PgUp), ESC [ 3 ~ (Delete), ESC [ 1 ~ (Home).
	seq := []byte{b2}
	for len(seq) < 8 {
		nb, ok, err := kr.readByteTimeout(40 * time.Millisecond)
		if err != nil || !ok {
			break
		}
		seq = append(seq, nb)
		if nb >= 0x40 && nb <= 0x7e {
			break
		}
	}
	switch string(seq) {
	case "1~", "7~":
		return Key{Type: KeyHome}, nil
	case "4~", "8~":
		return Key{Type: KeyEnd}, nil
	case "3~":
		return Key{Type: KeyDelete}, nil
	case "5~":
		return Key{Type: KeyPgUp}, nil
	case "6~":
		return Key{Type: KeyPgDn}, nil
	case "1;5A":
		return Key{Type: KeyUp}, nil
	case "1;5B":
		return Key{Type: KeyDown}, nil
	case "1;5C":
		return Key{Type: KeyRight}, nil
	case "1;5D":
		return Key{Type: KeyLeft}, nil
	}
	return Key{Type: KeyEsc}, nil
}

func (kr *KeyReader) readUTF8(first byte) (Key, error) {
	buf := []byte{first}
	need := 2
	switch {
	case first&0xE0 == 0xC0:
		need = 2
	case first&0xF0 == 0xE0:
		need = 3
	case first&0xF8 == 0xF0:
		need = 4
	default:
		return Key{Type: KeyRune, Rune: utf8.RuneError}, nil
	}
	for len(buf) < need {
		nb, ok, err := kr.readByteTimeout(100 * time.Millisecond)
		if err != nil || !ok {
			break
		}
		buf = append(buf, nb)
	}
	r, _ := utf8.DecodeRune(buf)
	return Key{Type: KeyRune, Rune: r}, nil
}

func (kr *KeyReader) readGB18030(first byte) (Key, error) {
	buf := []byte{first}
	b2, ok, err := kr.readByteTimeout(100 * time.Millisecond)
	if err != nil || !ok {
		return Key{Type: KeyRune, Rune: '?'}, nil
	}
	buf = append(buf, b2)
	// 4-byte GB18030 sequence has second byte in 0x30..0x39.
	if b2 >= 0x30 && b2 <= 0x39 {
		for len(buf) < 4 {
			nb, ok, err := kr.readByteTimeout(100 * time.Millisecond)
			if err != nil || !ok {
				break
			}
			buf = append(buf, nb)
		}
	}
	s := codec.DecodeGB18030(buf)
	r, _ := utf8.DecodeRuneInString(s)
	return Key{Type: KeyRune, Rune: r}, nil
}
