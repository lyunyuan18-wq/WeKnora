package access

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func documentCaller(id string, tenantID uint64, systemAdmin bool) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: tenantID, UserID: id})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: id})
	return context.WithValue(ctx, types.SystemAdminContextKey, systemAdmin)
}

func TestDocumentACLMatrix(t *testing.T) {
	general := types.KnowledgeVisibilityGeneral
	sales := types.KnowledgeVisibilitySales
	editorial := types.KnowledgeVisibilityEditorial
	securityServices := types.KnowledgeVisibilitySecurityServices
	development := types.KnowledgeVisibilityDevelopment
	board := types.KnowledgeVisibilityBoard
	invalid := types.KnowledgeVisibilityScope("invalid")
	scopes := []*types.KnowledgeVisibilityScope{
		&general, &sales, &editorial, &securityServices, &development, &board, nil, &invalid,
	}

	type result struct {
		read, upload, manage error
	}
	var allowAll result
	readOnly := result{upload: ErrForbidden, manage: ErrForbidden}
	outOfScope := result{read: ErrNotFound, upload: ErrForbidden, manage: ErrNotFound}
	unmarkedAdmin := result{upload: ErrInvalidVisibilityScope}
	invalidOrUnmarked := result{read: ErrNotFound, upload: ErrInvalidVisibilityScope, manage: ErrNotFound}

	kb := &types.KnowledgeBase{TenantID: 42, ID: "pilot-kb"}
	policy := DocumentACL{
		TenantID:        kb.TenantID,
		KnowledgeBaseID: kb.ID,
		Members: map[string]DocumentMember{
			"sales-admin":  {Department: sales, Role: DocumentDepartmentAdmin},
			"sales-user":   {Department: sales, Role: DocumentDepartmentUser},
			"editor-admin": {Department: editorial, Role: DocumentDepartmentAdmin},
			"board-1":      {Department: board, Role: DocumentDepartmentUser},
			"board-2":      {Department: board, Role: DocumentDepartmentAdmin},
		},
	}
	cases := []struct {
		user        string
		systemAdmin bool
		want        []result
	}{
		{"sys", true, []result{allowAll, allowAll, allowAll, allowAll, allowAll, allowAll, unmarkedAdmin, invalidOrUnmarked}},
		{"sales-admin", false, []result{allowAll, allowAll, outOfScope, outOfScope, outOfScope, outOfScope, invalidOrUnmarked, invalidOrUnmarked}},
		{"sales-user", false, []result{readOnly, readOnly, outOfScope, outOfScope, outOfScope, outOfScope, invalidOrUnmarked, invalidOrUnmarked}},
		{"editor-admin", false, []result{allowAll, outOfScope, allowAll, outOfScope, outOfScope, outOfScope, invalidOrUnmarked, invalidOrUnmarked}},
		{"board-1", false, []result{allowAll, allowAll, allowAll, allowAll, allowAll, allowAll, invalidOrUnmarked, invalidOrUnmarked}},
		{"board-2", false, []result{allowAll, allowAll, allowAll, allowAll, allowAll, allowAll, invalidOrUnmarked, invalidOrUnmarked}},
	}
	for _, tc := range cases {
		t.Run(tc.user, func(t *testing.T) {
			ctx := documentCaller(tc.user, kb.TenantID, tc.systemAdmin)
			listScopes, err := policy.ReadableScopes(ctx, kb)
			require.NoError(t, err)
			if tc.systemAdmin {
				require.Nil(t, listScopes)
			}
			for i, scope := range scopes {
				name := "unmarked"
				var uploadScope types.KnowledgeVisibilityScope
				if scope != nil {
					name = string(*scope)
					uploadScope = *scope
				}
				t.Run(name, func(t *testing.T) {
					doc := &types.Knowledge{ID: "doc", TenantID: kb.TenantID, KnowledgeBaseID: kb.ID, VisibilityScope: scope}
					require.ErrorIs(t, policy.CheckDocument(ctx, doc, DocumentRead), tc.want[i].read)
					require.ErrorIs(t, policy.CheckUpload(ctx, kb, uploadScope), tc.want[i].upload)
					require.ErrorIs(t, policy.CheckDocument(ctx, doc, DocumentManage), tc.want[i].manage)
					if !tc.systemAdmin && scope != nil {
						if tc.want[i].read == nil {
							require.Contains(t, listScopes, *scope)
						} else {
							require.NotContains(t, listScopes, *scope)
						}
					}
				})
			}
		})
	}
}

func TestDocumentACLRejectsUnboundIdentityAndTarget(t *testing.T) {
	general := types.KnowledgeVisibilityGeneral
	policy := DocumentACL{
		TenantID: 42, KnowledgeBaseID: "pilot-kb",
		Members: map[string]DocumentMember{
			"sales-admin": {Department: types.KnowledgeVisibilitySales, Role: DocumentDepartmentAdmin},
			"bad-dept":    {Department: general, Role: DocumentDepartmentAdmin},
			"bad-role":    {Department: types.KnowledgeVisibilityBoard, Role: "unknown"},
		},
	}
	kb := &types.KnowledgeBase{TenantID: 42, ID: "pilot-kb"}
	doc := &types.Knowledge{ID: "doc", TenantID: 42, KnowledgeBaseID: "pilot-kb", VisibilityScope: &general}
	salesAdmin := documentCaller("sales-admin", 42, false)
	systemAdmin := documentCaller("sys", 42, true)
	tenantOwner := types.WithCaller(documentCaller("owner", 42, false),
		types.Caller{TenantID: 42, UserID: "owner", Role: types.TenantRoleOwner})
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		readErr error
		wantErr error
	}{
		{"anonymous", context.Background(), ErrUnauthorized, ErrUnauthorized},
		{"different active workspace", documentCaller("sales-admin", 7, false), ErrNotFound, ErrNotFound},
		{"execution workspace does not grant access", types.WithExecutionTenant(documentCaller("sales-admin", 7, false), 42), ErrNotFound, ErrNotFound},
		{"owner without binding", tenantOwner, ErrNotFound, ErrForbidden},
		{"invalid department", documentCaller("bad-dept", 42, false), ErrNotFound, ErrForbidden},
		{"invalid board role", documentCaller("bad-role", 42, false), ErrNotFound, ErrForbidden},
		{"API principal", types.WithPrincipal(salesAdmin, types.Principal{Type: types.PrincipalAPITenant, ID: "key"}), ErrUnauthorized, ErrUnauthorized},
		{"different authenticated subject", types.WithPrincipal(salesAdmin, types.Principal{Type: types.PrincipalWebUser, ID: "other"}), ErrUnauthorized, ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, policy.CheckDocument(tc.ctx, doc, DocumentRead), tc.readErr)
			require.ErrorIs(t, policy.CheckDocument(tc.ctx, doc, DocumentManage), tc.readErr)
			require.ErrorIs(t, policy.CheckUpload(tc.ctx, kb, general), tc.wantErr)
		})
	}

	otherKB := &types.KnowledgeBase{TenantID: 42, ID: "other-kb"}
	otherDoc := *doc
	otherDoc.KnowledgeBaseID = otherKB.ID
	for _, ctx := range []context.Context{salesAdmin, systemAdmin} {
		require.ErrorIs(t, policy.CheckDocument(ctx, &otherDoc, DocumentRead), ErrNotFound)
		require.ErrorIs(t, policy.CheckUpload(ctx, otherKB, general), ErrNotFound)
		require.ErrorIs(t, policy.CheckDocument(ctx, nil, DocumentRead), ErrNotFound)
		require.ErrorIs(t, policy.CheckUpload(ctx, nil, general), ErrNotFound)
		require.ErrorIs(t, policy.CheckDocument(ctx, doc, DocumentUpload), ErrForbidden)
	}
	otherDoc = *doc
	otherDoc.TenantID = 7
	require.ErrorIs(t, policy.CheckDocument(salesAdmin, &otherDoc, DocumentRead), ErrNotFound)
	require.ErrorIs(t, (DocumentACL{}).CheckDocument(systemAdmin, doc, DocumentRead), ErrNotFound)
}
