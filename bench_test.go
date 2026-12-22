package main

import (
	"strings"
	"testing"
	"unicode"
)

// The benchmarks below cover the places that used to grow with the size of
// the document: the inline parsing of a paragraph, the tokens of a text
// block, the word count and the search.

func benchSource() string {
	var sb strings.Builder
	for i := 0; i < 400; i++ {
		sb.WriteString("## Section ")
		sb.WriteString(string(rune('A' + i%26)))
		sb.WriteString("\n\nSome paragraph text with **bold**, *italic*, `code`, ")
		sb.WriteString("a [link](https://example.com) and 一些中文内容混在中间。\n\n")
		sb.WriteString("- item one\n- item two\n  - nested\n\n")
		sb.WriteString("```go\nfmt.Println(\"hello\")\n```\n\n")
	}
	return sb.String()
}

func BenchmarkParseDocument(b *testing.B) {
	src := benchSource()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		doc := parseDocument(src)
		_ = doc
	}
}

func BenchmarkParseParagraph(b *testing.B) {
	raw := "Some paragraph text with **bold**, *italic*, `code`, a [link](x) and 中文内容混在中间。"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _, _, _, _ = parseParagraph(raw)
	}
}

func BenchmarkBuildTokens(b *testing.B) {
	plain, segs := parseInlineSegs("Some paragraph text with **bold**, *italic*, `code`, a [link](x) and 中文内容混在中间。")
	matches := []renderMatch{{start: 10, end: 20}}
	a := &App{}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = a.buildTokens(plain, segs, matches)
	}
}

func BenchmarkWordCount(b *testing.B) {
	doc := parseDocument(benchSource())
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = doc.WordCount()
	}
}

// The search of one block. The lower cased text is kept in a buffer that is
// reused for the next block.
func BenchmarkFindBlock(b *testing.B) {
	plain := "Some paragraph text with **bold**, *italic*, `code`, a [link](x) and 中文内容混在中间。"
	qr := []rune("text")
	scratch := []rune(nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		lower := scratch[:0]
		for _, r := range plain {
			lower = append(lower, unicode.ToLower(r))
		}
		for j := 0; j+len(qr) <= len(lower); {
			match := true
			for k := range qr {
				if lower[j+k] != qr[k] {
					match = false
					break
				}
			}
			if match {
				j += len(qr)
			} else {
				j++
			}
		}
		scratch = lower
	}
}

// The highlight lookup of a character. The matches of a block are sorted, so
// a cursor finds the match of a character without walking the whole list.
func BenchmarkMatchLookup(b *testing.B) {
	matches := make([]renderMatch, 0, 200)
	for i := 0; i < 200; i++ {
		matches = append(matches, renderMatch{start: i * 50, end: i*50 + 10})
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		mi := 0
		for off := 0; off < 10000; off++ {
			for mi < len(matches) && matches[mi].end <= off {
				mi++
			}
			_ = mi
		}
	}
}
