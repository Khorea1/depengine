package zstdspike

import (
	"bytes"
	"crypto/rand"
	"io"
	"os/exec"
	"testing"

	"github.com/klauspost/compress/zstd"
)

var payload = bytes.Repeat([]byte("depengine archive payload\n"), 1<<14)

func fixture(t *testing.T) []byte {
	t.Helper()
	cmd := exec.Command("zstd", "-q", "--check", "-c")
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("zstd fixture: %v", err)
	}
	return out
}

func TestZstdGoodAndTruncatedFixtures(t *testing.T) {
	compressed := fixture(t)
	r, err := zstd.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("decoded payload mismatch")
	}
	truncated := compressed[:len(compressed)-4]
	r, err = zstd.NewReader(bytes.NewReader(truncated))
	if err == nil {
		_, err = io.ReadAll(r)
		r.Close()
	}
	if err == nil {
		t.Fatal("truncated Zstandard accepted")
	}
	corrupt := append([]byte(nil), compressed...)
	corrupt[len(corrupt)/2] ^= 0xff
	r, err = zstd.NewReader(bytes.NewReader(corrupt))
	if err == nil {
		_, err = io.ReadAll(r)
		r.Close()
	}
	if err == nil {
		t.Fatal("corrupt checksummed Zstandard accepted")
	}
}

func TestZstdConfiguredWindowLimit(t *testing.T) {
	data := make([]byte, 4<<20)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("zstd", "-q", "--long=22", "--check", "-c")
	cmd.Stdin = bytes.NewReader(data)
	compressed, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	r, err := zstd.NewReader(bytes.NewReader(compressed), zstd.WithDecoderMaxWindow(1<<20), zstd.WithDecoderMaxMemory(1<<20))
	if err == nil {
		_, err = io.Copy(io.Discard, r)
		r.Close()
	}
	if err == nil {
		t.Fatal("Zstandard stream exceeded configured window limit but decoded")
	}
}

func compressedFixture(b *testing.B) []byte {
	b.Helper()
	cmd := exec.Command("zstd", "-q", "-c")
	cmd.Stdin = bytes.NewReader(payload)
	compressed, err := cmd.Output()
	if err != nil {
		b.Fatal(err)
	}
	return compressed
}

func BenchmarkZstdReader(b *testing.B) {
	compressed := compressedFixture(b)
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))
	for b.Loop() {
		r, err := zstd.NewReader(bytes.NewReader(compressed))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			b.Fatal(err)
		}
		r.Close()
	}
}

func BenchmarkZstdSubprocess(b *testing.B) {
	compressed := compressedFixture(b)
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))
	for b.Loop() {
		cmd := exec.Command("zstd", "-q", "-d", "-c")
		cmd.Stdin = bytes.NewReader(compressed)
		cmd.Stdout = io.Discard
		if err := cmd.Run(); err != nil {
			b.Fatal(err)
		}
	}
}
