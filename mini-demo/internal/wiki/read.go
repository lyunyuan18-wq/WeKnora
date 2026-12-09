package wiki

import (
	"context"

	"minidemo/internal/acl"
	"minidemo/internal/store"
)

// Reader 读路径:目录、阅读都执行整页全来源鉴权(方案 §4.7)。
type Reader struct {
	DB *store.DB
}

type SourceInfo struct {
	VersionID  string `json:"version_id"`
	AssetID    string `json:"asset_id"`
	AssetTitle string `json:"asset_title"`
	VersionNo  int    `json:"version_no"`
	FileName   string `json:"file_name"`
}

type PageView struct {
	PageID      string       `json:"page_id"`
	RevisionID  string       `json:"revision_id"`
	Domain      string       `json:"knowledge_domain"`
	RevNo       int          `json:"rev_no"`
	Title       string       `json:"title"`
	Aliases     []string     `json:"aliases"`
	Summary     string       `json:"summary"`
	BodyMD      string       `json:"body_md,omitempty"`
	SourceCount int          `json:"source_count"`
	Sources     []SourceInfo `json:"sources,omitempty"`
}

// visible 整页鉴权:修订的全部来源均须已发布且当前用户可读;空来源不可见。
func (r *Reader) visible(ctx context.Context, user *store.User, rev *store.WikiRevision,
	assetCache map[string]*store.Asset) (bool, []SourceInfo, error) {
	if len(rev.SourceVersionIDs) == 0 {
		return false, nil, nil
	}
	sources := make([]SourceInfo, 0, len(rev.SourceVersionIDs))
	for _, vid := range rev.SourceVersionIDs {
		v, err := r.DB.GetVersion(ctx, vid)
		if err != nil {
			return false, nil, err
		}
		if v == nil || v.Status != "published" {
			return false, nil, nil
		}
		asset, ok := assetCache[v.AssetID]
		if !ok {
			asset, err = r.DB.GetAsset(ctx, v.AssetID)
			if err != nil {
				return false, nil, err
			}
			assetCache[v.AssetID] = asset
		}
		if asset == nil || !acl.CanRead(user, asset) {
			return false, nil, nil
		}
		sources = append(sources, SourceInfo{
			VersionID: v.ID, AssetID: asset.ID, AssetTitle: asset.Title,
			VersionNo: v.VersionNo, FileName: v.FileName,
		})
	}
	return true, sources, nil
}

// VisiblePages 当前用户可见的页面目录。
func (r *Reader) VisiblePages(ctx context.Context, user *store.User) ([]PageView, error) {
	pages, err := r.DB.PagesWithCurrentRevisions(ctx)
	if err != nil {
		return nil, err
	}
	cache := map[string]*store.Asset{}
	var out []PageView
	for _, pr := range pages {
		ok, _, err := r.visible(ctx, user, pr.Revision, cache)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		out = append(out, PageView{
			PageID: pr.Page.ID, RevisionID: pr.Revision.ID, Domain: pr.Page.Domain,
			RevNo: pr.Revision.RevNo, Title: pr.Revision.Title, Aliases: pr.Revision.Aliases,
			Summary: pr.Revision.Summary, SourceCount: len(pr.Revision.SourceVersionIDs),
		})
	}
	return out, nil
}

// PageForUser 阅读单页;不可见返回 (nil, nil),与不存在一致。
func (r *Reader) PageForUser(ctx context.Context, user *store.User, pageID string) (*PageView, error) {
	page, err := r.DB.GetPage(ctx, pageID)
	if err != nil || page == nil || page.CurrentRevisionID == nil {
		return nil, err
	}
	rev, err := r.DB.GetRevision(ctx, *page.CurrentRevisionID)
	if err != nil || rev == nil {
		return nil, err
	}
	ok, sources, err := r.visible(ctx, user, rev, map[string]*store.Asset{})
	if err != nil || !ok {
		return nil, err
	}
	return &PageView{
		PageID: page.ID, RevisionID: rev.ID, Domain: page.Domain, RevNo: rev.RevNo,
		Title: rev.Title, Aliases: rev.Aliases, Summary: rev.Summary, BodyMD: rev.BodyMD,
		SourceCount: len(sources), Sources: sources,
	}, nil
}

// VisibleRevision 维基问答复核用:返回该页面当前修订(可见且 revisionID 为当前修订时)。
func (r *Reader) VisibleRevision(ctx context.Context, user *store.User, pageID, revisionID string) (*PageView, error) {
	pv, err := r.PageForUser(ctx, user, pageID)
	if err != nil || pv == nil {
		return nil, err
	}
	if pv.RevisionID != revisionID {
		return nil, nil // 命中的是旧修订,已切换
	}
	return pv, nil
}
