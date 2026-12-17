package buffer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnsavedContentStaysModified(t *testing.T) {
	b := New()
	b.SetUnsavedContent("uno\ndos\n")
	if !b.IsModified() {
		t.Fatal("the content is not on disk, the buffer must be modified")
	}

	b.InsertRune(0, 0, 'x')
	b.Undo()
	if !b.IsModified() {
		t.Error("undo marked clean a buffer that was never saved")
	}

	path := filepath.Join(t.TempDir(), "a.txt")
	if err := b.SaveFile(path); err != nil {
		t.Fatal(err)
	}
	if b.IsModified() {
		t.Error("still modified after saving")
	}
}

func TestFileContentMatchesSavedFile(t *testing.T) {
	for _, content := range []string{"", "a", "a\n", "a\r\nb\r\n", "a\rb\r", "\n", "ñ🚀\n\n"} {
		b := New()
		b.SetContent(content)
		path := filepath.Join(t.TempDir(), "a.txt")
		if err := b.SaveFile(path); err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := b.FileContent(); got != string(saved) || got != content {
			t.Errorf("FileContent() = %q, saved %q, original %q", got, saved, content)
		}
	}
}
