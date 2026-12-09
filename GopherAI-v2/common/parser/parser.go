package parser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	pdfLib "github.com/ledongthuc/pdf"
)

// Page 解析出的单个"页"：PDF 按物理页，txt/md/docx 按逻辑页（整篇为 1 页）
type Page struct {
	PageNo int
	Text   string
}

// ParsedDoc 文档解析结果
type ParsedDoc struct {
	Pages     []Page
	PageCount int
	FileType  string // txt / md / pdf / docx
}

// SupportedExts 解析器支持的文件扩展名
var SupportedExts = map[string]bool{
	".txt":  true,
	".md":   true,
	".pdf":  true,
	".docx": true,
}

// ParseFile 按扩展名分发解析器
func ParseFile(filePath string) (*ParsedDoc, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".txt", ".md":
		return parsePlainText(filePath, ext)
	case ".pdf":
		return parsePDF(filePath)
	case ".docx":
		return parseDocx(filePath)
	default:
		return nil, fmt.Errorf("unsupported file type: %s", ext)
	}
}

func parsePlainText(filePath string, ext string) (*ParsedDoc, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil, fmt.Errorf("file is empty: %s", filePath)
	}
	return &ParsedDoc{
		Pages: []Page{{PageNo: 1, Text: text}},
		PageCount: 1,
		FileType: strings.TrimPrefix(ext, "."),
	}, nil
}

// parsePDF 使用 ledongthuc/pdf 逐页提取文本（仅支持文本型 PDF，扫描件需 OCR 不在范围）
func parsePDF(filePath string) (*ParsedDoc, error) {
	f, r, err := pdfLib.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open pdf: %w", err)
	}
	defer f.Close()

	total := r.NumPage()
	doc := &ParsedDoc{FileType: "pdf"}
	for i := 1; i <= total; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			doc.Pages = append(doc.Pages, Page{PageNo: i, Text: ""})
			continue
		}
		text, pageErr := extractPDFPageText(p)
		if pageErr != nil {
			// 单页提取失败不阻断整篇解析，标记为空页
			text = ""
		}
		doc.Pages = append(doc.Pages, Page{PageNo: i, Text: strings.TrimSpace(text)})
	}
	doc.PageCount = total
	if doc.empty() {
		return nil, fmt.Errorf("pdf contains no extractable text (may be a scanned document): %s", filePath)
	}
	return doc, nil
}

func extractPDFPageText(p pdfLib.Page) (string, error) {
	content := p.Content()
	var sb strings.Builder
	lastY := -1.0
	for _, t := range content.Text {
		// 基线 Y 变化视为换行，尽量保留段落结构
		if lastY >= 0 && t.Y != lastY {
			sb.WriteByte('\n')
		}
		sb.WriteString(t.S)
		lastY = t.Y
	}
	return sb.String(), nil
}

// parseDocx 使用标准库 zip + xml 流式解析 word/document.xml，
// 提取 <w:t> 文本、按 <w:p> 段落换行，零第三方依赖
func parseDocx(filePath string) (*ParsedDoc, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open docx: %w", err)
	}
	defer zr.Close()

	var docXML *zip.File
	for _, zf := range zr.File {
		if zf.Name == "word/document.xml" {
			docXML = zf
			break
		}
	}
	if docXML == nil {
		return nil, fmt.Errorf("invalid docx: word/document.xml not found")
	}

	rc, err := docXML.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open document.xml: %w", err)
	}
	defer rc.Close()

	text, err := extractDocxBodyText(rc)
	if err != nil {
		return nil, fmt.Errorf("failed to parse document.xml: %w", err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("docx contains no extractable text: %s", filePath)
	}

	return &ParsedDoc{
		Pages:     []Page{{PageNo: 1, Text: text}},
		PageCount: 1,
		FileType:  "docx",
	}, nil
}

// extractDocxBodyText 流式扫描 XML，遇到 <w:p> 结束输出一行段落文本
func extractDocxBodyText(r io.Reader) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(mustReadAll(r)))
	var sb strings.Builder
	inPara := false
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p": // <w:p> 段落开始
				inPara = true
			case "br", "cr": // <w:br/> 换行
				sb.WriteByte('\n')
			case "tab": // <w:tab/> 制表
				sb.WriteByte('\t')
			case "t": // <w:t> 文本节点
				var text string
				if err := decoder.DecodeElement(&text, &t); err == nil {
					sb.WriteString(text)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "p" && inPara {
				sb.WriteByte('\n')
				inPara = false
			}
		}
	}
	return sb.String(), nil
}

func mustReadAll(r io.Reader) []byte {
	data, _ := io.ReadAll(r)
	return data
}

func (d *ParsedDoc) empty() bool {
	for _, p := range d.Pages {
		if p.Text != "" {
			return false
		}
	}
	return true
}
