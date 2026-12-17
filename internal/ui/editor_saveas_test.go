package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/laborin/emed/internal/project"
)

type saveAsTest struct {
	t      *testing.T
	root   string
	app    *tview.Application
	screen tcell.SimulationScreen
	editor *Editor
	tab    *EditorTab
}

// newSaveAsTest opens an untitled document with "draft" typed in it and
// presses save, so the "Save As" dialog is open.
func newSaveAsTest(t *testing.T) *saveAsTest {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("init screen: %v", err)
	}
	screen.SetSize(120, 40)
	app := tview.NewApplication().SetScreen(screen)

	prevRoot := mainAppRoot
	root := t.TempDir()
	editor := NewEditor()
	editor.SetApp(app)
	editor.SetRootPath(root)
	SetMainAppRoot(editor.GetView())
	app.SetRoot(editor.GetView(), true)
	t.Cleanup(func() {
		SetMainAppRoot(prevRoot)
		modalIsOpen = false
		app.Stop()
	})

	editor.NewDocument()
	tab := editor.GetActiveTab()
	app.SetFocus(tab.codeEditor)
	s := &saveAsTest{t: t, root: root, app: app, screen: screen, editor: editor, tab: tab}
	s.typeText("draft")
	editor.SaveCurrentFile()
	s.requireInput()
	return s
}

func (s *saveAsTest) typeText(text string) {
	for _, r := range text {
		s.app.GetFocus().InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone),
			func(p tview.Primitive) { s.app.SetFocus(p) })
	}
}

func (s *saveAsTest) requireInput() *tview.TextArea {
	s.t.Helper()
	input, ok := s.app.GetFocus().(*tview.TextArea)
	if !IsModalOpen() || !ok {
		s.t.Fatalf("expected the Save As input focused, got %T", s.app.GetFocus())
	}
	return input
}

func (s *saveAsTest) submit(name string) {
	s.requireInput().SetText(name, true)
	pressFocused(s.app, tcell.KeyEnter)
}

func (s *saveAsTest) screenText() string {
	s.app.ForceDraw()
	cells, width, _ := s.screen.GetContents()
	var sb strings.Builder
	for i, cell := range cells {
		if i%width == 0 {
			sb.WriteByte('\n')
		}
		for _, r := range cell.Runes {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (s *saveAsTest) requireSavedAt(path string) {
	s.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	if string(data) != "draft" {
		s.t.Fatalf("content on disk = %q", data)
	}
	if s.tab.GetPath() != path || s.tab.IsModified() || s.editor.GetTabByPath(path) != s.tab {
		s.t.Fatalf("tab not moved to %s: path %q, modified %v", path, s.tab.GetPath(), s.tab.IsModified())
	}
	if IsModalOpen() {
		s.t.Fatal("no modal expected after saving")
	}
}

func TestSaveAsNamesUntitledDocument(t *testing.T) {
	s := newSaveAsTest(t)
	var saved, oldPath, newPath string
	s.editor.SetOnFileSaved(func(p string) { saved = p })
	s.editor.SetOnTabPathChanged(func(o, n string) { oldPath, newPath = o, n })
	if err := os.Mkdir(filepath.Join(s.root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	s.submit("sub/new.go")

	path := filepath.Join(s.root, "sub", "new.go")
	s.requireSavedAt(path)
	if saved != path || oldPath != "" || newPath != path {
		t.Fatalf("callbacks: saved %q, path changed %q -> %q", saved, oldPath, newPath)
	}
	if s.tab.GetTitle() != "new.go" {
		t.Fatalf("title = %q", s.tab.GetTitle())
	}
	if s.app.GetFocus() != s.tab.codeEditor {
		t.Fatalf("focus should return to the editor, got %T", s.app.GetFocus())
	}
}

func TestSaveAsRejectsInvalidTargets(t *testing.T) {
	s := newSaveAsTest(t)
	if err := os.Mkdir(filepath.Join(s.root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(s.root, "open.txt")
	writeFile(t, open, "keep")
	s.editor.tabsMu.Lock()
	s.editor.tabsByPath[open] = &EditorTab{path: open}
	s.editor.tabsMu.Unlock()

	for name, message := range map[string]string{
		"  ":            "type a file name",
		"a\nb":          "line breaks",
		"../escape.txt": "inside the project",
		filepath.Join(filepath.Dir(s.root), "x.txt"): "inside the project",
		"sub":           "that is a folder",
		"new/":          "that is a folder",
		"missing/a.txt": "folder does not exist",
		"open.txt":      "already open in another tab",
	} {
		s.submit(name)
		if text := s.screenText(); !strings.Contains(text, message) {
			t.Errorf("%q: message %q not shown in:%s", name, message, text)
		}
	}

	if !s.tab.IsModified() || s.tab.GetPath() != "" {
		t.Fatal("the document must stay untitled and dirty")
	}
	if data, _ := os.ReadFile(open); string(data) != "keep" {
		t.Fatalf("open.txt was changed: %q", data)
	}
}

func TestSaveAsConfirmsOverwrite(t *testing.T) {
	s := newSaveAsTest(t)
	path := filepath.Join(s.root, "a.txt")
	writeFile(t, path, "keep")

	// A second Enter lands on Cancel and goes back to the dialog.
	s.submit("a.txt")
	pressFocused(s.app, tcell.KeyEnter)
	if got := s.requireInput().GetText(); got != "a.txt" {
		t.Fatalf("typed name lost, input has %q", got)
	}
	if data, _ := os.ReadFile(path); string(data) != "keep" {
		t.Fatalf("file overwritten without confirmation: %q", data)
	}

	pressFocused(s.app, tcell.KeyEnter)
	pressFocused(s.app, tcell.KeyTab) // Overwrite
	pressFocused(s.app, tcell.KeyEnter)
	s.requireSavedAt(path)
}

func TestSaveAsEscapeKeepsDocument(t *testing.T) {
	s := newSaveAsTest(t)
	s.typeText("a.txt")
	s.screen.InjectKey(tcell.KeyEscape, 0, tcell.ModNone)
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for open := true; open && time.Now().Before(deadline); {
			s.app.QueueUpdate(func() { open = IsModalOpen() })
		}
		s.app.Stop()
	}()
	if err := s.app.Run(); err != nil {
		t.Fatal(err)
	}
	if IsModalOpen() {
		t.Fatal("Esc should close the dialog")
	}
	if !s.tab.IsModified() || s.tab.GetPath() != "" {
		t.Fatal("cancel must keep the untitled document dirty")
	}
}

func TestLayoutTracksTabSavedWithNewPath(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	l := newSessionTestLayout(t, root)
	l.openFileInodes = map[string]uint64{}
	l.editor.SetRootPath(root)
	l.editor.SetOnFileSaved(l.recordInode)
	l.editor.SetOnTabPathChanged(l.handleTabPathChanged)

	l.editor.NewDocument()
	tab := l.editor.GetActiveTab()
	path := filepath.Join(root, "new.txt")
	if !l.editor.saveTab(tab, path) {
		t.Fatal("save failed")
	}

	session, err := project.NewStore(root).LoadSession()
	if err != nil {
		t.Fatal(err)
	}
	if session.ActiveFile != "new.txt" {
		t.Fatalf("session = %+v", session)
	}
	if _, ok := l.openFileInodes[path]; !ok {
		t.Fatal("inode not recorded for the new path")
	}
	if node := l.fileManager.htree.GetCurrentNode(); node == nil || node.Path != path {
		t.Fatalf("new file not revealed in the tree: %+v", node)
	}
}

func TestCtrlNOpensUntitledDocumentOnlyFromEditor(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	l := newSessionTestLayout(t, root)
	l.app = tview.NewApplication().SetRoot(l.editor.GetView(), true)
	l.editor.SetApp(l.app)
	l.editor.OpenFile(writeProjectFile(t, root, "a.txt", "a"))
	ctrlN := tcell.NewEventKey(tcell.KeyCtrlN, 'n', tcell.ModCtrl)

	l.focusedPanel = 0
	if event, _ := l.handleMainModeCtrlShortcuts(ctrlN); event != ctrlN {
		t.Fatal("the file tree must keep receiving Ctrl+N")
	}
	l.focusedPanel = 1
	if event, handled := l.handleMainModeCtrlShortcuts(ctrlN); event != nil || !handled {
		t.Fatal("Ctrl+N must be consumed in the editor")
	}
	if tab := l.editor.GetActiveTab(); tab == nil || tab.GetPath() != "" || l.editor.GetTabCount() != 2 {
		t.Fatal("expected a new untitled tab")
	}
	if l.app.GetFocus() != l.editor.GetActiveTab().codeEditor {
		t.Fatalf("the new document must be focused, got %T", l.app.GetFocus())
	}
}
