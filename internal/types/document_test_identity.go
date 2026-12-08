package types

import "context"

const (
	DocumentTestSystemAdmin     = "system_admin"
	DocumentTestDepartmentAdmin = "department_admin"
	DocumentTestDepartmentUser  = "department_user"
)

// DocumentTestIdentity is the public projection of an operator-configured account.
type DocumentTestIdentity struct {
	Key         string                   `json:"identity_key"`
	DisplayName string                   `json:"display_name"`
	Role        string                   `json:"role"`
	Department  KnowledgeVisibilityScope `json:"department"`
}

type DocumentTestSession struct {
	DocumentTestIdentity
	TenantID        uint64     `json:"tenant_id"`
	KnowledgeBaseID string     `json:"knowledge_base_id"`
	WorkspaceRole   TenantRole `json:"-"`
}

func DocumentTestSessionFromContext(ctx context.Context) *DocumentTestSession {
	user, _ := ctx.Value(UserContextKey).(*User)
	if user == nil {
		return nil
	}
	return user.DocumentTestSession
}
