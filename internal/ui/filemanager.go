// Package ui provides the main user interface components for the emed text editor.
package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/laborin/emed/internal/config"
	coreclipboard "github.com/laborin/emed/internal/core/clipboard"
	"github.com/laborin/emed/internal/core/pathutil"
	"github.com/laborin/emed/internal/filemanager/clipboard"
	"github.com/laborin/emed/internal/filemanager/operations"
	"github.com/laborin/emed/internal/logging"
	"github.com/laborin/emed/internal/theme"
	"github.com/rivo/tview"
)

// FileManager provides file system navigation and file operations.
type FileManager struct {
	htree          *HTree
	root           *HTreeNode
	rootPath       string
	onFileSelected func(path string)
	onFilePreview  func(path string)
	app            *tview.Application

	fileOps   *operations.FileOperations
	clipboard *clipboard.Clipboard

	onClipboardChange func(path string, isCut bool)
	onFileRenamed     func(oldPath, newPath string)
	onFileDeleted     func(path string)
	onFileCreated     func(path string)
}

// NewFileManager creates a new FileManager with the current working directory as root.
func NewFileManager() *FileManager {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}

	fm := &FileManager{
		htree:     NewHTree(),
		rootPath:  cwd,
		fileOps:   operations.New(cwd),
		clipboard: clipboard.New(),
	}

	fm.root = &HTreeNode{
		Text:       filepath.Base(cwd),
		Path:       cwd,
		IsDir:      true,
		IsExpanded: true,
		Color:      tcell.ColorBlue,
	}

	fm.htree.
		SetRoot(fm.root).
		SetHideRoot(true).
		SetCurrentNode(fm.root).
		SetBorder(true).
		SetBorderColor(theme.Current.Border).
		SetTitle(" " + filepath.Base(cwd) + " ").
		SetTitleColor(theme.Current.Title).
		SetTitleAlign(tview.AlignLeft)

	fm.loadInitialDirectory()

	if len(fm.root.Children) > 0 {
		fm.htree.SetCurrentNode(fm.root.Children[0])
	}

	fm.htree.SetSelectedFunc(func(node *HTreeNode, fromMouse bool) {
		if !node.IsDir {
			if fm.isBinaryFile(node.Path) {
				fm.showBinaryFileDialog(node)
				return
			}
			if fromMouse && fm.onFilePreview != nil {
				fm.onFilePreview(node.Path)
			} else if fm.onFileSelected != nil {
				fm.onFileSelected(node.Path)
			} else if fm.onFilePreview != nil {
				fm.onFilePreview(node.Path)
			}
		}
	})

	fm.htree.SetInfoFunc(func(node *HTreeNode) {
		fm.showInfoModal(node)
	})

	fm.htree.SetCreateFileFunc(func(node *HTreeNode) {
		fm.CreateNewFile()
	})

	fm.htree.SetCreateDirectoryFunc(func(node *HTreeNode) {
		fm.CreateNewDirectory()
	})

	fm.htree.SetCopyFunc(func(node *HTreeNode) {
		fm.CopySelected()
	})

	fm.htree.SetCutFunc(func(node *HTreeNode) {
		fm.CutSelected()
	})

	fm.htree.SetPasteFunc(func(node *HTreeNode) {
		fm.PasteClipboard()
	})

	fm.htree.SetDeleteFunc(func(node *HTreeNode) {
		fm.DeleteSelected(nil)
	})

	fm.htree.SetRenameFunc(func(node *HTreeNode) {
		fm.RenameSelected(nil)
	})

	return fm
}

func (fm *FileManager) loadInitialDirectory() {
	files, err := os.ReadDir(fm.root.Path)
	if err != nil {
		return
	}

	for _, file := range files {
		childPath := filepath.Join(fm.root.Path, file.Name())
		child := &HTreeNode{
			Text:   file.Name(),
			Path:   childPath,
			IsDir:  file.IsDir(),
			Parent: fm.root,
		}

		if file.Name()[0] == '.' {
			child.Color = tcell.NewRGBColor(80, 80, 80)
		} else if file.IsDir() {
			child.Color = tcell.ColorBlue
		} else if fm.isCodeFile(file.Name()) {
			child.Color = tcell.ColorLightBlue
		} else {
			child.Color = tcell.ColorSilver
		}

		fm.root.Children = append(fm.root.Children, child)
	}

	sortNodes(fm.root.Children)
}

func (fm *FileManager) isCodeFile(filename string) bool {
	lower := strings.ToLower(filename)
	for _, ext := range config.CodeFileExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func (fm *FileManager) isBinaryFile(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()

	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil {
		return false
	}

	for i := 0; i < n; i++ {
		if buf[i] == 0 {
			return true
		}
	}

	return false
}

func (fm *FileManager) showBinaryFileDialog(node *HTreeNode) {
	if fm.app == nil {
		return
	}

	config := EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      50,
		FixedHeight:     7,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " Binary File ",
		TitleAlign:      tview.AlignCenter,
	}

	modal, content := NewConfiguredModal(fm.app, config, true)
	modal.SetPreviousRoot(mainAppRoot)

	flex := tview.NewFlex().SetDirection(tview.FlexRow)

	msgText := tview.NewTextView().
		SetTextAlign(tview.AlignCenter).
		SetText("Cannot open binary file in editor")

	okButton := tview.NewButton("OK").SetSelectedFunc(func() {
		modal.Close()
	})
	okButton.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
	okButton.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))

	buttonRow := tview.NewFlex().SetDirection(tview.FlexColumn)
	buttonRow.AddItem(nil, 0, 1, false)
	buttonRow.AddItem(okButton, 6, 0, true)
	buttonRow.AddItem(nil, 0, 1, false)

	flex.AddItem(msgText, 2, 0, false)
	flex.AddItem(buttonRow, 1, 0, true)

	content.AddItem(flex, 0, 1, true)
	modal.Show()
	fm.app.SetFocus(okButton)
}

// GetView returns the root primitive for the file manager component.
func (fm *FileManager) GetView() tview.Primitive {
	return fm.htree
}

// HasFocus checks if the file manager has focus.
func (fm *FileManager) HasFocus(focused tview.Primitive) bool {
	return focused == fm.htree
}

// SetFileSelectedHandler sets the callback for when a file is selected.
func (fm *FileManager) SetFileSelectedHandler(handler func(path string)) {
	fm.onFileSelected = handler
}

// SetFilePreviewHandler sets the callback for when a file is selected for preview.
func (fm *FileManager) SetFilePreviewHandler(handler func(path string)) {
	fm.onFilePreview = handler
}

// SetApp sets the application reference for the file manager.
func (fm *FileManager) SetApp(app *tview.Application) {
	fm.app = app
	fm.htree.SetApp(app)
}

// SetClipboardChangeHandler sets the callback for clipboard changes.
func (fm *FileManager) SetClipboardChangeHandler(handler func(path string, isCut bool)) {
	fm.onClipboardChange = handler
}

// SetFileRenamedHandler sets the callback for when files are renamed.
func (fm *FileManager) SetFileRenamedHandler(handler func(oldPath, newPath string)) {
	fm.onFileRenamed = handler
}

// SetFileDeletedHandler sets the callback for when files are deleted.
func (fm *FileManager) SetFileDeletedHandler(handler func(path string)) {
	fm.onFileDeleted = handler
}

// SetFileCreatedHandler sets the callback for when files are created.
func (fm *FileManager) SetFileCreatedHandler(handler func(path string)) {
	fm.onFileCreated = handler
}

// ShowSearch displays the file search dialog.
func (fm *FileManager) ShowSearch() {
	// TODO: Implement fuzzy search
}

// RefreshCurrentDirectory refreshes the currently selected directory.
func (fm *FileManager) RefreshCurrentDirectory() {
	node := fm.htree.GetCurrentNode()
	if node == nil {
		return
	}

	var dirNode *HTreeNode
	if node.IsDir {
		dirNode = node
	} else if node.Parent != nil {
		dirNode = node.Parent
	} else {
		return
	}

	fm.htree.RefreshNode(dirNode)
}

// RefreshDirectory refreshes a specific directory by path.
func (fm *FileManager) RefreshDirectory(dirPath string) {
	dirNode := fm.htree.FindNodeByPath(dirPath)
	if dirNode != nil && dirNode.IsDir {
		if dirNode.IsExpanded {
			fm.htree.RefreshNode(dirNode)
		}
	}
}

// ClearClipboard clears the file clipboard.
func (fm *FileManager) ClearClipboard() {
	fm.clipboard.Clear()
	if fm.onClipboardChange != nil {
		fm.onClipboardChange("", false)
	}
}

// reportError logs a failed file operation and tells the user about it.
// action completes the sentence "Could not ...".
func (fm *FileManager) reportError(action string, err error) {
	logging.Error("Failed to %s: %v", action, err)
	if fm.app != nil {
		ShowErrorModal(fm.app, "File Error", fmt.Sprintf("Could not %s.\n\n%s", action, err.Error()))
	}
}

// CreateNewDirectory creates a new directory in the current location.
func (fm *FileManager) CreateNewDirectory() {
	node := fm.htree.GetCurrentNode()
	if node == nil {
		return
	}

	var targetDir string
	if node.IsDir {
		targetDir = node.Path
	} else {
		targetDir = filepath.Dir(node.Path)
	}

	baseName := "new_folder"
	dirName := baseName
	counter := 1
	for {
		err := fm.fileOps.CreateDirectory(targetDir, dirName)
		if err == nil {
			break
		}
		if !strings.Contains(err.Error(), "already exists") {
			fm.reportError("create the directory", err)
			return
		}
		dirName = fmt.Sprintf("%s%d", baseName, counter)
		counter++
	}

	fullPath := filepath.Join(targetDir, dirName)

	if fm.app != nil {
		fm.scheduleRefreshAndSelect(targetDir, fullPath, true)
	}
}

// CreateNewFile creates a new file in the current location.
func (fm *FileManager) CreateNewFile() {
	node := fm.htree.GetCurrentNode()
	if node == nil {
		return
	}

	var targetDir string
	if node.IsDir {
		targetDir = node.Path
	} else {
		targetDir = filepath.Dir(node.Path)
	}

	baseName := "untitled"
	fileName := baseName
	counter := 1
	for {
		err := fm.fileOps.CreateFile(targetDir, fileName)
		if err == nil {
			break
		}
		if !strings.Contains(err.Error(), "already exists") {
			fm.reportError("create the file", err)
			return
		}
		fileName = fmt.Sprintf("%s%d", baseName, counter)
		counter++
	}

	fullPath := filepath.Join(targetDir, fileName)

	if fm.onFileCreated != nil {
		fm.onFileCreated(fullPath)
	}

	if fm.app != nil {
		fm.scheduleRefreshAndSelect(targetDir, fullPath, true)
	}
}

func (fm *FileManager) scheduleRefreshAndSelect(targetDir, fullPath string, rename bool) {
	go func() {
		fm.app.QueueUpdateDraw(func() {
			targetNode := fm.htree.FindNodeByPath(targetDir)

			if targetNode != nil {
				if !targetNode.IsExpanded {
					targetNode.IsExpanded = true
				}

				fm.htree.RefreshNode(targetNode)

				newNode := fm.htree.FindNodeByPath(fullPath)
				if newNode != nil {
					fm.htree.SetCurrentNode(newNode)
					fm.app.SetFocus(fm.htree)
					if rename {
						fm.RenameSelected(nil)
					}
				}
			}
		})
	}()
}

// CopySelected copies the currently selected file or directory.
func (fm *FileManager) CopySelected() {
	node := fm.htree.GetCurrentNode()
	if node == nil || node == fm.root {
		return
	}

	fm.clipboard.Copy(node.Path)

	if fm.onClipboardChange != nil {
		fm.onClipboardChange(node.Path, false)
	}
}

// CutSelected cuts the currently selected file or directory.
func (fm *FileManager) CutSelected() {
	node := fm.htree.GetCurrentNode()
	if node == nil || node == fm.root {
		return
	}

	fm.clipboard.Cut(node.Path)

	if fm.onClipboardChange != nil {
		fm.onClipboardChange(node.Path, true)
	}
}

// PasteClipboard pastes the clipboard contents to the current location.
func (fm *FileManager) PasteClipboard() {
	clipboardItem := fm.clipboard.Get()
	if clipboardItem == nil {
		return
	}

	node := fm.htree.GetCurrentNode()
	if node == nil {
		return
	}

	var targetDir string
	if node.IsDir {
		targetDir = node.Path
	} else {
		targetDir = filepath.Dir(node.Path)
	}

	var sourceDir string
	if clipboardItem.IsCut {
		sourceDir = filepath.Dir(clipboardItem.Path)

		if sourceDir == targetDir {
			fm.ClearClipboard()
			return
		}
	}

	sourceName := filepath.Base(clipboardItem.Path)
	targetPath := filepath.Join(targetDir, sourceName)

	if _, err := os.Stat(targetPath); err == nil {
		base := sourceName
		ext := filepath.Ext(sourceName)
		if ext != "" {
			base = sourceName[:len(sourceName)-len(ext)]
		}

		counter := 1
		for {
			targetPath = filepath.Join(targetDir, fmt.Sprintf("%s_%d%s", base, counter, ext))
			if _, err := os.Stat(targetPath); os.IsNotExist(err) {
				break
			}
			counter++
		}
	}

	var err error
	if clipboardItem.IsCut {
		err = fm.fileOps.MovePath(clipboardItem.Path, targetPath)
		if err == nil && fm.onFileRenamed != nil {
			fm.onFileRenamed(clipboardItem.Path, targetPath)
		}
	} else {
		err = fm.fileOps.CopyPath(clipboardItem.Path, targetPath)
		if err == nil && fm.onFileCreated != nil {
			fm.onFileCreated(targetPath)
		}
	}

	if err != nil {
		fm.RefreshDirectory(targetDir) // a failed copy can leave part of the files
		fm.reportError(fmt.Sprintf("paste '%s'", sourceName), err)
		return
	}

	wasCut := clipboardItem.IsCut
	fm.ClearClipboard()

	if fm.app != nil {
		go func() {
			fm.app.QueueUpdateDraw(func() {
				if wasCut && sourceDir != "" && sourceDir != targetDir {
					sourceNode := fm.htree.FindNodeByPath(sourceDir)
					if sourceNode != nil && sourceNode.IsExpanded {
						fm.htree.RefreshNode(sourceNode)
					}
				}

				targetNode := fm.htree.FindNodeByPath(targetDir)
				if targetNode != nil {
					if !targetNode.IsExpanded {
						targetNode.IsExpanded = true
					}

					fm.htree.RefreshNode(targetNode)

					pastedNode := fm.htree.FindNodeByPath(targetPath)
					if pastedNode != nil {
						fm.htree.SetCurrentNode(pastedNode)
						fm.app.SetFocus(fm.htree)
					}
				}
			})
		}()
	}
}

// RenameSelected shows a rename dialog for the selected file or directory.
func (fm *FileManager) RenameSelected(parentModal tview.Primitive) {
	node := fm.htree.GetCurrentNode()
	if node == nil || node == fm.root {
		return
	}

	oldPath := node.Path
	oldName := filepath.Base(oldPath)

	config := EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      50,
		FixedHeight:     7,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " Rename ",
		TitleAlign:      tview.AlignCenter,
	}

	modal, content := NewConfiguredModal(fm.app, config, true)

	if parentModal != nil {
		modal.SetPreviousRoot(parentModal)
	} else {
		modal.SetPreviousRoot(mainAppRoot)
	}

	var parentModalWrapper *modalWrapper
	if pm, ok := parentModal.(*modalWrapper); ok {
		parentModalWrapper = pm
	}

	label := tview.NewTextView().
		SetText("New name:").
		SetTextAlign(tview.AlignLeft)

	inputArea := tview.NewTextArea().
		SetText(oldName, true).
		SetWrap(false)
	inputArea.SetTextStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
	inputArea.SetBackgroundColor(theme.Current.ModalBg)
	inputArea.Select(0, len(oldName))

	content.
		AddItem(nil, 1, 0, false).
		AddItem(tview.NewFlex().
			AddItem(nil, 2, 0, false).
			AddItem(label, 0, 1, false).
			AddItem(nil, 2, 0, false), 1, 0, false).
		AddItem(tview.NewFlex().
			AddItem(nil, 2, 0, false).
			AddItem(inputArea, 0, 1, true).
			AddItem(nil, 2, 0, false), 1, 0, true).
		AddItem(nil, 1, 0, false)

	applyRename := func() {
		newName := inputArea.GetText()
		if newName != "" && newName != oldName {
			err := fm.fileOps.RenamePath(oldPath, newName)
			if err == nil {
				newPath := filepath.Join(filepath.Dir(oldPath), newName)

				if fm.onFileRenamed != nil {
					fm.onFileRenamed(oldPath, newPath)
				}

				modal.Close()
				if parentModalWrapper != nil {
					parentModalWrapper.Close()
				}

				if fm.app != nil {
					go func() {
						fm.app.QueueUpdateDraw(func() {
							parentPath := filepath.Dir(newPath)
							parentNode := fm.htree.FindNodeByPath(parentPath)
							if parentNode != nil {
								fm.htree.RefreshNode(parentNode)
								renamedNode := fm.htree.FindNodeByPath(newPath)
								if renamedNode != nil {
									fm.htree.SetCurrentNode(renamedNode)
								}
							}
						})
					}()
				}
			} else {
				modal.Close()
				fm.reportError(fmt.Sprintf("rename '%s'", oldName), err)
			}
		} else {
			modal.Close()
		}
	}

	inputArea.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEnter:
			applyRename()
			return nil
		case tcell.KeyEscape:
			modal.Cancel()
			return nil
		}
		return event
	})

	modal.Show()
	fm.app.SetFocus(inputArea)
}

// DeleteSelected shows a confirmation dialog and deletes the selected item.
func (fm *FileManager) DeleteSelected(parentModal tview.Primitive) {
	node := fm.htree.GetCurrentNode()
	if node == nil || node == fm.root {
		return
	}

	path := node.Path
	fileName := filepath.Base(path)
	parentPath := filepath.Dir(path)

	itemType := "file"
	if node.IsDir {
		itemType = "directory"
	}

	parentNode := fm.htree.FindNodeByPath(parentPath)
	var currentIndex int = -1
	var siblingCount int = 0

	if parentNode != nil {
		children := parentNode.Children
		siblingCount = len(children)
		for i, child := range children {
			if child.Path == path {
				currentIndex = i
				break
			}
		}
	}

	message := fmt.Sprintf("Are you sure you want to delete the %s:\n\n%s\n\nThis action cannot be undone.\n(unless you know about code versioning =))", itemType, fileName)

	if parentModal != nil {
		if parentModalWrapper, ok := parentModal.(*modalWrapper); ok {
			fm.showConfirmModalWithParent(parentModalWrapper, "Delete Confirmation", message,
				func() {
					parentModalWrapper.Close()
					fm.performDelete(path, parentPath, currentIndex, siblingCount)
				},
				nil)
		} else {
			ShowConfirmModal(fm.app, "Delete Confirmation", message,
				func() {
					fm.performDelete(path, parentPath, currentIndex, siblingCount)
				},
				nil)
		}
	} else {
		ShowConfirmModal(fm.app, "Delete Confirmation", message,
			func() {
				fm.performDelete(path, parentPath, currentIndex, siblingCount)
			},
			nil)
	}
}

func (fm *FileManager) performDelete(path, parentPath string, currentIndex, siblingCount int) {
	err := fm.fileOps.DeletePath(path)
	if err != nil {
		fm.RefreshDirectory(parentPath) // part of a directory can be already deleted
		fm.reportError(fmt.Sprintf("delete '%s'", filepath.Base(path)), err)
		return
	}

	if fm.onFileDeleted != nil {
		fm.onFileDeleted(path)
	}

	if fm.app != nil {
		go func() {
			fm.app.QueueUpdateDraw(func() {
				parentNode := fm.htree.FindNodeByPath(parentPath)
				if parentNode != nil {
					fm.htree.RefreshNode(parentNode)

					children := parentNode.Children
					newChildCount := len(children)

					if newChildCount == 0 {
						fm.htree.SetCurrentNode(parentNode)
						fm.app.SetFocus(fm.htree)
					} else if currentIndex >= 0 && siblingCount > 1 {
						var nodeToSelect *HTreeNode

						if currentIndex < newChildCount {
							nodeToSelect = children[currentIndex]
						} else if currentIndex > 0 && newChildCount > 0 {
							nodeToSelect = children[newChildCount-1]
						} else {
							nodeToSelect = children[0]
						}

						if nodeToSelect != nil {
							fm.htree.SetCurrentNode(nodeToSelect)
							fm.app.SetFocus(fm.htree)
						}
					} else {
						fm.htree.SetCurrentNode(parentNode)
						fm.app.SetFocus(fm.htree)
					}
				}
			})
		}()
	}
}

func (fm *FileManager) showConfirmModalWithParent(parentModal *modalWrapper, title, message string, onConfirm, onCancel func()) {
	config := EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      50,
		FixedHeight:     10,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " " + title + " ",
		TitleAlign:      tview.AlignCenter,
	}

	modal, contentFlex := NewConfiguredModal(fm.app, config, true)
	modal.SetPreviousRoot(parentModal)

	messageView := tview.NewTextView().
		SetText(message).
		SetTextAlign(tview.AlignCenter).
		SetDynamicColors(true)

	buttonsFlex := tview.NewFlex().SetDirection(tview.FlexColumn)

	yesButton := tview.NewButton("YES")
	yesButton.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
	yesButton.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))

	noButton := tview.NewButton("NO")
	noButton.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
	noButton.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))

	leftSpacer := tview.NewBox().SetBackgroundColor(theme.Current.ModalBg)
	middleSpacer := tview.NewBox().SetBackgroundColor(theme.Current.ModalBg)
	rightSpacer := tview.NewBox().SetBackgroundColor(theme.Current.ModalBg)
	topSpacer := tview.NewBox().SetBackgroundColor(theme.Current.ModalBg)
	bottomSpacer := tview.NewBox().SetBackgroundColor(theme.Current.ModalBg)

	buttonsFlex.
		AddItem(leftSpacer, 0, 1, false).
		AddItem(yesButton, 10, 0, true).
		AddItem(middleSpacer, 2, 0, false).
		AddItem(noButton, 10, 0, false).
		AddItem(rightSpacer, 0, 1, false)

	contentFlex.
		AddItem(topSpacer, 0, 1, false).
		AddItem(messageView, 0, 2, false).
		AddItem(buttonsFlex, 3, 0, true).
		AddItem(bottomSpacer, 0, 1, false)

	yesButton.SetSelectedFunc(func() {
		modal.Close()
		if onConfirm != nil {
			onConfirm()
		}
	})

	noButton.SetSelectedFunc(func() {
		modal.Cancel()
	})

	yesButton.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyRight, tcell.KeyLeft:
			fm.app.SetFocus(noButton)
			return nil
		}
		return event
	})

	noButton.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyTab, tcell.KeyRight, tcell.KeyLeft:
			fm.app.SetFocus(yesButton)
			return nil
		}
		return event
	})

	modal.modal.SetOnCancel(onCancel)
	modal.Show()
	fm.app.SetFocus(yesButton)
}

func (fm *FileManager) showInfoModal(node *HTreeNode) {
	if fm.app == nil || node == nil {
		return
	}

	_, err := os.Stat(node.Path)
	if err != nil {
		return
	}

	relativePath := fm.htree.GetRelativePath(node)

	fileType := "File"
	if node.IsDir {
		fileType = "Directory"
	}

	sizeStr := "N/A"
	if !node.IsDir {
		sizeStr = getFileSize(node.Path)
	}

	contentWidth := 61
	pathLines := (len(relativePath) + contentWidth - 1) / contentWidth
	if pathLines < 1 {
		pathLines = 1
	}
	infoTextHeight := 4 + pathLines
	modalHeight := infoTextHeight + 8

	config := EmModalConfig{
		UseFixedSize:    true,
		FixedWidth:      65,
		FixedHeight:     modalHeight,
		BackgroundColor: theme.Current.ModalBg,
		BorderColor:     theme.Current.Border,
		TitleColor:      theme.Current.Title,
		Title:           " File Information ",
		TitleAlign:      tview.AlignCenter,
	}

	modal, content := NewConfiguredModal(fm.app, config, true)
	modal.SetPreviousRoot(mainAppRoot)

	flex := tview.NewFlex().SetDirection(tview.FlexRow)

	infoText := tview.NewTextView().
		SetDynamicColors(true).
		SetText(fmt.Sprintf("[blue]Name:[-] %s\n[blue]Type:[-] %s\n[blue]Size:[-] %s\n[blue]Relative Path:[-]\n%s\n",
			node.Text,
			fileType,
			sizeStr,
			relativePath))

	flex.AddItem(infoText, infoTextHeight, 0, false)

	buttonList := tview.NewFlex().SetDirection(tview.FlexRow)

	var buttons []*tview.Button
	var currentButtonIndex int

	createButton := func(label string, handler func()) *tview.Button {
		btn := tview.NewButton(label).SetSelectedFunc(handler)
		btn.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(theme.Current.ModalBg))
		btn.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tcell.ColorWhite))

		buttons = append(buttons, btn)
		btnIndex := len(buttons) - 1

		btn.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			switch event.Key() {
			case tcell.KeyTab, tcell.KeyDown, tcell.KeyRight:
				currentButtonIndex = (btnIndex + 1) % len(buttons)
				fm.app.SetFocus(buttons[currentButtonIndex])
				return nil
			case tcell.KeyBacktab, tcell.KeyUp, tcell.KeyLeft:
				currentButtonIndex = btnIndex - 1
				if currentButtonIndex < 0 {
					currentButtonIndex = len(buttons) - 1
				}
				fm.app.SetFocus(buttons[currentButtonIndex])
				return nil
			}
			return event
		})

		return btn
	}

	buttonList.AddItem(createButton("Copy Name", func() {
		copyToSystemClipboard(node.Text)
		modal.Close()
	}), 1, 0, true)

	buttonList.AddItem(createButton("Copy Relative Path", func() {
		copyToSystemClipboard(relativePath)
		modal.Close()
	}), 1, 0, false)

	buttonList.AddItem(createButton("Copy Full Path", func() {
		copyToSystemClipboard(node.Path)
		modal.Close()
	}), 1, 0, false)

	buttonList.AddItem(nil, 1, 0, false)

	buttonList.AddItem(createButton("Close", func() {
		modal.Close()
	}), 1, 0, false)

	flex.AddItem(buttonList, 0, 1, true)

	content.AddItem(flex, 0, 1, true)

	modal.Show()
	if len(buttons) > 0 {
		fm.app.SetFocus(buttons[0])
		currentButtonIndex = 0
	}
}

// copyToSystemClipboard copies text and logs the error if it fails.
func copyToSystemClipboard(text string) {
	if text == "" {
		return
	}
	if err := coreclipboard.New().Copy(text); err != nil {
		logging.Error("Failed to copy to the system clipboard: %v", err)
	}
}

// RevealFile expands directories and selects the file in the tree.
func (fm *FileManager) RevealFile(path string) {
	if !pathutil.IsWithin(fm.rootPath, path) {
		return
	}

	relPath, err := filepath.Rel(fm.rootPath, path)
	if err != nil || strings.HasPrefix(relPath, "..") {
		return
	}

	parts := strings.Split(relPath, string(filepath.Separator))
	current := fm.root
	currentPath := fm.rootPath

	for i, part := range parts {
		if part == "" {
			continue
		}

		currentPath = filepath.Join(currentPath, part)
		isLast := i == len(parts)-1

		if current.IsDir && !current.IsExpanded {
			current.IsExpanded = true
			fm.htree.RefreshNode(current)
		}

		var found *HTreeNode
		for _, child := range current.Children {
			if child.Text == part {
				found = child
				break
			}
		}

		if found == nil {
			return
		}

		if isLast {
			fm.htree.SetCurrentNode(found)
		} else {
			current = found
		}
	}
}

// GetHighlightedPath returns the path of the currently selected node.
func (fm *FileManager) GetHighlightedPath() string {
	node := fm.htree.GetCurrentNode()
	if node == nil {
		return ""
	}
	return node.Path
}

func getFileSize(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "unknown"
	}

	size := info.Size()
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}
