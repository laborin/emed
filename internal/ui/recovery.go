package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"

	"github.com/laborin/emed/internal/core/pathutil"
	"github.com/laborin/emed/internal/logging"
	"github.com/laborin/emed/internal/recovery"
	"github.com/laborin/emed/internal/theme"
)

const (
	// recoveryDelay is the time from an edit to its copy on disk. More edits
	// in between do not restart it, so typing without a pause is also covered.
	recoveryDelay = 2 * time.Second

	// recoverySignalTimeout limits how long a signal waits for the UI loop,
	// which can be blocked writing to a dead terminal.
	recoverySignalTimeout = time.Second

	maxListedRecoveries = 8
	recoveryListWidth   = 50 // the dialog fits in 60 columns
)

type copiedState struct {
	revision uint64
	path     string
}

// documentRecovery keeps the copies on disk equal to the unsaved tabs.
type documentRecovery struct {
	dir    string
	store  *recovery.Store
	copied map[int]copiedState

	timerMu sync.Mutex
	timer   *time.Timer

	// The UI loop is not running anymore and the copies are on disk
	closed    chan struct{}
	closeOnce sync.Once

	asking    bool
	afterward []func()
}

func (l *Layout) setupRecovery() {
	dir, err := recovery.DefaultDir()
	if err != nil {
		logging.Warn("Unsaved changes will not be recoverable: %v", err)
		return
	}
	l.enableRecovery(dir)
}

func (l *Layout) enableRecovery(dir string) {
	l.recovery = &documentRecovery{
		dir:    dir,
		store:  recovery.NewStore(dir),
		copied: make(map[int]copiedState),
		closed: make(chan struct{}),
	}
	l.editor.SetOnDocumentsChanged(l.scheduleRecoverySync)
}

func (l *Layout) scheduleRecoverySync() {
	r := l.recovery
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	if r.timer != nil {
		return
	}
	r.timer = time.AfterFunc(recoveryDelay, func() {
		l.app.QueueUpdate(func() {
			r.timerMu.Lock()
			r.timer = nil
			r.timerMu.Unlock()
			l.syncRecovery()
		})
	})
}

// recoveryProject returns the project of the copies, empty in single file mode.
func (l *Layout) recoveryProject() string {
	if l.projectStore == nil {
		return ""
	}
	return l.projectStore.Root()
}

// syncRecovery queues a copy of every unsaved tab that changed since the last
// call, and removes the copies of tabs that were saved or closed.
func (l *Layout) syncRecovery() {
	r := l.recovery
	unsaved := make(map[int]bool)

	for _, tab := range l.editor.GetAllTabs() {
		if !tab.modified || tab.codeEditor == nil {
			continue
		}
		unsaved[tab.id] = true

		state := copiedState{revision: tab.revision, path: tab.path}
		if last, ok := r.copied[tab.id]; ok && last == state {
			continue
		}
		row, col := tab.codeEditor.GetCursorPosition()
		r.store.Put(tab.id, recovery.Document{
			Project:     l.recoveryProject(),
			Path:        tab.path,
			Content:     tab.codeEditor.buffer.FileContent(),
			Row:         row,
			Col:         col,
			BaseModTime: tab.lastModTime,
			SavedAt:     time.Now(),
		})
		r.copied[tab.id] = state
	}

	for id := range r.copied {
		if !unsaved[id] {
			r.store.Remove(id)
			delete(r.copied, id)
		}
	}
}

// closeRecovery writes the last changes and leaves the copies on disk. It must
// run in the UI goroutine, or after the UI loop ended.
func (l *Layout) closeRecovery() {
	r := l.recovery
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		defer close(r.closed)
		// It also runs after a panic, when a buffer can be broken. Another
		// panic here would leave the terminal without restoring.
		defer func() {
			if p := recover(); p != nil {
				logging.Error("Could not copy the last unsaved changes: %v", p)
			}
		}()
		l.syncRecovery()
		if err := r.store.Close(); err != nil {
			logging.Error("Could not store the unsaved changes: %v", err)
		}
	})
}

func (l *Layout) closeRecoveryFromSignal() {
	if l.recovery == nil {
		return
	}
	go l.app.QueueUpdate(l.closeRecovery)

	select {
	case <-l.recovery.closed:
	case <-time.After(recoverySignalTimeout):
		logging.Warn("The UI did not answer, changes from the last seconds can be missing in the recovery copies")
	}
}

// discardRecovery removes the copies after the user chose to quit without
// saving.
func (l *Layout) discardRecovery() {
	r := l.recovery
	if r == nil {
		return
	}
	if err := r.store.Discard(); err != nil {
		logging.Error("Could not remove the recovery copies: %v", err)
	}
}

// afterRecovery runs f now, or when the recovery dialog closes if it is open.
func (l *Layout) afterRecovery(f func()) {
	if l.recovery != nil && l.recovery.asking {
		l.recovery.afterward = append(l.recovery.afterward, f)
		return
	}
	f()
}

// isRecoverable reports if a copy belongs to what is open in this emed.
func (l *Layout) isRecoverable(doc recovery.Document) bool {
	if l.singleFileMode {
		return doc.Path != "" && doc.Path == l.startupFile
	}
	root := l.recoveryProject()
	if root == "" {
		return false
	}
	return doc.Project == root || doc.Path != "" && pathutil.IsWithin(root, doc.Path)
}

// offerRecovery asks what to do with the unsaved changes of an emed that did
// not exit cleanly, if there are any.
func (l *Layout) offerRecovery() {
	if l.recovery == nil {
		return
	}
	orphans, err := recovery.FindOrphans(l.recovery.dir, l.isRecoverable)
	if err != nil {
		logging.Error("Could not look for unsaved changes: %v", err)
		return
	}

	var pending []recovery.Orphan
	for _, item := range orphans.Items {
		if item.IsSaved() {
			l.deleteOrphan(orphans, item)
			continue
		}
		pending = append(pending, item)
	}
	if len(pending) == 0 {
		l.releaseOrphans(orphans)
		return
	}

	l.recovery.asking = true
	done := func() {
		l.releaseOrphans(orphans)
		l.recovery.asking = false
		afterward := l.recovery.afterward
		l.recovery.afterward = nil
		for _, f := range afterward {
			f()
		}
	}
	showRecoveryDialog(l.app, l.describeRecoveries(pending), recoveryActions{
		recover: func() {
			l.recoverDocuments(orphans, pending)
			done()
		},
		discard: func() {
			for _, item := range pending {
				l.deleteOrphan(orphans, item)
			}
			done()
		},
		later: done,
	})
}

func (l *Layout) deleteOrphan(orphans *recovery.Orphans, item recovery.Orphan) {
	if err := orphans.Delete(item); err != nil {
		logging.Error("Could not remove a recovery copy: %v", err)
	}
}

func (l *Layout) releaseOrphans(orphans *recovery.Orphans) {
	if err := orphans.Release(); err != nil {
		logging.Error("Could not release the recovery copies: %v", err)
	}
}

// recoverDocuments opens the documents with their unsaved content. The old
// copies are removed only when this emed has its own copies on disk.
func (l *Layout) recoverDocuments(orphans *recovery.Orphans, items []recovery.Orphan) {
	var opened []recovery.Orphan
	for _, item := range items {
		if l.recoverDocument(item.Document) {
			opened = append(opened, item)
		} else {
			logging.Error("Could not recover the changes of %s, its copy is kept", item.Path)
		}
	}

	l.syncRecovery()
	if err := l.recovery.store.Flush(); err != nil {
		logging.Error("Keeping the old recovery copies, the new ones failed: %v", err)
		return
	}
	for _, item := range opened {
		l.deleteOrphan(orphans, item)
	}
}

func (l *Layout) recoverDocument(doc recovery.Document) bool {
	var tab *EditorTab
	missing := false

	if doc.Path != "" {
		if _, err := os.Stat(doc.Path); err == nil {
			l.OpenFile(doc.Path)
			tab = l.editor.GetTabByPath(doc.Path)
		} else {
			missing = true
		}
	}
	if tab == nil {
		if l.singleFileMode {
			return false
		}
		l.newDocument()
		tab = l.editor.GetActiveTab()
		if missing {
			l.editor.setTabPath(tab, doc.Path)
		}
	}

	tab.codeEditor.SetUnsavedContent(doc.Content, doc.Row, doc.Col)
	// With this set, saving asks before replacing a file that changed
	if doc.Path != "" && (missing || !tab.lastModTime.Equal(doc.BaseModTime)) {
		tab.externallyModified = true
	}
	return true
}

// setTabPath binds an untitled tab to a path that does not exist on disk.
func (e *Editor) setTabPath(tab *EditorTab, path string) {
	e.tabsMu.Lock()
	tab.path = path
	e.tabsByPath[path] = tab
	e.tabsMu.Unlock()
	tab.codeEditor.SetFilePath(path)
	e.UpdateTabBar()
}

func (l *Layout) describeRecoveries(items []recovery.Orphan) []string {
	var lines []string
	// Newest first, the items come in the order they will be opened
	for i := len(items) - 1; i >= 0; i-- {
		if len(lines) == maxListedRecoveries && i > 0 {
			lines = append(lines, fmt.Sprintf("and %d more", i+1))
			break
		}
		doc := items[i].Document

		name := "Untitled"
		if doc.Path != "" {
			name = filepath.Base(doc.Path)
			if rel, ok := projectRelPath(l.recoveryProject(), doc.Path); ok {
				name = rel
			}
		}
		note := ""
		if doc.Path != "" {
			if info, err := os.Stat(doc.Path); err != nil {
				note = " (deleted)"
			} else if !info.ModTime().Equal(doc.BaseModTime) {
				note = " (changed on disk)"
			}
		}
		date := doc.SavedAt.Local().Format("Jan 02 15:04") + "  "
		if extra := runewidth.StringWidth(name) - (recoveryListWidth - len(date) - len(note)); extra > 0 {
			name = runewidth.TruncateLeft(name, extra+1, "…")
		}
		lines = append(lines, date+name+note)
	}
	return lines
}

type recoveryActions struct {
	recover, discard, later func()
}

// showRecoveryDialog lists the unsaved documents. "Recover" has the initial
// focus and Esc means "Later", so no key pressed by accident loses anything.
func showRecoveryDialog(app *tview.Application, documents []string, actions recoveryActions) {
	modal, content := NewConfiguredModal(app, EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      recoveryListWidth + 8,
		FixedHeight:     len(documents) + 9,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " Unsaved Changes Found ",
		TitleAlign:      tview.AlignCenter,
	}, true)
	modal.SetPreviousRoot(GetMainAppRoot())
	modal.modal.SetOnCancel(func() {
		// Cancel closes the modal after this callback
		go app.QueueUpdateDraw(actions.later)
	})

	message := tview.NewTextView().
		SetText("emed closed before these changes were saved:").
		SetTextAlign(tview.AlignCenter)
	list := tview.NewTextView().SetText(strings.Join(documents, "\n")).SetWrap(false)

	newButton := func(label string, action func()) *tview.Button {
		button := tview.NewButton(label).SetSelectedFunc(func() {
			modal.Close()
			action()
		})
		button.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
		button.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))
		return button
	}
	buttons := []*tview.Button{
		newButton("Recover", actions.recover),
		newButton("Later", actions.later),
		newButton("Discard", actions.discard),
	}

	row := tview.NewFlex().AddItem(nil, 0, 1, false)
	for i, button := range buttons {
		next := buttons[(i+1)%len(buttons)]
		previous := buttons[(i+len(buttons)-1)%len(buttons)]
		button.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			switch event.Key() {
			case tcell.KeyTab, tcell.KeyRight:
				app.SetFocus(next)
				return nil
			case tcell.KeyBacktab, tcell.KeyLeft:
				app.SetFocus(previous)
				return nil
			}
			return event
		})
		row.AddItem(button, 11, 0, i == 0).AddItem(nil, 1, 0, false)
	}
	row.AddItem(nil, 0, 1, false)

	content.
		AddItem(nil, 1, 0, false).
		AddItem(message, 1, 0, false).
		AddItem(nil, 1, 0, false).
		AddItem(tview.NewFlex().
			AddItem(nil, 4, 0, false).
			AddItem(list, 0, 1, false).
			AddItem(nil, 2, 0, false), 0, 1, false).
		AddItem(nil, 1, 0, false).
		AddItem(row, 1, 0, true).
		AddItem(nil, 1, 0, false)

	modal.Show()
	app.SetFocus(buttons[0])
}
