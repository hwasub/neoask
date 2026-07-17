package rich

import (
	"context"
	"io"

	"github.com/hwasub/neoask/internal/ui/plain"
)

func WithStatus[T any](
	ctx context.Context,
	label string,
	stream io.Writer,
	runner func(context.Context) (T, error),
) (T, error) {
	return plain.WithStatus(ctx, label, stream, true, runner)
}
