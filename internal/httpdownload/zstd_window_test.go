package httpdownload

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/Khorea1/depengine/internal/run"
)

func TestExtractZstdWindowLimit(t *testing.T) {
	// Produced by the zstd CLI; only the frame window descriptor differs.
	for _, tc := range []struct {
		name    string
		frame   string
		wantErr bool
	}{
		{"128MiB", "KLUv/QSIpQIAAgQOFYBJHcS2nOCy/78ZmB61B1oaUA0dZAWwvVTUYXJhWphgWsqkdMttRrrXTQUCoW+D4f9ziv8ijGUJAI4XwA8EKCvekBoAkgMMoNUAx8pleAJan8+Y2w==", false},
		{"144MiB", "KLUv/QSJpQIAAgQOFYBJHcS2nOCy/78ZmB61B1oaUA0dZAWwvVTUYXJhWphgWsqkdMttRrrXTQUCoW+D4f9ziv8ijGUJAI4XwA8EKCvekBoAkgMMoNUAx8pleAJan8+Y2w==", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame, err := base64.StdEncoding.DecodeString(tc.frame)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "fixture.tar.zst")
			if err := os.WriteFile(src, frame, 0o600); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(dir, "dest")
			err = Extract(context.Background(), src, dest, ".tar.zst", &run.FakeRunner{}, false, "")
			if tc.wantErr {
				if !errors.Is(err, zstd.ErrWindowSizeExceeded) {
					t.Fatalf("expected window limit error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dest, "tool")) // #nosec G304 -- dest is under t.TempDir.
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "zstd independent fixture\n" {
				t.Fatalf("unexpected extracted content: %q", got)
			}
		})
	}
}
