//go:build !windows

package executor

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// openPty returns a pseudo-terminal of the same size as terminal: what the
// command writes to child arrives unchanged on parent.
func openPty(terminal *os.File) (parent, child *os.File, err error) {
	parent, child, err = pty.Open()
	if err != nil {
		return nil, nil, err
	}
	// The real terminal translates line endings, so this one must not.
	if _, err = term.MakeRaw(child.Fd()); err == nil {
		err = pty.InheritSize(terminal, parent)
	}
	if err != nil {
		_ = parent.Close()
		_ = child.Close()
		return nil, nil, err
	}
	return parent, child, nil
}

// followSize keeps parent as large as terminal until stop is called.
func followSize(terminal, parent *os.File) (stop func()) {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-resized:
				_ = pty.InheritSize(terminal, parent)
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(resized)
		close(done)
	}
}
