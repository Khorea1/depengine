package httpdownload

import (
	"context"
	"fmt"

	"github.com/Khorea1/depengine/internal/run"
)

func extractExternalXZ(ctx context.Context, src, dest string, rn run.Runner) (retErr error) {
	pipe, err := run.OpenStdoutPipe(ctx, rn, "xz", "-d", "-c", "--", src)
	if err != nil {
		return fmt.Errorf("tar: start xz decoder: %w", err)
	}
	defer func() {
		if retErr != nil {
			_ = pipe.Abort()
		}
	}()

	extractErr := extractTarStream(ctx, pipe.Reader, dest)
	if extractErr != nil {
		_ = pipe.Abort()
	}
	var closeErr error
	if extractErr == nil {
		closeErr = pipe.Reader.Close()
		if closeErr != nil {
			_ = pipe.Abort()
		}
	}
	result := pipe.Wait()
	if extractErr != nil {
		return extractErr
	}
	if err := run.CheckResult(result, "xz decoder"); err != nil {
		return fmt.Errorf("tar: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("tar: close xz decoder stdout: %w", closeErr)
	}
	return nil
}
