// Package wiki 按读者范围拆分主题页(方案 §4.7 的 demo 版):合成、整页鉴权、目录。
package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"

	"minidemo/internal/acl"
	"minidemo/internal/config"
	"minidemo/internal/embed"
	"minidemo/internal/index"
	"minidemo/internal/llm"
	"minidemo/internal/store"
)


type Syncer struct {
	DB   *store.DB
	Emb  *embed.Client
	Chat *llm.ChatClient
	Idx  *index.Client
	Cfg  *config.Config

	locks sync.Map // domain → *sync.Mutex:同一知识域的同步串行,避免并发导致中间态页面残留
}

func (s *Syncer) lockFor(domain string) *sync.Mutex {
	v, _ := s.locks.LoadOrStore(domain, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func (s *Syncer) HandleWikiSync(ctx context.Context, t *asynq.Task) error {
	var p struct {
		Domain string `json:"domain"`
	}
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	mu := s.lockFor(p.Domain)
	mu.Lock()
	defer mu.Unlock()
	return s.SyncDomain(ctx, p.Domain)
}

type group struct {
	scope   acl.ReaderScope
	level   int
	sources []store.PublishedSource
}

// SyncDomain 重算一个知识域的全部读者范围页面;重复执行幂等。
func (s *Syncer) SyncDomain(ctx context.Context, domain string) error {
	all, err := s.DB.PublishedSourcesByDomain(ctx, domain)
	if err != nil {
		return err
	}
	// 每个资产只取「当前生效」的版本(方案 §4.7 选源),避免新旧版本混进同一页面
	now := time.Now()
	sources := make([]store.PublishedSource, 0, len(all))
	for _, src := range all {
		if effectiveCovers(src.Version, now) {
			sources = append(sources, src)
		}
	}
	groups := map[string]*group{}
	for _, src := range sources {
		scope := acl.ScopeOf(src.Asset.SecurityLevel, src.Grants)
		g, ok := groups[scope.Key]
		if !ok {
			g = &group{scope: scope, level: src.Asset.SecurityLevel}
			groups[scope.Key] = g
		}
		g.sources = append(g.sources, src)
	}

	// 隐藏来源集合已消失的页面(撤权/换域后整页不可见)
	pages, err := s.DB.PagesByDomain(ctx, domain)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if _, ok := groups[p.ScopeKey]; !ok && p.CurrentRevisionID != nil {
			if err := s.DB.ClearCurrentRevision(ctx, p.ID); err != nil {
				return err
			}
			log.Printf("[wiki] 页面 %s 来源消失,已隐藏", p.ID)
		}
	}

	for _, g := range groups {
		if err := s.syncGroup(ctx, domain, g); err != nil {
			return err
		}
	}
	return nil
}

func (s *Syncer) syncGroup(ctx context.Context, domain string, g *group) error {
	sort.Slice(g.sources, func(i, j int) bool {
		return g.sources[i].Version.ID < g.sources[j].Version.ID
	})
	versionIDs := make([]string, len(g.sources))
	for i, src := range g.sources {
		versionIDs[i] = src.Version.ID
	}
	page, err := s.DB.GetOrCreatePage(ctx, domain, g.scope.Key, g.level)
	if err != nil {
		return err
	}
	if page.CurrentRevisionID != nil {
		cur, err := s.DB.GetRevision(ctx, *page.CurrentRevisionID)
		if err != nil {
			return err
		}
		if cur != nil && sameSet(cur.SourceVersionIDs, versionIDs) && cur.GrantsHash == g.scope.GrantsHash {
			return nil // 来源与权限指纹未变,跳过
		}
	}

	material, err := s.buildMaterial(ctx, g)
	if err != nil {
		return err
	}
	page0, err := s.synthesize(ctx, domain, material)
	if err != nil {
		return err
	}
	rev := &store.WikiRevision{
		PageID: page.ID, Title: page0.Title, Aliases: page0.Aliases,
		Summary: page0.Summary, BodyMD: page0.BodyMD,
		SourceVersionIDs: versionIDs, GrantsHash: g.scope.GrantsHash,
	}
	if err := s.DB.InsertRevisionAndSetCurrent(ctx, rev); err != nil {
		return err
	}

	// 页面向量(标题+别名+摘要)
	embedText := rev.Title + "\n" + strings.Join(rev.Aliases, ",") + "\n" + rev.Summary
	vecs, err := s.Emb.Embed(ctx, []string{embedText})
	if err != nil {
		return err
	}
	return s.Idx.UpsertWiki(ctx, []index.WikiPoint{{
		RevisionID: rev.ID, PageID: page.ID, Domain: domain,
		Title: rev.Title, Summary: rev.Summary, Dense: vecs[0],
	}})
}

func (s *Syncer) buildMaterial(ctx context.Context, g *group) (string, error) {
	var sb strings.Builder
	total := 0
	for _, src := range g.sources {
		chunks, err := s.DB.ChunksByVersion(ctx, src.Version.ID)
		if err != nil {
			return "", err
		}
		sb.WriteString(fmt.Sprintf("《%s》V%d:\n", src.Asset.Title, src.Version.VersionNo))
		for _, c := range chunks {
			piece := c.Content + "\n"
			if total+len([]rune(piece)) > 6000 {
				sb.WriteString("(材料截断)\n")
				return sb.String(), nil
			}
			sb.WriteString(piece)
			total += len([]rune(piece))
		}
	}
	return sb.String(), nil
}

type synthResult struct {
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Summary string   `json:"summary"`
	BodyMD  string   `json:"body_md"`
}

const wikiSystemPrompt = `你是知识整理助手。根据给定材料,输出一个 JSON 对象(不要输出其他内容):
{"title":"页面标题","aliases":["别名"],"summary":"80字内摘要","body_md":"Markdown 正文"}
要求:正文分小节;只写材料中有依据的内容;金额日期与材料一致;不要编造来源。`

func (s *Syncer) synthesize(ctx context.Context, domain, material string) (*synthResult, error) {
	user := fmt.Sprintf("主题域:%s\n材料:\n%s", domain, material)
	out, err := s.Chat.Chat(ctx, wikiSystemPrompt, user)
	if err != nil {
		return nil, err
	}
	out = strings.TrimSpace(out)
	out = strings.TrimPrefix(out, "```json")
	out = strings.TrimPrefix(out, "```")
	out = strings.TrimSuffix(out, "```")
	start, end := strings.Index(out, "{"), strings.LastIndex(out, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("Wiki 合成输出无 JSON: %s", out[:min(len(out), 200)])
	}
	var r synthResult
	if err := json.Unmarshal([]byte(out[start:end+1]), &r); err != nil {
		return nil, fmt.Errorf("Wiki 合成 JSON 解析失败: %w", err)
	}
	if r.Title == "" || r.BodyMD == "" {
		return nil, fmt.Errorf("Wiki 合成结果缺少 title/body_md")
	}
	return &r, nil
}

// effectiveCovers 版本生效区间是否覆盖给定时间(上界排他)。
func effectiveCovers(v store.Version, at time.Time) bool {
	if v.EffFrom != nil && at.Before(*v.EffFrom) {
		return false
	}
	if v.EffTo != nil && !at.Before(*v.EffTo) {
		return false
	}
	return true
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]string{}, a...)
	bs := append([]string{}, b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
