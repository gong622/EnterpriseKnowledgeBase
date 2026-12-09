package rag

import (
	"strings"
	"testing"

	"GopherAI/common/pgvector"
)

func TestFuseRRF(t *testing.T) {
	p := &Pipeline{rrfK: 60}
	vectorResults := []pgvector.RetrievalResult{
		{ID: 1, DocID: "d1", KBID: "k1", ChunkIndex: 0, Content: "共享内容A", Score: 0.9},
		{ID: 2, DocID: "d1", KBID: "k1", ChunkIndex: 1, Content: "仅向量B", Score: 0.7},
	}
	keywordResults := []KeywordHit{
		{ChunkRowID: 1, DocID: "d1", KBID: "k1", ChunkIndex: 0, Content: "共享内容A", Score: 5.2},
		{ChunkRowID: 3, DocID: "d2", KBID: "k1", ChunkIndex: 2, Content: "仅关键词C", Score: 3.1},
	}
	fused := p.fuseRRF(vectorResults, keywordResults)
	if len(fused) != 3 {
		t.Fatalf("expected 3 fused hits, got %d", len(fused))
	}
	// 融合命中的 RRF 分应高于单路命中
	if fused[0].ChunkRowID != 1 || fused[0].Source != "fused" {
		t.Fatalf("fused hit should rank first, got %+v", fused[0])
	}
	// 排序检查：RRF 分单调递减
	for i := 1; i < len(fused); i++ {
		if fused[i].RRFScore > fused[i-1].RRFScore {
			t.Fatalf("rrf scores not descending at %d", i)
		}
	}
	// 每路 rank 正确
	if fused[0].VectorRank != 1 || fused[0].KeywordRank != 1 {
		t.Fatalf("ranks wrong: %+v", fused[0])
	}
}

func TestBuildCitedPrompt(t *testing.T) {
	citations := []Citation{
		{Index: 1, DocID: "d1", FileName: "员工手册.pdf", PageNo: 3, Content: "报销流程：提交-审核-打款。"},
		{Index: 2, DocID: "d2", FileName: "", PageNo: 1, Content: "考勤说明。"},
	}
	prompt := BuildCitedPrompt("报销怎么走？", citations)
	for _, want := range []string{"[1]", "[2]", "员工手册.pdf 第3页", "报销流程", "报销怎么走"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
	// 无引用时直接返回原问题
	if BuildCitedPrompt("hi", nil) != "hi" {
		t.Fatal("empty citations should return raw query")
	}
}

func TestApplyRerankDisabled(t *testing.T) {
	// reranker=nil（关闭/降级）时应原样返回
	p := &Pipeline{}
	fused := []fusedHit{{KeywordHit: KeywordHit{ChunkRowID: 1, Content: "a"}}, {KeywordHit: KeywordHit{ChunkRowID: 2, Content: "b"}}}
	out := p.applyRerank(t.Context(), "q", fused)
	if len(out) != 2 || out[0].ChunkRowID != 1 {
		t.Fatalf("expected unchanged order, got %+v", out)
	}
}
