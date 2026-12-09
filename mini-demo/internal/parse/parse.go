// Package parse 解析原件为纯文本。demo 支持 md/markdown/txt(原生 UTF-8)。
package parse

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var ErrUnsupported = fmt.Errorf("不支持的格式(demo 仅支持 md/markdown/txt)")

func Parse(fileName string, data []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	switch ext {
	case ".md", ".markdown", ".txt":
	default:
		return "", ErrUnsupported
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("文件不是有效的 UTF-8 文本")
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return text, nil
}
