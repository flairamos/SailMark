package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestRegisterPressDoubleClick(t *testing.T) {
	base := time.Unix(0, 0)
	gtx := layout.Context{
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:    base,
	}
	a := &App{}
	if a.registerPress(gtx, image.Pt(10, 10)) {
		t.Fatal("first press must not be a double click")
	}

	// A slower second press than Gio's 200ms gesture window still counts as
	// a double click, matching the usual system double-click speed.
	gtx.Now = base.Add(300 * time.Millisecond)
	if !a.registerPress(gtx, image.Pt(14, 12)) {
		t.Fatal("second press within the double-click window should count")
	}

	// The state was reset by the double click, so a following press starts
	// a new click instead of chaining.
	gtx.Now = base.Add(400 * time.Millisecond)
	if a.registerPress(gtx, image.Pt(14, 12)) {
		t.Fatal("press after a completed double click must not chain")
	}

	// A press far from the previous one is not a double click, even when it
	// follows quickly on another block.
	gtx.Now = base.Add(450 * time.Millisecond)
	if a.registerPress(gtx, image.Pt(200, 200)) {
		t.Fatal("press far away must not be a double click")
	}

	// Presses outside the interval are independent clicks.
	gtx.Now = base.Add(1000 * time.Millisecond)
	if a.registerPress(gtx, image.Pt(200, 200)) {
		t.Fatal("press after the interval must not be a double click")
	}
}

func TestTokenRuneOffsets(t *testing.T) {
	plain, segs := parseInlineSegs("Hello **world** 你好 `code` and more")
	a := &App{}
	tokens := a.buildTokens(plain, segs, nil)
	if len(tokens) == 0 {
		t.Fatal("expected tokens")
	}
	runes := []rune(plain)
	for _, tok := range tokens {
		if tok.hardBreak || tok.runes == 0 {
			continue
		}
		if tok.start < 0 || tok.start+tok.runes > len(runes) {
			t.Fatalf("token %q has out-of-range offsets %d..%d", tok.text, tok.start, tok.start+tok.runes)
		}
		if got := string(runes[tok.start : tok.start+tok.runes]); got != tok.text {
			t.Fatalf("token %q points at %q (%d..%d)", tok.text, got, tok.start, tok.start+tok.runes)
		}
	}
}

func TestSelectionHitAndText(t *testing.T) {
	doc := parseDocument("Hello world\n\nSecond 段落")
	a := &App{doc: doc, docOpen: true}
	a.selSpans = []selSpan{
		{block: 0, start: 0, end: 5, rect: image.Rect(10, 20, 60, 48)},
		{block: 0, start: 6, end: 11, rect: image.Rect(70, 20, 130, 48)},
		{block: 1, start: 0, end: 9, rect: image.Rect(10, 60, 110, 88)},
	}
	pos, ok := a.hitTextPos(image.Pt(10, 30))
	if !ok || pos.block != 0 || pos.off != 0 {
		t.Fatalf("hit at start of first token = %+v, %v", pos, ok)
	}
	pos, ok = a.hitTextPos(image.Pt(57, 30))
	if !ok || pos.block != 0 || pos.off != 5 {
		t.Fatalf("hit at end of first token = %+v, %v", pos, ok)
	}
	// Clicking in the gap picks the closer token.
	pos, ok = a.hitTextPos(image.Pt(68, 30))
	if !ok || pos.block != 0 || pos.off != 6 {
		t.Fatalf("hit near start of second token = %+v, %v", pos, ok)
	}
	// The next line wins over the horizontal distance.
	pos, ok = a.hitTextPos(image.Pt(20, 70))
	if !ok || pos.block != 1 || pos.off != 1 {
		t.Fatalf("hit on second block = %+v, %v", pos, ok)
	}

	a.selAnchor = selPos{block: 0, off: 0, valid: true}
	a.selFocus = selPos{block: 1, off: 1, valid: true}
	a.selActive = true
	if got := a.selectedText(); got != "Hello world\nS" {
		t.Fatalf("selectedText() = %q, want %q", got, "Hello world\nS")
	}
	if lo, hi, ok := a.selectionInBlock(0); !ok || lo != 0 || hi < 100 {
		t.Fatalf("selectionInBlock(0) = %d, %d, %v", lo, hi, ok)
	}
	if lo, hi, ok := a.selectionInBlock(1); !ok || lo != 0 || hi != 1 {
		t.Fatalf("selectionInBlock(1) = %d, %d, %v", lo, hi, ok)
	}
	if _, _, ok := a.selectionInBlock(2); ok {
		t.Fatal("block outside the selection must not be highlighted")
	}

	// A backwards drag selects the same text.
	a.selAnchor, a.selFocus = a.selFocus, a.selAnchor
	if got := a.selectedText(); got != "Hello world\nS" {
		t.Fatalf("reverse selectedText() = %q, want %q", got, "Hello world\nS")
	}

	a.clearSelection()
	if a.selectedText() != "" {
		t.Fatal("cleared selection must be empty")
	}
}

func TestSelectionDragFlow(t *testing.T) {
	doc := parseDocument("Hello world")
	a := &App{doc: doc, docOpen: true, editIdx: -1}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Unix(0, 0)}
	a.blockRects = []image.Rectangle{image.Rect(0, 0, 200, 60)}
	a.selSpans = []selSpan{
		{block: 0, start: 0, end: 5, rect: image.Rect(10, 20, 60, 48)},
		{block: 0, start: 6, end: 11, rect: image.Rect(70, 20, 130, 48)},
	}
	a.handleViewportPress(gtx, image.Pt(10, 30))
	if a.selActive {
		t.Fatal("press alone should not activate selection")
	}
	if !a.selDragging || !a.selAnchor.valid || a.selAnchor.off != 0 {
		t.Fatalf("press should anchor the selection, got %+v", a.selAnchor)
	}
	a.handleViewportDrag(gtx, image.Pt(12, 31))
	if a.selActive {
		t.Fatal("small movement should not start a selection")
	}
	a.handleViewportDrag(gtx, image.Pt(120, 30))
	if !a.selActive {
		t.Fatal("dragging should select text")
	}
	a.handleViewportRelease(gtx, image.Pt(130, 30), false)
	if got := a.selectedText(); got != "Hello world" {
		t.Fatalf("selectedText() = %q, want %q", got, "Hello world")
	}
	if !a.selActive {
		t.Fatal("release should keep the selection")
	}
	// A plain click without dragging clears the selection.
	a.handleViewportPress(gtx, image.Pt(20, 30))
	a.handleViewportRelease(gtx, image.Pt(20, 30), false)
	if a.selActive || a.selectedText() != "" {
		t.Fatal("plain click should clear the selection")
	}
}

func TestLayoutRecordsSpans(t *testing.T) {
	fonts, err := loadFonts()
	if err != nil {
		t.Fatal(err)
	}
	doc := parseDocument("Hello **world**\n\n```go\nfmt.Println(1)\n```")
	a := &App{fonts: fonts, doc: doc, docOpen: true, editIdx: -1}
	var ops op.Ops
	gtx := layout.Context{
		Ops:    &ops,
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	org := image.Pt(30, 40)
	dims := a.layoutBlock(gtx, 0, 380, org)
	if len(a.selSpans) == 0 {
		t.Fatal("expected spans for a rendered paragraph")
	}
	plain0 := []rune(doc.Blocks[0].Display.Plain)
	foundHello := false
	for _, s := range a.selSpans {
		if s.block != 0 {
			t.Fatalf("paragraph span has block %d, want 0", s.block)
		}
		if s.rect.Min.X < org.X || s.rect.Max.X > org.X+380 {
			t.Fatalf("span horizontally outside the block: %v", s.rect)
		}
		if s.rect.Min.Y < org.Y || s.rect.Max.Y > org.Y+dims.Size.Y {
			t.Fatalf("span vertically outside the block: %v (height %d)", s.rect, dims.Size.Y)
		}
		if s.start < 0 || s.end > len(plain0) || s.start >= s.end {
			t.Fatalf("span offsets %d..%d out of range for %d runes", s.start, s.end, len(plain0))
		}
		if string(plain0[s.start:s.end]) == "Hello" {
			foundHello = true
			if s.rect.Min.X != org.X {
				t.Fatalf("first token should start at the block origin, got x=%d", s.rect.Min.X)
			}
		}
	}
	if !foundHello {
		t.Fatal("no span for the first word")
	}

	a.selSpans = a.selSpans[:0]
	org2 := image.Pt(30, 300)
	a.layoutBlock(gtx, 1, 380, org2)
	if len(a.selSpans) == 0 {
		t.Fatal("expected spans for a rendered code block")
	}
	plain1 := []rune(doc.Blocks[1].Display.Plain)
	sawCode := false
	for _, s := range a.selSpans {
		if s.block != 1 {
			t.Fatalf("code span has block %d, want 1", s.block)
		}
		if s.start < 0 || s.end > len(plain1) || s.start >= s.end {
			t.Fatalf("code span offsets %d..%d out of range for %d runes", s.start, s.end, len(plain1))
		}
		if string(plain1[s.start:s.end]) == "fmt.Println(1)" {
			sawCode = true
			if s.rect.Min.X < org2.X || s.rect.Min.Y < org2.Y {
				t.Fatalf("code span misplaced: %v", s.rect)
			}
		}
	}
	if !sawCode {
		t.Fatal("no span for the code line")
	}

	// Table cells use offsets into the table's combined plain text.
	tableDoc := parseDocument("| A | B |\n| --- | --- |\n| C | D |")
	a.doc = tableDoc
	a.selSpans = a.selSpans[:0]
	a.layoutBlock(gtx, 0, 380, org)
	if len(a.selSpans) == 0 {
		t.Fatal("expected spans for table cells")
	}
	plainT := []rune(tableDoc.Blocks[0].Display.Plain)
	seen := map[string]bool{}
	for _, s := range a.selSpans {
		if s.block != 0 || s.start < 0 || s.end > len(plainT) || s.start >= s.end {
			t.Fatalf("bad table span %+v for %d runes", s, len(plainT))
		}
		seen[string(plainT[s.start:s.end])] = true
	}
	for _, want := range []string{"A", "B", "C", "D"} {
		if !seen[want] {
			t.Fatalf("missing span for table cell %q (got %v)", want, seen)
		}
	}
}

func TestUndoRedoDocument(t *testing.T) {
	doc := parseDocument("a\n\nb\n")
	a := &App{doc: doc, docOpen: true, editIdx: -1, findCur: -1, pendingScrollBlock: -1}
	a.pushUndo()
	a.setBlockSource(0, "a1\n\nnew")
	if len(a.doc.Blocks) != 3 {
		t.Fatalf("blocks after split = %d", len(a.doc.Blocks))
	}
	if got, want := a.doc.Source(), "a1\n\nnew\n\nb\n"; got != want {
		t.Fatalf("source = %q, want %q", got, want)
	}
	if !a.dirty {
		t.Fatal("edit should mark document dirty")
	}
	a.undo()
	if got, want := a.doc.Source(), "a\n\nb\n"; got != want {
		t.Fatalf("after undo = %q, want %q", got, want)
	}
	if a.dirty {
		t.Fatal("undo should restore the clean state")
	}
	a.redo()
	if got, want := a.doc.Source(), "a1\n\nnew\n\nb\n"; got != want {
		t.Fatalf("after redo = %q, want %q", got, want)
	}
	if !a.dirty {
		t.Fatal("redo should restore the dirty state")
	}

	// A new change clears the redo stack.
	a.undo()
	a.pushUndo()
	a.setBlockSource(0, "x")
	if len(a.redoStack) != 0 {
		t.Fatalf("redo stack should be cleared by a new edit, got %d", len(a.redoStack))
	}
	a.undo()
	if got, want := a.doc.Source(), "a\n\nb\n"; got != want {
		t.Fatalf("after second undo = %q, want %q", got, want)
	}
}

func TestToggleTaskUndo(t *testing.T) {
	a := &App{
		doc:                parseDocument("- [ ] task\n"),
		docOpen:            true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
	}
	a.toggleTask(0)
	if got, want := a.doc.Source(), "- [x] task\n"; got != want {
		t.Fatalf("toggled source = %q, want %q", got, want)
	}
	if !a.dirty {
		t.Fatal("task toggle should mark the document dirty")
	}
	a.undo()
	if got, want := a.doc.Source(), "- [ ] task\n"; got != want {
		t.Fatalf("undo source = %q, want %q", got, want)
	}
}

func TestReplaceCurrentAndAll(t *testing.T) {
	a := &App{
		doc:                parseDocument("foo bar foo\n\nfoo\n"),
		docOpen:            true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
	}
	a.findOpen = true
	a.updateFind("foo")
	a.replaceEd.SetText("baz")
	a.replaceCurrent()
	if got, want := a.doc.Source(), "baz bar foo\n\nfoo\n"; got != want {
		t.Fatalf("after replace current = %q, want %q", got, want)
	}
	if len(a.findMatches) != 2 {
		t.Fatalf("matches after replace = %d, want 2", len(a.findMatches))
	}
	a.replaceCurrent()
	if got, want := a.doc.Source(), "baz bar baz\n\nfoo\n"; got != want {
		t.Fatalf("after second replace = %q, want %q", got, want)
	}
	a.replaceAll()
	if got, want := a.doc.Source(), "baz bar baz\n\nbaz\n"; got != want {
		t.Fatalf("after replace all = %q, want %q", got, want)
	}
	if len(a.findMatches) != 0 {
		t.Fatalf("matches after replace all = %d", len(a.findMatches))
	}
	a.undo()
	if got, want := a.doc.Source(), "baz bar baz\n\nfoo\n"; got != want {
		t.Fatalf("undo replace all = %q, want %q", got, want)
	}
}

func TestNewDocumentAndPending(t *testing.T) {
	a := &App{
		doc:                parseDocument("dirty\n"),
		path:               "old.md",
		docOpen:            true,
		dirty:              true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
	}
	a.undoStack = []docSnapshot{a.captureSnapshot()}
	a.requestNew()
	if a.modal == nil || a.modal.pending != "new" {
		t.Fatalf("requestNew on dirty document should ask before discarding, modal=%+v", a.modal)
	}
	a.performPending()
	if a.modal != nil || !a.docOpen || a.doc == nil || a.path != "" || a.dirty {
		t.Fatalf("new document state wrong: modal=%+v open=%v doc=%v path=%q dirty=%v", a.modal, a.docOpen, a.doc, a.path, a.dirty)
	}
	if got := a.doc.Source(); got != "" {
		t.Fatalf("new document source = %q", got)
	}
	if len(a.undoStack) != 0 || len(a.redoStack) != 0 {
		t.Fatal("new document should start with empty history")
	}
}

func TestScrollingShortcutsAndScrollbar(t *testing.T) {
	a := &App{
		docOpen:      true,
		viewportRect: image.Rect(0, 0, 500, 300),
		contentH:     2000,
	}
	a.scrollByPage(1)
	if a.scroll != 240 {
		t.Fatalf("page down scroll = %d, want 240", a.scroll)
	}
	a.scrollByPage(-1)
	if a.scroll != 0 {
		t.Fatalf("page up scroll = %d, want 0", a.scroll)
	}
	a.scrollToEdge(1)
	if a.scroll != 1700 {
		t.Fatalf("scroll to end = %d, want 1700", a.scroll)
	}
	a.scrollToEdge(-1)
	if a.scroll != 0 {
		t.Fatalf("scroll to top = %d, want 0", a.scroll)
	}

	a.scrollTrackTop = 8
	a.scrollTrackH = 284
	a.scrollThumbH = 60
	a.scrollMax = 1700
	a.scrollBarHit = image.Rect(485, 0, 500, 300)
	a.scrollBarThumb = image.Rect(480, 8, 502, 68)
	if !a.beginScrollbarDrag(image.Pt(490, 150)) {
		t.Fatal("clicking the scrollbar track should start a drag")
	}
	if a.scroll != 850 {
		t.Fatalf("track click scroll = %d, want 850", a.scroll)
	}
	a.dragScrollbar(image.Pt(490, 292))
	if a.scroll != 1700 {
		t.Fatalf("drag to bottom scroll = %d, want 1700", a.scroll)
	}
	a.scrollBarDrag = false
	a.scroll = 100
	if !a.beginScrollbarDrag(image.Pt(490, 20)) {
		t.Fatal("clicking the thumb should start a drag")
	}
	if a.scroll != 100 {
		t.Fatalf("thumb click should not jump, scroll = %d", a.scroll)
	}
	if a.scrollGrabOff != 12 {
		t.Fatalf("thumb grab offset = %d, want 12", a.scrollGrabOff)
	}
}

func TestLayoutRecordsLinksAndTasks(t *testing.T) {
	fonts, err := loadFonts()
	if err != nil {
		t.Fatal(err)
	}
	doc := parseDocument("[site](https://example.com)\n\n- [ ] task")
	a := &App{fonts: fonts, doc: doc, docOpen: true, editIdx: -1}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	a.layoutBlock(gtx, 0, 380, image.Pt(30, 40))
	if len(a.linkRects) == 0 {
		t.Fatal("expected a clickable link rectangle")
	}
	foundLink := false
	for _, lh := range a.linkRects {
		if lh.url == "https://example.com" {
			foundLink = true
			center := lh.rect.Min.Add(lh.rect.Max).Div(2)
			if got, ok := a.hitLink(center); !ok || got != "https://example.com" {
				t.Fatalf("hitLink(%v) = %q, %v", center, got, ok)
			}
		}
	}
	if !foundLink {
		t.Fatalf("link URL not recorded: %+v", a.linkRects)
	}
	a.layoutBlock(gtx, 1, 380, image.Pt(30, 120))
	if len(a.taskRects) != 1 || a.taskRects[0].block != 1 {
		t.Fatalf("task rectangles = %+v", a.taskRects)
	}
	center := a.taskRects[0].rect.Min.Add(a.taskRects[0].rect.Max).Div(2)
	if _, ok := a.hitTask(center); !ok {
		t.Fatal("task checkbox should be hit-testable")
	}
	a.handleViewportPressMods(gtx, center, 0)
	if got, want := a.doc.Source(), "[site](https://example.com)\n\n- [x] task"; got != want {
		t.Fatalf("after task click = %q, want %q", got, want)
	}
	a.undo()
	if got, want := a.doc.Source(), "[site](https://example.com)\n\n- [ ] task"; got != want {
		t.Fatalf("after task undo = %q, want %q", got, want)
	}
}

func TestSaveThenUndoDirtyState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	a := &App{editIdx: -1, findCur: -1, pendingScrollBlock: -1}
	if err := a.openPath(path); err != nil {
		t.Fatal(err)
	}
	a.pushUndo()
	a.setBlockSource(0, "b")
	if !a.dirty {
		t.Fatal("edit should be dirty")
	}
	if !a.writeCurrentDocument() {
		t.Fatal("save failed")
	}
	if a.dirty {
		t.Fatal("save should clear dirty")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "b" {
		t.Fatalf("saved file = %q, err=%v", data, err)
	}
	// Undoing after a save returns to content that differs from the file on
	// disk, so the document must be dirty again.
	a.undo()
	if got := a.doc.Source(); got != "a" {
		t.Fatalf("after undo = %q, want %q", got, "a")
	}
	if !a.dirty {
		t.Fatal("undo after save should mark the document dirty")
	}
	// Redo returns to the saved content, which is clean again.
	a.redo()
	if got := a.doc.Source(); got != "b" {
		t.Fatalf("after redo = %q, want %q", got, "b")
	}
	if a.dirty {
		t.Fatal("redo back to saved content should be clean")
	}
}

func TestSaveAsFinishSavePath(t *testing.T) {
	dir := t.TempDir()
	a := &App{
		doc:                parseDocument("hello"),
		docOpen:            true,
		dirty:              true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
	}
	a.stateID = 1
	a.nextStateID = 1
	dst := filepath.Join(dir, "copy")
	a.finishSavePath(dst)
	want := dst + ".md"
	if a.path != want {
		t.Fatalf("path = %q, want %q", a.path, want)
	}
	data, err := os.ReadFile(want)
	if err != nil || string(data) != "hello" {
		t.Fatalf("saved file = %q, err=%v", data, err)
	}
	if a.dirty {
		t.Fatal("save as should clear dirty")
	}
	// A failed save must keep the previous path.
	a.dirty = true
	bad := filepath.Join(dir, "missing-dir", "x.md")
	oldPath := a.path
	a.finishSavePath(bad)
	if a.path != oldPath {
		t.Fatalf("failed save changed path to %q, want %q", a.path, oldPath)
	}
	if !a.dirty {
		t.Fatal("failed save should keep the document dirty")
	}
}

func TestClosingInterceptsDirtyDocument(t *testing.T) {
	a := &App{
		doc:                parseDocument("x"),
		docOpen:            true,
		dirty:              true,
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
	}
	a.handleClosing(&gioapp.ClosingEvent{})
	if a.modal == nil || a.modal.pending != "exit" {
		t.Fatalf("closing a dirty document should prompt, modal=%+v", a.modal)
	}
	a.closeModal()
	if a.modal != nil {
		t.Fatal("cancel should close the prompt")
	}
	a.dirty = false
	a.handleClosing(&gioapp.ClosingEvent{})
	if a.modal != nil {
		t.Fatal("closing a clean document should not prompt")
	}
	a.dirty = true
	a.handleClosing(&gioapp.ClosingEvent{})
	a.performPending()
	if !a.allowClose {
		t.Fatal("discarding the prompt should allow the window to close")
	}
}

func TestDoubleClickEntersEditAndClearsSelection(t *testing.T) {
	doc := parseDocument("Hello world")
	a := &App{doc: doc, docOpen: true, editIdx: -1}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Unix(1, 0)}
	a.blockRects = []image.Rectangle{image.Rect(0, 0, 200, 60)}
	a.selSpans = []selSpan{
		{block: 0, start: 0, end: 5, rect: image.Rect(10, 20, 60, 48)},
	}
	a.selActive = true
	a.selAnchor = selPos{block: 0, off: 0, valid: true}
	a.selFocus = selPos{block: 0, off: 5, valid: true}
	gtx.Now = time.Unix(1, 0)
	a.handleViewportPress(gtx, image.Pt(20, 30))
	if a.selActive {
		t.Fatal("press should clear the old selection")
	}
	gtx.Now = time.Unix(1, 0).Add(100 * time.Millisecond)
	a.handleViewportPress(gtx, image.Pt(21, 31))
	if a.editIdx != 0 {
		t.Fatalf("double click should open block 0 for editing, got %d", a.editIdx)
	}
	if a.selActive {
		t.Fatal("editing should not keep a selection")
	}
}
