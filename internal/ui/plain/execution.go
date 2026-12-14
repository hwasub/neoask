package plain

import (
	"strconv"
	"time"

	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/i18n"
)

func RenderExecutionResult(result *executor.ExecutionResult) string {
	if result == nil {
		return ""
	}
	if result.Signal != "" {
		return i18n.T("ui.shared.execution.signal", result.Signal, executionDuration(result))
	}
	exit := "—"
	if result.ExitCode != nil {
		exit = strconv.Itoa(*result.ExitCode)
	}
	status := i18n.T("ui.shared.execution.failed", exit, executionDuration(result))
	if result.ExitCode != nil && *result.ExitCode == 0 {
		status = i18n.T("ui.shared.execution.completed", exit, executionDuration(result))
	}
	return status
}

func executionDuration(result *executor.ExecutionResult) string {
	start, startErr := time.Parse(time.RFC3339Nano, result.StartedAt)
	end, endErr := time.Parse(time.RFC3339Nano, result.EndedAt)
	if startErr != nil || endErr != nil {
		return "—"
	}
	duration := end.Sub(start)
	if duration < time.Second {
		return strconv.FormatInt(duration.Milliseconds(), 10) + "ms"
	}
	return strconv.FormatFloat(duration.Seconds(), 'f', 1, 64) + "s"
}
