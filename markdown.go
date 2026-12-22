package main

import (
	"bytes"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

type blockKind int

const (
	kindParagraph blockKind = iota
	kindHeading
	kindCode
	kindQuote
	kindList
	kindTable
	kindRule
)

type Block struct {
	Raw     string
	Kind    blockKind
	Level   int
	Display *blockDisplay
}

type Document struct {
	Blocks []*Block
	// Gaps holds the exact source text before each block and after the last
	// block. Index i is the gap before Blocks[i]; the final element is the
	// trailing gap. Keeping gaps separate makes saving lossless even when the
	// user has not touched a region.
	Gaps []string
	EOL  string
}

type inlineStyle struct {
	Bold   bool
	Italic bool
	Code   bool
	Link   bool
	Strike bool
	// URL is the link target of a linked run of text. Keeping it in the
	// style makes the renderer record clickable rectangles without a second
	// lookup and stops adjacent links with different targets from merging.
	URL string
}

type inlineSeg struct {
	// The text of a segment is a slice of the plain text of its block, so
	// a block stores its content only once. TextStart and TextEnd are byte
	// offsets into that text, Start is the rune offset the search and the
	// layout work with.
	TextStart int32
	TextEnd   int32
	Start     int
	Style     inlineStyle
}

type listDisplay struct {
	Indent  int
	Ordered bool
	Number  string
	Task    int // -1: not a task, 0: unchecked, 1: checked
	Segs    []inlineSeg
}

type tableCell struct {
	Plain string
	Segs  []inlineSeg
}

type tableDisplay struct {
	Header []tableCell
	Rows   [][]tableCell
}

// codeDisplay holds what a code block needs. It is kept apart from the
// other fields of a block, because only code blocks use it.
type codeDisplay struct {
	Code     string
	CodeLang string
	Mermaid  *mermaidGraph
}

type blockDisplay struct {
	Plain  string
	Segs   []inlineSeg
	Code   *codeDisplay
	List   *listDisplay
	Table  *tableDisplay
	Images []docImage
	Center bool
}

var (
	reFence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	reATX   = regexp.MustCompile(`^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$`)
	reSetex = regexp.MustCompile(`^ {0,3}(=+|-+)\s*$`)
	reHR    = regexp.MustCompile(`^ {0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})$`)
	reList  = regexp.MustCompile(`^(\s*)([-+*]|\d{1,9}[.)])(\s+)(.*)$`)
	reTable = regexp.MustCompile(`^ {0,3}\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?\s*$`)
	reTask  = regexp.MustCompile(`(?s)^\[([ xX])\]\s+(.*)$`)
	reQuote = regexp.MustCompile(`^ {0,3}>\s?(.*)$`)
	// reTaskRaw matches a task marker on the first line of a list item while
	// keeping the list marker and indentation intact for the toggle rewrite.
	reTaskRaw = regexp.MustCompile(`^(\s*(?:[-+*]|\d{1,9}[.)])\s+)\[([ xX])\]`)

	inlineParser = goldmark.New(goldmark.WithExtensions(extension.GFM))
)

func runeCount(s string) int {
	return utf8.RuneCountInString(s)
}

func splitSourceLines(src string) ([]string, []int) {
	lines := make([]string, 0, 64)
	offsets := make([]int, 0, 64)
	start := 0
	offsets = append(offsets, 0)
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			lines = append(lines, src[start:i])
			start = i + 1
			offsets = append(offsets, start)
		}
	}
	lines = append(lines, src[start:])
	return lines, offsets
}

func parseDocument(src string) *Document {
	eol := "\n"
	if strings.Contains(src, "\r\n") {
		eol = "\r\n"
		src = strings.ReplaceAll(src, "\r\n", "\n")
	} else {
		src = strings.ReplaceAll(src, "\r", "\n")
	}
	lines, offsets := splitSourceLines(src)
	doc := &Document{EOL: eol}
	gapStart := 0
	i := 0
	for i < len(lines) {
		if isBlankLine(lines[i]) {
			i++
			continue
		}
		start := i
		end := blockEnd(lines, i)
		if end <= start {
			end = start + 1
		}
		for end > start && isBlankLine(lines[end-1]) {
			end--
		}
		rawStart := offsets[start]
		rawEnd := len(src)
		if end < len(offsets) {
			rawEnd = offsets[end]
		}
		if rawEnd > rawStart && src[rawEnd-1] == '\n' {
			rawEnd--
		}
		doc.Gaps = append(doc.Gaps, src[gapStart:rawStart])
		raw := src[rawStart:rawEnd]
		doc.Blocks = append(doc.Blocks, newBlock(raw))
		gapStart = rawEnd
		i = end
	}
	if len(doc.Blocks) == 0 {
		// An empty document still needs an editable block. Everything the file
		// contained (possibly blank lines) becomes leading whitespace.
		doc.Gaps = []string{src, ""}
		doc.Blocks = []*Block{newBlock("")}
	} else {
		doc.Gaps = append(doc.Gaps, src[gapStart:])
	}
	return doc
}

func isBlankLine(s string) bool {
	return strings.TrimSpace(s) == ""
}

func fenceInfo(line string) (string, string, bool) {
	m := reFence.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	return m[1], strings.TrimSpace(m[2]), true
}

func listInfo(line string) (indent int, marker, content string, ok bool) {
	m := reList.FindStringSubmatch(line)
	if m == nil {
		return 0, "", "", false
	}
	for _, r := range m[1] {
		if r == '\t' {
			indent += 4
		} else {
			indent++
		}
	}
	return indent, m[2], m[4], true
}

func isTableStart(lines []string, i int) bool {
	if i+1 >= len(lines) {
		return false
	}
	if !strings.Contains(lines[i], "|") {
		return false
	}
	return reTable.MatchString(lines[i+1])
}

func isQuoteLine(line string) bool {
	return reQuote.MatchString(line)
}

func isIndentedCodeLine(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

func isParagraphBreaker(lines []string, i int) bool {
	line := lines[i]
	if isBlankLine(line) {
		return true
	}
	if _, _, ok := fenceInfo(line); ok {
		return true
	}
	if reATX.MatchString(line) || reHR.MatchString(line) || isQuoteLine(line) {
		return true
	}
	if _, _, _, ok := listInfo(line); ok {
		return true
	}
	if isTableStart(lines, i) {
		return true
	}
	return false
}

func blockEnd(lines []string, start int) int {
	line := lines[start]

	// Fenced code may contain blank lines and any other block syntax.
	if fence, _, ok := fenceInfo(line); ok {
		fenceChar := fence[0]
		fenceLen := len(fence)
		for i := start + 1; i < len(lines); i++ {
			trim := strings.TrimSpace(lines[i])
			if len(trim) >= fenceLen && trim[0] == fenceChar && strings.Count(trim, string(fenceChar)) >= fenceLen && strings.HasPrefix(trim, strings.Repeat(string(fenceChar), fenceLen)) {
				return i + 1
			}
		}
		return len(lines)
	}

	if reATX.MatchString(line) || reHR.MatchString(line) {
		return start + 1
	}

	// Setext headings are a paragraph line followed by an underline.
	if start+1 < len(lines) && reSetex.MatchString(lines[start+1]) && !isBlankLine(line) && !reList.MatchString(line) {
		return start + 2
	}

	if isTableStart(lines, start) {
		i := start + 2
		for i < len(lines) && !isBlankLine(lines[i]) && strings.Contains(lines[i], "|") {
			i++
		}
		return i
	}

	if isQuoteLine(line) {
		i := start + 1
		for i < len(lines) && isQuoteLine(lines[i]) {
			i++
		}
		return i
	}

	if _, _, _, ok := listInfo(line); ok {
		i := start + 1
		for i < len(lines) {
			if isBlankLine(lines[i]) {
				break
			}
			// Nested and following list items are separate editable blocks.
			// This keeps each bullet independently clickable and preserves
			// the visual indentation of nested lists.
			if _, _, _, ok := listInfo(lines[i]); ok {
				break
			}
			if reATX.MatchString(lines[i]) || reHR.MatchString(lines[i]) {
				break
			}
			if _, _, ok := fenceInfo(lines[i]); ok {
				break
			}
			i++
		}
		return i
	}

	if isIndentedCodeLine(line) {
		i := start + 1
		for i < len(lines) && isIndentedCodeLine(lines[i]) {
			i++
		}
		return i
	}

	// Ordinary paragraph: stop at a blank line or a block that cannot be a
	// lazy continuation.
	i := start + 1
	for i < len(lines) {
		if isParagraphBreaker(lines, i) {
			break
		}
		i++
	}
	return i
}

func newBlock(raw string) *Block {
	b := &Block{Raw: raw}
	b.Kind, b.Level = classifyBlock(raw)
	b.Display = buildDisplay(b)
	return b
}

// isEmptyCodeBlock reports whether raw is a fenced code block with neither
// content nor a language. Such a block has nothing to show, so emptying one
// while editing deletes it instead of leaving an empty frame behind.
func isEmptyCodeBlock(raw string) bool {
	kind, _ := classifyBlock(raw)
	if kind != kindCode {
		return false
	}
	// The code body is read directly: building the whole display of the
	// block would parse the text and the diagram for nothing.
	code, lang := codeText(raw)
	return strings.TrimSpace(code) == "" && strings.TrimSpace(lang) == ""
}

func classifyBlock(raw string) (blockKind, int) {
	if strings.TrimSpace(raw) == "" {
		return kindParagraph, 0
	}
	lines := strings.Split(raw, "\n")
	first := lines[0]
	if _, _, ok := fenceInfo(first); ok {
		return kindCode, 0
	}
	if m := reATX.FindStringSubmatch(first); m != nil {
		return kindHeading, len(m[1])
	}
	if reHR.MatchString(first) {
		return kindRule, 0
	}
	if len(lines) > 1 && reSetex.MatchString(lines[1]) {
		if strings.HasPrefix(strings.TrimSpace(lines[1]), "=") {
			return kindHeading, 1
		}
		return kindHeading, 2
	}
	if len(lines) > 1 && strings.Contains(first, "|") && reTable.MatchString(lines[1]) {
		return kindTable, 0
	}
	if isQuoteLine(first) {
		return kindQuote, 0
	}
	if _, _, _, ok := listInfo(first); ok {
		return kindList, 0
	}
	if isIndentedCodeLine(first) {
		return kindCode, 0
	}
	return kindParagraph, 0
}

func headingText(raw string) (int, string) {
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 {
		return 0, ""
	}
	if m := reATX.FindStringSubmatch(lines[0]); m != nil {
		text := ""
		if len(m) > 2 {
			text = strings.TrimSpace(m[2])
		}
		text = strings.TrimSpace(strings.TrimRight(text, "#"))
		return len(m[1]), text
	}
	if len(lines) > 1 && reSetex.MatchString(lines[1]) {
		level := 2
		if strings.HasPrefix(strings.TrimSpace(lines[1]), "=") {
			level = 1
		}
		return level, strings.TrimSpace(lines[0])
	}
	return 0, strings.TrimSpace(raw)
}

func codeText(raw string) (string, string) {
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 {
		return "", ""
	}
	first := lines[0]
	if fence, lang, ok := fenceInfo(first); ok {
		lang = strings.TrimSpace(strings.Trim(lang, "{}"))
		body := lines[1:]
		if len(body) > 0 {
			trim := strings.TrimSpace(body[len(body)-1])
			if len(trim) >= len(fence) && strings.HasPrefix(trim, strings.Repeat(string(fence[0]), len(fence))) {
				body = body[:len(body)-1]
			}
		}
		return strings.Join(body, "\n"), lang
	}
	body := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "\t") {
			body = append(body, line[1:])
		} else if strings.HasPrefix(line, "    ") {
			body = append(body, line[4:])
		} else {
			body = append(body, line)
		}
	}
	return strings.Join(body, "\n"), ""
}

func quoteText(raw string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if m := reQuote.FindStringSubmatch(line); m != nil {
			out = append(out, m[1])
		} else {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return strings.Join(out, "\n")
}

func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	if line == "" {
		return []string{""}
	}
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func parseTableDisplay(raw string) *tableDisplay {
	lines := strings.Split(raw, "\n")
	if len(lines) < 2 {
		return nil
	}
	headerText := splitTableRow(lines[0])
	makeCell := func(s string) tableCell {
		plain, segs := parseInlineSegs(s)
		return tableCell{Plain: plain, Segs: segs}
	}
	td := &tableDisplay{}
	for _, h := range headerText {
		td.Header = append(td.Header, makeCell(h))
	}
	for _, line := range lines[2:] {
		if isBlankLine(line) {
			continue
		}
		cells := splitTableRow(line)
		row := make([]tableCell, 0, len(cells))
		for _, c := range cells {
			row = append(row, makeCell(c))
		}
		td.Rows = append(td.Rows, row)
	}
	return td
}

func tablePlain(td *tableDisplay) string {
	var sb strings.Builder
	// The rune offset of the table text is tracked while it is written;
	// measuring the builder again for every cell would make a table with
	// many columns quadratic.
	runes := 0
	addCell := func(cell *tableCell) {
		for i := range cell.Segs {
			cell.Segs[i].Start += runes
		}
		sb.WriteString(cell.Plain)
		sb.WriteByte('\t')
		runes += runeCount(cell.Plain) + 1
	}
	for i := range td.Header {
		addCell(&td.Header[i])
	}
	sb.WriteByte('\n')
	runes++
	for ri := range td.Rows {
		for ci := range td.Rows[ri] {
			addCell(&td.Rows[ri][ci])
		}
		sb.WriteByte('\n')
		runes++
	}
	return sb.String()
}

func buildDisplay(b *Block) *blockDisplay {
	switch b.Kind {
	case kindCode:
		code, lang := codeText(b.Raw)
		cd := &codeDisplay{Code: code, CodeLang: lang}
		if strings.EqualFold(lang, "mermaid") {
			cd.Mermaid = parseMermaid(code)
		}
		return &blockDisplay{Plain: code, Code: cd}
	case kindHeading:
		_, text := headingText(b.Raw)
		plain, segs := parseInlineSegs(text)
		return &blockDisplay{Plain: plain, Segs: segs}
	case kindQuote:
		plain, segs := parseInlineSegs(quoteText(b.Raw))
		return &blockDisplay{Plain: plain, Segs: segs}
	case kindList:
		return buildListDisplay(b.Raw)
	case kindTable:
		td := parseTableDisplay(b.Raw)
		if td == nil {
			return &blockDisplay{}
		}
		return &blockDisplay{Plain: tablePlain(td), Table: td}
	case kindRule:
		return &blockDisplay{}
	default:
		// The paragraph is parsed once: the walk that collects the images
		// also produces the inline segments of the text.
		images, textOnly, center, plain, segs := parseParagraph(b.Raw)
		if len(images) > 0 {
			// The text left next to the images is a different source, so
			// it needs its own parse.
			plain, segs = parseInlineSegs(textOnly)
			return &blockDisplay{Plain: plain, Segs: segs, Images: images, Center: center}
		}
		if text, ok := stripHTMLToText(b.Raw); ok {
			plain, segs = parseInlineSegs(text)
			return &blockDisplay{Plain: plain, Segs: segs}
		}
		return &blockDisplay{Plain: plain, Segs: segs}
	}
}

func buildListDisplay(raw string) *blockDisplay {
	lines := strings.Split(raw, "\n")
	indent, marker, content, _ := listInfo(lines[0])
	ld := &listDisplay{Indent: indent, Task: -1}
	ld.Ordered = marker != "" && marker[0] >= '0' && marker[0] <= '9'
	if ld.Ordered {
		ld.Number = marker
	}
	// Continuation lines are rendered as part of the item. The common
	// indentation is removed so wrapping looks natural.
	parts := []string{content}
	for _, line := range lines[1:] {
		trimmed := line
		cut := 0
		for cut < len(trimmed) && cut < indent+2 && (trimmed[cut] == ' ' || trimmed[cut] == '\t') {
			cut++
		}
		trimmed = trimmed[cut:]
		parts = append(parts, trimmed)
	}
	joined := strings.Join(parts, "\n")
	if m := reTask.FindStringSubmatch(joined); m != nil {
		if m[1] == " " {
			ld.Task = 0
		} else {
			ld.Task = 1
		}
		joined = m[2]
	}
	plain, segs := parseInlineSegs(joined)
	ld.Segs = segs
	return &blockDisplay{Plain: plain, Segs: segs, List: ld}
}

// toggleTaskRaw flips the task marker on the first line of a list item while
// leaving the list marker, indentation and the rest of the source untouched.
func toggleTaskRaw(raw string) (string, bool) {
	loc := reTaskRaw.FindStringSubmatchIndex(raw)
	if loc == nil || len(loc) < 6 || loc[4] < 0 || loc[5] > len(raw) || loc[4] >= loc[5] {
		return raw, false
	}
	b := []byte(raw)
	if b[loc[4]] == ' ' {
		b[loc[4]] = 'x'
	} else {
		b[loc[4]] = ' '
	}
	return string(b), true
}

// inlineBuilder collects the plain text of a block and the styled segments
// it is made of. The text is written once and the segments only point into
// it, so a block keeps a single copy of its content.
type inlineBuilder struct {
	buf   []byte
	segs  []inlineSeg
	runes int
	// mapStarts and mapEnds are only populated on the replacement code path.
	// They record the source byte range of every plain rune, so a match found
	// in the rendered text can be edited in the original Markdown source.
	mapStarts  []int
	mapEnds    []int
	mapInvalid bool
}

func (b *inlineBuilder) recordMapped(start, end int) {
	if b.mapStarts != nil {
		b.mapStarts = append(b.mapStarts, start)
		b.mapEnds = append(b.mapEnds, end)
	}
}

// addSourceBytes appends bytes that are a direct slice of the source text.
func (b *inlineBuilder) addSourceBytes(p []byte, st inlineStyle, rawStart int) {
	if len(p) == 0 {
		return
	}
	start := len(b.buf)
	b.buf = append(b.buf, p...)
	for i := 0; i < len(p); {
		_, size := utf8.DecodeRune(p[i:])
		if size <= 0 {
			size = 1
		}
		b.recordMapped(rawStart+i, rawStart+i+size)
		i += size
	}
	b.addPiece(start, len(b.buf), st)
	b.runes += utf8.RuneCount(p)
}

// addMappedString appends generated text that has no one-to-one source span,
// mapping it to the given source byte position.
func (b *inlineBuilder) addMappedString(s string, st inlineStyle, rawPos int) {
	if s == "" {
		return
	}
	start := len(b.buf)
	b.buf = append(b.buf, s...)
	for range s {
		b.recordMapped(rawPos, rawPos)
	}
	b.addPiece(start, len(b.buf), st)
	b.runes += utf8.RuneCountInString(s)
}

func (b *inlineBuilder) addBytes(p []byte, st inlineStyle) {
	if len(p) == 0 {
		return
	}
	start := len(b.buf)
	b.buf = append(b.buf, p...)
	b.addPiece(start, len(b.buf), st)
	b.runes += utf8.RuneCount(p)
}

func (b *inlineBuilder) addString(s string, st inlineStyle) {
	if s == "" {
		return
	}
	start := len(b.buf)
	b.buf = append(b.buf, s...)
	if b.mapStarts != nil {
		for range s {
			b.recordMapped(0, 0)
		}
	}
	b.addPiece(start, len(b.buf), st)
	b.runes += utf8.RuneCountInString(s)
}

// addPiece records a piece of text. The pieces follow each other without a
// gap, so a piece that shares the style of the one before it extends that
// one instead of starting a new segment.
func (b *inlineBuilder) addPiece(start, end int, st inlineStyle) {
	if n := len(b.segs); n > 0 && b.segs[n-1].Style == st {
		b.segs[n-1].TextEnd = int32(end)
		return
	}
	b.segs = append(b.segs, inlineSeg{
		TextStart: int32(start),
		TextEnd:   int32(end),
		Start:     b.runes,
		Style:     st,
	})
}

// result returns the plain text and the segments that describe it.
//
// Both are trimmed to their exact size: the builder and the segment slice
// grow while the text is collected, and the unused tail of both would stay
// in memory for as long as the document lives.
func (b *inlineBuilder) result() (string, []inlineSeg) {
	plain := string(b.buf)
	if cap(b.segs)-len(b.segs) > 4 {
		exact := make([]inlineSeg, len(b.segs))
		copy(exact, b.segs)
		b.segs = exact
	}
	return plain, b.segs
}

// walkInline walks an inline AST and collects the styled text pieces of the
// source. When imgList is not nil, the images in the source are appended to
// it and the raw HTML of the source is written to htmlOut.
func walkInline(doc ast.Node, source []byte, b *inlineBuilder, imgList *[]docImage, htmlOut *strings.Builder) {
	var walk func(n ast.Node, st inlineStyle)
	walk = func(n ast.Node, st inlineStyle) {
		switch n := n.(type) {
		case *ast.Text:
			seg := n.Segment
			if b.mapStarts != nil {
				b.addSourceBytes(seg.Value(source), st, seg.Start)
				if n.SoftLineBreak() {
					b.addMappedString(" ", st, seg.Stop)
				}
				if n.HardLineBreak() {
					b.addMappedString("\n", st, seg.Stop)
				}
			} else {
				b.addBytes(seg.Value(source), st)
				if n.SoftLineBreak() {
					b.addString(" ", st)
				}
				if n.HardLineBreak() {
					b.addString("\n", st)
				}
			}
		case *ast.String:
			if b.mapStarts != nil {
				// Entity and escape replacements are synthesized by goldmark
				// and have no one-to-one source span. Fall back to searching
				// the raw block when such a node is present.
				b.mapInvalid = true
				b.addMappedString(string(n.Value), st, 0)
			} else {
				b.addBytes(n.Value, st)
			}
		case *ast.CodeSpan:
			st.Code = true
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *ast.Emphasis:
			if n.Level >= 2 {
				st.Bold = true
			} else {
				st.Italic = true
			}
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *ast.Link:
			st.Link = true
			st.URL = string(n.Destination)
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *ast.AutoLink:
			st.Link = true
			if n.AutoLinkType == ast.AutoLinkEmail {
				st.URL = "mailto:" + string(n.Label(source))
			} else {
				st.URL = string(n.URL(source))
			}
			label := n.Label(source)
			if b.mapStarts != nil {
				rawPos := bytes.Index(source, label)
				if rawPos < 0 {
					rawPos = 0
				}
				b.addSourceBytes(label, st, rawPos)
			} else {
				b.addBytes(label, st)
			}
		case *ast.Image:
			if imgList != nil {
				*imgList = append(*imgList, docImage{
					Src: string(n.Destination),
					Alt: nodeAltText(n, source),
				})
			}
			st.Link = true
			st.URL = string(n.Destination)
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *extast.Strikethrough:
			st.Strike = true
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *ast.RawHTML:
			if n.Segments != nil {
				var tag strings.Builder
				for i := 0; i < n.Segments.Len(); i++ {
					seg := n.Segments.At(i)
					value := seg.Value(source)
					tag.Write(value)
					if htmlOut != nil {
						htmlOut.Write(value)
					}
				}
				if strings.HasPrefix(strings.ToLower(tag.String()), "<br") {
					if b.mapStarts != nil && n.Segments.Len() > 0 {
						b.addMappedString("\n", st, n.Segments.At(0).Start)
					} else {
						b.addString("\n", st)
					}
				}
				// Other inline HTML tags are not rendered as literal source.
			}
		case *ast.HTMLBlock:
			if htmlOut != nil && n.Lines() != nil {
				for i := 0; i < n.Lines().Len(); i++ {
					line := n.Lines().At(i)
					htmlOut.Write(line.Value(source))
				}
				if n.HasClosure() {
					htmlOut.Write(n.ClosureLine.Value(source))
				}
			}
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		case *ast.ThematicBreak:
			// handled at block level
		default:
			if n.Type() == ast.TypeBlock && n.Kind() == ast.KindParagraph {
				if len(b.segs) > 0 {
					b.addString("\n", inlineStyle{})
				}
			}
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				walk(c, st)
			}
		}
	}
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		walk(c, inlineStyle{})
	}
}

// parseInlineSegs parses the inline markup of a source and returns its plain
// text together with the styled segments. The segment texts are slices of the
// returned plain text, so the text of a block is held only once.
func parseInlineSegs(src string) (string, []inlineSeg) {
	source := []byte(src)
	doc := inlineParser.Parser().Parse(text.NewReader(source))
	var b inlineBuilder
	walkInline(doc, source, &b, nil, nil)
	if len(b.segs) == 0 && src != "" {
		b.addString(src, inlineStyle{})
	}
	return b.result()
}

// parseInlineMapped parses inline markup like parseInlineSegs and also returns
// the byte range in src of every rune of the plain text. The mapping is used
// only while replacing text, never for normal rendering.
func parseInlineMapped(src string) (string, []inlineSeg, []int, []int) {
	source := []byte(src)
	doc := inlineParser.Parser().Parse(text.NewReader(source))
	b := inlineBuilder{
		mapStarts: make([]int, 0, len(src)),
		mapEnds:   make([]int, 0, len(src)),
	}
	walkInline(doc, source, &b, nil, nil)
	if len(b.segs) == 0 && src != "" {
		b.addSourceBytes(source, inlineStyle{}, 0)
	}
	plain, segs := b.result()
	if b.mapInvalid || len(b.mapStarts) != runeCount(plain) || len(b.mapEnds) != len(b.mapStarts) {
		return plain, segs, nil, nil
	}
	return plain, segs, b.mapStarts, b.mapEnds
}

// byteMap describes a piece of Markdown text together with a mapping from
// each byte boundary in text back to a byte offset in the original block raw.
// raw has len(text)+1 entries.
type byteMap struct {
	text string
	raw  []int
}

type rawByteMapBuilder struct {
	text []byte
	raw  []int
}

func (b *rawByteMapBuilder) addRaw(raw string, start, end int) {
	if start < 0 {
		start = 0
	}
	if end > len(raw) {
		end = len(raw)
	}
	if start >= end {
		return
	}
	for i := start; i < end; i++ {
		b.raw = append(b.raw, i)
		b.text = append(b.text, raw[i])
	}
}

func (b *rawByteMapBuilder) addAt(s string, rawPos int) {
	for i := 0; i < len(s); i++ {
		b.raw = append(b.raw, rawPos)
		b.text = append(b.text, s[i])
	}
}

func (b *rawByteMapBuilder) finish(rawLen int) byteMap {
	b.raw = append(b.raw, rawLen)
	return byteMap{text: string(b.text), raw: b.raw}
}

func identityByteMap(raw string) byteMap {
	rawMap := make([]int, len(raw)+1)
	for i := range rawMap {
		rawMap[i] = i
	}
	return byteMap{text: raw, raw: rawMap}
}

func sliceByteMap(raw string, start, end int) byteMap {
	if start < 0 {
		start = 0
	}
	if end > len(raw) {
		end = len(raw)
	}
	if start > end {
		start = end
	}
	text := raw[start:end]
	rawMap := make([]int, len(text)+1)
	for i := range rawMap {
		rawMap[i] = start + i
	}
	return byteMap{text: text, raw: rawMap}
}

func lineStartOffsets(lines []string) []int {
	starts := make([]int, len(lines))
	pos := 0
	for i, line := range lines {
		starts[i] = pos
		pos += len(line) + 1
	}
	return starts
}

func headingByteMap(raw string) (byteMap, bool) {
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 {
		return byteMap{}, false
	}
	if loc := reATX.FindStringSubmatchIndex(lines[0]); loc != nil {
		if len(loc) < 6 || loc[4] < 0 || loc[5] < 0 {
			return sliceByteMap(raw, 0, 0), true
		}
		group := lines[0][loc[4]:loc[5]]
		text := strings.TrimSpace(group)
		text = strings.TrimSpace(strings.TrimRight(text, "#"))
		rel := 0
		if text != "" {
			idx := strings.Index(group, text)
			if idx < 0 {
				return byteMap{}, false
			}
			rel = idx
		}
		start := loc[4] + rel
		return sliceByteMap(raw, start, start+len(text)), true
	}
	if len(lines) > 1 && reSetex.MatchString(lines[1]) {
		text := strings.TrimSpace(lines[0])
		rel := 0
		if text != "" {
			if idx := strings.Index(lines[0], text); idx >= 0 {
				rel = idx
			}
		}
		return sliceByteMap(raw, rel, rel+len(text)), true
	}
	return byteMap{}, false
}

func quoteByteMap(raw string) byteMap {
	lines := strings.Split(raw, "\n")
	starts := lineStartOffsets(lines)
	var b rawByteMapBuilder
	for i, line := range lines {
		if i > 0 {
			b.addAt("\n", starts[i]-1)
		}
		if loc := reQuote.FindStringSubmatchIndex(line); loc != nil && loc[2] >= 0 && loc[3] >= 0 {
			b.addRaw(raw, starts[i]+loc[2], starts[i]+loc[3])
			continue
		}
		trimmed := strings.TrimSpace(line)
		rel := 0
		if trimmed != "" {
			if idx := strings.Index(line, trimmed); idx >= 0 {
				rel = idx
			}
		}
		b.addRaw(raw, starts[i]+rel, starts[i]+rel+len(trimmed))
	}
	return b.finish(len(raw))
}

func listByteMap(raw string) byteMap {
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 {
		return identityByteMap(raw)
	}
	starts := lineStartOffsets(lines)
	indent, _, _, _ := listInfo(lines[0])
	var b rawByteMapBuilder
	for i, line := range lines {
		if i > 0 {
			b.addAt("\n", starts[i]-1)
		}
		if i == 0 {
			loc := reList.FindStringSubmatchIndex(line)
			if loc == nil || len(loc) < 10 || loc[8] < 0 || loc[9] < 0 {
				return identityByteMap(raw)
			}
			b.addRaw(raw, starts[0]+loc[8], starts[0]+loc[9])
			continue
		}
		cut := 0
		for cut < len(line) && cut < indent+2 && (line[cut] == ' ' || line[cut] == '\t') {
			cut++
		}
		b.addRaw(raw, starts[i]+cut, starts[i]+len(line))
	}
	bm := b.finish(len(raw))
	if loc := reTask.FindStringSubmatchIndex(bm.text); loc != nil && loc[4] >= 0 && loc[4] <= len(bm.text) {
		prefix := loc[4]
		bm.text = bm.text[prefix:]
		bm.raw = bm.raw[prefix:]
	}
	return bm
}

func codeByteMap(raw string) (byteMap, bool) {
	lines := strings.Split(raw, "\n")
	starts := lineStartOffsets(lines)
	type bodyLine struct {
		lineIdx int
		start   int
		end     int
	}
	var body []bodyLine
	if fence, _, ok := fenceInfo(lines[0]); ok {
		end := len(lines)
		if end > 1 {
			trim := strings.TrimSpace(lines[end-1])
			if len(trim) >= len(fence) && strings.HasPrefix(trim, strings.Repeat(string(fence[0]), len(fence))) {
				end--
			}
		}
		for i := 1; i < end; i++ {
			body = append(body, bodyLine{lineIdx: i, start: starts[i], end: starts[i] + len(lines[i])})
		}
	} else {
		for i, line := range lines {
			cut := 0
			if strings.HasPrefix(line, "\t") {
				cut = 1
			} else if strings.HasPrefix(line, "    ") {
				cut = 4
			}
			body = append(body, bodyLine{lineIdx: i, start: starts[i] + cut, end: starts[i] + len(line)})
		}
	}
	var b rawByteMapBuilder
	for i, bl := range body {
		if i > 0 {
			b.addAt("\n", starts[bl.lineIdx]-1)
		}
		b.addRaw(raw, bl.start, bl.end)
	}
	bm := b.finish(len(raw))
	code, _ := codeText(raw)
	if bm.text != code {
		return byteMap{}, false
	}
	return bm, true
}

// inlineSourceMapForBlock returns the inline Markdown text of a block and a
// mapping of its bytes back to the block source. Paragraphs with images or raw
// HTML use a simpler fallback because their rendered text is transformed more
// heavily.
func inlineSourceMapForBlock(b *Block) (byteMap, bool) {
	if b == nil {
		return byteMap{}, false
	}
	switch b.Kind {
	case kindParagraph:
		if b.Display != nil && len(b.Display.Images) > 0 {
			return byteMap{}, false
		}
		if _, ok := stripHTMLToText(b.Raw); ok {
			return byteMap{}, false
		}
		return identityByteMap(b.Raw), true
	case kindHeading:
		return headingByteMap(b.Raw)
	case kindQuote:
		return quoteByteMap(b.Raw), true
	case kindList:
		return listByteMap(b.Raw), true
	}
	return byteMap{}, false
}

type rawEdit struct {
	start int
	end   int
	text  string
	match int
}

// appendMappedEdits turns one plain-text match into one or more raw edits.
// A match can span inline formatting, so its runes may map to several
// contiguous source pieces separated by Markdown delimiters. The first piece
// receives the replacement text and the remaining pieces are deleted, which
// keeps the delimiters balanced instead of slicing across them.
func appendMappedEdits(edits []rawEdit, runStarts, runEnds []int, rawMap []int, rawLen int, m findMatch, matchIdx int, replacement string) []rawEdit {
	if m.Start < 0 || m.End > len(runStarts) || m.Start >= m.End {
		return edits
	}
	type span struct{ start, end int }
	var spans []span
	for i := m.Start; i < m.End; i++ {
		ts := runStarts[i]
		te := runEnds[i]
		if ts < 0 || te < ts || te >= len(rawMap) {
			continue
		}
		rs := rawMap[ts]
		re := rawMap[te]
		if rs < 0 || re < rs || re > rawLen {
			continue
		}
		if rs == re {
			// Zero-width generated mapping (for example a soft line break
			// space). It has no source byte range of its own.
			continue
		}
		if n := len(spans); n > 0 && spans[n-1].end == rs {
			spans[n-1].end = re
		} else {
			spans = append(spans, span{start: rs, end: re})
		}
	}
	if len(spans) == 0 {
		return edits
	}
	for i, sp := range spans {
		text := ""
		if i == 0 {
			text = replacement
		}
		edits = append(edits, rawEdit{start: sp.start, end: sp.end, text: text, match: matchIdx})
	}
	return edits
}

type byteSpan struct {
	start int
	end   int
}

// splitTableRowSourceSpans mirrors splitTableRow but keeps byte spans relative
// to line so replacements can be written back to the exact cell source.
func splitTableRowSourceSpans(line string) []byteSpan {
	trimmed := strings.TrimSpace(line)
	base := 0
	if trimmed != "" {
		if idx := strings.Index(line, trimmed); idx >= 0 {
			base = idx
		}
	}
	t := trimmed
	if strings.HasPrefix(t, "|") {
		t = t[1:]
		base++
	}
	if strings.HasSuffix(t, "|") {
		t = t[:len(t)-1]
	}
	if t == "" {
		return []byteSpan{{start: base, end: base}}
	}
	var out []byteSpan
	cur := 0
	for {
		idx := strings.IndexByte(t[cur:], '|')
		end := len(t)
		if idx >= 0 {
			end = cur + idx
		}
		part := t[cur:end]
		ptrim := strings.TrimSpace(part)
		rel := 0
		if ptrim != "" {
			if j := strings.Index(part, ptrim); j >= 0 {
				rel = j
			}
		}
		start := base + cur + rel
		out = append(out, byteSpan{start: start, end: start + len(ptrim)})
		if idx < 0 {
			break
		}
		cur = end + 1
	}
	return out
}

type tableCellSource struct {
	rawStart int
	rawEnd   int
	source   string
	plain    string
	runes    int
}

func tableCellSourceRows(raw string) [][]tableCellSource {
	lines := strings.Split(raw, "\n")
	starts := lineStartOffsets(lines)
	var rows [][]tableCellSource
	if len(lines) == 0 {
		return rows
	}
	addRow := func(lineIdx int) {
		line := lines[lineIdx]
		spans := splitTableRowSourceSpans(line)
		row := make([]tableCellSource, 0, len(spans))
		for _, sp := range spans {
			start := starts[lineIdx] + sp.start
			end := starts[lineIdx] + sp.end
			if start < 0 {
				start = 0
			}
			if end > len(raw) {
				end = len(raw)
			}
			if start > end {
				start = end
			}
			source := raw[start:end]
			plain, _ := parseInlineSegs(source)
			row = append(row, tableCellSource{
				rawStart: start,
				rawEnd:   end,
				source:   source,
				plain:    plain,
				runes:    runeCount(plain),
			})
		}
		rows = append(rows, row)
	}
	addRow(0)
	for i := 2; i < len(lines); i++ {
		if isBlankLine(lines[i]) {
			continue
		}
		addRow(i)
	}
	return rows
}

// tableRawEdits maps matches in the flattened table plain text back to edits in
// the cell source. Matches spanning a tab/newline separator are skipped.
func tableRawEdits(b *Block, matches []findMatch, replacement string) ([]rawEdit, bool) {
	rows := tableCellSourceRows(b.Raw)
	if len(rows) == 0 {
		return nil, false
	}
	plainPos := 0
	var edits []rawEdit
	for _, row := range rows {
		for _, cell := range row {
			cellStart := plainPos
			cellEnd := cellStart + cell.runes
			for mi, m := range matches {
				if m.Start < cellStart || m.End > cellEnd || m.Start >= m.End {
					continue
				}
				plain, _, starts, ends := parseInlineMapped(cell.source)
				if plain != cell.plain || starts == nil || ends == nil {
					continue
				}
				rawMap := make([]int, len(cell.source)+1)
				for i := range rawMap {
					rawMap[i] = cell.rawStart + i
				}
				rel := findMatch{Block: m.Block, Start: m.Start - cellStart, End: m.End - cellStart}
				edits = appendMappedEdits(edits, starts, ends, rawMap, len(b.Raw), rel, mi, replacement)
			}
			plainPos = cellEnd + 1 // trailing tab
		}
		plainPos++ // row newline
	}
	return edits, len(edits) > 0
}

func runeByteOffsets(s string) []int {
	offsets := make([]int, 0, utf8.RuneCountInString(s)+1)
	for i := range s {
		offsets = append(offsets, i)
	}
	offsets = append(offsets, len(s))
	return offsets
}

func fallbackRawEdits(b *Block, matches []findMatch, replacement string) ([]rawEdit, bool) {
	if b == nil || b.Display == nil {
		return nil, false
	}
	runes := []rune(b.Display.Plain)
	cursor := 0
	var edits []rawEdit
	for mi, m := range matches {
		if m.Start < 0 || m.End > len(runes) || m.Start >= m.End {
			continue
		}
		needle := string(runes[m.Start:m.End])
		if needle == "" || cursor > len(b.Raw) {
			continue
		}
		idx := strings.Index(b.Raw[cursor:], needle)
		if idx < 0 {
			continue
		}
		start := cursor + idx
		end := start + len(needle)
		edits = append(edits, rawEdit{start: start, end: end, text: replacement, match: mi})
		cursor = end
	}
	return edits, len(edits) > 0
}

func blockRawEdits(b *Block, matches []findMatch, replacement string) ([]rawEdit, bool) {
	if b == nil || len(matches) == 0 || b.Display == nil {
		return nil, false
	}
	switch b.Kind {
	case kindCode:
		bm, ok := codeByteMap(b.Raw)
		if !ok {
			return fallbackRawEdits(b, matches, replacement)
		}
		offsets := runeByteOffsets(bm.text)
		var edits []rawEdit
		for mi, m := range matches {
			if m.Start < 0 || m.End >= len(offsets) || m.Start >= m.End {
				continue
			}
			runStarts := make([]int, m.End-m.Start)
			runEnds := make([]int, m.End-m.Start)
			for i := m.Start; i < m.End; i++ {
				runStarts[i-m.Start] = offsets[i]
				runEnds[i-m.Start] = offsets[i+1]
			}
			rel := findMatch{Block: m.Block, Start: 0, End: len(runStarts)}
			edits = appendMappedEdits(edits, runStarts, runEnds, bm.raw, len(b.Raw), rel, mi, replacement)
		}
		if len(edits) > 0 {
			return edits, true
		}
		return fallbackRawEdits(b, matches, replacement)
	case kindTable:
		if edits, ok := tableRawEdits(b, matches, replacement); ok {
			return edits, true
		}
		return nil, false
	case kindRule:
		return nil, false
	}
	sm, ok := inlineSourceMapForBlock(b)
	if !ok {
		return fallbackRawEdits(b, matches, replacement)
	}
	plain, _, starts, ends := parseInlineMapped(sm.text)
	if plain != b.Display.Plain || starts == nil || ends == nil {
		return fallbackRawEdits(b, matches, replacement)
	}
	var edits []rawEdit
	for mi, m := range matches {
		edits = appendMappedEdits(edits, starts, ends, sm.raw, len(b.Raw), m, mi, replacement)
	}
	if len(edits) > 0 {
		return edits, true
	}
	return fallbackRawEdits(b, matches, replacement)
}

// replaceBlockMatches replaces the given plain-text matches in one block and
// returns the new source and the number of matches replaced.
func replaceBlockMatches(b *Block, matches []findMatch, replacement string) (string, int) {
	if b == nil || len(matches) == 0 {
		return "", 0
	}
	edits, ok := blockRawEdits(b, matches, replacement)
	if !ok || len(edits) == 0 {
		return b.Raw, 0
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start < edits[j].start
		}
		return edits[i].end < edits[j].end
	})
	var sb strings.Builder
	pos := 0
	applied := make(map[int]bool)
	for _, e := range edits {
		if e.start < pos || e.end > len(b.Raw) || e.start > e.end || e.start < 0 {
			continue
		}
		sb.WriteString(b.Raw[pos:e.start])
		sb.WriteString(e.text)
		pos = e.end
		applied[e.match] = true
	}
	if len(applied) == 0 {
		return b.Raw, 0
	}
	sb.WriteString(b.Raw[pos:])
	return sb.String(), len(applied)
}

// splitBlock replaces one edited block by the blocks parsed from its new
// source text. This is what makes adding a blank line inside an edited block
// behave like adding a new paragraph, instead of keeping everything glued
// together until the file is reopened.
func (d *Document) splitBlock(idx int, raw string) int {
	if idx < 0 || idx >= len(d.Blocks) {
		return 0
	}
	sub := parseDocument(raw)
	n := len(sub.Blocks)
	if n == 0 {
		return 0
	}
	oldBefore := ""
	if idx < len(d.Gaps) {
		oldBefore = d.Gaps[idx]
	}
	oldAfter := ""
	if idx+1 < len(d.Gaps) {
		oldAfter = d.Gaps[idx+1]
	}
	newGaps := make([]string, 0, len(d.Gaps)-1+n)
	newGaps = append(newGaps, d.Gaps[:idx]...)
	newGaps = append(newGaps, oldBefore+sub.Gaps[0])
	if n > 1 {
		newGaps = append(newGaps, sub.Gaps[1:n]...)
	}
	newGaps = append(newGaps, sub.Gaps[n]+oldAfter)
	if idx+2 < len(d.Gaps) {
		newGaps = append(newGaps, d.Gaps[idx+2:]...)
	}
	newBlocks := make([]*Block, 0, len(d.Blocks)-1+n)
	newBlocks = append(newBlocks, d.Blocks[:idx]...)
	newBlocks = append(newBlocks, sub.Blocks...)
	newBlocks = append(newBlocks, d.Blocks[idx+1:]...)
	d.Blocks = newBlocks
	d.Gaps = newGaps
	return n - 1
}

// removeBlock deletes a block. The gap that separated it from the next block
// becomes the separator to the previous one, so neighbouring blocks keep their
// blank line and cannot accidentally merge into a different construct (for
// example a paragraph followed by "---" turning into a setext heading). It is
// used when an edit empties a block: the block disappears instead of lingering
// as an empty paragraph.
func (d *Document) removeBlock(idx int) {
	if idx < 0 || idx >= len(d.Blocks) || len(d.Blocks) <= 1 {
		return
	}
	if idx+1 < len(d.Gaps) {
		if idx == 0 {
			// Nothing precedes the first block any more: start the file at
			// the block that follows it.
			d.Gaps = append([]string{""}, d.Gaps[2:]...)
		} else {
			d.Gaps[idx] = d.Gaps[idx+1]
			d.Gaps = append(d.Gaps[:idx+1], d.Gaps[idx+2:]...)
		}
	}
	d.Blocks = append(d.Blocks[:idx], d.Blocks[idx+1:]...)
}

func (d *Document) Source() string {
	var sb strings.Builder
	for i, b := range d.Blocks {
		if i < len(d.Gaps) {
			sb.WriteString(d.Gaps[i])
		}
		sb.WriteString(b.Raw)
	}
	if len(d.Gaps) > len(d.Blocks) {
		sb.WriteString(d.Gaps[len(d.Blocks)])
	}
	src := sb.String()
	if d.EOL == "\r\n" {
		src = strings.ReplaceAll(src, "\n", "\r\n")
	}
	return src
}

// WordCount counts the words of the document. The plain text is walked block
// by block instead of being materialized as one string, so a large file does
// not need a second copy of its text just to be counted.
func (d *Document) WordCount() int {
	count := 0
	inWord := false
	for _, b := range d.Blocks {
		if b.Display != nil {
			for _, r := range b.Display.Plain {
				if isCJK(r) {
					count++
					inWord = false
					continue
				}
				if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
					inWord = false
					continue
				}
				if !inWord {
					count++
					inWord = true
				}
			}
		}
		// Blocks are separated by a newline in the plain text.
		inWord = false
	}
	return count
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}

type tocEntry struct {
	Level int
	Title string
	Block int
}

// TOC collects the document headings in source order, using the rendered
// plain text as the entry title so inline markers do not show up.
func (d *Document) TOC() []tocEntry {
	var out []tocEntry
	for i, b := range d.Blocks {
		if b.Kind != kindHeading || b.Display == nil {
			continue
		}
		title := strings.TrimSpace(b.Display.Plain)
		if title == "" {
			continue
		}
		out = append(out, tocEntry{Level: b.Level, Title: title, Block: i})
	}
	return out
}
