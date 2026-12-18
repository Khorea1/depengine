// Package luaadapter loads operator-pinned, pure Lua programs. A program can
// propose data or argv, but cannot see a runner or grant itself capabilities.
package luaadapter

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Khorea1/depengine/internal/luadata"
)

// Program retains the verified bytes for every phase, even if the source
// path changes between observation and mutation.
type Program struct {
	source []byte
}

func Load(path, digest, kind string) (*Program, error) {
	if !filepath.IsAbs(path) || digest == "" {
		return nil, errors.New("external Lua adapter requires an absolute path and a sha256:<hex> digest")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > luadata.MaxSource {
		return nil, errors.New("external Lua adapter must be a bounded regular file")
	}
	f, err := os.Open(path) // #nosec G304 -- explicit operator path, content pinned below.
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("external Lua adapter file changed while opening")
	}
	src, err := io.ReadAll(io.LimitReader(f, luadata.MaxSource+1))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(src)) != digest {
		return nil, errors.New("external Lua adapter SHA-256 mismatch")
	}
	p := &Program{source: src}
	desc, err := luadata.EvalWithInput(src, map[string]any{"phase": "describe"})
	if err != nil {
		return nil, fmt.Errorf("external Lua adapter describe: %w", err)
	}
	if len(desc) != 2 || desc["api"] != int64(1) || desc["kind"] != kind {
		return nil, fmt.Errorf("expected Lua adapter API 1 for %q", kind)
	}
	return p, nil
}

func (p *Program) call(in map[string]any, key string) (any, error) {
	reply, err := luadata.EvalWithInput(p.source, in)
	if err != nil {
		return nil, fmt.Errorf("external Lua adapter %s: %w", in["phase"], err)
	}
	if len(reply) != 1 || reply[key] == nil {
		return nil, fmt.Errorf("external Lua adapter %s: expected only %q", in["phase"], key)
	}
	return reply[key], nil
}

func (p *Program) Text(in map[string]any, key string) (string, error) {
	value, err := p.call(in, key)
	if err != nil {
		return "", err
	}
	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("external Lua adapter %s: expected text for %q", in["phase"], key)
	}
	return s, nil
}

// Command checks the complete proposal against the host's grant for this
// phase and resolved identity. Never execute the grant as a fallback.
func (p *Program) Command(in map[string]any, grant []string) ([]string, error) {
	value, err := p.call(in, "argv")
	if err != nil {
		return nil, err
	}
	args, ok := value.([]any)
	if !ok || len(args) == 0 || len(args) != len(grant) {
		return nil, fmt.Errorf("external Lua adapter %s: unauthorized command", in["phase"])
	}
	cmd := make([]string, len(args))
	for i, arg := range args {
		s, ok := arg.(string)
		if !ok || s != grant[i] {
			return nil, fmt.Errorf("external Lua adapter %s: unauthorized argument %d", in["phase"], i)
		}
		cmd[i] = s
	}
	return cmd, nil
}
