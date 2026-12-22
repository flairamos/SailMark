package main

import (
	"strings"
	"testing"
)

func TestParseMermaidFlowchart(t *testing.T) {
	src := `flowchart TD
    A[OpenCode 计费体系] --> B[方式一：完全免费<br>自带订阅]
    A --> C[方式二：订阅制]
    C1 & C2 & C3 --> E[核心规则]
    E --> F{判断}`
	g := parseMermaid(src)
	if g == nil {
		t.Fatal("parseMermaid returned nil")
	}
	if g.Direction != "TD" {
		t.Fatalf("direction = %q", g.Direction)
	}
	if len(g.Nodes) != 8 {
		t.Fatalf("nodes = %d, want 8", len(g.Nodes))
	}
	if len(g.Edges) != 6 {
		t.Fatalf("edges = %d, want 6", len(g.Edges))
	}
	var b *mermaidNode
	for _, n := range g.Nodes {
		if n.ID == "B" {
			b = n
		}
	}
	if b == nil || b.Label != "方式一：完全免费\n自带订阅" {
		t.Fatalf("B label = %q", b.Label)
	}
	if f := nodeByID(g, "F"); f == nil || f.Shape != mermaidDiamond {
		t.Fatalf("F shape = %v", f)
	}
}

func TestParseMermaidBillingGuide(t *testing.T) {
	// The diagram from the documentation that prompted the renderer.
	src := `flowchart TD
    A[OpenCode 计费体系] --> B[方式一：完全免费<br>自带订阅]
    A --> C[方式二：订阅制<br>OpenCode Go]
    A --> D[方式三：按量付费<br>Console 充值]

    B --> B1[免费模型<br>无需账号]
    B --> B2[ChatGPT Plus/Pro<br>登录使用]
    B --> B3[GitHub Copilot<br>登录使用]

    C --> C1[Go $10/月]
    C --> C2[Go Plus $40/月]
    C --> C3[Go Teams $20/人/月<br>最少2人]

    D --> D1[预充值余额]
    D --> D2[按请求扣费]
    D --> D3[自动续费可选]

    C1 & C2 & C3 --> E[💳 核心计量规则<br>滚动窗口额度]
    D1 & D2 --> F[💳 计量规则<br>Token 按量计费]

    E --> E1[⏱️ 5小时滚动窗口<br>约月度额度20%]
    E --> E2[📅 每周窗口<br>约月度额度50%]
    E --> E3[🌙 月度总额度]

    E1 & E2 & E3 --> G[额度用尽后<br>→ 切换免费模型 或 按量付费]`
	g := parseMermaid(src)
	if g == nil {
		t.Fatal("parseMermaid returned nil")
	}
	if len(g.Nodes) != 19 {
		t.Fatalf("nodes = %d, want 19", len(g.Nodes))
	}
	if len(g.Edges) != 23 {
		t.Fatalf("edges = %d, want 23", len(g.Edges))
	}
	if !strings.Contains(nodeByID(g, "G").Label, "\n") {
		t.Fatalf("G label should keep its line break: %q", nodeByID(g, "G").Label)
	}
}

func TestParseMermaidQuotedAndSemicolons(t *testing.T) {
	g := parseMermaid(`graph LR
    A["带 ] 括号"] --> B(圆角); B --> C{菱形}`)
	if g == nil {
		t.Fatal("nil")
	}
	if g.Direction != "LR" {
		t.Fatalf("direction = %q", g.Direction)
	}
	if n := nodeByID(g, "A"); n == nil || n.Label != "带 ] 括号" {
		t.Fatalf("A label = %v", n)
	}
	if n := nodeByID(g, "B"); n == nil || n.Shape != mermaidRound {
		t.Fatalf("B shape = %v", n)
	}
	if len(g.Edges) != 2 {
		t.Fatalf("edges = %d", len(g.Edges))
	}
}

func TestParseMermaidRejectsNonFlowchart(t *testing.T) {
	if g := parseMermaid("just some text, not a diagram"); g != nil {
		t.Fatalf("expected nil, got %d nodes", len(g.Nodes))
	}
}

func nodeByID(g *mermaidGraph, id string) *mermaidNode {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}
