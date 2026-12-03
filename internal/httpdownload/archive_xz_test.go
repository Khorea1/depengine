package httpdownload

import (
	"archive/tar"
	"context"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/run"
)

func TestExtractXZFilterAndLargeDictionary(t *testing.T) {
	for _, tc := range []struct {
		name      string
		options   []string
		largeDict bool
	}{
		{name: "x86", options: []string{"--x86", "--lzma2"}},
		{name: "dictionary-256MiB", largeDict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "payload.tar.xz")
			payload := []byte("executable payload\xe8\x00\x00\x00\x00")
			plain := plainTarBytes(t, []tarEntry{{header: tar.Header{Name: "tool", Mode: 0o755}, body: payload}})
			writeXZTar(t, src, plain, tc.options...)
			if tc.largeDict {
				data, err := os.ReadFile(src) // #nosec G304 G703 -- src is under t.TempDir.
				if err != nil {
					t.Fatal(err)
				}
				// Rewrite the LZMA2 dictionary property and the block-header CRC.
				// The original stream uses only the smaller dictionary, so it remains valid.
				if len(data) < 24 {
					t.Fatal("short XZ fixture")
				}
				end := 12 + (int(data[12])+1)*4
				if end > len(data) || data[13]&0x3f != 0 {
					t.Fatal("unexpected XZ fixture block header")
				}
				pos := 14
				for _, flag := range []byte{0x40, 0x80} {
					if data[13]&flag != 0 {
						_, n := binary.Uvarint(data[pos : end-4])
						if n <= 0 {
							t.Fatal("invalid XZ block size")
						}
						pos += n
					}
				}
				if pos+2 >= end-4 || data[pos] != 0x21 || data[pos+1] != 1 {
					t.Fatal("unexpected XZ fixture filter")
				}
				data[pos+2] = 32
				binary.LittleEndian.PutUint32(data[end-4:end], crc32.ChecksumIEEE(data[12:end-4]))
				if err := os.WriteFile(src, data, 0o600); err != nil { // #nosec G304 G703 -- src is under t.TempDir.
					t.Fatal(err)
				}
			}
			dest := filepath.Join(dir, "dest")
			if err := Extract(context.Background(), src, dest, ".tar.xz", run.OSExecRunner{}, false, ""); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dest, "tool")) // #nosec G304 G703 -- dest is under t.TempDir.
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(payload) {
				t.Fatalf("extracted %q, want %q", got, payload)
			}
		})
	}
}

func TestExtractXZRejectsCorruptStream(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bad.tar.xz")
	writeXZTar(t, src, plainTarBytes(t, []tarEntry{{header: tar.Header{Name: "tool", Mode: 0o755}, body: []byte("payload")}}))
	data, err := os.ReadFile(src) // #nosec G304 G703 -- src is under t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(src, data, 0o600); err != nil { // #nosec G304 G703 -- src is under t.TempDir.
		t.Fatal(err)
	}
	if err := Extract(context.Background(), src, filepath.Join(dir, "dest"), ".tar.xz", run.OSExecRunner{}, false, ""); err == nil {
		t.Fatal("corrupt stream was accepted")
	}
}

func TestExtractXZRejectsDecoderFailureAfterTarEOF(t *testing.T) {
	data := plainTarBytes(t, []tarEntry{{header: tar.Header{Name: "tool", Mode: 0o755}, body: []byte("payload")}})
	runner := &run.FakeRunner{Stdout: string(data), ExitCode: 1, Stderr: "corrupt stream"}
	err := Extract(context.Background(), "archive", filepath.Join(t.TempDir(), "dest"), ".tar.xz", runner, false, "")
	if err == nil {
		t.Fatal("decoder failure was accepted")
	}
}

func TestExtractXZRejectsBlockedRunner(t *testing.T) {
	err := Extract(context.Background(), "archive", filepath.Join(t.TempDir(), "dest"), ".tar.xz", run.BlockedRunner{Reason: "dry-run"}, false, "")
	if err == nil {
		t.Fatal("blocked runner was bypassed")
	}
}
