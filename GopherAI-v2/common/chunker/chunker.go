package chunker

import (
	"strings"
	"unicode/utf8"
)

// Strategy 切片策略
type Strategy string

const (
	// StrategyFixed 固定窗口 + 重叠滑动
	StrategyFixed Strategy = "fixed"
	// StrategyHeading 按 Markdown 标题/段落切分，超长段落二次切分
	StrategyHeading Strategy = "heading"
)

// Options 切片参数（来自 config.RagPipelineConfig）
type Options struct {
	Strategy     Strategy
	ChunkSize    int // 目标切片近似字符数
	Overlap      int // 相邻切片重叠字符数
	MaxChunkSize int // heading 策略下超长段落的二次切分阈值
}

// Chunk 切片结果（不含向量与库级元数据）
type Chunk struct {
	Content    string
	ChunkIndex int
	PageNo     int
}

// Page 解析器的页单元（与 parser.Page 字段一致，避免包间耦合）
type Page struct {
	PageNo int
	Text   string
}

// ChunkPages 对解析出的页面执行切片
// 页面语义：PDF 按物理页切，保证 Chunk 可溯源到页码；
// txt/md/docx 整篇为 1 个逻辑页，heading 策略按标题层级切
func ChunkPages(pages []Page, opt Options) []Chunk {
	switch opt.Strategy {
	case StrategyHeading:
		return chunkByHeading(pages, opt)
	default:
		return chunkByFixedWindow(pages, opt)
	}
}

// chunkByFixedWindow 逐页滑动窗口，保证每个 chunk 只属于一页（引用溯源页码准确）
func chunkByFixedWindow(pages []Page, opt Options) []Chunk {
	size := normalizeSize(opt.ChunkSize, 512)
	overlap := normalizeOverlap(opt.Overlap, size)

	var result []Chunk
	idx := 0
	for _, page := range pages {
		runes := []rune(strings.TrimSpace(page.Text))
		if len(runes) == 0 {
			continue
		}
		if len(runes) <= size {
			result = append(result, Chunk{Content: string(runes), ChunkIndex: idx, PageNo: page.PageNo})
			idx++
			continue
		}
		step := size - overlap
		if step <= 0 {
			step = size
		}
		for start := 0; start < len(runes); start += step {
			end := start + size
			if end > len(runes) {
				end = len(runes)
			}
			result = append(result, Chunk{Content: string(runes[start:end]), ChunkIndex: idx, PageNo: page.PageNo})
			idx++
			if end >= len(runes) {
				break
			}
		}
	}
	return result
}

// chunkByHeading 面向结构化文本（markdown 标题 / 空行段落）：
// 1) 按标题或空行切成小节；2) 小节合并到接近 ChunkSize；
// 3) 超过 MaxChunkSize 的小节按固定窗口二次切分
func chunkByHeading(pages []Page, opt Options) []Chunk {
	size := normalizeSize(opt.ChunkSize, 512)
	maxSize := opt.MaxChunkSize
	if maxSize <= 0 || maxSize < size {
		maxSize = size * 2
	}

	var sections []struct {
		text   string
		pageNo int
	}
	for _, page := range pages {
		sections = append(sections, splitSections(page)...)
	}
	if len(sections) == 0 {
		return nil
	}

	// 合并相邻小节（不跨页）直到接近目标大小
	var merged []struct {
		text   string
		pageNo int
	}
	buf := ""
	bufPage := sections[0].pageNo
	flush := func() {
		if strings.TrimSpace(buf) != "" {
			merged = append(merged, struct {
				text   string
				pageNo int
			}{buf, bufPage})
		}
		buf = ""
	}
	for _, sec := range sections {
		if sec.pageNo != bufPage && buf != "" {
			flush()
			bufPage = sec.pageNo
		}
		if buf != "" && utf8.RuneCountInString(buf)+utf8.RuneCountInString(sec.text) > size {
			flush()
			bufPage = sec.pageNo
		}
		if buf == "" {
			bufPage = sec.pageNo
		}
		buf = strings.TrimSpace(buf + "\n\n" + sec.text)
		if utf8.RuneCountInString(buf) >= maxSize {
			flush()
		}
	}
	flush()

	// 二次切分超长块
	var result []Chunk
	idx := 0
	windowOpt := Options{Strategy: StrategyFixed, ChunkSize: size, Overlap: normalizeOverlap(opt.Overlap, size)}
	for _, m := range merged {
		runes := []rune(m.text)
		if len(runes) > maxSize {
			for _, c := range chunkByFixedWindow([]Page{{PageNo: m.pageNo, Text: m.text}}, windowOpt) {
				result = append(result, Chunk{Content: c.Content, ChunkIndex: idx, PageNo: c.PageNo})
				idx++
			}
		} else {
			result = append(result, Chunk{Content: m.text, ChunkIndex: idx, PageNo: m.pageNo})
			idx++
		}
	}
	return result
}

// splitSections 单页内按标题/空行切小节
func splitSections(page Page) []struct {
	text   string
	pageNo int
} {
	type section = struct {
		text   string
		pageNo int
	}
	var sections []section
	lines := strings.Split(page.Text, "\n")
	var cur []string
	flushSection := func() {
		text := strings.TrimSpace(strings.Join(cur, "\n"))
		if text != "" {
			sections = append(sections, section{text: text, pageNo: page.PageNo})
		}
		cur = nil
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		isHeading := isHeadingLine(trimmed)
		isBoundary := trimmed == "" || isHeading
		if isBoundary && len(cur) > 0 {
			flushSection()
		}
		if isHeading {
			cur = []string{trimmed}
		} else if trimmed != "" {
			cur = append(cur, trimmed)
		}
	}
	flushSection()
	return sections
}

func isHeadingLine(line string) bool {
	if line == "" {
		return false
	}
	if strings.HasPrefix(line, "#") {
		return true
	}
	// docx/pdf 转出的纯文本没有 # 前缀，尝试识别「编号. 标题」或「第X章」等常见标题模式
	return false
}

func normalizeSize(v int, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func normalizeOverlap(v int, size int) int {
	if v < 0 {
		return 0
	}
	if v >= size {
		return size / 8
	}
	return v
}
