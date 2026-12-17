package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rivo/tview"
)

// replaceProject searches term in path like the modal does and replaces all.
func replaceProject(t *testing.T, modal *ProjectSearchModal, path string, openTab *EditorTab, change func()) {
	t.Helper()
	modal.app = tview.NewApplication()
	modal.getOpenFiles = func() map[string]*EditorTab {
		if openTab == nil {
			return nil
		}
		return map[string]*EditorTab{path: openTab}
	}

	regex, err := modal.buildSearchRegex()
	if err != nil {
		t.Fatal(err)
	}
	found := make(chan SearchResult, 100)
	modal.searchFile(t.Context(), path, regex, found)
	close(found)
	for result := range found {
		modal.results = append(modal.results, result)
	}
	if change != nil {
		change()
	}
	modal.performReplaceAll()
}

func TestProjectReplaceInFile(t *testing.T) {
	tests := []struct {
		name  string
		modal *ProjectSearchModal
		file  string
		want  string
	}{
		{"regex with several matches in a line",
			&ProjectSearchModal{searchTerm: "foo", replaceTerm: "foobar", useRegex: true},
			"foo foo\nx\nfoo\n", "foobar foobar\nx\nfoobar\n"},
		{"regex groups",
			&ProjectSearchModal{searchTerm: `(\w+)-(\w+)`, replaceTerm: "$2-$1", useRegex: true},
			"a-b c-d\n", "b-a d-c\n"},
		{"plain text with several matches",
			&ProjectSearchModal{searchTerm: "foo", replaceTerm: "foobar"},
			"foo FOO foo\n", "foobar foobar foobar\n"},
		{"plain text is not a pattern",
			&ProjectSearchModal{searchTerm: "a.b", replaceTerm: "$1"},
			"a.b axb\n", "$1 axb\n"},
		{"case and whole word",
			&ProjectSearchModal{searchTerm: "foo", replaceTerm: "bar", caseSensitive: true, wholeWord: true},
			"foo Foo food foo\n", "bar Foo food bar\n"},
		{"windows line endings",
			&ProjectSearchModal{searchTerm: "foo$", replaceTerm: "bar", useRegex: true},
			"a foo\r\nfoo\r\n", "a bar\r\nbar\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "a.txt")
			if err := os.WriteFile(path, []byte(tt.file), 0o644); err != nil {
				t.Fatal(err)
			}
			replaceProject(t, tt.modal, path, nil, nil)
			if got, _ := os.ReadFile(path); string(got) != tt.want {
				t.Errorf("file = %q, want %q", got, tt.want)
			}
		})
	}
}

// The file can change between the search and the replace. The text at the old
// position of a match is not the searched one anymore.
func TestProjectReplaceInChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("foo = 1\nfoo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	modal := &ProjectSearchModal{searchTerm: "foo", replaceTerm: "bar"}
	replaceProject(t, modal, path, nil, func() {
		if err := os.WriteFile(path, []byte("my foo = 1\nother\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if got, _ := os.ReadFile(path); string(got) != "my bar = 1\nother\n" {
		t.Errorf("file = %q", got)
	}
}

func TestProjectReplaceInUnsavedTab(t *testing.T) {
	for _, useRegex := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "a.txt")
		if err := os.WriteFile(path, []byte("foo foo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		editor := NewEditor()
		editor.OpenFile(path)
		tab := editor.GetTabByPath(path)
		tab.codeEditor.insertRune('>')

		replaceProject(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "foobar", useRegex: useRegex}, path, tab, nil)

		if got := tab.codeEditor.buffer.GetContent(); got != ">foobar foobar" {
			t.Errorf("regex %v: buffer = %q", useRegex, got)
		}
		if got, _ := os.ReadFile(path); string(got) != "foo foo\n" {
			t.Errorf("regex %v: the file of an unsaved tab changed: %q", useRegex, got)
		}
	}
}
