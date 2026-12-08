package access

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

var ErrInvalidVisibilityScope = errors.New("document access: invalid visibility scope")

type DocumentOperation string

const (
	DocumentRead   DocumentOperation = "read"
	DocumentUpload DocumentOperation = "upload"
	DocumentManage DocumentOperation = "manage"
)

type DocumentRole string

const (
	DocumentDepartmentAdmin DocumentRole = types.DocumentTestDepartmentAdmin
	DocumentDepartmentUser  DocumentRole = types.DocumentTestDepartmentUser
)

// DocumentMember is a server-side binding for an authenticated user in the pilot workspace.
type DocumentMember struct {
	Department types.KnowledgeVisibilityScope
	Role       DocumentRole
}

// DocumentACL supplements the existing workspace, knowledge base, and route checks.
// It authorizes only the server-configured pilot knowledge base.
type DocumentACL struct {
	TenantID        uint64
	KnowledgeBaseID string
	Members         map[string]DocumentMember
}

// PilotDocumentACL returns the policy for the one file knowledge base in the pilot.
func PilotDocumentACL(cfg *config.Config, kbID string) *DocumentACL {
	if cfg == nil || cfg.DocumentTest == nil || cfg.DocumentTest.KnowledgeBaseID != kbID {
		return nil
	}
	pilot := cfg.DocumentTest
	members := make(map[string]DocumentMember, len(pilot.Accounts))
	for _, account := range pilot.Accounts {
		members[account.UserID] = DocumentMember{
			Department: account.Department,
			Role:       DocumentRole(account.Role),
		}
	}
	return &DocumentACL{TenantID: pilot.TenantID, KnowledgeBaseID: pilot.KnowledgeBaseID, Members: members}
}

// ReadableScopes returns the SQL allowlist for a pilot list query. A nil
// slice means that the system admin can also list unmarked documents.
func (p DocumentACL) ReadableScopes(ctx context.Context, kb *types.KnowledgeBase) ([]types.KnowledgeVisibilityScope, error) {
	if kb == nil {
		return nil, ErrNotFound
	}
	if p.check(ctx, kb.TenantID, kb.ID, nil, DocumentRead) == nil {
		return nil, nil
	}
	var allowed []types.KnowledgeVisibilityScope
	for _, scope := range []types.KnowledgeVisibilityScope{
		types.KnowledgeVisibilityGeneral, types.KnowledgeVisibilitySales,
		types.KnowledgeVisibilityEditorial, types.KnowledgeVisibilitySecurityServices,
		types.KnowledgeVisibilityDevelopment, types.KnowledgeVisibilityBoard,
	} {
		err := p.check(ctx, kb.TenantID, kb.ID, &scope, DocumentRead)
		if errors.Is(err, ErrUnauthorized) {
			return nil, err
		}
		if err == nil {
			allowed = append(allowed, scope)
		}
	}
	if len(allowed) == 0 {
		return nil, ErrNotFound
	}
	return allowed, nil
}

type documentUploadScopeKey struct{}

// WithDocumentUploadScope carries the HTTP upload's validated scope to the
// normal create path without changing other ingestion entry points.
func WithDocumentUploadScope(ctx context.Context, scope types.KnowledgeVisibilityScope) context.Context {
	return context.WithValue(ctx, documentUploadScopeKey{}, scope)
}

func DocumentUploadScope(ctx context.Context) (types.KnowledgeVisibilityScope, bool) {
	scope, ok := ctx.Value(documentUploadScopeKey{}).(types.KnowledgeVisibilityScope)
	return scope, ok
}

// CheckDocument uses the visibility scope stored with the document.
func (p DocumentACL) CheckDocument(ctx context.Context, doc *types.Knowledge, operation DocumentOperation) error {
	if doc == nil || doc.ID == "" {
		return ErrNotFound
	}
	if operation != DocumentRead && operation != DocumentManage {
		return ErrForbidden
	}
	return p.check(ctx, doc.TenantID, doc.KnowledgeBaseID, doc.VisibilityScope, operation)
}

// CheckUpload validates a requested scope before reserving resources for a new document.
func (p DocumentACL) CheckUpload(ctx context.Context, kb *types.KnowledgeBase, scope types.KnowledgeVisibilityScope) error {
	if kb == nil {
		return ErrNotFound
	}
	if !scope.IsValid() {
		return ErrInvalidVisibilityScope
	}
	return p.check(ctx, kb.TenantID, kb.ID, &scope, DocumentUpload)
}

func (p DocumentACL) check(
	ctx context.Context, tenantID uint64, kbID string, scope *types.KnowledgeVisibilityScope, operation DocumentOperation,
) error {
	caller := types.CallerFromContext(ctx)
	principal, ok := types.PrincipalFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" || !ok ||
		principal.Type != types.PrincipalWebUser || principal.ID != caller.UserID || types.IsSyntheticUserID(caller.UserID) {
		return ErrUnauthorized
	}
	if p.TenantID == 0 || p.KnowledgeBaseID == "" || caller.TenantID != p.TenantID ||
		tenantID != p.TenantID || kbID != p.KnowledgeBaseID {
		return ErrNotFound
	}

	systemAdmin := types.IsSystemAdminFromContext(ctx)
	if scope == nil {
		if systemAdmin {
			return nil
		}
		return ErrNotFound
	}
	if !scope.IsValid() {
		return ErrNotFound
	}
	if systemAdmin {
		return nil
	}

	member, exists := p.Members[caller.UserID]
	if !exists || !member.Department.IsDepartment() ||
		(member.Role != DocumentDepartmentAdmin && member.Role != DocumentDepartmentUser) {
		return documentScopeDenied(operation)
	}
	if member.Department == types.KnowledgeVisibilityBoard {
		return nil
	}
	if *scope != types.KnowledgeVisibilityGeneral && *scope != member.Department {
		return documentScopeDenied(operation)
	}
	if operation == DocumentRead || member.Role == DocumentDepartmentAdmin {
		return nil
	}
	return ErrForbidden
}

func documentScopeDenied(operation DocumentOperation) error {
	if operation == DocumentUpload {
		return ErrForbidden
	}
	return ErrNotFound
}
