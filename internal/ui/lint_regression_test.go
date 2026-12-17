package ui

import (
	"testing"

	"github.com/rivo/tview"
)

func TestGetLineIndentStopsAtFirstText(t *testing.T) {
	editor := NewCodeEditor()
	defer editor.Close()
	tab := editor.buffer.GetTabSize()

	tests := []struct {
		line string
		want int
	}{
		{"", -1},
		{"text with spaces", 0},
		{"  a b c", 2},
		{"\ta\tb", tab},
		{" \ta", tab},
		{"   ", 3},
	}
	for _, tt := range tests {
		if got := editor.getLineIndent([]rune(tt.line)); got != tt.want {
			t.Errorf("getLineIndent(%q) = %d, want %d", tt.line, got, tt.want)
		}
	}
}

func TestModalBackgroundRect(t *testing.T) {
	bg := &backgroundWithContent{
		Flex:       tview.NewFlex(),
		background: tview.NewBox(),
		content:    tview.NewFlex(),
	}
	bg.SetRect(3, 4, 50, 10)

	for name, p := range map[string]tview.Primitive{"modal": bg, "background": bg.background} {
		x, y, width, height := p.GetRect()
		if x != 3 || y != 4 || width != 50 || height != 10 {
			t.Errorf("%s rect = (%d, %d, %d, %d), want (3, 4, 50, 10)", name, x, y, width, height)
		}
	}
}
