package xzspike

import (
	"bytes"
	"crypto/rand"
	"io"
	"os/exec"
	"testing"

	"github.com/ulikunitz/xz"
)

var payload = bytes.Repeat([]byte("depengine archive payload\n"), 1<<14)

func fixture(t *testing.T) []byte {
	t.Helper()
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("xz fixture: %v", err)
	}
	return out
}

func TestXZGoodAndTruncatedFixtures(t *testing.T) {
	compressed := fixture(t)
	r, err := xz.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("decoded payload mismatch")
	}
	truncated := compressed[:len(compressed)-4]
	r, err = xz.NewReader(bytes.NewReader(truncated))
	if err == nil {
		_, err = io.ReadAll(r)
	}
	if err == nil {
		t.Fatal("truncated XZ accepted")
	}
	corrupt := append([]byte(nil), compressed...)
	corrupt[len(corrupt)/2] ^= 0xff
	r, err = xz.NewReader(bytes.NewReader(corrupt))
	if err == nil {
		_, err = io.ReadAll(r)
	}
	if err == nil {
		t.Fatal("corrupt XZ accepted")
	}
}

func TestXZCandidateDoesNotSupportX86Filter(t *testing.T) {
	cmd := exec.Command("xz", "--x86", "--lzma2=dict=1MiB", "-c")
	cmd.Stdin = bytes.NewReader(payload)
	compressed, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	baseline := exec.Command("xz", "-d", "-c")
	baseline.Stdin = bytes.NewReader(compressed)
	got, err := baseline.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("system xz baseline payload mismatch")
	}
	r, err := xz.NewReader(bytes.NewReader(compressed))
	if err == nil {
		_, err = io.Copy(io.Discard, r)
	}
	if err == nil {
		t.Fatal("candidate unexpectedly accepted the system-xz X86 filter fixture")
	}
}

func TestXZStreamHeaderOverridesConfiguredDictionaryCap(t *testing.T) {
	data := make([]byte, 10<<20)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xz", "--lzma2=dict=8MiB", "-c")
	cmd.Stdin = bytes.NewReader(data)
	compressed, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	r, err := (xz.ReaderConfig{DictCap: 1 << 20}).NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatalf("candidate unexpectedly rejected stream: %v", err)
	}
}

func compressedFixture(b *testing.B) []byte {
	b.Helper()
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = bytes.NewReader(payload)
	compressed, err := cmd.Output()
	if err != nil {
		b.Fatal(err)
	}
	return compressed
}

func BenchmarkXZReader(b *testing.B) {
	compressed := compressedFixture(b)
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))
	for b.Loop() {
		r, err := xz.NewReader(bytes.NewReader(compressed))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkXZSubprocess(b *testing.B) {
	compressed := compressedFixture(b)
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))
	for b.Loop() {
		cmd := exec.Command("xz", "-d", "-c")
		cmd.Stdin = bytes.NewReader(compressed)
		cmd.Stdout = io.Discard
		if err := cmd.Run(); err != nil {
			b.Fatal(err)
		}
	}
}
