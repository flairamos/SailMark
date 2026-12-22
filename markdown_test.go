package main

import (
	"os"
	"strings"
	"testing"
)

func TestCodeBlockText(t *testing.T) {
	raw := "```go\nfunc main() {\n    fmt.Println(\"Hello\")\n}\n```"
	b := newBlock(raw)
	if b.Kind != kindCode {
		t.Fatalf("kind = %v", b.Kind)
	}
	if b.Display.Code.Code != "func main() {\n    fmt.Println(\"Hello\")\n}" {
		t.Fatalf("code = %q", b.Display.Code.Code)
	}
	if b.Display.Code.CodeLang != "go" {
		t.Fatalf("lang = %q", b.Display.Code.CodeLang)
	}
}

func TestDocumentRoundTrip(t *testing.T) {
	cases := []string{
		"",
		"# Title\n\nHello **world**.\n",
		"a\n\n- one\n- two\n\n> quote\n\n```go\nfmt.Println(1)\n```\n",
		"| a | b |\n| --- | --- |\n| 1 | 2 |\n",
	}
	for _, src := range cases {
		doc := parseDocument(src)
		if got := doc.Source(); got != src {
			t.Fatalf("round trip:\nwant %q\ngot  %q", src, got)
		}
	}
}

// Emptying a block removes it and keeps a single separating gap, so saving
// does not accumulate blank lines where the paragraph used to be.
func TestRemoveBlock(t *testing.T) {
	src := "a\n\nb\n\nc\n"
	doc := parseDocument(src)
	if len(doc.Blocks) != 3 {
		t.Fatalf("blocks = %d", len(doc.Blocks))
	}
	doc.removeBlock(1)
	if got, want := doc.Source(), "a\n\nc\n"; got != want {
		t.Fatalf("remove middle: got %q want %q", got, want)
	}
	doc.removeBlock(0)
	if got, want := doc.Source(), "c\n"; got != want {
		t.Fatalf("remove first: got %q want %q", got, want)
	}
	// The last remaining block is never removed; an empty document still needs
	// something to click and type into.
	doc.removeBlock(0)
	if len(doc.Blocks) != 1 {
		t.Fatalf("last block removed, blocks = %d", len(doc.Blocks))
	}
}

// A fence with no code and no language has nothing to render, so editing it
// away should delete the block instead of leaving an empty frame.
func TestIsEmptyCodeBlock(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"```\n```", true},
		{"```\n\n```", true},
		{"```go\n```", false},
		{"```\nfmt.Println(1)\n```", false},
		{"", false},
		{"para", false},
	}
	for _, c := range cases {
		if got := isEmptyCodeBlock(c.raw); got != c.want {
			t.Fatalf("isEmptyCodeBlock(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func TestBlockKinds(t *testing.T) {
	src := "# H1\n\npara\nline2\n\n- item\n- [x] task\n\n> quote\n\n```go\ncode\n```\n\n---\n\n| a | b |\n| --- | --- |\n| 1 | 2 |"
	doc := parseDocument(src)
	var kinds []blockKind
	for _, b := range doc.Blocks {
		kinds = append(kinds, b.Kind)
	}
	want := []blockKind{kindHeading, kindParagraph, kindList, kindList, kindQuote, kindCode, kindRule, kindTable}
	if len(kinds) != len(want) {
		t.Fatalf("got %d blocks: %v", len(kinds), kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("block %d kind = %v want %v", i, kinds[i], want[i])
		}
	}
}

func TestDocumentTOC(t *testing.T) {
	src := "# 标题 **一**\n\npara\n\n## 小节\n\n###  \n\n#### Deep *name*\n\nsetext\n======\n\nno heading\n\n### Another\n"
	doc := parseDocument(src)
	toc := doc.TOC()
	want := []tocEntry{
		{Level: 1, Title: "标题 一"},
		{Level: 2, Title: "小节"},
		{Level: 4, Title: "Deep name"},
		{Level: 1, Title: "setext"},
		{Level: 3, Title: "Another"},
	}
	if len(toc) != len(want) {
		t.Fatalf("got %d entries: %+v", len(toc), toc)
	}
	for i, e := range want {
		if toc[i].Level != e.Level || toc[i].Title != e.Title {
			t.Fatalf("entry %d = (%d, %q) want (%d, %q)", i, toc[i].Level, toc[i].Title, e.Level, e.Title)
		}
		if toc[i].Block < 0 || toc[i].Block >= len(doc.Blocks) {
			t.Fatalf("entry %d block index out of range: %d", i, toc[i].Block)
		}
		if doc.Blocks[toc[i].Block].Kind != kindHeading {
			t.Fatalf("entry %d points to a non-heading block", i)
		}
	}
}

func TestInlinePlain(t *testing.T) {
	doc := parseDocument("a **bold** and `code` and [link](x)\n")
	got := doc.Blocks[0].Display.Plain
	if !strings.Contains(got, "bold") || !strings.Contains(got, "code") || !strings.Contains(got, "link") {
		t.Fatalf("plain = %q", got)
	}
	if strings.Contains(got, "**") || strings.Contains(got, "](") {
		t.Fatalf("markdown syntax leaked into plain: %q", got)
	}
}

func TestCaretForClick(t *testing.T) {
	if got := caretForClick("0123456789", 500, 10, 1000, 30); got != 5 {
		t.Fatalf("single line caret = %d, want 5", got)
	}
	got := caretForClick("abc\ndefgh", 0, 45, 100, 60)
	if got != 4 {
		t.Fatalf("second line caret = %d, want 4", got)
	}
}

func TestTablePlain(t *testing.T) {
	doc := parseDocument("| name | value |\n| --- | --- |\n| alpha | 42 |\n")
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != kindTable {
		t.Fatalf("unexpected blocks: %#v", doc.Blocks)
	}
	plain := doc.Blocks[0].Display.Plain
	if !strings.Contains(plain, "alpha") || !strings.Contains(plain, "42") {
		t.Fatalf("table plain = %q", plain)
	}
}

func TestInlineStyles(t *testing.T) {
	_, segs := parseInlineSegs("~~strike~~ **bold** *italic* `code` [link](x)")
	var strike, bold, italic, code, link bool
	for _, s := range segs {
		strike = strike || s.Style.Strike
		bold = bold || s.Style.Bold
		italic = italic || s.Style.Italic
		code = code || s.Style.Code
		link = link || s.Style.Link
	}
	if !(strike && bold && italic && code && link) {
		t.Fatalf("styles strike=%v bold=%v italic=%v code=%v link=%v segs=%+v", strike, bold, italic, code, link, segs)
	}
}

func TestSegmentsDescribePlainText(t *testing.T) {
	doc := parseDocument("# Head **ing**\n\nbody [link](x) and `code`\n\n> quoted\n\n- item\n\n| a | b |\n| --- | --- |\n| 1 | 2 |\n")
	for _, b := range doc.Blocks {
		if b.Display == nil || len(b.Display.Segs) == 0 {
			continue
		}
		var sb strings.Builder
		for _, s := range b.Display.Segs {
			if s.TextStart < 0 || s.TextEnd > int32(len(b.Display.Plain)) || s.TextStart > s.TextEnd {
				t.Fatalf("segment range %d..%d is outside the plain text %q", s.TextStart, s.TextEnd, b.Display.Plain)
			}
			sb.WriteString(b.Display.Plain[s.TextStart:s.TextEnd])
		}
		if sb.String() != b.Display.Plain {
			t.Fatalf("segments do not add up to the plain text:\n %q\n %q", sb.String(), b.Display.Plain)
		}
	}
}

func TestCRLFRoundTrip(t *testing.T) {
	src := "# Title\r\n\r\nHello\r\n"
	doc := parseDocument(src)
	if got := doc.Source(); got != src {
		t.Fatalf("CRLF round trip: want %q got %q", src, got)
	}
}

func TestNestedListSplit(t *testing.T) {
	doc := parseDocument("- parent\n  - child\n- next\n")
	if len(doc.Blocks) != 3 {
		t.Fatalf("got %d blocks, want 3", len(doc.Blocks))
	}
	if doc.Blocks[1].Display.List == nil || doc.Blocks[1].Display.List.Indent != 2 {
		t.Fatalf("nested block indent = %#v", doc.Blocks[1].Display.List)
	}
	if got := doc.Source(); got != "- parent\n  - child\n- next\n" {
		t.Fatalf("source = %q", got)
	}
}

func TestSplitBlock(t *testing.T) {
	doc := parseDocument("para\n\nnext\n")
	before := doc.Source()
	delta := doc.splitBlock(0, "line one\n\nline two")
	if delta != 1 {
		t.Fatalf("delta = %d, want 1", delta)
	}
	if len(doc.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3", len(doc.Blocks))
	}
	want := "line one\n\nline two\n\nnext\n"
	if got := doc.Source(); got != want {
		t.Fatalf("source = %q, want %q (before %q)", got, want, before)
	}
}

func TestSplitBlockPreservesGaps(t *testing.T) {
	doc := parseDocument("\n\na\n\n\nb\n\n")
	doc.splitBlock(0, "a\n\nnew")
	want := "\n\na\n\nnew\n\n\nb\n\n"
	if got := doc.Source(); got != want {
		t.Fatalf("source = %q, want %q", got, want)
	}
}

func TestDialogOpenResult(t *testing.T) {
	dir := t.TempDir()
	path := dir + string(os.PathSeparator) + "note.md"
	if err := os.WriteFile(path, []byte("# hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a := &App{
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
		dialogCh:           make(chan dialogResult, 1),
		dialogBusy:         true,
	}
	a.dialogCh <- dialogResult{kind: "open", path: path}
	a.pollDialog()
	if !a.docOpen || a.path != path || a.doc == nil {
		t.Fatalf("dialog open result not applied: open=%v path=%q doc=%v", a.docOpen, a.path, a.doc)
	}
	if a.dialogBusy {
		t.Fatal("dialogBusy should be cleared")
	}
}

func TestSaveDialogResult(t *testing.T) {
	dir := t.TempDir()
	a := &App{
		editIdx:            -1,
		findCur:            -1,
		pendingScrollBlock: -1,
		doc:                parseDocument("# note\n"),
		docOpen:            true,
		dirty:              true,
	}
	a.finishSavePath(dir + string(os.PathSeparator) + "out")
	if a.path == "" || !strings.HasSuffix(a.path, ".md") {
		t.Fatalf("path = %q", a.path)
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "# note\n" {
		t.Fatalf("saved %q", data)
	}
	if a.dirty {
		t.Fatal("document should be clean after save")
	}
}
