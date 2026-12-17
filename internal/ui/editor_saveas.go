package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/laborin/emed/internal/core/pathutil"
	"github.com/laborin/emed/internal/theme"
)

// saveTarget is a validated destination for "Save as".
type saveTarget struct {
	path   string
	exists bool
}

// SetRootPath sets the project root. "Save as" resolves relative names
// against it and refuses paths outside of it.
func (e *Editor) SetRootPath(root string) {
	e.rootPath = root
}

// SetOnTabPathChanged sets a callback for when a save moves a tab to a new
// path. oldPath is empty when the tab was an untitled document.
func (e *Editor) SetOnTabPathChanged(handler func(oldPath, newPath string)) {
	e.onTabPathChanged = handler
}

// resolveSaveTarget turns the name typed in the "Save as" dialog into a
// path inside the project root where tab can be saved.
func (e *Editor) resolveSaveTarget(tab *EditorTab, name string) (saveTarget, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return saveTarget{}, errors.New("type a file name")
	}
	if strings.ContainsAny(name, "\r\n") {
		return saveTarget{}, errors.New("the file name can not have line breaks")
	}

	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.rootPath, path)
	}
	path = filepath.Clean(path)

	if !pathutil.IsWithin(e.rootPath, path) {
		return saveTarget{}, errors.New("the file must be inside the project")
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() || strings.HasSuffix(name, "/") {
		return saveTarget{}, errors.New("that is a folder, add a file name")
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return saveTarget{}, errors.New("the folder does not exist")
	}
	if other := e.GetTabByPath(path); other != nil && other != tab {
		return saveTarget{}, errors.New("that file is already open in another tab")
	}

	_, err := os.Lstat(path)
	return saveTarget{path: path, exists: err == nil}, nil
}

// showSaveAsDialog asks where to save tab, starting with name in the input.
func (e *Editor) showSaveAsDialog(tab *EditorTab, name string) {
	if e.dialogManager == nil {
		return
	}

	e.dialogManager.ShowSaveAsDialog(name,
		func(name string) (saveTarget, error) {
			return e.resolveSaveTarget(tab, name)
		},
		func(name string, target saveTarget) {
			if !target.exists {
				e.saveTab(tab, target.path)
				return
			}
			e.dialogManager.ShowOverwriteDialog(target.path,
				func() { e.saveTab(tab, target.path) },
				func() { e.showSaveAsDialog(tab, name) },
			)
		},
	)
}

// ShowSaveAsDialog asks for a file name. resolve validates it: its error is
// shown in the dialog, which stays open. onAccept runs after the dialog closes.
func (dm *EditorDialogManager) ShowSaveAsDialog(
	name string,
	resolve func(name string) (saveTarget, error),
	onAccept func(name string, target saveTarget),
) {
	if dm.app == nil {
		return
	}

	modal, content := NewConfiguredModal(dm.app, EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      64,
		FixedHeight:     8,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " Save As ",
		TitleAlign:      tview.AlignCenter,
	}, true)
	modal.SetPreviousRoot(GetMainAppRoot())

	label := tview.NewTextView().SetText("File name, relative to the project root:")
	status := tview.NewTextView().SetText("Enter: save   Esc: cancel")

	input := tview.NewTextArea().SetText(name, true).SetWrap(false)
	input.SetTextStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
	input.SetBackgroundColor(theme.Current.ModalBg)
	input.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() != tcell.KeyEnter {
			return event
		}
		target, err := resolve(input.GetText())
		if err != nil {
			status.SetText(err.Error())
			return nil
		}
		modal.Close()
		onAccept(input.GetText(), target)
		return nil
	})

	padded := func(item tview.Primitive, focus bool) *tview.Flex {
		return tview.NewFlex().
			AddItem(nil, 2, 0, false).
			AddItem(item, 0, 1, focus).
			AddItem(nil, 2, 0, false)
	}
	content.
		AddItem(nil, 1, 0, false).
		AddItem(padded(label, false), 1, 0, false).
		AddItem(padded(input, true), 1, 0, true).
		AddItem(nil, 1, 0, false).
		AddItem(padded(status, false), 1, 0, false)

	modal.Show()
	dm.app.SetFocus(input)
}

// ShowOverwriteDialog confirms replacing an existing file. "Cancel" has the
// initial focus, so a repeated Enter can not overwrite anything.
func (dm *EditorDialogManager) ShowOverwriteDialog(path string, onOverwrite, onBack func()) {
	if dm.app == nil {
		return
	}

	modal, content := NewConfiguredModal(dm.app, EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      60,
		FixedHeight:     9,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " File Exists ",
		TitleAlign:      tview.AlignCenter,
	}, true)
	modal.SetPreviousRoot(GetMainAppRoot())

	message := tview.NewTextView().
		SetText(fmt.Sprintf("'%s' already exists.\n\nDo you want to overwrite it?", filepath.Base(path))).
		SetTextAlign(tview.AlignCenter)

	newButton := func(label string, action func()) *tview.Button {
		button := tview.NewButton(label).SetSelectedFunc(func() {
			modal.Close()
			action()
		})
		button.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
		button.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))
		return button
	}
	overwriteBtn := newButton("Overwrite", onOverwrite)
	cancelBtn := newButton("Cancel", onBack)

	focusOther := func(other *tview.Button) func(*tcell.EventKey) *tcell.EventKey {
		return func(event *tcell.EventKey) *tcell.EventKey {
			switch event.Key() {
			case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyLeft, tcell.KeyRight:
				dm.app.SetFocus(other)
				return nil
			}
			return event
		}
	}
	overwriteBtn.SetInputCapture(focusOther(cancelBtn))
	cancelBtn.SetInputCapture(focusOther(overwriteBtn))

	buttons := tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(overwriteBtn, 13, 0, false).
		AddItem(nil, 2, 0, false).
		AddItem(cancelBtn, 10, 0, true).
		AddItem(nil, 0, 1, false)

	content.
		AddItem(nil, 1, 0, false).
		AddItem(message, 0, 1, false).
		AddItem(buttons, 1, 0, true).
		AddItem(nil, 1, 0, false)

	modal.Show()
	dm.app.SetFocus(cancelBtn)
}
