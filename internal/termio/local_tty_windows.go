//go:build windows

package termio

import (
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

func prepareLocalConsole(outFD int) (func(), error) {
	h := windows.Handle(outFD)
	var origMode uint32
	if err := windows.GetConsoleMode(h, &origMode); err != nil {
		return func() {}, nil
	}
	newMode := origMode | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING | windows.DISABLE_NEWLINE_AUTO_RETURN
	if err := windows.SetConsoleMode(h, newMode); err != nil {
		// Fallback to just VT processing if DISABLE_NEWLINE_AUTO_RETURN is unsupported.
		newMode = origMode | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
		if err2 := windows.SetConsoleMode(h, newMode); err2 != nil {
			return func() {}, nil
		}
	}
	return func() {
		_ = windows.SetConsoleMode(h, origMode)
	}, nil
}

func watchLocalResize(outFD int, onResize func(rows, cols int)) func() {
	done := make(chan struct{})
	lastCols, lastRows, _ := term.GetSize(outFD)
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if cols, rows, err := term.GetSize(outFD); err == nil && cols > 0 && rows > 0 {
					if cols != lastCols || rows != lastRows {
						lastCols, lastRows = cols, rows
						onResize(rows, cols)
					}
				}
			}
		}
	}()
	return func() {
		close(done)
	}
}
