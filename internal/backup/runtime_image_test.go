package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinnedRuntimeImageOfflineAndMissing(t *testing.T) {
	for _, tc := range []struct {
		name, exists, pull string
		wantPull, wantErr  bool
	}{
		{"preloaded works offline", "0", "1", false, false},
		{"missing pulls", "1", "0", true, false},
		{"missing offline fails", "1", "1", true, true},
		{"storage error fails without pull", "125", "0", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$IMAGE_TEST_CALLS\"\ncase \"$1 $2\" in\n'image exists') exit " + tc.exists + ";;\n'pull --quiet') exit " + tc.pull + ";;\n*) exit 125;;\nesac\n"
			if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("IMAGE_TEST_CALLS", calls)
			image := "localhost/fixture@sha256:" + strings.Repeat("a", 64)
			if err := ensurePinnedRuntimeImage(image); (err != nil) != tc.wantErr {
				t.Fatalf("unexpected result: %v", err)
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			want := "image exists " + image + "\n"
			if tc.wantPull {
				want += "pull --quiet " + image + "\n"
			}
			if string(got) != want {
				t.Fatalf("calls = %q; want %q", got, want)
			}
		})
	}
}
