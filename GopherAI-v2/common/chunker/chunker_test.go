package chunker

import (
	"strings"
	"testing"
)

func makePages(text string, pageN int) []Page {
	return []Page{{PageNo: pageN, Text: text}}
}

func TestFixedWindowShortText(t *testing.T) {
	opt := Options{Strategy: StrategyFixed, ChunkSize: 512, Overlap: 64, MaxChunkSize: 1024}
	chunks := ChunkPages(makePages("短文本，不足一个窗口。", 3), opt)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	if chunks[0].PageNo != 3 {
		t.Fatalf("expected page 3, got %d", chunks[0].PageNo)
	}
	if chunks[0].ChunkIndex != 0 {
		t.Fatalf("expected index 0, got %d", chunks[0].ChunkIndex)
	}
}

func TestFixedWindowOverlap(t *testing.T) {
	// 构造 1200 个汉字，chunkSize=200 overlap=50：应产生多个切片且相邻切片有重叠
	text := strings.Repeat("汉", 1200)
	opt := Options{Strategy: StrategyFixed, ChunkSize: 200, Overlap: 50, MaxChunkSize: 1024}
	chunks := ChunkPages(makePages(text, 1), opt)
	if len(chunks) < 6 {
		t.Fatalf("expected >=6 chunks for 1200 chars with size 200, got %d", len(chunks))
	}
	// 相邻切片按 50 字重叠滑动（最后一段可能不足 50，跳过）
	for i := 0; i+1 < len(chunks); i++ {
		first := []rune(chunks[i].Content)
		second := []rune(chunks[i+1].Content)
		if len(second) < 50 {
			continue
		}
		if string(first[len(first)-50:]) != string(second[:50]) {
			t.Fatalf("chunks %d/%d have no overlap", i, i+1)
		}
	}
	for _, c := range chunks {
		if len([]rune(c.Content)) > 200 {
			t.Fatalf("chunk exceeds size: %d", len([]rune(c.Content)))
		}
	}
}

func TestHeadingSplitPreservesContent(t *testing.T) {
	// 标题+段落结构，内容全部保留
	text := strings.Repeat("标题甲\n甲正文第一段。\n\n甲正文第二段。\n\n标题乙\n乙正文。\n\n标题丙\n丙正文。", 3)
	runes := []rune(text)
	// 原文中空行被当作分隔符丢弃，统计非空白字符数作为期望值
	expectTotal := 0
	for _, r := range runes {
		if r != '\n' {
			expectTotal++
		}
	}
	opt := Options{Strategy: StrategyHeading, ChunkSize: 100, Overlap: 20, MaxChunkSize: 300}
	chunks := ChunkPages(makePages(text, 1), opt)
	total := 0
	for _, c := range chunks {
		if c.Content == "" {
			t.Fatal("empty chunk content")
		}
		total += len([]rune(c.Content))
	}
	if total < expectTotal {
		t.Fatalf("content lost: total %d chars, expect >= %d", total, expectTotal)
	}
}

func TestHeadingSplitLongSection(t *testing.T) {
	// 单个超长段落（800 字）应触发 MaxChunkSize=300 的二次切分
	text := "第一章 概述\n" + strings.Repeat("超", 800)
	opt := Options{Strategy: StrategyHeading, ChunkSize: 100, Overlap: 20, MaxChunkSize: 300}
	chunks := ChunkPages(makePages(text, 1), opt)
	if len(chunks) < 2 {
		t.Fatalf("expected secondary split into >=2 chunks, got %d", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		total += len([]rune(c.Content))
	}
	// 每段带 20 字重叠，总保留应接近 800（>= 780）
	if total < 780 {
		t.Fatalf("content lost on secondary split: total %d, expect >= 780", total)
	}
}

func TestMultiPageFixed(t *testing.T) {
	// 两个页面，chunk 不应跨页
	opt := Options{Strategy: StrategyFixed, ChunkSize: 10, Overlap: 0, MaxChunkSize: 1024}
	pages := []Page{
		{PageNo: 1, Text: strings.Repeat("A", 25)},
		{PageNo: 2, Text: strings.Repeat("B", 25)},
	}
	chunks := ChunkPages(pages, opt)
	for _, c := range chunks {
		if c.PageNo == 1 && strings.Contains(c.Content, "B") {
			t.Fatal("chunk crosses page boundary")
		}
		if c.PageNo == 2 && strings.Contains(c.Content, "A") {
			t.Fatal("chunk crosses page boundary")
		}
	}
}
