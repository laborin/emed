package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/laborin/emed/internal/core/pathutil"
	"github.com/laborin/emed/internal/core/search"
	"github.com/laborin/emed/internal/logging"
	"github.com/laborin/emed/internal/theme"
)

const (
	replaceAllHint    = "[#666666]Alt+A replace all[-]"
	replaceDialogPage = "dialog"
)

// searchQuery is what the user asked to search. The zero value means none.
type searchQuery struct {
	term                               string
	caseSensitive, wholeWord, useRegex bool
}

func (m *ProjectSearchModal) query() searchQuery {
	return searchQuery{m.searchTerm, m.caseSensitive, m.wholeWord, m.useRegex}
}

// replaceTarget is one file to change. tab is set when the file has unsaved
// changes in the editor, then only the tab is modified.
type replaceTarget struct {
	path string
	tab  *EditorTab
	rows map[int]bool
}

type replacePlan struct {
	targets []replaceTarget
	matches int
	skipped int // files outside of the project
}

func (m *ProjectSearchModal) handleReplaceRune(r rune) bool {
	if r != 'a' && r != 'A' {
		return false
	}
	m.confirmReplaceAll()
	return true
}

// planReplaceAll groups the results by real file, so a file that is also
// reachable through a symlink is changed only once.
func (m *ProjectSearchModal) planReplaceAll() (replacePlan, error) {
	root, err := os.Getwd()
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return replacePlan{}, err
	}

	unsaved := make(map[string]*EditorTab)
	if m.getOpenFiles != nil {
		for path, tab := range m.getOpenFiles() {
			if !tab.IsModified() {
				continue
			}
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				path = resolved
			}
			unsaved[path] = tab
		}
	}

	var plan replacePlan
	targets := make(map[string]int)
	source := make(map[string]string) // real path -> path in the results
	for _, result := range m.results {
		path, err := filepath.Abs(result.FilePath)
		if err == nil {
			path, err = filepath.EvalSymlinks(path)
		}
		if err != nil {
			path = result.FilePath // writing it will fail and be reported
		} else if !pathutil.IsWithin(root, path) {
			if _, seen := source[path]; !seen {
				source[path] = result.FilePath
				plan.skipped++
			}
			continue
		}

		index, ok := targets[path]
		if !ok {
			index = len(plan.targets)
			targets[path] = index
			source[path] = result.FilePath
			plan.targets = append(plan.targets, replaceTarget{path: path, tab: unsaved[path], rows: make(map[int]bool)})
		}
		if source[path] != result.FilePath {
			continue
		}
		plan.matches++
		plan.targets[index].rows[result.Line-1] = true
	}
	return plan, nil
}

// confirmReplaceAll asks before replacing, because there is no undo for the
// files on disk.
func (m *ProjectSearchModal) confirmReplaceAll() {
	query := m.query()
	if query.term == "" {
		return
	}
	if m.resultsQuery != query {
		m.hint.SetText("[yellow]Searching, try again[-]")
		if m.runningQuery != query {
			m.debouncedSearch()
		}
		return
	}
	if len(m.results) == 0 {
		return
	}

	regex, err := m.buildSearchRegex()
	if err != nil {
		logging.Error("Invalid search pattern: %v", err)
		return
	}
	plan, err := m.planReplaceAll()
	if err != nil {
		logging.Error("Could not prepare the replacement: %v", err)
		m.showDialog(fmt.Sprintf("Could not replace.\n\n%v", err), []string{"OK"}, func(string) {})
		return
	}
	if len(plan.targets) == 0 {
		m.showDialog("All the files with matches are outside of the project.", []string{"OK"}, func(string) {})
		return
	}

	focus := m.app.GetFocus()
	m.showDialog(m.describePlan(plan), []string{"Cancel", "Replace"}, func(button string) {
		if button != "Replace" {
			m.app.SetFocus(focus)
			return
		}
		m.performReplaceAll(plan, regex)
	})
}

func (m *ProjectSearchModal) describePlan(plan replacePlan) string {
	tabs := 0
	for _, target := range plan.targets {
		if target.tab != nil {
			tabs++
		}
	}

	count := fmt.Sprintf("%s in %s", plural(plan.matches, "match", "matches"), plural(len(plan.targets), "file", "files"))
	text := fmt.Sprintf("Replace %s with '%s'?", count, m.replaceTerm)
	if m.replaceTerm == "" {
		text = fmt.Sprintf("Delete %s?", count)
	}
	if files := len(plan.targets) - tabs; files > 0 {
		text += fmt.Sprintf("\n\n%s will be written to disk. There is no undo for that.", plural(files, "file", "files"))
	}
	if tabs > 0 {
		text += fmt.Sprintf("\n\n%s with unsaved changes will change only in the editor.", plural(tabs, "tab", "tabs"))
	}
	if plan.skipped > 0 {
		text += fmt.Sprintf("\n\n%s outside of the project will not change.", plural(plan.skipped, "file", "files"))
	}
	return text
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (m *ProjectSearchModal) performReplaceAll(plan replacePlan, regex *regexp.Regexp) {
	inTabs, inFiles, failed := 0, 0, 0
	for _, target := range plan.targets {
		if target.tab != nil {
			inTabs += m.replaceInTab(target.tab, regex)
			continue
		}
		count, err := m.replaceInFile(target.path, target.rows, regex)
		if err != nil {
			logging.Error("Could not replace in %s: %v", target.path, err)
			failed++
			continue
		}
		// Open tabs without changes are reloaded by the file watcher
		inFiles += count
	}

	text := fmt.Sprintf("%s in files", plural(inFiles, "replacement", "replacements"))
	if inTabs > 0 {
		text += fmt.Sprintf("\n%s in unsaved tabs", plural(inTabs, "replacement", "replacements"))
	}
	if failed > 0 {
		text += fmt.Sprintf("\n\n%s could not be changed, see the log.", plural(failed, "file", "files"))
	}
	m.showDialog(text, []string{"OK"}, func(string) {
		if m.onClose != nil {
			m.onClose()
		}
	})
}

// replaceInTab replaces in the whole buffer. The search reads the disk, so
// its line numbers can be wrong for a tab with changes.
func (m *ProjectSearchModal) replaceInTab(tab *EditorTab, regex *regexp.Regexp) int {
	if tab.codeEditor == nil || tab.codeEditor.buffer == nil {
		return 0
	}

	replacements := 0
	for row := range tab.codeEditor.buffer.GetLineCount() {
		line, count := search.ReplaceInLine(string(tab.codeEditor.buffer.GetLine(row)), regex, m.replaceTerm, !m.useRegex)
		if count > 0 {
			tab.codeEditor.replaceLine(row, line)
			replacements += count
		}
	}
	if replacements > 0 {
		tab.codeEditor.finishReplace()
	}
	return replacements
}

func (m *ProjectSearchModal) replaceInFile(path string, rows map[int]bool, regex *regexp.Regexp) (int, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}

	lines := strings.Split(string(content), "\n")
	replacements := 0

	for row := range rows {
		if row < 0 || row >= len(lines) {
			continue
		}
		// The search does not see the "\r" of Windows line endings
		text, hadCR := strings.CutSuffix(lines[row], "\r")
		line, count := search.ReplaceInLine(text, regex, m.replaceTerm, !m.useRegex)
		if count == 0 {
			continue
		}
		if hadCR {
			line += "\r"
		}
		lines[row] = line
		replacements += count
	}

	if replacements > 0 {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			return 0, err
		}
	}
	return replacements, nil
}

// showDialog shows a question over the search. The first button has the
// initial focus, and onDone gets the pressed button or "" after Esc.
func (m *ProjectSearchModal) showDialog(text string, buttons []string, onDone func(button string)) {
	dialog := tview.NewModal().
		SetText(tview.Escape(text)).
		AddButtons(buttons).
		SetBackgroundColor(theme.Current.ModalBg).
		SetButtonStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg)).
		SetButtonActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))
	m.dialogDone = func(button string) {
		m.dialogDone = nil
		m.pages.RemovePage(replaceDialogPage)
		m.Focus()
		onDone(button)
	}
	dialog.SetDoneFunc(func(_ int, label string) {
		if m.dialogDone != nil {
			m.dialogDone(label)
		}
	})
	m.pages.AddPage(replaceDialogPage, dialog, true, true)
	m.app.SetFocus(dialog)
}

// closeDialog cancels the open question and reports if there was one.
func (m *ProjectSearchModal) closeDialog() bool {
	if m.dialogDone == nil {
		return false
	}
	m.dialogDone("")
	return true
}
