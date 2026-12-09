// Package tokenize 封装 jiebago(纯 Go jieba)搜索模式分词,替代正式方案的 GoJieba(CGO)。
// 词典 dict.txt 内嵌进二进制,启动时释放到临时目录加载。
package tokenize

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/wangbin/jiebago"
)

//go:embed dict.txt
var dictData []byte

var (
	seg  jiebago.Segmenter
	once sync.Once
	mu   sync.Mutex
	err0 error
)

func initSeg() {
	path := filepath.Join(os.TempDir(), "minidemo_jieba_dict.txt")
	if _, err := os.Stat(path); err != nil {
		if err := os.WriteFile(path, dictData, 0o644); err != nil {
			err0 = err
			return
		}
	}
	err0 = seg.LoadDictionary(path)
}

// cut 执行分词并收集结果(v0.3.2 API 返回 channel)。
func cut(text string) []string {
	once.Do(initSeg)
	if err0 != nil {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	var words []string
	for w := range seg.CutForSearch(text, true) {
		words = append(words, w)
	}
	return words
}

func normalize(w string) (string, bool) {
	w = strings.TrimSpace(strings.ToLower(w))
	if utf8.RuneCountInString(w) < 2 {
		return "", false
	}
	return w, true
}

// Terms 分词并归一化:小写、去首尾空白、过滤不足两个字符的词、去重(保持顺序)。
func Terms(text string) ([]string, error) {
	once.Do(initSeg)
	if err0 != nil {
		return nil, err0
	}
	seen := map[string]bool{}
	var out []string
	for _, w := range cut(text) {
		w, ok := normalize(w)
		if !ok || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out, nil
}

// Freq 返回词项→词频(tf),同样做归一化;供 BM25 文档侧权重使用。
func Freq(text string) (map[string]int, error) {
	once.Do(initSeg)
	if err0 != nil {
		return nil, err0
	}
	out := map[string]int{}
	for _, w := range cut(text) {
		if w, ok := normalize(w); ok {
			out[w]++
		}
	}
	return out, nil
}
