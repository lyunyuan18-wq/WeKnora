// Package seed 幂等种子:内置用户 + 三份演示文档(经完整加工流水线)+ 换版截断演示。
package seed

import (
	"context"
	_ "embed"
	"log"
	"time"

	"minidemo/internal/kb"
	"minidemo/internal/store"
)

//go:embed data/员工差旅制度-2025版.md
var doc2025 []byte

//go:embed data/员工差旅制度-2026版.md
var doc2026 []byte

//go:embed data/财务审核手册.md
var docFinance []byte

var users = []store.User{
	{ID: "admin", Name: "系统管理员", Dept: "平台组", Roles: []string{"admin"}, Clearance: 3},
	{ID: "li", Name: "李小", Dept: "综合部", Roles: []string{"employee"}, Clearance: 2},
	{ID: "wang", Name: "王芳", Dept: "财务部", Roles: []string{"employee", "finance"}, Clearance: 2},
}

// Run 幂等执行:用户 upsert;同名资产已存在则跳过文档种子。
func Run(ctx context.Context, db *store.DB, kbs *kb.Service) {
	for _, u := range users {
		if err := db.UpsertUser(ctx, u); err != nil {
			log.Printf("[seed] 写入用户失败: %v", err)
			return
		}
	}
	log.Printf("[seed] 用户就绪: admin / li(李小) / wang(王芳)")

	assets, err := db.ListAssets(ctx)
	if err != nil {
		log.Printf("[seed] 读取资产失败: %v", err)
		return
	}
	exists := map[string]string{}
	for _, a := range assets {
		exists[a.Title] = a.ID
	}

	// 1. 员工差旅制度 2025 版(无限期,后续由 2026 版截断)
	travelID, ok := exists["员工差旅制度"]
	if !ok {
		var versionID string
		travelID, versionID, err = kbs.CreateDocument(ctx, "员工差旅制度-2025版.md", doc2025, kb.UploadMeta{
			Title: "员工差旅制度", Domain: "差旅报销",
			EffectiveFrom: "2025-01-01",
			Grants:        []store.Grant{{SubjectType: "all", Effect: "allow"}},
		}, "admin")
		if err != nil {
			log.Printf("[seed] 上传 2025 版失败: %v", err)
			return
		}
		if !waitPublished(ctx, db, versionID, "2025 版") {
			return
		}
	}

	// 2. 换版:2026 版,勾选「从新版生效日起替换旧版」→ 发布时截断 2025 版
	if versions, err := db.VersionsOfAsset(ctx, travelID); err == nil && len(versions) < 2 {
		versionID, err := kbs.AddVersion(ctx, travelID, "员工差旅制度-2026版.md", doc2026, kb.UploadMeta{
			EffectiveFrom: "2026-01-01", ReplaceLatest: true,
		})
		if err != nil {
			log.Printf("[seed] 上传 2026 版失败: %v", err)
			return
		}
		if !waitPublished(ctx, db, versionID, "2026 版") {
			return
		}
	}

	// 3. 财务审核手册(仅财务岗位可读)
	if _, ok := exists["财务审核手册"]; !ok {
		_, versionID, err := kbs.CreateDocument(ctx, "财务审核手册.md", docFinance, kb.UploadMeta{
			Title: "财务审核手册", Domain: "差旅报销",
			EffectiveFrom: "2025-06-01",
			Grants:        []store.Grant{{SubjectType: "role", SubjectID: "finance", Effect: "allow"}},
		}, "admin")
		if err != nil {
			log.Printf("[seed] 上传财务手册失败: %v", err)
			return
		}
		if !waitPublished(ctx, db, versionID, "财务审核手册") {
			return
		}
	}

	// 等 Wiki 合成(outbox → Asynq)
	time.Sleep(3 * time.Second)
	log.Printf("[seed] 种子数据完成")
}

func waitPublished(ctx context.Context, db *store.DB, versionID, label string) bool {
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		v, err := db.GetVersion(ctx, versionID)
		if err != nil {
			log.Printf("[seed] 查询版本失败: %v", err)
			return false
		}
		if v != nil {
			switch v.Status {
			case "published":
				log.Printf("[seed] %s 已发布", label)
				return true
			case "failed":
				log.Printf("[seed] %s 加工失败: %s", label, v.FailReason)
				return false
			}
		}
		time.Sleep(2 * time.Second)
	}
	log.Printf("[seed] 等待 %s 发布超时", label)
	return false
}
