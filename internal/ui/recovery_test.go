package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/laborin/emed/internal/recovery"
)

type recoveryTest struct {
	t    *testing.T
	root string
	swap string
	l    *Layout
}

// newRecoveryTest creates a project with the file a.txt.
func newRecoveryTest(t *testing.T) *recoveryTest {
	t.Helper()
	r := &recoveryTest{t: t, root: t.TempDir(), swap: filepath.Join(t.TempDir(), "swap")}
	writeProjectFile(t, r.root, "a.txt", "saved\n")
	r.start()
	return r
}

func (r *recoveryTest) path(name string) string { return filepath.Join(r.root, name) }

// start opens the project in a new emed.
func (r *recoveryTest) start() {
	r.t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		r.t.Fatal(err)
	}
	screen.SetSize(120, 40)

	l := newSessionTestLayout(r.t, r.root)
	l.app = tview.NewApplication().SetScreen(screen)
	l.openFileInodes = make(map[string]uint64)
	l.editor.SetApp(l.app)
	l.enableRecovery(r.swap)
	l.rebuildLayout()

	prevRoot := mainAppRoot
	SetMainAppRoot(l.mainArea)
	l.app.SetRoot(l.mainArea, true)
	r.t.Cleanup(func() {
		l.closeRecovery()
		SetMainAppRoot(prevRoot)
		modalIsOpen = false
		l.app.Stop()
	})
	r.l = l
}

// crash ends emed without a question to the user and starts another one.
func (r *recoveryTest) crash() {
	r.t.Helper()
	r.l.closeRecovery()
	r.start()
	r.l.offerRecovery()
}

func (r *recoveryTest) typeText(text string) {
	editor := r.l.editor.GetActiveTab().codeEditor
	for _, char := range text {
		editor.insertRune(char)
	}
}

func (r *recoveryTest) press(label string) {
	r.t.Helper()
	for range 3 {
		button, ok := r.l.app.GetFocus().(*tview.Button)
		if !ok {
			r.t.Fatalf("no dialog, the focus is in %T", r.l.app.GetFocus())
		}
		key := tcell.KeyTab
		if button.GetLabel() == label {
			key = tcell.KeyEnter
		}
		event := tcell.NewEventKey(key, 0, tcell.ModNone)
		if capture := button.GetInputCapture(); capture != nil {
			event = capture(event)
		}
		if event != nil {
			button.InputHandler()(event, func(p tview.Primitive) { r.l.app.SetFocus(p) })
			return
		}
	}
	r.t.Fatalf("button %q not found", label)
}

func (r *recoveryTest) copies() []string {
	r.t.Helper()
	if err := r.l.recovery.store.Flush(); err != nil {
		r.t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(r.swap, "*", "*.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	return files
}

func (r *recoveryTest) activeContent() string {
	return r.l.editor.GetActiveTab().codeEditor.buffer.FileContent()
}

func TestRecoverUnsavedFile(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.crash()

	if button, ok := r.l.app.GetFocus().(*tview.Button); !ok || button.GetLabel() != "Recover" {
		t.Fatalf("expected the focus in Recover, got %T", r.l.app.GetFocus())
	}
	r.press("Recover")

	tab := r.l.editor.GetActiveTab()
	if tab == nil || tab.path != r.path("a.txt") {
		t.Fatalf("active tab = %+v, want a.txt", tab)
	}
	if got := r.activeContent(); got != "new saved\n" {
		t.Errorf("content = %q", got)
	}
	if !tab.modified || tab.externallyModified {
		t.Errorf("modified = %v, conflict = %v, want modified without conflict", tab.modified, tab.externallyModified)
	}
	if _, col := tab.codeEditor.GetCursorPosition(); col != 4 {
		t.Errorf("cursor column = %d, want 4", col)
	}
	if n := len(r.copies()); n != 1 {
		t.Errorf("%d copies, want only the one of the new emed", n)
	}

	// Another crash right after recovering loses nothing
	r.crash()
	r.press("Recover")
	if got := r.activeContent(); got != "new saved\n" {
		t.Errorf("content after the second crash = %q", got)
	}

	r.l.editor.SaveCurrentFile()
	r.l.syncRecovery()
	if n := len(r.copies()); n != 0 {
		t.Errorf("%d copies left after saving", n)
	}
	r.crash()
	if IsModalOpen() {
		t.Error("recovery offered after saving")
	}
}

func TestRecoverUntitledDocument(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.newDocument()
	r.typeText("draft")
	r.crash()
	r.press("Recover")

	tab := r.l.editor.GetActiveTab()
	if tab == nil || tab.path != "" || !tab.modified || r.activeContent() != "draft" {
		t.Errorf("tab = %+v, want the untitled draft", tab)
	}
}

func TestRecoverWarnsAboutChangedFile(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("mine ")
	r.l.closeRecovery()

	writeProjectFile(t, r.root, "a.txt", "theirs\n")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(r.path("a.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	r.start()
	r.l.offerRecovery()
	r.press("Recover")

	if r.activeContent() != "mine saved\n" || !r.l.editor.GetActiveTab().externallyModified {
		t.Fatal("the recovered tab must have my changes and be marked as a conflict")
	}
	r.l.editor.SaveCurrentFile()
	if !IsModalOpen() {
		t.Error("saving must ask before replacing the changes of the disk")
	}
	if data, _ := os.ReadFile(r.path("a.txt")); string(data) != "theirs\n" {
		t.Errorf("file overwritten: %q", data)
	}
}

func TestRecoverDeletedFile(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("mine ")
	if err := os.Remove(r.path("a.txt")); err != nil {
		t.Fatal(err)
	}
	r.crash()
	r.press("Recover")

	tab := r.l.editor.GetActiveTab()
	if tab.path != r.path("a.txt") || r.activeContent() != "mine saved\n" {
		t.Fatalf("path = %q, content = %q", tab.path, r.activeContent())
	}
	if r.l.editor.GetTabByPath(tab.path) != tab {
		t.Error("the tab can not be found by its path")
	}
	if !r.l.editor.saveTab(tab, tab.path) {
		t.Fatal("save failed")
	}
	if data, _ := os.ReadFile(r.path("a.txt")); string(data) != "mine saved\n" {
		t.Errorf("file = %q", data)
	}
}

func TestDiscardRecovery(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.crash()
	r.press("Discard")

	if n := len(r.copies()); n != 0 {
		t.Errorf("%d copies left after discarding", n)
	}
	if r.l.editor.HasUnsavedChanges() {
		t.Error("discarded changes are in the editor")
	}
}

func TestLaterKeepsTheCopies(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.crash()

	launched := false
	r.l.afterRecovery(func() { launched = true })
	if launched {
		t.Error("did not wait for the dialog")
	}
	r.press("Later")
	if !launched {
		t.Error("the waiting action did not run")
	}
	if n := len(r.copies()); n != 1 {
		t.Fatalf("copies = %d, want 1", n)
	}

	r.crash()
	if !IsModalOpen() {
		t.Error("recovery not offered again")
	}
}

func TestQuitWithoutSavingRemovesTheCopies(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.l.syncRecovery()
	if n := len(r.copies()); n != 1 {
		t.Fatalf("copies = %d, want 1", n)
	}

	r.l.discardRecovery() // what "quit" does after the user confirms
	r.crash()
	if IsModalOpen() {
		t.Error("recovery offered after quitting without saving")
	}
}

func TestClosedAndRenamedTabs(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.l.syncRecovery()

	if err := os.Rename(r.path("a.txt"), r.path("b.txt")); err != nil {
		t.Fatal(err)
	}
	r.l.editor.UpdateFilePath(r.path("a.txt"), r.path("b.txt"))
	r.l.syncRecovery()
	copies := r.copies()
	if len(copies) != 1 {
		t.Fatalf("copies = %d, want 1", len(copies))
	}
	if data, _ := os.ReadFile(copies[0]); !strings.Contains(string(data), "b.txt") {
		t.Errorf("the copy does not follow the rename: %s", data)
	}

	r.l.editor.doCloseCurrentTab()
	r.l.syncRecovery()
	if n := len(r.copies()); n != 0 {
		t.Errorf("%d copies left after closing the tab", n)
	}
}

// Project replace changes the buffer directly, without the editor widget.
func TestProjectReplaceIsCopied(t *testing.T) {
	r := newRecoveryTest(t)
	r.l.OpenFile(r.path("a.txt"))
	r.typeText("new ")
	r.l.syncRecovery()

	modal := &ProjectSearchModal{replaceTerm: "replaced"}
	modal.replaceInBuffer(r.l.editor.GetActiveTab(), []SearchResult{{Line: 1}}, regexp.MustCompile("saved"))
	r.l.syncRecovery()
	copies := r.copies()
	if len(copies) != 1 {
		t.Fatalf("copies = %d, want 1", len(copies))
	}
	if data, _ := os.ReadFile(copies[0]); !strings.Contains(string(data), "new replaced") {
		t.Errorf("copy without the replacement: %s", data)
	}
}

func TestRecoveryMatchesOnlyWhatIsOpen(t *testing.T) {
	root := t.TempDir()
	project := newSessionTestLayout(t, root)
	single := &Layout{singleFileMode: true, startupFile: filepath.Join(root, "a.txt")}

	tests := []struct {
		name                    string
		doc                     recovery.Document
		wantProject, wantSingle bool
	}{
		{"file of the project", recovery.Document{Project: root, Path: filepath.Join(root, "a.txt")}, true, true},
		{"opened alone", recovery.Document{Path: filepath.Join(root, "a.txt")}, true, true},
		{"another file", recovery.Document{Path: filepath.Join(root, "b.txt")}, true, false},
		{"untitled of the project", recovery.Document{Project: root}, true, false},
		{"outside, opened from the project", recovery.Document{Project: root, Path: "/etc/hosts"}, true, false},
		{"another project", recovery.Document{Project: "/other", Path: "/other/a.txt"}, false, false},
		{"untitled of another project", recovery.Document{Project: "/other"}, false, false},
	}
	for _, tt := range tests {
		if got := project.isRecoverable(tt.doc); got != tt.wantProject {
			t.Errorf("%s: project = %v, want %v", tt.name, got, tt.wantProject)
		}
		if got := single.isRecoverable(tt.doc); got != tt.wantSingle {
			t.Errorf("%s: single file = %v, want %v", tt.name, got, tt.wantSingle)
		}
	}
}

func TestRecoveryListFitsTheDialog(t *testing.T) {
	l := newSessionTestLayout(t, t.TempDir())
	var items []recovery.Orphan
	for range 12 {
		items = append(items, recovery.Orphan{Document: recovery.Document{
			Path: "/gone/" + strings.Repeat("long", 30) + ".go", SavedAt: time.Now(),
		}})
	}

	lines := l.describeRecoveries(items)
	if len(lines) != maxListedRecoveries+1 || lines[maxListedRecoveries] != "and 4 more" {
		t.Errorf("lines = %d, last %q", len(lines), lines[len(lines)-1])
	}
	if width := tview.TaggedStringWidth(lines[0]); width > recoveryListWidth || !strings.HasSuffix(lines[0], "long.go (deleted)") {
		t.Errorf("line %q is %d wide", lines[0], width)
	}
}
