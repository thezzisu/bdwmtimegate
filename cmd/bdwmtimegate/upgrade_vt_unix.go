//go:build !windows

package main

func enableStderrVT(_ int) func() {
	return func() {}
}
