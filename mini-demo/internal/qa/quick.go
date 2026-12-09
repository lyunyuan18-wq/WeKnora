// Package qa 快速问答与维基问答(方案 §5.2 的 demo 版:双路召回+wRRF+重排回退+引用校验)。
package qa

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"minidemo/internal/acl"
	"minidemo/internal/config"
	"minidemo/internal/embed"
	"minidemo/internal/index"
	"minidemo/internal/llm"
	"minidemo/internal/store"
	"minidemo/internal/tokenize"
	"minidemo/internal/wiki"
)

type Services struct {
	DB         *store.DB
	Idx        *index.Client
	Emb        *embed.Client
	Chat       *llm.ChatClient
	Rerank     *llm.RerankClient // 可为 nil(未配置)
	Cfg        *config.Config
	WikiReader *wiki.Reader
}

type Citation struct {
	N          int    `json:"n"`
	Type       string `json:"type"` // chunk / wiki
	AssetID    string `json:"asset_id,omitempty"`
	AssetTitle string `json:"asset_title,omitempty"`
	VersionID  string `json:"version_id,omitempty"`
	VersionNo  int    `json:"version_no,omitempty"`
	ChunkID    string `json:"chunk_id,omitempty"`
	HeadingPath string `json:"heading_path,omitempty"`
	PageNo     *int   `json:"page_no,omitempty"`
	CharStart  int    `json:"char_start,omitempty"`
	CharEnd    int    `json:"char_end,omitempty"`
	Snippet    string `json:"snippet,omitempty"`
	Effective  string `json:"effective,omitempty"`
	// wiki 引用
	PageID     string            `json:"page_id,omitempty"`
	RevisionID string            `json:"revision_id,omitempty"`
	RevNo      int               `json:"rev_no,omitempty"`
	Title      string            `json:"title,omitempty"`
	Sources    []wiki.SourceInfo `json:"sources,omitempty"`
}

type Result struct {
	RequestID string         `json:"request_id"`
	AnswerMD  string         `json:"answer_md"`
	Citations []Citation     `json:"citations"`
	Meta      map[string]any `json:"meta"`
}

const zeroHitAnswer = "未找到可用依据"

func today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
}

func effectiveText(v *store.Version) string {
	from := ""
	if v.EffFrom != nil {
		from = v.EffFrom.Format("2006-01-02")
	}
	to := "至今"
	if v.EffTo != nil {
		to = v.EffTo.AddDate(0, 0, -1).Format("2006-01-02")
	}
	return from + " ~ " + to
}

// AskQuick 快速问答主流程。
func (s *Services) AskQuick(ctx context.Context, user *store.User, question string,
	businessDate *time.Time, docIDs []string) (*Result, error) {

	start := time.Now()
	date := today()
	if businessDate != nil {
		date = *businessDate
	}
	requestID := uuid.NewString()
	meta := map[string]any{"mode": "quick", "business_date": date.Format("2006-01-02")}

	finish := func(res *Result, result string) (*Result, error) {
		meta["elapsed_ms"] = time.Since(start).Milliseconds()
		res.Meta = meta
		s.DB.InsertQALog(ctx, res.RequestID, user.ID, "quick", question, &date, result, meta)
		return res, nil
	}
	zeroHit := func(reason string) (*Result, error) {
		meta["zero_hit"] = true
		meta["reason"] = reason
		return finish(&Result{RequestID: requestID, AnswerMD: zeroHitAnswer, Citations: []Citation{}}, "zero_hit")
	}

	// 1. 可读资产 → 按业务日期选版
	assets, err := s.DB.ListAssets(ctx)
	if err != nil {
		return nil, err
	}
	docFilter := map[string]bool{}
	for _, id := range docIDs {
		docFilter[id] = true
	}
	var allowed []string
	for i := range assets {
		a := &assets[i]
		if !acl.CanRead(user, a) {
			continue
		}
		if len(docFilter) > 0 && !docFilter[a.ID] {
			continue
		}
		pv, err := s.DB.PickVersion(ctx, a.ID, date)
		if err != nil {
			return nil, err
		}
		if pv != nil {
			allowed = append(allowed, pv.ID)
		}
	}
	if len(allowed) == 0 {
		return zeroHit("无可用来源版本")
	}

	// 2. 双路召回(同一权限过滤下推)
	var densePts, sparsePts []index.ScoredPoint
	var denseErr, sparseErr error

	if vecs, err := s.Emb.Embed(ctx, []string{question}); err != nil {
		denseErr = err
	} else {
		densePts, denseErr = s.Idx.QueryDense(ctx, allowed, vecs[0], s.Cfg.RecallLimit)
	}

	terms, err := tokenize.Terms(question)
	if err != nil {
		sparseErr = err
	} else if len(terms) > 0 {
		stats, err := s.DB.TermStats(ctx, terms)
		if err != nil {
			sparseErr = err
		} else {
			n, _ := s.DB.ChunkCount(ctx)
			var indices []uint32
			var values []float32
			for _, t := range terms {
				st, ok := stats[t]
				if !ok {
					continue // 无 term_id 的新词无法映射
				}
				id, df := st[0], float64(st[1])
				idf := math.Log(1 + (float64(n)-df+0.5)/(df+0.5))
				indices = append(indices, uint32(id))
				values = append(values, float32(idf))
			}
			sparsePts, sparseErr = s.Idx.QuerySparse(ctx, allowed, indices, values, s.Cfg.RecallLimit)
		}
	}
	if denseErr != nil && sparseErr != nil {
		return nil, fmt.Errorf("召回失败: dense=%v sparse=%v", denseErr, sparseErr)
	}
	meta["recall"] = map[string]any{
		"dense": len(densePts), "sparse": len(sparsePts),
		"dense_err": errText(denseErr), "sparse_err": errText(sparseErr),
	}

	// 3. wRRF 融合与判空
	fused := WRRF(densePts, sparsePts)
	meta["fused"] = len(fused)
	if len(fused) == 0 {
		return zeroHit("召回为零")
	}
	if len(fused) > s.Cfg.RecallLimit {
		fused = fused[:s.Cfg.RecallLimit]
	}

	chunkIDs := make([]string, len(fused))
	for i, c := range fused {
		chunkIDs[i] = c.ChunkID
	}
	chunkMap, err := s.DB.ChunksWithSource(ctx, chunkIDs)
	if err != nil {
		return nil, err
	}
	var ordered []store.ChunkWithSource
	for _, c := range fused {
		if cs, ok := chunkMap[c.ChunkID]; ok && cs.Status == "published" {
			ordered = append(ordered, cs)
		}
	}
	if len(ordered) == 0 {
		return zeroHit("候选切片均已失效")
	}

	// 4. 重排(超时/失败回退 wRRF 原序)
	picked := ordered
	if s.Rerank != nil {
		docs := make([]string, len(ordered))
		for i, c := range ordered {
			docs[i] = truncate(c.Content, 1000)
		}
		rctx, cancel := context.WithTimeout(ctx, time.Duration(s.Cfg.RerankTimeoutMS)*time.Millisecond)
		results, err := s.Rerank.Rerank(rctx, question, docs, s.Cfg.RerankTopN)
		cancel()
		if err != nil {
			meta["rerank"] = "fallback:" + err.Error()
		} else {
			meta["rerank"] = "ok"
			var reranked []store.ChunkWithSource
			for _, r := range results {
				if r.Index < len(ordered) {
					reranked = append(reranked, ordered[r.Index])
				}
			}
			if len(reranked) > 0 {
				picked = reranked
			}
		}
	} else {
		meta["rerank"] = "skipped:未配置"
	}
	if len(picked) > s.Cfg.EvidenceN {
		picked = picked[:s.Cfg.EvidenceN]
	}

	// 5. 生成与引用校验
	items := make([]evidenceItem, len(picked))
	for i, c := range picked {
		v := c // 取版本生效区间
		ver, _ := s.DB.GetVersion(ctx, v.VersionID)
		header := fmt.Sprintf("《%s》V%d", c.AssetTitle, c.VersionNo)
		if ver != nil {
			header += ",生效 " + effectiveText(ver)
		}
		if c.HeadingPath != "" {
			header += "," + c.HeadingPath
		}
		items[i] = evidenceItem{N: i + 1, Header: header, Content: truncate(c.Content, 1200)}
	}
	answer, err := s.Chat.Chat(ctx, qaSystemPrompt, buildQAUser(date.Format("2006-01-02"), question, items))
	if err != nil {
		return nil, err
	}

	var citations []Citation
	for _, n := range parseCited(answer, len(picked)) {
		c := picked[n-1]
		citations = append(citations, Citation{
			N: n, Type: "chunk", AssetID: c.AssetID, AssetTitle: c.AssetTitle,
			VersionID: c.VersionID, VersionNo: c.VersionNo, ChunkID: c.ID,
			HeadingPath: c.HeadingPath, PageNo: c.PageNo,
			CharStart: c.CharStart, CharEnd: c.CharEnd,
			Snippet: truncate(c.Content, 120),
		})
	}
	for i := range citations {
		if ver, _ := s.DB.GetVersion(ctx, citations[i].VersionID); ver != nil {
			citations[i].Effective = effectiveText(ver)
		}
	}
	result := "answered"
	if strings.HasPrefix(strings.TrimSpace(answer), "依据不足") {
		result = "insufficient"
	}
	return finish(&Result{RequestID: requestID, AnswerMD: answer, Citations: citations}, result)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
