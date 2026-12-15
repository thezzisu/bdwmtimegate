package termio

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"golang.org/x/term"
)

// ErrNotTerminal is returned when direct TTY mode is started without an
// interactive stdin/stdout terminal.
var ErrNotTerminal = errors.New("standard input/output is not an interactive terminal")

type stdioRWC struct {
	in      *os.File
	out     *os.File
	onClose func()
}

func (s *stdioRWC) Read(p []byte) (int, error)  { return s.in.Read(p) }
func (s *stdioRWC) Write(p []byte) (int, error) { return s.out.Write(p) }
func (s *stdioRWC) Close() error {
	if s.onClose != nil {
		s.onClose()
	}
	return nil
}

// OpenLocalTTY puts the current interactive terminal into raw mode and returns
// a VT100 Terminal bound directly to stdin/stdout plus an idempotent cleanup
// function that restores the original terminal state.
func OpenLocalTTY(encoding string) (*Terminal, func(), error) {
	inFD := int(os.Stdin.Fd())
	outFD := int(os.Stdout.Fd())
	if !term.IsTerminal(inFD) || !term.IsTerminal(outFD) {
		return nil, nil, ErrNotTerminal
	}

	restoreConsole, err := prepareLocalConsole(outFD)
	if err != nil {
		return nil, nil, fmt.Errorf("prepare local console: %w", err)
	}

	oldState, err := term.MakeRaw(inFD)
	if err != nil {
		restoreConsole()
		return nil, nil, fmt.Errorf("enable raw terminal mode: %w", err)
	}

	var (
		once       sync.Once
		stopResize func()
	)
	cleanup := func() {
		once.Do(func() {
			if stopResize != nil {
				stopResize()
			}
			// Restore cursor visibility and reset SGR attributes before leaving raw mode.
			_, _ = os.Stdout.WriteString("\x1b[?25h\x1b[0m")
			_ = term.Restore(inFD, oldState)
			restoreConsole()
		})
	}

	rw := &stdioRWC{
		in:      os.Stdin,
		out:     os.Stdout,
		onClose: cleanup,
	}
	t := NewTerminal(rw, encoding)
	if cols, rows, err := term.GetSize(outFD); err == nil && cols > 0 && rows > 0 {
		t.SetSize(rows, cols)
	}
	stopResize = watchLocalResize(outFD, func(rows, cols int) {
		t.SetSize(rows, cols)
	})
	return t, cleanup, nil
}
