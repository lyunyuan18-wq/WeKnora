// Package kb 文档资产的写入侧服务:上传、换版、授权变更(上传即登记 outbox 加工任务)。
package kb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"minidemo/internal/objs"
	"minidemo/internal/store"
)

type Service struct {
	DB  *store.DB
	Obj *objs.Store
}

type UploadMeta struct {
	Title         string        `json:"title"`
	Domain        string        `json:"knowledge_domain"`
	EffectiveFrom string        `json:"effective_from"` // YYYY-MM-DD 必填
	EffectiveTo   string        `json:"effective_to"`   // YYYY-MM-DD 含当天,可空
	Grants        []store.Grant `json:"grants"`
	ReplaceLatest bool          `json:"replace"`
}

// DeriveLevel 由可见范围推导密级:全员可读=公开(1),限定对象=内部(2)。
// 可见范围是唯一输入,密级只作派生标签,避免出现「授权了却因密级读不到」的困惑(demo 简化,见 SPEC §15)。
func DeriveLevel(grants []store.Grant) int {
	return store.DeriveSecurityLevel(grants)
}

func (m *UploadMeta) validate() (from time.Time, toExcl *time.Time, err error) {
	if m.Title == "" || m.Domain == "" {
		return from, nil, fmt.Errorf("标题与知识域必填")
	}
	from, err = time.ParseInLocation("2006-01-02", m.EffectiveFrom, time.Local)
	if err != nil {
		return from, nil, fmt.Errorf("生效日期格式须为 YYYY-MM-DD")
	}
	if m.EffectiveTo != "" {
		t, err := time.ParseInLocation("2006-01-02", m.EffectiveTo, time.Local)
		if err != nil {
			return from, nil, fmt.Errorf("截止日期格式须为 YYYY-MM-DD")
		}
		if t.Before(from) {
			return from, nil, fmt.Errorf("截止日期不能早于生效日期")
		}
		t = t.AddDate(0, 0, 1) // 界面含当天,库内排他上界
		toExcl = &t
	}
	for _, g := range m.Grants {
		switch g.SubjectType {
		case "all":
		case "dept", "role", "user":
			if g.SubjectID == "" {
				return from, nil, fmt.Errorf("授权对象 %s 缺少 subject_id", g.SubjectType)
			}
		default:
			return from, nil, fmt.Errorf("非法授权对象类型 %q", g.SubjectType)
		}
		if g.Effect != "allow" && g.Effect != "deny" {
			return from, nil, fmt.Errorf("授权效果须为 allow/deny")
		}
	}
	if len(m.Grants) == 0 {
		return from, nil, fmt.Errorf("至少配置一条可见范围授权")
	}
	return from, toExcl, nil
}

func contentTypeOf(fileName string) string {
	switch {
	case hasExt(fileName, ".md"), hasExt(fileName, ".markdown"):
		return "text/markdown; charset=utf-8"
	case hasExt(fileName, ".txt"):
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

func hasExt(name, ext string) bool {
	return len(name) > len(ext) && name[len(name)-len(ext):] == ext
}

func jobPayload(versionID string) []byte {
	p, _ := json.Marshal(map[string]string{"version_id": versionID})
	return p
}

// CreateDocument 上传新文档:先写 SeaweedFS,再一个事务登记资产/版本/授权/outbox。
func (s *Service) CreateDocument(ctx context.Context, fileName string, data []byte, meta UploadMeta, ownerID string) (string, string, error) {
	from, toExcl, err := meta.validate()
	if err != nil {
		return "", "", err
	}
	assetID, versionID, buildID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	key := objs.KeyFor(assetID, versionID, fileName)
	if err := s.Obj.Put(ctx, key, bytes.NewReader(data), int64(len(data)), contentTypeOf(fileName)); err != nil {
		return "", "", err
	}
	a := &store.Asset{ID: assetID, Title: meta.Title, Domain: meta.Domain,
		SecurityLevel: DeriveLevel(meta.Grants), OwnerID: ownerID, Grants: meta.Grants}
	v := &store.Version{ID: versionID, AssetID: assetID, VersionNo: 1, FileName: fileName,
		ObjectKey: key, IndexBuildID: buildID, EffFrom: &from, EffTo: toExcl}
	if err := s.DB.CreateDocument(ctx, a, v, "doc:process", jobPayload(versionID), "doc:process:"+versionID); err != nil {
		return "", "", err
	}
	return assetID, versionID, nil
}

// AddVersion 换版:replace 为 true 时指定发布时截断当前最新已发布版。
func (s *Service) AddVersion(ctx context.Context, assetID, fileName string, data []byte, meta UploadMeta) (string, error) {
	asset, err := s.DB.GetAsset(ctx, assetID)
	if err != nil {
		return "", err
	}
	if asset == nil {
		return "", fmt.Errorf("文档不存在")
	}
	from, toExcl, err := meta.validateVersion()
	if err != nil {
		return "", err
	}
	versionID, buildID := uuid.NewString(), uuid.NewString()
	key := objs.KeyFor(assetID, versionID, fileName)
	if err := s.Obj.Put(ctx, key, bytes.NewReader(data), int64(len(data)), contentTypeOf(fileName)); err != nil {
		return "", err
	}
	v := &store.Version{ID: versionID, AssetID: assetID, FileName: fileName,
		ObjectKey: key, IndexBuildID: buildID, EffFrom: &from, EffTo: toExcl}
	if meta.ReplaceLatest {
		latest, err := s.DB.LatestPublishedVersion(ctx, assetID)
		if err != nil {
			return "", err
		}
		if latest != nil {
			v.ReplaceVersionID = latest.ID
		}
	}
	if err := s.DB.AddVersion(ctx, v, "doc:process", jobPayload(versionID), "doc:process:"+versionID); err != nil {
		return "", err
	}
	return v.ID, nil
}

func (m *UploadMeta) validateVersion() (time.Time, *time.Time, error) {
	full := *m
	full.Title, full.Domain, full.Grants = "x", "x", []store.Grant{{SubjectType: "all", Effect: "allow"}}
	return full.validate()
}

// ReplaceGrants 授权/撤权:全量替换,同事务登记 wiki:sync。
func (s *Service) ReplaceGrants(ctx context.Context, assetID string, grants []store.Grant) error {
	asset, err := s.DB.GetAsset(ctx, assetID)
	if err != nil {
		return err
	}
	if asset == nil {
		return fmt.Errorf("文档不存在")
	}
	m := UploadMeta{Title: "x", Domain: "x", EffectiveFrom: "2000-01-01", Grants: grants}
	if _, _, err := m.validate(); err != nil {
		return err
	}
	return s.DB.ReplaceGrants(ctx, assetID, asset.Domain, grants)
}
