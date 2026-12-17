package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// newFileErrorTest returns a file manager over a project with "dir/a.txt",
// attached to a headless app, with dir selected.
func newFileErrorTest(t *testing.T) (*tview.Application, tcell.SimulationScreen, *FileManager, string) {
	t.Helper()

	root := t.TempDir()
	writeProjectFile(t, root, "dir/a.txt", "a")
	t.Chdir(root)

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("init screen: %v", err)
	}
	screen.SetSize(120, 40)
	app := tview.NewApplication().SetScreen(screen)
	fm := NewFileManager()
	fm.SetApp(app)
	prevRoot := mainAppRoot
	SetMainAppRoot(fm.htree)
	app.SetRoot(fm.htree, true)
	t.Cleanup(func() {
		SetMainAppRoot(prevRoot)
		modalIsOpen = false
		app.Stop()
	})

	fm.htree.SetCurrentNode(fm.htree.FindNodeByPath(filepath.Join(root, "dir")))
	return app, screen, fm, root
}

func requireFileError(t *testing.T, app *tview.Application, screen tcell.SimulationScreen, want string) {
	t.Helper()

	requireSaveErrorShown(t, app) // same OK dialog
	app.ForceDraw()
	cells, width, _ := screen.GetContents()
	var sb strings.Builder
	for i, cell := range cells {
		if i%width == 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(string(cell.Runes))
	}
	if !strings.Contains(sb.String(), want) {
		t.Fatalf("%q not shown in:%s", want, sb.String())
	}

	pressFocused(app, tcell.KeyEnter)
	if IsModalOpen() {
		t.Fatal("OK should close the error dialog")
	}
}

// replaceWithFile removes the directory behind the tree's back and leaves a
// regular file in its place, so operations inside it fail even as root.
func replaceWithFile(t *testing.T, dir string) {
	t.Helper()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "")
}

func TestCreateErrorsAreShown(t *testing.T) {
	app, screen, fm, root := newFileErrorTest(t)
	replaceWithFile(t, filepath.Join(root, "dir"))

	fm.CreateNewFile()
	requireFileError(t, app, screen, "Could not create the file")

	fm.CreateNewDirectory()
	requireFileError(t, app, screen, "Could not create the directory")
}

func TestPasteErrorIsShown(t *testing.T) {
	app, screen, fm, _ := newFileErrorTest(t)

	fm.CopySelected()
	fm.PasteClipboard() // dir into dir

	requireFileError(t, app, screen, "cannot copy dir into itself")
}

func TestRenameErrorIsShown(t *testing.T) {
	app, screen, fm, root := newFileErrorTest(t)
	writeFile(t, filepath.Join(root, "taken"), "keep")

	fm.RenameSelected(nil)
	input, ok := app.GetFocus().(*tview.TextArea)
	if !ok {
		t.Fatalf("rename input not focused, got %T", app.GetFocus())
	}
	input.SetText("taken", true)
	input.GetInputCapture()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	requireFileError(t, app, screen, "destination already exists: taken")
}

func TestDeleteErrorIsShown(t *testing.T) {
	app, screen, fm, root := newFileErrorTest(t)

	fm.performDelete(root, filepath.Dir(root), -1, 0)

	requireFileError(t, app, screen, "cannot delete working directory")
}

func TestErrorModalShowsEndOfLongMessage(t *testing.T) {
	app, screen, fm, _ := newFileErrorTest(t)
	long := "/" + strings.Repeat("some-long-directory-name/", 20)

	fm.reportError("paste 'x'", &os.PathError{Op: "open", Path: long, Err: os.ErrPermission})

	requireFileError(t, app, screen, "permission denied")
}
