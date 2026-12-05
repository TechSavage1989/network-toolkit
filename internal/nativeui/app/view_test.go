package app

import (
	"testing"

	"networktoolkit/internal/nativeui"
)

func TestViewShellShowsOnlyTheRegisteredView(t *testing.T) {
	marker := nativeui.Text("view content", 12, nativeui.WeightNormal, nativeui.ToneText)
	var got *ViewInfo
	RegisterView("test-kind", func(s *Shell) nativeui.Widget { got = s.View(); return marker })
	defer delete(views, "test-kind")
	s := NewViewShell(nil, "1.0.0", ViewInfo{Kind: "test-kind", ID: "abc", Title: "T"})
	if got == nil || got.ID != "abc" || s.View().Kind != "test-kind" {
		t.Fatalf("view info %+v", got)
	}
	if len(s.Children) != 1 || s.Children[0] != nativeui.Widget(s.content) {
		t.Fatal("a view window has no sidebar")
	}
	if len(s.slot.Children) != 1 || s.slot.Children[0] != nativeui.Widget(marker) {
		t.Fatal("view content not shown")
	}
	if NewShell(nil, "1.0.0").View() != nil {
		t.Fatal("the main window is not a view")
	}
	closes := 0
	s.BeforeClose = append(s.BeforeClose, func() bool { closes++; return true }, func() bool { return false })
	if s.CanClose() || closes != 1 {
		t.Fatal("BeforeClose false keeps the window open")
	}
}
