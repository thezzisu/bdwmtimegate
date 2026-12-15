package termio

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sync"
)

// Telnet protocol constants (RFC 854, 857, 858, 1073).
const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	se   = 240

	optEcho = 1
	optSGA  = 3
	optNAWS = 31
)

// TelnetConn wraps a raw TCP connection with minimal RFC 854 negotiation and
// IAC filtering so FTerm, CTerm, STerm, FQTerm, Welly, and telnet(1) work
// cleanly in character-at-a-time raw mode.
type TelnetConn struct {
	conn     net.Conn
	br       *bufio.Reader
	wmu      sync.Mutex
	onResize func(rows, cols int)
}

// NewTelnetConn initiates server-side ECHO, Suppress-Go-Ahead, and NAWS negotiation.
func NewTelnetConn(conn net.Conn, onResize func(rows, cols int)) *TelnetConn {
	tc := &TelnetConn{
		conn:     conn,
		br:       bufio.NewReaderSize(conn, 256),
		onResize: onResize,
	}
	// Request character-at-a-time mode with server echo and window size updates.
	_, _ = conn.Write([]byte{
		iac, will, optEcho,
		iac, will, optSGA,
		iac, do, optSGA,
		iac, do, optNAWS,
	})
	return tc
}

func (tc *TelnetConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n := 0
	for n < len(p) {
		b, err := tc.br.ReadByte()
		if err != nil {
			if n > 0 {
				return n, nil
			}
			return 0, err
		}
		if b != iac {
			p[n] = b
			n++
			if tc.br.Buffered() == 0 {
				return n, nil
			}
			continue
		}
		cmd, err := tc.br.ReadByte()
		if err != nil {
			if n > 0 {
				return n, nil
			}
			return 0, err
		}
		switch cmd {
		case iac:
			p[n] = iac
			n++
		case will, wont, do, dont:
			_, _ = tc.br.ReadByte()
		case sb:
			tc.readSubnegotiation()
		}
	}
	return n, nil
}

func (tc *TelnetConn) readSubnegotiation() {
	var sub []byte
	for len(sub) < 64 {
		b, err := tc.br.ReadByte()
		if err != nil {
			return
		}
		if b == iac {
			next, err := tc.br.ReadByte()
			if err != nil {
				return
			}
			if next == se {
				break
			}
			if next == iac {
				sub = append(sub, iac)
			}
			continue
		}
		sub = append(sub, b)
	}
	if len(sub) == 5 && sub[0] == optNAWS && tc.onResize != nil {
		cols := int(binary.BigEndian.Uint16(sub[1:3]))
		rows := int(binary.BigEndian.Uint16(sub[3:5]))
		tc.onResize(rows, cols)
	}
}

func (tc *TelnetConn) Write(p []byte) (int, error) {
	tc.wmu.Lock()
	defer tc.wmu.Unlock()
	// Escape any 0xFF byte as IAC IAC per RFC 854.
	if !containsByte(p, iac) {
		return tc.conn.Write(p)
	}
	out := make([]byte, 0, len(p)+8)
	for _, b := range p {
		out = append(out, b)
		if b == iac {
			out = append(out, iac)
		}
	}
	_, err := tc.conn.Write(out)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (tc *TelnetConn) Close() error { return tc.conn.Close() }

func containsByte(b []byte, target byte) bool {
	for _, x := range b {
		if x == target {
			return true
		}
	}
	return false
}

var _ io.ReadWriteCloser = (*TelnetConn)(nil)
