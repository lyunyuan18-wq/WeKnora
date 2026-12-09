// Package chunker 按 Markdown 标题分节、段落聚合切片,记录全文 Unicode 字符偏移锚点。
package chunker

import (
	"strings"
	"unicode/utf8"
)

const (
	targetSize = 500 // 目标片长(字符)
	maxSize    = 800 // 片长上限
)

type Chunk struct {
	Seq         int
	HeadingPath string
	Content     string
	CharStart   int // 全文 rune 偏移,含
	CharEnd     int // 不含
}

type heading struct {
	level int
	title string
}

// ChunkText 切片主入口。标题行本身不进入正文,但会作为 heading_path 上下文。
func ChunkText(text string) []Chunk {
	runes := []rune(text)
	var chunks []Chunk
	var hs []heading
	var buf strings.Builder
	bufStart := -1 // buf 第一个字符在全文中的 rune 偏移
	seq := 0

	flush := func(end int) {
		content := strings.TrimSpace(buf.String())
		if content != "" {
			seq++
			chunks = append(chunks, Chunk{
				Seq:         seq,
				HeadingPath: pathOf(hs),
				Content:     content,
				CharStart:   bufStart,
				CharEnd:     end,
			})
		}
		buf.Reset()
		bufStart = -1
	}

	// 逐行扫描,维护 rune 偏移
	offset := 0
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		lineRunes := utf8.RuneCountInString(line)
		lineStart := offset
		offset += lineRunes + 1 // +\n

		trimmed := strings.TrimSpace(line)
		if level, title, ok := parseHeading(trimmed); ok {
			flush(lineStart)
			hs = setHeading(hs, level, title)
			continue
		}
		if trimmed == "" {
			flush(lineStart)
			continue
		}
		// 聚合段落行
		if bufStart < 0 {
			bufStart = lineStart + (lineRunes - utf8.RuneCountInString(strings.TrimLeft(line, " \t")))
		}
		if buf.Len() > 0 {
			buf.WriteString("\n")
		}
		buf.WriteString(trimmed)
		if utf8.RuneCountInString(buf.String()) >= targetSize {
			flush(offset)
		}
	}
	flush(len(runes))

	// 超长片硬切(单段落超过 maxSize)
	return splitOversize(chunks)
}

func splitOversize(in []Chunk) []Chunk {
	var out []Chunk
	seq := 0
	for _, c := range in {
		runes := []rune(c.Content)
		if len(runes) <= maxSize {
			seq++
			c.Seq = seq
			out = append(out, c)
			continue
		}
		for start := 0; start < len(runes); {
			end := start + maxSize
			if end > len(runes) {
				end = len(runes)
			} else {
				// 尽量在句号等边界断开
				for i := end - 1; i > start+maxSize/2; i-- {
					if runes[i] == '。' || runes[i] == '；' || runes[i] == '!' || runes[i] == '?' || runes[i] == '\n' {
						end = i + 1
						break
					}
				}
			}
			seq++
			out = append(out, Chunk{
				Seq:         seq,
				HeadingPath: c.HeadingPath,
				Content:     string(runes[start:end]),
				CharStart:   c.CharStart + start,
				CharEnd:     c.CharStart + end,
			})
			start = end
		}
	}
	return out
}

func parseHeading(line string) (int, string, bool) {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level < 1 || level > 4 || level >= len(line) || line[level] != ' ' {
		return 0, "", false
	}
	return level, strings.TrimSpace(line[level:]), true
}

func setHeading(hs []heading, level int, title string) []heading {
	for len(hs) > 0 && hs[len(hs)-1].level >= level {
		hs = hs[:len(hs)-1]
	}
	return append(hs, heading{level, title})
}

func pathOf(hs []heading) string {
	parts := make([]string, len(hs))
	for i, h := range hs {
		parts[i] = h.title
	}
	return strings.Join(parts, " > ")
}
