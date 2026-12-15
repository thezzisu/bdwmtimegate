//go:build windows

package main

import "golang.org/x/sys/windows"

func enableStderrVT(fd int) func() {
	h := windows.Handle(fd)
	var orig uint32
	if err := windows.GetConsoleMode(h, &orig); err != nil {
		return func() {}
	}
	if err := windows.SetConsoleMode(h, orig|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return func() {}
	}
	return func() {
		_ = windows.SetConsoleMode(h, orig)
	}
}
