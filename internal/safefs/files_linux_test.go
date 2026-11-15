package safefs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReadOpenRetriesAtomicReplacementWithoutAcceptingUnsafeFiles(t *testing.T) {
	for _, scenario := range []string{"replacement", "replacement-hardlink", "repeated-replacement", "hardlink", "permissions", "write", "create", "truncate", "direct-open"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "lifecycle.json")
			if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
				t.Fatal(err)
			}
			flags := unix.O_RDONLY
			switch scenario {
			case "hardlink":
				if err := os.Link(path, filepath.Join(dir, "alias")); err != nil {
					t.Fatal(err)
				}
			case "permissions":
				if err := os.Chmod(path, 0666); err != nil {
					t.Fatal(err)
				}
			case "write":
				flags = unix.O_RDWR
			case "create":
				flags = unix.O_CREAT | unix.O_RDONLY
			case "truncate":
				flags = unix.O_TRUNC | unix.O_RDONLY
			}
			attempts := 0
			var opened []*os.File
			f, err := openCheckedManagedFile(flags, scenario != "direct-open", func() (*os.File, error) {
				attempts++
				f, err := os.OpenFile(path, flags, 0600)
				if err != nil {
					return nil, err
				}
				opened = append(opened, f)
				t.Cleanup(func() { f.Close() })
				if scenario == "repeated-replacement" || attempts == 1 && (scenario == "replacement" || scenario == "replacement-hardlink" || scenario == "write" || scenario == "create" || scenario == "truncate" || scenario == "direct-open") {
					next := filepath.Join(dir, fmt.Sprintf("next-%d", attempts))
					if err := os.WriteFile(next, []byte("after"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(next, path); err != nil {
						t.Fatal(err)
					}
					if scenario == "replacement-hardlink" {
						if err := os.Link(path, filepath.Join(dir, "alias")); err != nil {
							t.Fatal(err)
						}
					}
				}
				return f, nil
			})
			if scenario == "replacement" {
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(f)
				if err != nil || string(got) != "after" || attempts != 2 {
					t.Fatalf("read stale inode or wrong retry count: %q, %v, %d", got, err, attempts)
				}
				f.Close()
			} else if err == nil || f != nil {
				t.Fatal("unsafe inode accepted", f, err)
			}
			want := 1
			if scenario == "repeated-replacement" {
				want = 3
			}
			if scenario == "replacement" || scenario == "replacement-hardlink" {
				want = 2
			}
			if attempts != want {
				t.Fatalf("open attempts = %d, want %d", attempts, want)
			}
			for _, old := range opened {
				if _, err := old.Stat(); !errors.Is(err, os.ErrClosed) {
					t.Fatal("opened descriptor was not closed", err)
				}
			}
		})
	}
}
