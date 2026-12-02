package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"time"
)

// StdoutPipe owns a child whose stdout must be drained or aborted before Wait.
type StdoutPipe struct {
	Reader   io.ReadCloser
	wait     func() Result
	abort    func() error
	waitOnce sync.Once
	result   Result
}

// NewStdoutPipe creates a streaming handle for a runner implementation.
func NewStdoutPipe(reader io.ReadCloser, wait func() Result, abort func() error) *StdoutPipe {
	return &StdoutPipe{Reader: reader, wait: wait, abort: abort}
}

// Wait returns the child result, waiting at most once.
func (p *StdoutPipe) Wait() Result {
	p.waitOnce.Do(func() { p.result = p.wait() })
	return p.result
}

// Abort closes stdout and terminates the child process tree.
func (p *StdoutPipe) Abort() error {
	_ = p.Reader.Close()
	if p.abort == nil {
		return nil
	}
	err := p.abort()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

// StdoutPipeRunner is an optional streaming subprocess capability.
type StdoutPipeRunner interface {
	OpenStdoutPipe(context.Context, string, ...string) (*StdoutPipe, error)
}

// OpenStdoutPipe fails closed when the runner cannot stream output.
func OpenStdoutPipe(ctx context.Context, rn Runner, name string, args ...string) (*StdoutPipe, error) {
	streamer, ok := rn.(StdoutPipeRunner)
	if !ok {
		return nil, errors.New("runner does not support stdout streaming")
	}
	return streamer.OpenStdoutPipe(ctx, name, args...)
}

func (r BlockedRunner) OpenStdoutPipe(context.Context, string, ...string) (*StdoutPipe, error) {
	return nil, r.blocked().Err
}

func (r OSExecRunner) OpenStdoutPipe(ctx context.Context, name string, args ...string) (*StdoutPipe, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- runner is the subprocess boundary.
	cmd.Env = omitEnv(DefaultEnv(), ctx)
	setupChild(cmd)
	cmd.Cancel = func() error { return terminateTree(cmd) }
	cmd.WaitDelay = killGracePeriod
	stderr := newCappedBuffer(maxCapturedOutput)
	if r.Stream != nil {
		cmd.Stderr = io.MultiWriter(stderr, r.Stream)
	} else {
		cmd.Stderr = stderr
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe for %s: %w", name, RedactError(err))
	}
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		return nil, fmt.Errorf("start %s: %w", name, RedactError(err))
	}
	return NewStdoutPipe(stdout, func() Result { return commandResult(ctx, cmd, cmd.Wait(), nil, stderr.Bytes()) }, cmd.Cancel), nil
}

func (f *FakeRunner) OpenStdoutPipe(ctx context.Context, name string, args ...string) (*StdoutPipe, error) {
	result := f.run(ctx, "", name, args...)
	if result.Err != nil {
		return nil, result.Err
	}
	stdout := result.Stdout
	result.Stdout = nil
	return NewStdoutPipe(io.NopCloser(bytes.NewReader(stdout)), func() Result { return result }, nil), nil
}

func (lr *LoggingRunner) OpenStdoutPipe(ctx context.Context, name string, args ...string) (*StdoutPipe, error) {
	attrs := lr.commandAttrs(name, args, "")
	lr.logger.Debug("run stream", attrs...)
	start := time.Now()
	pipe, err := OpenStdoutPipe(ctx, lr.inner, name, args...)
	if err != nil {
		level := slog.LevelWarn
		if lr.ctx.Probe {
			level = slog.LevelDebug
		}
		lr.logger.Log(ctx, level, "run stream failed", append(attrs, "error", RedactSensitiveText(err.Error()))...)
		return nil, err
	}
	return NewStdoutPipe(pipe.Reader, func() Result {
		result := pipe.Wait()
		attrs := completionAttrs(attrs, result.ExitCode, time.Since(start))
		level := slog.LevelWarn
		if lr.ctx.Probe {
			level = slog.LevelDebug
		}
		switch {
		case result.Err != nil:
			lr.logger.Log(ctx, level, "run stream failed", append(attrs, "error", RedactSensitiveText(result.Err.Error()), "stderr", truncateStderr(result.Stderr))...)
		case result.ExitCode != 0:
			lr.logger.Log(ctx, level, "run stream exited non-zero", append(attrs, "stderr", truncateStderr(result.Stderr))...)
		case result.WaitErr != nil:
			lr.logger.Log(ctx, level, "run stream output incomplete", append(attrs, "error", RedactSensitiveText(result.WaitErr.Error()))...)
		default:
			lr.logger.Debug("run stream ok", attrs...)
		}
		return result
	}, pipe.Abort), nil
}
