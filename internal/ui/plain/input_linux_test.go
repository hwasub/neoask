package plain_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/ui/plain"
)

func TestApprovalIgnoresQueuedEnterOnTerminal(t *testing.T) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	require.NoError(t, err)
	defer master.Close()
	fd := int(master.Fd())
	require.NoError(t, unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0))
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	require.NoError(t, err)
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	require.NoError(t, err)
	defer terminal.Close()
	require.NoError(t, terminal.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, err = master.WriteString("\n")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		queued, err := unix.IoctlGetInt(int(terminal.Fd()), unix.TIOCINQ)
		return err == nil && queued > 0
	}, time.Second, time.Millisecond)
	p := plain.NewInteractive(terminal, approvalCue{master})
	choice, err := p.Decision(t.Context(), &classifier.Result{Verdict: classifier.VerdictAllow}, &llm.CommandProposal{Command: "pwd"}, ask.DecisionContext{})
	require.NoError(t, err)
	require.Equal(t, ask.DecisionEdit, choice.Type)
}

type approvalCue struct{ master *os.File }

func (out approvalCue) Write(b []byte) (int, error) {
	if len(b) > 0 && b[0] == '[' {
		if _, err := out.master.WriteString("2\n"); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}
