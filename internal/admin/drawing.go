package admin

import (
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"
)

// readDrawingSVG читает содержимое SVG рисунка с ограничением размера.
func readDrawingSVG(ctx context.Context, library DrawingLibrary, id uuid.UUID) ([]byte, error) {
	reader, err := library.OpenDrawing(ctx, id)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = reader.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(reader, MaxDrawingSVGBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDrawingUnavailable, err)
	}
	if int64(len(data)) > MaxDrawingSVGBytes {
		return nil, ErrDrawingTooLarge
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: файл рисунка пуст", ErrDrawingUnavailable)
	}

	return data, nil
}
