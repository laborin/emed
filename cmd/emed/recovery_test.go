package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/laborin/emed/internal/recovery"
)

// TestUnsavedChangesSurvive types in a real emed and ends it without saving,
// in the ways a user can lose it.
func TestUnsavedChangesSurvive(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real emed process")
	}

	tests := []struct {
		name string
		// waitForCopy waits for the periodic copy, for deaths that give no
		// chance to write the last changes.
		waitForCopy bool
		end         func(ptm *os.File, process *os.Process) error
	}{
		{"hangup", false, func(ptm *os.File, _ *os.Process) error { return ptm.Close() }},
		{"terminate", false, func(_ *os.File, p *os.Process) error { return p.Signal(syscall.SIGTERM) }},
		{"kill", true, func(_ *os.File, p *os.Process) error { return p.Kill() }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home, projectDir := t.TempDir(), t.TempDir()
			file := filepath.Join(projectDir, "a.txt")
			if err := os.WriteFile(file, []byte("saved\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(projectDir, ".emed"), 0o755); err != nil {
				t.Fatal(err)
			}
			session := `{"openFiles": ["a.txt"], "activeFile": "a.txt"}`
			if err := os.WriteFile(filepath.Join(projectDir, ".emed", "session.json"), []byte(session), 0o644); err != nil {
				t.Fatal(err)
			}

			ptm, process, exited := startEmedProcess(t, home, projectDir)
			waitFor(t, "Claude lock file", func() bool {
				return len(lockFiles(t, filepath.Join(home, ".claude", "ide"))) == 1
			})
			// The editor gets the focus just after the first draw
			time.Sleep(500 * time.Millisecond)
			if _, err := ptm.WriteString("typed "); err != nil {
				t.Fatal(err)
			}
			if tt.waitForCopy {
				waitFor(t, "periodic copy", func() bool {
					copies, _ := filepath.Glob(filepath.Join(home, ".emed", "swap", "*", "*.json"))
					return len(copies) == 1
				})
			} else {
				time.Sleep(200 * time.Millisecond)
			}

			if err := tt.end(ptm, process); err != nil {
				t.Fatal(err)
			}
			select {
			case <-exited:
			case <-time.After(10 * time.Second):
				t.Fatal("emed did not exit")
			}

			orphans, err := recovery.FindOrphans(filepath.Join(home, ".emed", "swap"),
				func(recovery.Document) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = orphans.Release() }()
			if len(orphans.Items) != 1 {
				t.Fatalf("recovery copies = %d, want 1", len(orphans.Items))
			}
			if got := orphans.Items[0]; !strings.HasPrefix(got.Content, "typed") || !strings.HasSuffix(got.Content, "saved\n") {
				t.Errorf("content = %q, want the typed text before the saved one", got.Content)
			}
			if data, _ := os.ReadFile(file); string(data) != "saved\n" {
				t.Errorf("the file changed without saving: %q", data)
			}
		})
	}
}
