//go:build !windows

package tui

import (
	"os"
	"os/signal"
	"syscall"
)

// onHangup calls kill on the first SIGHUP (the terminal window closed)
// until the returned stop is called. Bubble Tea traps only SIGINT and
// SIGTERM: without this a SIGHUP ends rex before runProgram cleans up.
func onHangup(kill func()) (stop func()) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP)
	done := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		select {
		case <-sig:
			kill()
		case <-done:
		}
	}()
	return func() {
		signal.Stop(sig)
		close(done)
		<-ended
	}
}
