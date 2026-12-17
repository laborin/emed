package ui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

var iconTestFiles = []string{
	"config.json", "image.png", "song.mp3", "files.zip", "run.sh", "notes.md",
}

func TestTreeIconsAreTwoColumnsWide(t *testing.T) {
	icons := map[string]rune{
		"open directory":   getFileEmoji("dir", true, true),
		"closed directory": getFileEmoji("dir", true, false),
	}
	for _, name := range iconTestFiles {
		icons[name] = getFileEmoji(name, false, false)
	}

	for name, icon := range icons {
		if width := runewidth.RuneWidth(icon); width != 2 {
			t.Errorf("%s: icon %c (%U) has width %d, want 2", name, icon, icon, width)
		}
	}
}

// TestTreeRowsDrawIconsWithoutCombiningRunes checks the cell grid: the icon
// takes two cells, then a space, and the file name starts in the same column
// for every kind of file.
func TestTreeRowsDrawIconsWithoutCombiningRunes(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(30, 10)

	root := &HTreeNode{Text: "root", Path: "/root", IsDir: true, IsExpanded: true}
	dir := &HTreeNode{Text: "dir", Path: "/root/dir", IsDir: true, IsExpanded: true, Parent: root}
	root.Children = []*HTreeNode{dir}
	for _, name := range iconTestFiles {
		dir.Children = append(dir.Children, &HTreeNode{Text: name, Path: "/root/dir/" + name, Parent: dir})
	}

	tree := NewHTree().SetRoot(root).SetHideRoot(true)
	tree.SetRect(0, 0, 30, 10)
	tree.Draw(screen)

	const iconCol, nameCol = 1, 4
	for i, name := range iconTestFiles {
		row := i + 1 // after "dir/"
		_, combining, _, width := screen.GetContent(iconCol, row)
		if len(combining) != 0 || width != 2 {
			t.Errorf("%s: icon cell has width %d and combining runes %U", name, width, combining)
		}
		for j, want := range name {
			if got, _, _, _ := screen.GetContent(nameCol+j, row); got != want {
				t.Errorf("%s: column %d has %q, want %q", name, nameCol+j, got, want)
				break
			}
		}
	}
}
