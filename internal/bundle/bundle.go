package bundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Khorea1/depengine/internal/plan"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// formatVersion 2 adds the manifest snapshot declaration (ratified
// 2026-12-21): a bundle is a snapshot of the lock projection, exported
// without reconciling against the current target, and the manifest says
// so. Version 1 bundles carry no declaration and remain readable; older
// binaries reject version 2 by the version check, which is the point of
// bumping instead of adding the field silently (Open also rejects
// unknown fields).
const formatVersion = 2

// SnapshotDeclaration is the manifest/CLI metadata text naming the bundle
// as a snapshot that is not reconciled against the current target.
const SnapshotDeclaration = "snapshot of the lock projection; not reconciled against the current target"

// Transfer limits. The header limit bounds how long a server may take to send
// response headers; the idle limit bounds how long a transfer may go without
// receiving bytes. Neither is a total-download limit, so large payloads remain
// supported as long as they keep making progress.
const (
	defaultHeaderTimeout = 30 * time.Second
	defaultIdleTimeout   = 60 * time.Second
)

// downloadTimeouts resolves the documented environment overrides. Invalid or
// non-positive values keep the default rather than disabling the limit.
func downloadTimeouts() (header, idle time.Duration) {
	header, idle = defaultHeaderTimeout, defaultIdleTimeout
	if d, ok := positiveDuration(os.Getenv("DEPENGINE_DOWNLOAD_HEADER_TIMEOUT")); ok {
		header = d
	}
	if d, ok := positiveDuration(os.Getenv("DEPENGINE_DOWNLOAD_IDLE_TIMEOUT")); ok {
		idle = d
	}
	return header, idle
}

func positiveDuration(raw string) (time.Duration, bool) {
	if raw == "" {
		return 0, false
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

// newDownloadClient bounds the response-header wait without imposing a total
// transfer deadline.
func newDownloadClient(headerTimeout time.Duration) *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: transport}
}

// idleReader cancels the request when no bytes arrive for the idle window. It
// measures inactivity, not total duration, so a slow but progressing download
// is never cut off.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(r.idle)
	}
	return n, err
}

// download transfers one locked artifact into path, enforcing the header and
// idle limits and verifying the checksum before returning.
func download(ctx context.Context, client *http.Client, e Entry, path string, maxBytes int64, idle time.Duration) error {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, e.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("bundle: download %s/%s: %w", e.Tool, e.Method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bundle: download %s/%s: HTTP %s", e.Tool, e.Method, resp.Status)
	}
	if resp.ContentLength > maxBytes {
		return fmt.Errorf("bundle: download exceeds %d-byte limit", maxBytes)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- path is a checksum-derived child of the newly created bundle directory.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var stalled atomic.Bool
	timer := time.AfterFunc(idle, func() {
		stalled.Store(true)
		cancel()
	})
	n, copyErr := io.Copy(f, io.LimitReader(&idleReader{r: resp.Body, timer: timer, idle: idle}, maxBytes+1))
	timer.Stop()
	closeErr := f.Close()
	if copyErr != nil {
		if stalled.Load() {
			return fmt.Errorf("bundle: download %s/%s: transfer stalled for more than %s without data", e.Tool, e.Method, idle)
		}
		return fmt.Errorf("bundle: download %s/%s: %w", e.Tool, e.Method, copyErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxBytes {
		return fmt.Errorf("bundle: download exceeds %d-byte limit", maxBytes)
	}
	if err := verify(path, e.Checksum); err != nil {
		return fmt.Errorf("bundle: downloaded %s/%s: %w", e.Tool, e.Method, err)
	}
	return nil
}

// Entry binds a locked artifact URL to the content-addressed payload carrying
// its locked SHA-256 identity. The lock remains the authority for all metadata.
type Entry struct {
	Tool     string `json:"tool"`
	Method   string `json:"method"`
	URL      string `json:"url"`
	Checksum string `json:"checksum"`
	Payload  string `json:"payload"`
}

type manifest struct {
	Version  int     `json:"version"`
	Snapshot string  `json:"snapshot,omitempty"`
	Entries  []Entry `json:"entries"`
}

// Open validates the entire deterministic bundle before returning any payload
// paths. Symlinks, traversal, duplicates, unknown entries and corrupt bytes
// are rejected; callers must still compare the returned entries with the lock.
func Open(root string) ([]Entry, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("bundle: resolve root: %w", err)
	}
	for current := absolute; ; current = filepath.Dir(current) {
		info, inspectErr := os.Lstat(current)
		if inspectErr != nil {
			return nil, fmt.Errorf("bundle: inspect path component: %w", inspectErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("bundle: symlink path component %s", current)
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	root = absolute
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("bundle: inspect root: %w", err)
	}
	if !rootInfo.IsDir() {
		return nil, errors.New("bundle: root is not a directory")
	}
	manifestPath := filepath.Join(root, "manifest.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("bundle: inspect manifest: %w", err)
	}
	if !manifestInfo.Mode().IsRegular() {
		return nil, errors.New("bundle: manifest is not a regular file")
	}
	f, err := os.Open(manifestPath) // #nosec G304 -- fixed manifest name under the checked, symlink-free bundle root.
	if err != nil {
		return nil, fmt.Errorf("bundle: open manifest: %w", err)
	}
	defer func() { _ = f.Close() }()
	dec := json.NewDecoder(io.LimitReader(f, 16<<20))
	dec.DisallowUnknownFields()
	var m manifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("bundle: decode manifest: %w", err)
	}
	if m.Version != 1 && m.Version != formatVersion {
		return nil, fmt.Errorf("bundle: unsupported format version %d", m.Version)
	}
	if m.Version == formatVersion && m.Snapshot == "" {
		return nil, errors.New("bundle: version 2 manifest without snapshot declaration")
	}
	payloadDir := filepath.Join(root, "payloads")
	payloadInfo, err := os.Lstat(payloadDir)
	if err != nil {
		return nil, fmt.Errorf("bundle: inspect payload directory: %w", err)
	}
	if !payloadInfo.IsDir() {
		return nil, errors.New("bundle: payload directory is not a directory")
	}
	files, err := os.ReadDir(payloadDir)
	if err != nil {
		return nil, fmt.Errorf("bundle: read payload directory: %w", err)
	}
	expectedPayloads := make(map[string]struct{}, len(m.Entries))
	for _, entry := range m.Entries {
		expectedPayloads[filepath.Base(entry.Payload)] = struct{}{}
	}
	if len(files) != len(expectedPayloads) {
		return nil, errors.New("bundle: payload directory has missing or unreferenced files")
	}
	var trailing any
	if err := json.NewDecoder(f).Decode(&trailing); err != io.EOF {
		return nil, errors.New("bundle: trailing manifest data")
	}
	seen := make(map[string]bool, len(m.Entries))
	for _, e := range m.Entries {
		if e.Tool == "" || e.Method == "" || e.URL == "" || !validSHA256(e.Checksum) {
			return nil, errors.New("bundle: invalid artifact identity")
		}
		if e.Payload != "payloads/"+strings.TrimPrefix(e.Checksum, "sha256:") {
			return nil, fmt.Errorf("bundle: non-canonical payload path %q", e.Payload)
		}
		if seen[e.Tool+"\x00"+e.Method+"\x00"+e.URL] {
			return nil, errors.New("bundle: duplicate artifact identity")
		}
		seen[e.Tool+"\x00"+e.Method+"\x00"+e.URL] = true
		p := filepath.Join(root, filepath.FromSlash(e.Payload))
		st, err := os.Lstat(p)
		if err != nil {
			return nil, fmt.Errorf("bundle: payload %s: %w", e.Payload, err)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("bundle: payload %s is not a regular file", e.Payload)
		}
		if err := verify(p, e.Checksum); err != nil {
			return nil, fmt.Errorf("bundle: %s: %w", e.Payload, err)
		}
	}
	for _, file := range files {
		if file.Type()&os.ModeSymlink != 0 || file.IsDir() {
			return nil, fmt.Errorf("bundle: invalid payload entry %s", file.Name())
		}
		if _, found := expectedPayloads[file.Name()]; !found {
			return nil, fmt.Errorf("bundle: unreferenced payload %s", file.Name())
		}
	}
	return m.Entries, nil
}

func validSHA256(s string) bool {
	if !strings.HasPrefix(s, "sha256:") || len(s) != len("sha256:")+64 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(s, "sha256:"))
	return err == nil
}

func verify(path, checksum string) error {
	f, err := os.Open(path) // #nosec G304 -- caller supplies a validated bundle payload or a new content-addressed export path.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if "sha256:"+hex.EncodeToString(h.Sum(nil)) != strings.ToLower(checksum) {
		return errors.New("payload checksum mismatch")
	}
	return nil
}

// ArtifactEntries returns downloadable lock identities supported by this
// format. Signature-backed identities are deliberately rejected until their
// sidecar/key material can be carried and verified offline.
func ArtifactEntries(doc plan.LockDocument) ([]Entry, error) {
	var entries []Entry
	for _, p := range doc.Entries {
		for _, a := range p.Identity.Artifacts {
			if a.URL == "" {
				continue
			}
			if a.SignatureURL != "" || a.SignaturePath != "" || a.SigningKey != "" {
				return nil, fmt.Errorf("bundle: signature-backed artifact %s/%s is unsupported", p.Tool.Name, p.Candidate.Method)
			}
			if !validSHA256(a.Checksum) {
				return nil, fmt.Errorf("bundle: artifact %s/%s requires a fixed SHA-256 checksum", p.Tool.Name, p.Candidate.Method)
			}
			entries = append(entries, Entry{Tool: p.Tool.Name, Method: p.Candidate.Method, URL: a.URL, Checksum: a.Checksum, Payload: "payloads/" + strings.TrimPrefix(strings.ToLower(a.Checksum), "sha256:")})
		}
	}
	return entries, nil
}

// Export downloads every supported locked payload and writes a canonical
// directory bundle. Destination must not already exist.
func Export(root string, doc plan.LockDocument) error {
	return ExportContext(context.Background(), root, doc)
}

func ExportContext(ctx context.Context, root string, doc plan.LockDocument) error {
	entries, err := ArtifactEntries(doc)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Tool != entries[j].Tool {
			return entries[i].Tool < entries[j].Tool
		}
		if entries[i].Method != entries[j].Method {
			return entries[i].Method < entries[j].Method
		}
		return entries[i].URL < entries[j].URL
	})
	if err := os.Mkdir(root, 0o700); err != nil {
		return fmt.Errorf("bundle: create destination: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(root)
		}
	}()
	payloadDir := filepath.Join(root, "payloads")
	if err := os.Mkdir(payloadDir, 0o700); err != nil {
		return err
	}
	headerTimeout, idleTimeout := downloadTimeouts()
	client := newDownloadClient(headerTimeout)
	defer client.CloseIdleConnections()
	maxBytes := int64(4 << 30)
	if raw := os.Getenv("DEPENGINE_DOWNLOAD_MAX_BYTES"); raw != "" {
		if n, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && n > 0 {
			maxBytes = n
		}
	}
	writtenPayloads := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if _, ok := writtenPayloads[e.Payload]; ok {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(e.Payload))
		if err := download(ctx, client, e, path, maxBytes, idleTimeout); err != nil {
			return err
		}
		writtenPayloads[e.Payload] = struct{}{}
	}
	data, err := json.MarshalIndent(manifest{Version: formatVersion, Snapshot: SnapshotDeclaration, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), data, 0o600); err != nil {
		return err
	}
	ok = true
	return nil
}
