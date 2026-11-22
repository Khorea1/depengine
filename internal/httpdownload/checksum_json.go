package httpdownload

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ParseChecksumJSON extracts one checksum for a concrete artifact filename
// from publisher JSON metadata. Objects may be nested in maps or arrays, as
// with go.dev/dl/?mode=json: [{"version":"...", "files":[{"filename":"...",
// "sha256":"..."}]}]. The filename and algorithm keys are exact and
// case-sensitive; ambiguous or malformed matches fail closed.
func ParseChecksumJSON(r io.Reader, filename, algorithm string) (string, error) {
	if filename == "" || algorithm == "" {
		return "", errors.New("json checksum requires filename and algorithm")
	}
	const maxBytes = 16 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return "", fmt.Errorf("read checksum JSON: %w", err)
	}
	if len(data) > maxBytes {
		return "", errors.New("checksum JSON exceeds 16 MiB")
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return "", fmt.Errorf("invalid checksum JSON: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return "", errors.New("checksum JSON contains trailing data")
	}
	if _, ok := tree.(map[string]any); !ok {
		if _, ok := tree.([]any); !ok {
			return "", errors.New("checksum JSON root must be an object or array")
		}
	}
	expectedBytes := map[string]int{"sha256": 32, "sha512": 64, "sha1": 20, "md5": 16}
	nbytes, ok := expectedBytes[algorithm]
	if !ok {
		return "", fmt.Errorf("unsupported JSON checksum algorithm %q", algorithm)
	}
	var matched []string
	var walk func(any, int) error
	walk = func(value any, depth int) error {
		if depth > 20 {
			return errors.New("checksum JSON nesting exceeds 20 levels")
		}
		switch v := value.(type) {
		case map[string]any:
			if name, ok := v["filename"].(string); ok && name == filename {
				digest, ok := v[algorithm].(string)
				if !ok {
					return fmt.Errorf("checksum JSON entry %q lacks %s", filename, algorithm)
				}
				raw, err := hex.DecodeString(digest)
				if err != nil || len(raw) != nbytes {
					return fmt.Errorf("checksum JSON entry %q has invalid %s digest", filename, algorithm)
				}
				matched = append(matched, strings.ToLower(digest))
			}
			for _, child := range v {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range v {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(tree, 0); err != nil {
		return "", err
	}
	if len(matched) == 0 {
		return "", fmt.Errorf("checksum JSON has no entry for %q", filename)
	}
	if len(matched) != 1 {
		return "", fmt.Errorf("checksum JSON has %d entries for %q (ambiguous)", len(matched), filename)
	}
	return matched[0], nil
}
