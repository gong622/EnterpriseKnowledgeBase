package parser

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParsePlainText(t *testing.T) {
	dir := t.TempDir()
	p := writeTemp(t, dir, "a.md", []byte("# 标题\n\n这是正文内容。"))
	doc, err := ParseFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if doc.FileType != "md" || doc.PageCount != 1 {
		t.Fatalf("unexpected meta: %+v", doc)
	}
	if !strings.Contains(doc.Pages[0].Text, "正文内容") {
		t.Fatalf("text lost: %q", doc.Pages[0].Text)
	}
}

func TestParseEmptyFile(t *testing.T) {
	dir := t.TempDir()
	p := writeTemp(t, dir, "b.txt", []byte("   \n"))
	if _, err := ParseFile(p); err == nil {
		t.Fatal("expected error for empty file")
	}
}

func TestParseUnsupported(t *testing.T) {
	dir := t.TempDir()
	p := writeTemp(t, dir, "c.exe", []byte("binary"))
	if _, err := ParseFile(p); err == nil {
		t.Fatal("expected error for unsupported ext")
	}
}

// 构造一个最小 docx（zip 包含 word/document.xml）
func makeDocx(t *testing.T) []byte {
	docXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>知识库说明文档</w:t></w:r></w:p>
    <w:p><w:r><w:t>第一段：</w:t><w:tab/><w:t>包含制表符的文本</w:t></w:r></w:p>
    <w:p><w:r><w:t>第二段：</w:t><w:br/><w:t>换行后内容</w:t></w:r></w:p>
  </w:body>
</w:document>`

	var buf strings.Builder
	zw := zip.NewWriter(&stringWriter{&buf})
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(docXML)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return []byte(buf.String())
}

type stringWriter struct{ b *strings.Builder }

func (s *stringWriter) Write(p []byte) (int, error) { return s.b.Write(p) }

func TestParseDocx(t *testing.T) {
	dir := t.TempDir()
	p := writeTemp(t, dir, "d.docx", makeDocx(t))
	doc, err := ParseFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if doc.FileType != "docx" || doc.PageCount != 1 {
		t.Fatalf("unexpected meta: %+v", doc)
	}
	text := doc.Pages[0].Text
	for _, want := range []string{"知识库说明文档", "第一段：\t包含制表符的文本", "第二段：\n换行后内容"} {
		if !strings.Contains(text, want) {
			t.Fatalf("docx text missing %q, got: %q", want, text)
		}
	}
	// 段落间应有换行分隔
	if !strings.Contains(text, "知识库说明文档\n第一段") {
		t.Fatalf("paragraphs not separated: %q", text)
	}
}
