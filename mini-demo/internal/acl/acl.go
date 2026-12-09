// Package acl 实现文档读权判定、读者范围标识(方案 §4.7/§5.2 的 demo 版)。
package acl

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"minidemo/internal/store"
)

func hasRole(u *store.User, role string) bool {
	for _, r := range u.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func matchSubject(u *store.User, g store.Grant) bool {
	switch g.SubjectType {
	case "all":
		return true
	case "user":
		return g.SubjectID == u.ID
	case "dept":
		return g.SubjectID == u.Dept
	case "role":
		return hasRole(u, g.SubjectID)
	}
	return false
}

// CanRead 读权判定:admin 放行 → 密级 → deny 优先 → 需要一条 allow。
func CanRead(u *store.User, a *store.Asset) bool {
	if hasRole(u, "admin") {
		return true
	}
	if a.SecurityLevel > u.Clearance {
		return false
	}
	allowed := false
	for _, g := range a.Grants {
		if !matchSubject(u, g) {
			continue
		}
		if g.Effect == "deny" {
			return false
		}
		if g.Effect == "allow" {
			allowed = true
		}
	}
	return allowed
}

// ReaderScope 读者范围标识:授权规则序列(排序)+密级的指纹。规则等价才同页。
type ReaderScope struct {
	Key         string // sha1(canonical)[:16],页面定位用
	GrantsHash  string // 完整 sha1,存修订
	Canonical   string
}

func ScopeOf(securityLevel int, grants []store.Grant) ReaderScope {
	rules := make([]string, 0, len(grants))
	for _, g := range grants {
		rules = append(rules, g.Effect+":"+g.SubjectType+":"+g.SubjectID)
	}
	sort.Strings(rules)
	canonical := fmt.Sprintf("%d|%s", securityLevel, strings.Join(rules, ","))
	sum := sha1.Sum([]byte(canonical))
	full := hex.EncodeToString(sum[:])
	return ReaderScope{Key: full[:16], GrantsHash: full, Canonical: canonical}
}
