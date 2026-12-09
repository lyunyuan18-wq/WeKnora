package qa

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"minidemo/internal/store"
	"minidemo/internal/wiki"
)

// AskWiki 维基问答:页面向量召回 → 整页鉴权复核 → 生成(引用页面修订与来源清单)。
func (s *Services) AskWiki(ctx context.Context, user *store.User, question string,
	businessDate *time.Time) (*Result, error) {

	start := time.Now()
	date := today()
	if businessDate != nil {
		date = *businessDate
	}
	requestID := uuid.NewString()
	meta := map[string]any{"mode": "wiki", "business_date": date.Format("2006-01-02")}

	finish := func(res *Result, result string) (*Result, error) {
		meta["elapsed_ms"] = time.Since(start).Milliseconds()
		res.Meta = meta
		s.DB.InsertQALog(ctx, res.RequestID, user.ID, "wiki", question, &date, result, meta)
		return res, nil
	}
	zeroHit := func(reason string) (*Result, error) {
		meta["zero_hit"] = true
		meta["reason"] = reason
		return finish(&Result{RequestID: requestID, AnswerMD: zeroHitAnswer, Citations: []Citation{}}, "zero_hit")
	}

	// 1. 可见页面集合
	visible, err := s.WikiReader.VisiblePages(ctx, user)
	if err != nil {
		return nil, err
	}
	if len(visible) == 0 {
		return zeroHit("无可见页面")
	}
	visibleIDs := make([]string, len(visible))
	for i, p := range visible {
		visibleIDs[i] = p.PageID
	}
	meta["visible_pages"] = len(visibleIDs)

	// 2. 页面向量召回
	vecs, err := s.Emb.Embed(ctx, []string{question})
	if err != nil {
		return nil, err
	}
	hits, err := s.Idx.QueryWikiDense(ctx, visibleIDs, vecs[0], 3)
	if err != nil {
		return nil, err
	}
	meta["recall"] = map[string]any{"wiki": len(hits)}

	// 3. 整页鉴权复核(防生成期间撤权、旧修订)
	var pages []*wiki.PageView
	for _, h := range hits {
		pageID, _ := h.Payload["page_id"].(string)
		revisionID, _ := h.Payload["revision_id"].(string)
		pv, err := s.WikiReader.VisibleRevision(ctx, user, pageID, revisionID)
		if err != nil {
			return nil, err
		}
		if pv != nil {
			pages = append(pages, pv)
		}
		if len(pages) >= 2 {
			break
		}
	}
	if len(pages) == 0 {
		return zeroHit("复核后无可用页面")
	}

	// 4. 生成与引用
	items := make([]evidenceItem, len(pages))
	for i, p := range pages {
		header := fmt.Sprintf("Wiki 页面《%s》(修订 %d)", p.Title, p.RevNo)
		items[i] = evidenceItem{N: i + 1, Header: header,
			Content: truncate(p.Summary+"\n"+p.BodyMD, 2000)}
	}
	answer, err := s.Chat.Chat(ctx, qaSystemPrompt, buildQAUser(date.Format("2006-01-02"), question, items))
	if err != nil {
		return nil, err
	}
	var citations []Citation
	for _, n := range parseCited(answer, len(pages)) {
		p := pages[n-1]
		citations = append(citations, Citation{
			N: n, Type: "wiki", PageID: p.PageID, RevisionID: p.RevisionID,
			RevNo: p.RevNo, Title: p.Title, Sources: p.Sources,
		})
	}
	return finish(&Result{RequestID: requestID, AnswerMD: answer, Citations: citations}, "answered")
}
