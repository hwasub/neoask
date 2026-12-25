package executor

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// commandOutput carries one output stream of a running command. The child gets
// the terminal itself, or a pipe or pseudo-terminal that is copied and captured.
type commandOutput struct {
	child *os.File
	pipe  *os.File
	// terminal is set when pipe belongs to a pseudo-terminal standing in for it.
	terminal   *os.File
	stopResize func()
	capture    *capturingWriter
	done       chan struct{}
}

func openOutput(dst io.Writer, maxBytes int, needsTerminal, keepColor bool) (*commandOutput, error) {
	out := &commandOutput{capture: newCapturingWriter(dst, maxBytes)}
	var err error
	if file, ok := dst.(*os.File); ok && (needsTerminal || keepColor) && term.IsTerminal(file.Fd()) {
		if needsTerminal {
			out.child = file
			return out, nil
		}
		if out.pipe, out.child, err = openPty(file); err == nil {
			out.terminal = file
			return out, nil
		}
	}
	out.pipe, out.child, err = os.Pipe()
	return out, err
}

func (o *commandOutput) abandon() {
	if o.pipe != nil {
		_ = o.pipe.Close()
		_ = o.child.Close()
	}
}

func (o *commandOutput) start() {
	if o.pipe == nil {
		return
	}
	_ = o.child.Close()
	if o.terminal != nil {
		o.stopResize = followSize(o.terminal, o.pipe)
	}
	o.done = make(chan struct{})
	go func() {
		defer close(o.done)
		_, _ = io.Copy(o.capture, o.pipe)
		_ = o.pipe.Close()
	}()
}

// finish waits for the remaining output after the command has ended. It gives
// up once the pipe has been quiet for a while, because a process left running
// in the background may keep it open.
func (o *commandOutput) finish() {
	if o.pipe == nil {
		return
	}
	if o.stopResize != nil {
		o.stopResize()
	}
	ended := time.Now()
	poll := time.NewTicker(lingeringOutputWait / 10)
	defer poll.Stop()
	for {
		select {
		case <-o.done:
			return
		case <-poll.C:
			if o.capture.quietSince(ended) >= lingeringOutputWait {
				_ = o.pipe.Close()
				return
			}
		}
	}
}

// plainPreview removes terminal control sequences and keeps only the final
// state of lines that were redrawn with carriage returns.
func plainPreview(text string) string {
	lines := strings.Split(strings.ReplaceAll(ansi.Strip(text), "\r\n", "\n"), "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		lines[i] = line[strings.LastIndexByte(line, '\r')+1:]
	}
	return strings.Join(lines, "\n")
}

// dropRedrawn shortens captured output that contains control sequences and
// overwritten lines, which progress displays produce in quantity. The unfinished
// last line is kept as it is, because the next write continues it.
func dropRedrawn(captured []byte) []byte {
	if !bytes.ContainsAny(captured, "\r\x1b") {
		return captured
	}
	end := bytes.LastIndexAny(captured, "\r\n") + 1
	if end == 0 {
		return captured
	}
	finished := []byte(plainPreview(string(captured[:end])))
	if captured[end-1] == '\r' {
		finished = append(finished, '\r')
	}
	return append(finished, captured[end:]...)
}

// capturingWriter is an io.Writer that fans out to a destination and stores
// up to maxBytes of output for later access.
type capturingWriter struct {
	mu        sync.Mutex
	dst       io.Writer
	max       int
	cap       []byte
	overage   int
	writing   bool
	lastWrite time.Time
}

func newCapturingWriter(dst io.Writer, max int) *capturingWriter {
	if max < 0 {
		max = 0
	}
	return &capturingWriter{dst: dst, max: max, cap: make([]byte, 0, max)}
}

// Write fans out to the destination and captures up to max bytes.
func (w *capturingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writing = true
	w.mu.Unlock()
	n, err := w.dst.Write(p)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writing, w.lastWrite = false, time.Now()
	if len(w.cap)+n > w.max {
		w.cap = dropRedrawn(w.cap)
	}
	kept := min(n, w.max-len(w.cap))
	w.cap = append(w.cap, p[:kept]...)
	w.overage += n - kept
	return n, err
}

// quietSince returns how long no output has arrived, counting from start at
// the earliest. A write that is still blocked counts as activity.
func (w *capturingWriter) quietSince(start time.Time) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.writing {
		return 0
	}
	if w.lastWrite.After(start) {
		start = w.lastWrite
	}
	return time.Since(start)
}

func (w *capturingWriter) captured() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.cap...)
}

func (w *capturingWriter) truncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.overage > 0
}
