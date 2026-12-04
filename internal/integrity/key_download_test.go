package integrity

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadPublicKeySizeLimit(t *testing.T) {
	const limit = 4 << 20
	for _, tc := range []struct {
		name    string
		size    int
		chunked bool
		wantErr bool
	}{
		{"at limit", limit, false, false},
		{"over limit", limit + 1, false, true},
		{"chunked over limit", limit + 1, true, true},
		{"empty", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.chunked {
					w.(http.Flusher).Flush()
				} else {
					w.Header().Set("Content-Length", fmt.Sprint(tc.size))
				}
				_, _ = w.Write([]byte(strings.Repeat("x", tc.size)))
			}))
			defer server.Close()
			err := downloadPublicKey(context.Background(), server.URL, filepath.Join(t.TempDir(), "key"))
			if (err != nil) != tc.wantErr {
				t.Fatalf("downloadPublicKey() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
