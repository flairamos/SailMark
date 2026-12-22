package main

import (
	"image"
	"testing"
	"time"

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
