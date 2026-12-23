package executor

import (
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// commandOutput carries one output stream of a running command. The child gets
// either the terminal itself or a pipe that is copied and captured.
type commandOutput struct {
	child   *os.File
	pipe    *os.File
	capture *capturingWriter
	done    chan struct{}
}

func openOutput(dst io.Writer, maxBytes int, needsTerminal bool) (*commandOutput, error) {
	out := &commandOutput{capture: newCapturingWriter(dst, maxBytes)}
	if file, ok := dst.(*os.File); ok && needsTerminal && term.IsTerminal(file.Fd()) {
		out.child = file
		return out, nil
	}
	var err error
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
