package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func newCopyTestApp(t *testing.T, src string) *App {
	t.Helper()
	fonts, err := loadFonts()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{
		fonts:              fonts,
		doc:                parseDocument(src),
		docOpen:            true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
		tocCurrent:         -1,
		tocPicked:          -1,
		tocJump:            -1,
	}
	a.configureEditors()
	return a
}

// testFrames drives App.Layout through a real input router so keyboard events
// go through the same global shortcut filters and editor focus routing as the
// running application.
type testFrames struct {
	a   *App
	r   input.Router
	ops op.Ops
	now time.Time
}

func newTestFrames(a *App) *testFrames {
	return &testFrames{a: a, now: time.Unix(1, 0)}
}

func (f *testFrames) frame() {
	f.ops.Reset()
	gtx := layout.Context{
		Ops:         &f.ops,
		Source:      f.r.Source(),
		Constraints: layout.Exact(image.Pt(1000, 620)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         f.now,
	}
	f.a.Layout(gtx)
	f.r.Frame(&f.ops)
	f.now = f.now.Add(16 * time.Millisecond)
}

func (f *testFrames) pressCtrlC() {
	f.r.Queue(key.Event{Name: "C", Modifiers: key.ModShortcut, State: key.Press})
	f.frame()
}

func TestCopyRenderedSelectionCopiesPlainText(t *testing.T) {
	a := newCopyTestApp(t, "Hello **world**")
	// "world" occupies runes 6..11 of the rendered plain text.
	a.selAnchor = selPos{block: 0, off: 6, valid: true}
	a.selFocus = selPos{block: 0, off: 11, valid: true}
	a.selActive = true

	frames := newTestFrames(a)
	frames.frame()
	frames.pressCtrlC()

	mime, content, ok := frames.r.WriteClipboard()
	if !ok {
		t.Fatal("Ctrl+C in rendered view did not write to the clipboard")
	}
	if mime != "application/text" {
		t.Fatalf("clipboard mime = %q, want application/text", mime)
	}
	if got, want := string(content), "world"; got != want {
		t.Fatalf("rendered copy = %q, want plain text %q without Markdown markup", got, want)
	}
	if a.status != "已复制 5 个字符" {
		t.Fatalf("status = %q, want copy confirmation", a.status)
	}
}

func TestCopySourceEditorSelectionPreservesMarkdown(t *testing.T) {
	a := newCopyTestApp(t, "Hello **world**\n\nSecond")
	frames := newTestFrames(a)
	frames.frame()

	a.beginEditAt(0, 20, 20, 200, 40)
	frames.frame()
	frames.frame()

	a.blockEditor.SetCaret(0, a.blockEditor.Len())
	frames.pressCtrlC()

	mime, content, ok := frames.r.WriteClipboard()
	if !ok {
		t.Fatal("Ctrl+C while editing source did not write to the clipboard")
	}
	if mime != "application/text" {
		t.Fatalf("clipboard mime = %q, want application/text", mime)
	}
	if got, want := string(content), "Hello **world**"; got != want {
		t.Fatalf("source copy = %q, want raw Markdown %q", got, want)
	}
	if a.editIdx != 0 {
		t.Fatalf("copying in source editor must not leave edit mode, editIdx = %d", a.editIdx)
	}
	if a.status != "已复制 15 个字符" {
		t.Fatalf("status = %q, want copy confirmation", a.status)
	}
}
