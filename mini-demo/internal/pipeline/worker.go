package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"minidemo/internal/chunker"
	"minidemo/internal/config"
	"minidemo/internal/embed"
	"minidemo/internal/index"
	"minidemo/internal/objs"
	"minidemo/internal/parse"
	"minidemo/internal/store"
	"minidemo/internal/tokenize"
)


var pointNS = uuid.MustParse("7f3d9c2e-5a1b-4c8d-9e6f-2a0b1c3d4e5f")

// PointID 确定性点位 ID:重复投递不产生重复点。
func PointID(versionID, chunkID string) string {
	return uuid.NewSHA1(pointNS, []byte(versionID+"/"+chunkID)).String()
}

// Worker doc:process 处理器:解析→切片→双向量→入库→对账→发布。
type Worker struct {
	DB   *store.DB
	Obj  *objs.Store
	Emb  *embed.Client
	Idx  *index.Client
	Cfg  *config.Config
}

func (w *Worker) HandleDocProcess(ctx context.Context, t *asynq.Task) error {
	var p struct {
		VersionID string `json:"version_id"`
	}
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	v, err := w.DB.GetVersion(ctx, p.VersionID)
	if err != nil {
		return err
	}
	if v == nil || v.Status != "processing" {
		return nil // 幂等:已发布/已失败/不存在
	}
	bizFail := func(reason string) error {
		log.Printf("[worker] 版本 %s 加工失败: %s", v.ID, reason)
		return w.DB.MarkVersionFailed(ctx, v.ID, reason)
	}

	asset, err := w.DB.GetAsset(ctx, v.AssetID)
	if err != nil || asset == nil {
		return fmt.Errorf("读取资产失败: %v", err)
	}
	data, err := w.Obj.Get(ctx, v.ObjectKey)
	if err != nil {
		return err // 瞬时故障,交 Asynq 重试
	}
	text, err := parse.Parse(v.FileName, data)
	if err != nil {
		return bizFail(err.Error())
	}

	pieces := chunker.ChunkText(text)
	if len(pieces) == 0 {
		return bizFail("正文为空或无可用切片")
	}

	// 稠密向量
	inputs := make([]string, len(pieces))
	for i, c := range pieces {
		inputs[i] = truncateRunes(asset.Title+"\n"+c.HeadingPath+"\n"+c.Content, 2000)
	}
	vecs, err := w.Emb.Embed(ctx, inputs)
	if err != nil {
		return err
	}
	for i := range vecs {
		if len(vecs[i]) == 0 {
			return fmt.Errorf("第 %d 条向量为空", i)
		}
	}

	// 稀疏向量:分词 → 词项 ID → BM25 文档侧权重
	freqs := make([]map[string]int, len(pieces))
	allTerms := map[string]bool{}
	for i, c := range pieces {
		f, err := tokenize.Freq(c.Content)
		if err != nil {
			return err
		}
		freqs[i] = f
		for term := range f {
			allTerms[term] = true
		}
	}
	termList := make([]string, 0, len(allTerms))
	for t := range allTerms {
		termList = append(termList, t)
	}
	termIDs, err := w.DB.EnsureTerms(ctx, termList)
	if err != nil {
		return err
	}

	const k1, b = 1.2, 0.75
	sparseOf := func(i int) (indices []uint32, values []float32) {
		dl := float64(utf8.RuneCountInString(pieces[i].Content))
		avg := float64(w.Cfg.AvgDL)
		for term, tf := range freqs[i] {
			id, ok := termIDs[term]
			if !ok {
				continue
			}
			tfF := float64(tf)
			wgt := tfF * (k1 + 1) / (tfF + k1*(1-b+b*dl/avg))
			indices = append(indices, uint32(id))
			values = append(values, float32(wgt))
		}
		return
	}

	// 切片落库(重试幂等)+ df 更新(按切片去重)
	chunks := make([]store.Chunk, len(pieces))
	dfCount := map[int64]int{}
	for i, c := range pieces {
		chunks[i] = store.Chunk{
			ID: uuid.NewString(), VersionID: v.ID, Seq: c.Seq,
			HeadingPath: c.HeadingPath, Content: c.Content,
			CharStart: c.CharStart, CharEnd: c.CharEnd,
		}
		for term := range freqs[i] {
			if id, ok := termIDs[term]; ok {
				dfCount[id]++
			}
		}
	}
	dfIDs := make([]int64, 0, len(dfCount))
	dfCounts := make([]int, 0, len(dfCount))
	for id, cnt := range dfCount {
		dfIDs = append(dfIDs, id)
		dfCounts = append(dfCounts, cnt)
	}
	if err := w.DB.ReplaceChunksWithDF(ctx, v.ID, chunks, dfIDs, dfCounts); err != nil {
		return err
	}

	// 双向量入库
	points := make([]index.ChunkPoint, len(chunks))
	for i, c := range chunks {
		indices, values := sparseOf(i)
		points[i] = index.ChunkPoint{
			ID: PointID(v.ID, c.ID), VersionID: v.ID, ChunkID: c.ID, AssetID: v.AssetID,
			Domain: asset.Domain, SecurityLevel: asset.SecurityLevel, IndexBuildID: v.IndexBuildID,
			Dense: vecs[i], SparseIndices: indices, SparseValues: values, Content: c.Content,
		}
	}
	for start := 0; start < len(points); start += 64 {
		end := min(start+64, len(points))
		if err := w.Idx.UpsertChunks(ctx, points[start:end]); err != nil {
			return err
		}
	}

	// 对账:点位数须等于切片数,不符重试一次
	count, err := w.Idx.CountByBuild(ctx, v.IndexBuildID)
	if err != nil {
		return err
	}
	if count != len(chunks) {
		log.Printf("[worker] 对账不符(%d/%d),重试入库", count, len(chunks))
		for start := 0; start < len(points); start += 64 {
			end := min(start+64, len(points))
			if err := w.Idx.UpsertChunks(ctx, points[start:end]); err != nil {
				return err
			}
		}
		if count, err = w.Idx.CountByBuild(ctx, v.IndexBuildID); err != nil {
			return err
		}
		if count != len(chunks) {
			return bizFail(fmt.Sprintf("索引对账失败: 期望 %d 实际 %d", len(chunks), count))
		}
	}

	// 发布(含换版截断与重叠校验)
	domain, failReason, err := w.DB.PublishVersion(ctx, v.ID)
	if err != nil {
		return err
	}
	if failReason != "" {
		log.Printf("[worker] 版本 %s 发布被拒: %s", v.ID, failReason)
		return nil
	}
	log.Printf("[worker] 版本 %s 已发布(domain=%s, 切片 %d)", v.ID, domain, len(chunks))
	return nil
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

var ErrNotFound = errors.New("not found")

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
