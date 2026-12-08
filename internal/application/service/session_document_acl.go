package service

import (
	"context"
	"slices"

	"github.com/Tencent/WeKnora/internal/application/access"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

const documentPilotNoEvidence = "在你有权查看的文档中没有找到相关信息。"

func pilotDocumentReady(doc *types.Knowledge) bool {
	return doc != nil && doc.ParseStatus == types.ParseStatusCompleted && doc.EnableStatus == "enabled"
}

func (s *sessionService) buildPilotSearchTargets(
	ctx context.Context, pilot *types.DocumentTestSession, tenantID uint64,
	kbIDs, knowledgeIDs []string, tagScopes []types.TagScope,
) (types.SearchTargets, error) {
	policy := access.PilotDocumentACL(s.cfg, pilot.KnowledgeBaseID)
	if policy == nil || tenantID != pilot.TenantID || types.CallerFromContext(ctx).TenantID != pilot.TenantID {
		return nil, apperrors.NewForbiddenError("Invalid document pilot scope")
	}
	for _, id := range kbIDs {
		if id != pilot.KnowledgeBaseID {
			return nil, apperrors.NewForbiddenError("Outside the document pilot knowledge base")
		}
	}
	var selectedTags []string
	for _, scope := range tagScopes {
		if scope.KnowledgeBaseID != pilot.KnowledgeBaseID {
			return nil, apperrors.NewForbiddenError("Outside the document pilot knowledge base")
		}
		selectedTags = append(selectedTags, scope.TagIDs...)
	}

	pilotCtx := types.WithExecutionTenant(ctx, pilot.TenantID)
	docs, err := s.knowledgeService.ListKnowledgeByKnowledgeBaseID(pilotCtx, pilot.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}
	eligible := make([]string, 0, len(docs))
	for _, doc := range docs {
		if pilotDocumentReady(doc) && policy.CheckDocument(ctx, doc, access.DocumentRead) == nil {
			eligible = append(eligible, doc.ID)
		}
	}
	if len(knowledgeIDs) > 0 {
		eligible = intersectStrings(eligible, knowledgeIDs)
	}
	if len(selectedTags) > 0 && len(eligible) > 0 {
		tagged, err := s.knowledgeService.ListKnowledgeIDsByTagIDs(pilotCtx, pilot.TenantID, pilot.KnowledgeBaseID, selectedTags)
		if err != nil {
			return nil, err
		}
		eligible = intersectStrings(eligible, tagged)
	}
	slices.Sort(eligible)
	logger.Infof(ctx, "Document pilot scope kb=%s search_document_ids=%v", pilot.KnowledgeBaseID, eligible)
	if len(eligible) == 0 {
		return nil, nil
	}
	return types.SearchTargets{{
		Type: types.SearchTargetTypeKnowledge, KnowledgeBaseID: pilot.KnowledgeBaseID, TenantID: pilot.TenantID,
		KnowledgeIDs: eligible, ScopeTagIDs: selectedTags,
		DisableRecallThresholds: len(knowledgeIDs) > 0 || len(selectedTags) > 0,
	}}, nil
}
