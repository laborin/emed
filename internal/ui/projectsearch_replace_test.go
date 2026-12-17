package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// replaceTest is an open project search over a temporary project.
type replaceTest struct {
	t     *testing.T
	root  string
	app   *tview.Application
	modal *ProjectSearchModal
}

func newReplaceTest(t *testing.T, modal *ProjectSearchModal) *replaceTest {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	app := tview.NewApplication().SetScreen(screen)
	t.Cleanup(app.Stop)

	root := t.TempDir()
	t.Chdir(root)
	modal.app = app
	modal.setupUI()
	app.SetRoot(modal.GetContainer(), true)
	modal.Focus()
	return &replaceTest{t: t, root: root, app: app, modal: modal}
}

func (r *replaceTest) write(name, content string) string {
	return writeProjectFile(r.t, r.root, name, content)
}

func (r *replaceTest) read(name string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.root, name))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// search fills the results of files like a search that ended.
func (r *replaceTest) search(files ...string) {
	r.t.Helper()
	regex, err := r.modal.buildSearchRegex()
	if err != nil {
		r.t.Fatal(err)
	}
	found := make(chan SearchResult, 100)
	for _, file := range files {
		r.modal.searchFile(r.t.Context(), file, regex, found)
	}
	close(found)
	r.modal.results = nil
	for result := range found {
		r.modal.results = append(r.modal.results, result)
	}
	r.modal.resultsQuery = r.modal.query()
}

// key sends a key to the focused widget through the root, like the app does.
func (r *replaceTest) key(key tcell.Key, char rune, mod tcell.ModMask) {
	r.modal.pages.InputHandler()(tcell.NewEventKey(key, char, mod), func(p tview.Primitive) { r.app.SetFocus(p) })
}

func (r *replaceTest) replaceAll() {
	r.t.Helper()
	r.key(tcell.KeyRune, 'a', tcell.ModAlt)
	if r.modal.dialogDone == nil {
		r.t.Fatal("Alt+A did not ask for confirmation")
	}
	r.key(tcell.KeyTab, 0, tcell.ModNone)
	r.key(tcell.KeyEnter, 0, tcell.ModNone)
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
			r := newReplaceTest(t, tt.modal)
			r.write("a.txt", tt.file)
			r.search("a.txt")
			r.replaceAll()
			if got := r.read("a.txt"); got != tt.want {
				t.Errorf("file = %q, want %q", got, tt.want)
			}
		})
	}
}

// The file can change between the search and the replace. The text at the old
// position of a match is not the searched one anymore.
func TestProjectReplaceInChangedFile(t *testing.T) {
	r := newReplaceTest(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "bar"})
	r.write("a.txt", "foo = 1\nfoo\n")
	r.search("a.txt")
	r.write("a.txt", "my foo = 1\nother\n")
	r.replaceAll()
	if got := r.read("a.txt"); got != "my bar = 1\nother\n" {
		t.Errorf("file = %q", got)
	}
}

func TestProjectReplaceInUnsavedTab(t *testing.T) {
	for _, useRegex := range []bool{true, false} {
		r := newReplaceTest(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "foobar", useRegex: useRegex})
		path := r.write("a.txt", "foo foo\n")
		editor := NewEditor()
		editor.OpenFile(path)
		code := editor.GetTabByPath(path).codeEditor
		code.insertNewline() // the line numbers of the disk are not valid anymore
		r.modal.getOpenFiles = editor.GetOpenTabs

		r.search("a.txt")
		r.replaceAll()

		if got := code.buffer.GetContent(); got != "\nfoobar foobar" {
			t.Errorf("regex %v: buffer = %q", useRegex, got)
		}
		if got := r.read("a.txt"); got != "foo foo\n" {
			t.Errorf("regex %v: the file of an unsaved tab changed: %q", useRegex, got)
		}

		code.Undo()
		code.Undo()
		if got := code.buffer.GetContent(); got != "\nfoo foo" {
			t.Errorf("regex %v: after undo = %q", useRegex, got)
		}
	}
}

func TestProjectReplaceSymlinks(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newReplaceTest(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "foobar"})
	path := r.write("a.txt", "foo\n")
	for name, target := range map[string]string{"link.txt": path, "out.txt": outside} {
		if err := os.Symlink(target, filepath.Join(r.root, name)); err != nil {
			t.Fatal(err)
		}
	}
	r.search("a.txt", "link.txt", "out.txt")

	plan, err := r.modal.planReplaceAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.targets) != 1 || plan.matches != 1 || plan.skipped != 1 {
		t.Errorf("plan = %+v, want one file, one match and one skipped", plan)
	}
	r.replaceAll()
	if got := r.read("a.txt"); got != "foobar\n" {
		t.Errorf("file = %q, want one replacement", got)
	}
	if got, _ := os.ReadFile(outside); string(got) != "foo\n" {
		t.Errorf("file outside of the project changed: %q", got)
	}
}

func TestProjectReplaceAsksFirst(t *testing.T) {
	r := newReplaceTest(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "bar"})
	r.write("a.txt", "foo\n")
	r.search("a.txt")

	// Cancel has the initial focus
	r.key(tcell.KeyRune, 'a', tcell.ModAlt)
	r.key(tcell.KeyEnter, 0, tcell.ModNone)
	if r.modal.dialogDone != nil {
		t.Error("the question is still open after Cancel")
	}
	// Esc reaches the modal that contains the search first
	r.key(tcell.KeyRune, 'a', tcell.ModAlt)
	if !r.modal.closeDialog() || r.modal.closeDialog() {
		t.Error("Esc must close the question, and only once")
	}
	if !r.modal.searchField.HasFocus() {
		t.Errorf("focus in %T, want the search field", r.app.GetFocus())
	}
	if got := r.read("a.txt"); got != "foo\n" {
		t.Errorf("replaced without confirmation: %q", got)
	}
}

// The results on screen can belong to the previous search.
func TestProjectReplaceWaitsForTheSearch(t *testing.T) {
	r := newReplaceTest(t, &ProjectSearchModal{searchTerm: "foo", replaceTerm: "bar"})
	r.write("a.txt", "foo\n")
	r.search("a.txt")
	r.modal.searchTerm = "fo"
	r.modal.runningQuery = r.modal.query()

	r.key(tcell.KeyRune, 'a', tcell.ModAlt)
	if r.modal.dialogDone != nil {
		t.Error("offered to replace with old results")
	}
}

func TestDescribeReplacePlan(t *testing.T) {
	plan := replacePlan{
		targets: []replaceTarget{{path: "a"}, {path: "b", tab: &EditorTab{}}},
		matches: 3,
		skipped: 1,
	}
	want := "Replace 3 matches in 2 files with 'x'?\n\n1 file will be written to disk. There is no undo for that." +
		"\n\n1 tab with unsaved changes will change only in the editor.\n\n1 file outside of the project will not change."
	if got := (&ProjectSearchModal{replaceTerm: "x"}).describePlan(plan); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := (&ProjectSearchModal{}).describePlan(plan); !strings.HasPrefix(got, "Delete 3 matches in 2 files?") {
		t.Errorf("empty replacement: %q", got)
	}
}
