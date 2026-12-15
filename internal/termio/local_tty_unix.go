//go:build !windows

package termio

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

func prepareLocalConsole(_ int) (func(), error) {
	return func() {}, nil
}

func watchLocalResize(outFD int, onResize func(rows, cols int)) func() {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGWINCH)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ch:
				if cols, rows, err := term.GetSize(outFD); err == nil && cols > 0 && rows > 0 {
					onResize(rows, cols)
				}
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}
