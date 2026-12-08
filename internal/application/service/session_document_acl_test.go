package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type pilotSearchKnowledge struct {
	interfaces.KnowledgeService
	documents []*types.Knowledge
	tagged    []string
}

func (r pilotSearchKnowledge) ListKnowledgeByKnowledgeBaseID(context.Context, string) ([]*types.Knowledge, error) {
	return r.documents, nil
}

func (r pilotSearchKnowledge) ListKnowledgeIDsByTagIDs(context.Context, uint64, string, []string) ([]string, error) {
	return r.tagged, nil
}

func TestPilotSearchIntersectsDocumentAndTagScopes(t *testing.T) {
	pilot := &types.DocumentTestSession{TenantID: 42, KnowledgeBaseID: "pilot"}
	ctx := types.WithExecutionTenant(context.Background(), pilot.TenantID)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 42, UserID: "sales"})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "sales"})
	ctx = context.WithValue(ctx, types.UserContextKey, &types.User{ID: "sales", DocumentTestSession: pilot})
	makeDoc := func(id string, scope types.KnowledgeVisibilityScope, status string) *types.Knowledge {
		return &types.Knowledge{ID: id, TenantID: 42, KnowledgeBaseID: "pilot", VisibilityScope: &scope,
			ParseStatus: status, EnableStatus: "enabled"}
	}
	svc := &sessionService{
		cfg: &config.Config{DocumentTest: &config.DocumentTestConfig{
			TenantID: 42, KnowledgeBaseID: "pilot",
			Accounts: []config.DocumentTestAccount{{
				UserID: "sales", DocumentTestIdentity: types.DocumentTestIdentity{
					Role: types.DocumentTestDepartmentUser, Department: types.KnowledgeVisibilitySales,
				},
			}},
		}},
		knowledgeService: pilotSearchKnowledge{
			documents: []*types.Knowledge{
				makeDoc("public", types.KnowledgeVisibilityGeneral, types.ParseStatusCompleted),
				makeDoc("sales", types.KnowledgeVisibilitySales, types.ParseStatusCompleted),
				makeDoc("editorial", types.KnowledgeVisibilityEditorial, types.ParseStatusCompleted),
				makeDoc("reprocessing", types.KnowledgeVisibilitySales, types.ParseStatusPending),
			},
			tagged: []string{"sales", "editorial"},
		},
	}
	targets, err := svc.buildSearchTargets(ctx, 42, []string{"pilot"}, []string{"public", "sales", "editorial"},
		[]types.TagScope{{KnowledgeBaseID: "pilot", TagIDs: []string{"some-tag"}}})
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, types.SearchTargetTypeKnowledge, targets[0].Type)
	require.Equal(t, []string{"sales"}, targets[0].KnowledgeIDs)

	// A service with no retrieval dependencies can answer this request only
	// if the unauthorized selection returns before any retrieval pipeline.
	result, err := svc.SearchKnowledge(ctx, []string{"pilot"}, []string{"editorial", "reprocessing"}, nil, "fixture query", nil)
	require.NoError(t, err)
	require.Empty(t, result.Results)
}
