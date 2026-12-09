package qa

import (
	"fmt"
	"regexp"
	"strings"
)

const qaSystemPrompt = `你是企业知识库问答助手。只依据给定证据回答,不得使用外部知识。
每条结论后在句末标注证据编号,如 [1]、[2]。
证据不足以回答时,只回答一句:「依据不足:缺少……的内容」。
金额、日期、适用对象必须与证据原文一致。`

type evidenceItem struct {
	N       int
	Header  string // 《标题》版本N,生效区间 / Wiki 页面
	Content string
}

func buildQAUser(businessDate, question string, items []evidenceItem) string {
	var sb strings.Builder
	sb.WriteString("业务日期:" + businessDate + "\n问题:" + question + "\n证据:\n")
	for _, it := range items {
		sb.WriteString(fmt.Sprintf("[%d](%s)%s\n", it.N, it.Header, it.Content))
	}
	return sb.String()
}

var citeRe = regexp.MustCompile(`\[(\d{1,2})\]`)

// parseCited 提取答案中标注的证据编号(去重、升序保持出现顺序)。
func parseCited(answer string, maxN int) []int {
	seen := map[int]bool{}
	var out []int
	for _, m := range citeRe.FindAllStringSubmatch(answer, -1) {
		var n int
		fmt.Sscanf(m[1], "%d", &n)
		if n >= 1 && n <= maxN && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}
