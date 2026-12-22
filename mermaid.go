package main

// A small Mermaid flowchart renderer.
//
// SailMark is a Markdown editor, not a diagram engine: this file understands
// the subset of `flowchart`/`graph` syntax that is common in technical notes
// (node declarations with [] () {}, `-->`/`---`/`-.->`/`==>` links, `&` groups,
// <br> line breaks and quoted labels) and lays it out as a simple layered
// diagram. Anything it cannot parse falls back to the plain code block, so a
// document never breaks because of a diagram.

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

type mermaidShape int

const (
	mermaidRect mermaidShape = iota
	mermaidRound
	mermaidDiamond
)

type mermaidNode struct {
	ID    string
	Label string
	Shape mermaidShape
}

type mermaidEdge struct {
	From *mermaidNode
	To   *mermaidNode
}

type mermaidGraph struct {
	Direction string
	Nodes     []*mermaidNode
	Edges     []*mermaidEdge
}

var mermaidBR = strings.NewReplacer(
	"<br/>", "\n", "<br />", "\n", "<br>", "\n",
	"<BR/>", "\n", "<BR />", "\n", "<BR>", "\n",
)

func cleanMermaidLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	s = mermaidBR.Replace(s)
	return strings.TrimSpace(s)
}

func isMermaidIDChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// parseMermaid parses the body of a ```mermaid fence. It returns nil when the
// source does not describe a flowchart this renderer understands.
func parseMermaid(src string) *mermaidGraph {
	g := &mermaidGraph{Direction: "TD"}
	byID := make(map[string]*mermaidNode)
	node := func(id string) *mermaidNode {
		if n, ok := byID[id]; ok {
			return n
		}
		n := &mermaidNode{ID: id, Label: id}
		byID[id] = n
		g.Nodes = append(g.Nodes, n)
		return n
	}

	sawHeader := false
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		for _, stmt := range splitMermaidStatements(line) {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			lower := strings.ToLower(stmt)
			if !sawHeader && (strings.HasPrefix(lower, "flowchart") || strings.HasPrefix(lower, "graph")) {
				fields := strings.Fields(stmt)
				if len(fields) > 1 {
					g.Direction = strings.ToUpper(fields[1])
				}
				sawHeader = true
				continue
			}
			switch {
			case strings.HasPrefix(lower, "subgraph"), lower == "end",
				strings.HasPrefix(lower, "style "), strings.HasPrefix(lower, "classdef"),
				strings.HasPrefix(lower, "class "), strings.HasPrefix(lower, "click "),
				strings.HasPrefix(lower, "linkstyle"), strings.HasPrefix(lower, "direction "),
				strings.HasPrefix(lower, "%%"):
				continue
			}
			parseMermaidStatement(g, node, stmt)
		}
	}
	if !sawHeader || len(g.Nodes) == 0 {
		return nil
	}
	return g
}

// splitMermaidStatements splits a line on ';' outside of brackets and quotes.
func splitMermaidStatements(line string) []string {
	var out []string
	depth := 0
	quoted := false
	start := 0
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '(' || c == '{':
			depth++
		case c == ']' || c == ')' || c == '}':
			if depth > 0 {
				depth--
			}
		case c == ';' && depth == 0:
			out = append(out, line[start:i])
			start = i + 1
		}
	}
	out = append(out, line[start:])
	return out
}

type mermaidParser struct {
	s    string
	pos  int
	node func(string) *mermaidNode
}

func (p *mermaidParser) eof() bool { return p.pos >= len(p.s) }

func (p *mermaidParser) skipSpaces() {
	for !p.eof() && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t') {
		p.pos++
	}
}

func (p *mermaidParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.s[p.pos]
}

// parseRef parses "id", "id[label]", "id(label)", "id{label}", "id((label))".
func (p *mermaidParser) parseRef() *mermaidNode {
	p.skipSpaces()
	start := p.pos
	for !p.eof() && isMermaidIDChar(p.s[p.pos]) {
		p.pos++
	}
	if p.pos == start {
		return nil
	}
	n := p.node(p.s[start:p.pos])
	p.skipSpaces()
	if p.eof() {
		return n
	}

	open := p.s[p.pos]
	closeCh := byte(0)
	shape := mermaidRect
	switch open {
	case '[':
		closeCh = ']'
	case '(':
		closeCh = ')'
		shape = mermaidRound
	case '{':
		closeCh = '}'
		shape = mermaidDiamond
	}
	if closeCh == 0 {
		return n
	}
	p.pos++
	// A double parenthesis is a circle: treat it as a rounded node.
	if open == '(' && !p.eof() && p.s[p.pos] == '(' {
		p.pos++
		end := strings.Index(p.s[p.pos:], "))")
		if end < 0 {
			return nil
		}
		n.Label = cleanMermaidLabel(p.s[p.pos : p.pos+end])
		p.pos += end + 2
		n.Shape = mermaidRound
		return n
	}
	labelStart := p.pos
	quoted := false
	for !p.eof() {
		c := p.s[p.pos]
		if c == '"' {
			quoted = !quoted
		}
		if !quoted && c == closeCh {
			break
		}
		p.pos++
	}
	if p.eof() {
		return nil
	}
	label := cleanMermaidLabel(p.s[labelStart:p.pos])
	p.pos++ // closing bracket
	if label != "" {
		n.Label = label
		n.Shape = shape
	}
	return n
}

// parseArrow consumes one link operator, including the "<-->" reverse form.
func (p *mermaidParser) parseArrow() string {
	p.skipSpaces()
	start := p.pos
	for !p.eof() {
		switch p.s[p.pos] {
		case '-', '.', '=', '>', '<', '|':
			p.pos++
			continue
		}
		break
	}
	return p.s[start:p.pos]
}

func parseMermaidStatement(g *mermaidGraph, node func(string) *mermaidNode, stmt string) {
	p := &mermaidParser{s: stmt, node: node}

	var groups [][]*mermaidNode
	for {
		p.skipSpaces()
		if p.eof() {
			break
		}
		var group []*mermaidNode
		for {
			p.skipSpaces()
			n := p.parseRef()
			if n == nil {
				return // unparsable statement: ignore it
			}
			group = append(group, n)
			p.skipSpaces()
			if p.peek() == '&' {
				p.pos++
				continue
			}
			break
		}
		groups = append(groups, group)
		p.skipSpaces()
		if p.eof() {
			break
		}
		arrow := p.parseArrow()
		if arrow == "" {
			return
		}
		p.skipSpaces()
		if p.peek() == '|' {
			// An edge label is read and skipped over. It is not drawn, but
			// it has to be consumed to reach the next node of the link.
			p.pos++
			end := strings.Index(p.s[p.pos:], "|")
			if end < 0 {
				return
			}
			p.pos += end + 1
		}
	}
	for i := 1; i < len(groups); i++ {
		for _, from := range groups[i-1] {
			for _, to := range groups[i] {
				g.Edges = append(g.Edges, &mermaidEdge{From: from, To: to})
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Layout and painting
// ---------------------------------------------------------------------------

type mermaidBox struct {
	node  *mermaidNode
	x, y  int
	w, h  int
	lines []string
	lineW []int
	lineH []int
	calls []op.CallOp
}

func (a *App) layoutMermaid(gtx layout.Context, g *mermaidGraph, width int) layout.Dimensions {
	if g == nil || len(g.Nodes) == 0 {
		return layout.Dimensions{}
	}
	top := gtx.Dp(unit.Dp(8))
	bottom := gtx.Dp(unit.Dp(8))
	padX := gtx.Dp(unit.Dp(12))
	padY := gtx.Dp(unit.Dp(8))
	style := textStyle{size: unit.Sp(13.5), color: colText}

	boxes := make([]*mermaidBox, len(g.Nodes))
	index := make(map[*mermaidNode]int, len(g.Nodes))
	for i, n := range g.Nodes {
		index[n] = i
		b := &mermaidBox{node: n, lines: strings.Split(n.Label, "\n")}
		maxW := 0
		for _, line := range b.lines {
			dims, call := a.measureText(gtx, line, style)
			b.calls = append(b.calls, call)
			b.lineW = append(b.lineW, dims.Size.X)
			b.lineH = append(b.lineH, dims.Size.Y)
			if dims.Size.X > maxW {
				maxW = dims.Size.X
			}
			b.h += dims.Size.Y
		}
		b.w = maxW + 2*padX
		if minW := gtx.Dp(unit.Dp(56)); b.w < minW {
			b.w = minW
		}
		b.h += 2 * padY
		boxes[i] = b
	}

	// Layer assignment: longest path from the roots, with a guard so cycles
	// cannot grow forever.
	n := len(boxes)
	rank := make([]int, n)
	for it := 0; it <= n; it++ {
		changed := false
		for _, e := range g.Edges {
			fi, ti := index[e.From], index[e.To]
			if fi == ti || rank[fi]+1 >= n {
				continue
			}
			if rank[ti] < rank[fi]+1 {
				rank[ti] = rank[fi] + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	maxRank := 0
	for _, r := range rank {
		if r > maxRank {
			maxRank = r
		}
	}
	order := make([][]int, maxRank+1)
	for i := range boxes {
		order[rank[i]] = append(order[rank[i]], i)
	}

	dir := strings.ToUpper(strings.TrimSpace(g.Direction))
	vertical := true
	if dir == "LR" || dir == "RL" {
		vertical = false
	}
	if dir == "BT" || dir == "RL" {
		for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
			order[i], order[j] = order[j], order[i]
		}
	}

	nodeGap := gtx.Dp(unit.Dp(16))
	rankGap := gtx.Dp(unit.Dp(44))
	diagramW, diagramH := 0, 0

	if vertical {
		rowW := make([]int, len(order))
		rowH := make([]int, len(order))
		for r, row := range order {
			for i, idx := range row {
				if i > 0 {
					rowW[r] += nodeGap
				}
				rowW[r] += boxes[idx].w
				if boxes[idx].h > rowH[r] {
					rowH[r] = boxes[idx].h
				}
			}
			if rowW[r] > diagramW {
				diagramW = rowW[r]
			}
		}
		y := 0
		for r, row := range order {
			if len(row) == 0 {
				continue
			}
			x := (diagramW - rowW[r]) / 2
			for _, idx := range row {
				b := boxes[idx]
				b.x = x
				b.y = y + (rowH[r]-b.h)/2
				x += b.w + nodeGap
			}
			y += rowH[r] + rankGap
		}
		if y > 0 {
			diagramH = y - rankGap
		}
	} else {
		colW := make([]int, len(order))
		colH := make([]int, len(order))
		for c, col := range order {
			for i, idx := range col {
				if i > 0 {
					colH[c] += nodeGap
				}
				colH[c] += boxes[idx].h
				if boxes[idx].w > colW[c] {
					colW[c] = boxes[idx].w
				}
			}
			if colH[c] > diagramH {
				diagramH = colH[c]
			}
		}
		x := 0
		for c, col := range order {
			if len(col) == 0 {
				continue
			}
			y := (diagramH - colH[c]) / 2
			for _, idx := range col {
				b := boxes[idx]
				b.y = y
				b.x = x + (colW[c]-b.w)/2
				y += b.h + nodeGap
			}
			x += colW[c] + rankGap
		}
		if x > 0 {
			diagramW = x - rankGap
		}
	}
	if diagramW <= 0 || diagramH <= 0 {
		return layout.Dimensions{}
	}

	strokeColor := colTextMuted

	// Stagger the horizontal part of parallel links so several sources in the
	// same rank do not collapse into one indistinguishable bus line.
	lane := make([]int, len(g.Edges))
	laneCount := make(map[int]int)
	for i, e := range g.Edges {
		r := rank[index[e.From]]
		lane[i] = laneCount[r]
		laneCount[r]++
	}

	drawEdges := func() {
		for i, e := range g.Edges {
			fi, ti := index[e.From], index[e.To]
			if fi == ti {
				continue
			}
			l := lane[i]
			if l > 8 {
				l = 8
			}
			drawMermaidEdge(gtx, boxes[fi], boxes[ti], vertical, l, strokeColor)
		}
	}
	drawNodes := func() {
		for _, b := range boxes {
			r := image.Rect(b.x, b.y, b.x+b.w, b.y+b.h)
			if b.node.Shape == mermaidDiamond {
				drawMermaidDiamond(gtx, r, colSurface, colBorder)
			} else {
				radius := gtx.Dp(unit.Dp(7))
				if b.node.Shape == mermaidRound {
					radius = b.h / 2
				}
				if radius < 2 {
					radius = 2
				}
				fillRRect(gtx.Ops, r, radius, colBorder)
				inner := image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Max.Y-1)
				fillRRect(gtx.Ops, inner, radius-1, colSurface)
			}
			ty := b.y + padY
			for i := range b.lines {
				x := b.x + (b.w-b.lineW[i])/2
				off := op.Offset(image.Pt(x, ty)).Push(gtx.Ops)
				b.calls[i].Add(gtx.Ops)
				off.Pop()
				ty += b.lineH[i]
			}
		}
	}

	xoff := 0
	if width > diagramW {
		xoff = (width - diagramW) / 2
	}
	totalH := top + diagramH + bottom
	scale := float32(1)
	if width > 0 && diagramW > width {
		scale = float32(width) / float32(diagramW)
		xoff = 0
	}
	draw := func() {
		off := op.Offset(image.Pt(xoff, top)).Push(gtx.Ops)
		drawEdges()
		drawNodes()
		off.Pop()
	}
	if scale < 1 {
		tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Point{X: scale, Y: scale})).Push(gtx.Ops)
		draw()
		tr.Pop()
		return layout.Dimensions{Size: image.Pt(width, int(float32(totalH)*scale))}
	}
	draw()
	if width < diagramW {
		width = diagramW
	}
	return layout.Dimensions{Size: image.Pt(width, totalH)}
}

func drawMermaidEdge(gtx layout.Context, from, to *mermaidBox, vertical bool, lane int, c color.NRGBA) {
	var p clip.Path
	p.Begin(gtx.Ops)
	tipX, tipY := 0, 0
	var dirX, dirY float32
	if vertical {
		sx := from.x + from.w/2
		tx := to.x + to.w/2
		var sy, ty int
		if to.y+to.h/2 >= from.y+from.h/2 {
			sy = from.y + from.h
			ty = to.y
			dirY = 1
		} else {
			sy = from.y
			ty = to.y + to.h
			dirY = -1
		}
		midY := (sy+ty)/2 + int(dirY)*lane*gtx.Dp(unit.Dp(2))
		p.MoveTo(f32.Pt(float32(sx), float32(sy)))
		p.LineTo(f32.Pt(float32(sx), float32(midY)))
		p.LineTo(f32.Pt(float32(tx), float32(midY)))
		p.LineTo(f32.Pt(float32(tx), float32(ty)))
		tipX, tipY = tx, ty
	} else {
		sy := from.y + from.h/2
		ty := to.y + to.h/2
		var sx, tx int
		if to.x+to.w/2 >= from.x+from.w/2 {
			sx = from.x + from.w
			tx = to.x
			dirX = 1
		} else {
			sx = from.x
			tx = to.x + to.w
			dirX = -1
		}
		midX := (sx+tx)/2 + int(dirX)*lane*gtx.Dp(unit.Dp(2))
		p.MoveTo(f32.Pt(float32(sx), float32(sy)))
		p.LineTo(f32.Pt(float32(midX), float32(sy)))
		p.LineTo(f32.Pt(float32(midX), float32(ty)))
		p.LineTo(f32.Pt(float32(tx), float32(ty)))
		tipX, tipY = tx, ty
	}
	paint.FillShape(gtx.Ops, c, clip.Stroke{
		Path:  p.End(),
		Width: float32(gtx.Dp(unit.Dp(1.3))),
	}.Op())

	w := float32(gtx.Dp(unit.Dp(4.5)))
	l := float32(gtx.Dp(unit.Dp(9)))
	var head clip.Path
	head.Begin(gtx.Ops)
	tip := f32.Pt(float32(tipX), float32(tipY))
	switch {
	case vertical:
		head.MoveTo(tip)
		head.LineTo(f32.Pt(tip.X-w, tip.Y-dirY*l))
		head.LineTo(f32.Pt(tip.X+w, tip.Y-dirY*l))
	case dirX != 0:
		head.MoveTo(tip)
		head.LineTo(f32.Pt(tip.X-dirX*l, tip.Y-w))
		head.LineTo(f32.Pt(tip.X-dirX*l, tip.Y+w))
	}
	head.Close()
	paint.FillShape(gtx.Ops, c, clip.Outline{Path: head.End()}.Op())
}

func drawMermaidDiamond(gtx layout.Context, r image.Rectangle, fill, border color.NRGBA) {
	diamond := func(rr image.Rectangle, c color.NRGBA) {
		if rr.Dx() <= 0 || rr.Dy() <= 0 {
			return
		}
		var p clip.Path
		p.Begin(gtx.Ops)
		cx := (rr.Min.X + rr.Max.X) / 2
		cy := (rr.Min.Y + rr.Max.Y) / 2
		p.MoveTo(f32.Pt(float32(cx), float32(rr.Min.Y)))
		p.LineTo(f32.Pt(float32(rr.Max.X), float32(cy)))
		p.LineTo(f32.Pt(float32(cx), float32(rr.Max.Y)))
		p.LineTo(f32.Pt(float32(rr.Min.X), float32(cy)))
		p.Close()
		paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
	}
	diamond(r, border)
	diamond(image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Max.Y-1), fill)
}
