package validate

import "testing"

func TestValidateManagedPathsPOSIX(t *testing.T) {
	for _, tc := range []struct {
		path  string
		valid bool
	}{
		{"/usr/local/go", true},
		{"/usr/local/bin/nvim", true},
		{"/", false},
		{"/usr", false},
		{"/usr/local/bin", false},
		{"/usr/local/go/../..", false},
		{"relative/path", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			result := &Result{}
			validateManagedPaths("example", 0, []any{tc.path}, result)
			if got := !result.HasErrors(); got != tc.valid {
				t.Fatalf("valid = %v, want %v: %+v", got, tc.valid, result.Errors)
			}
		})
	}
}
