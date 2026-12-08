package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

const documentTestIdentityClaim = "document_test_identity"

var ErrDocumentTestIdentity = errors.New("document test identity is unavailable")

func (s *userService) documentTestConfig() *config.DocumentTestConfig {
	if s.config == nil {
		return nil
	}
	return s.config.DocumentTest
}

func (s *userService) authJWTKey(token *jwt.Token) (interface{}, error) {
	if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
		return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
	}
	claims := token.Claims.(jwt.MapClaims)
	if _, test := claims[documentTestIdentityClaim]; test {
		cfg := s.documentTestConfig()
		if cfg == nil || token.Method != jwt.SigningMethodHS256 {
			return nil, ErrDocumentTestIdentity
		}
		key := cfg.SigningKey()
		return key[:], nil
	}
	return []byte(getJwtSecret()), nil
}

func (s *userService) resolveDocumentTestSession(
	ctx context.Context, key string, user *types.User,
) (*types.DocumentTestSession, *types.TenantMember, error) {
	cfg := s.documentTestConfig()
	if cfg == nil || key == "" || user == nil || !user.IsActive || s.memberService == nil || s.knowledgeBaseRepo == nil {
		return nil, nil, ErrDocumentTestIdentity
	}
	for _, account := range cfg.Accounts {
		if account.Key != key || account.UserID != user.ID {
			continue
		}
		if user.IsSystemAdmin != (account.Role == types.DocumentTestSystemAdmin) {
			return nil, nil, ErrDocumentTestIdentity
		}
		member, err := s.memberService.GetMembership(ctx, user.ID, cfg.TenantID)
		if err != nil || member == nil || member.Status != types.TenantMemberStatusActive || !member.Role.IsValid() {
			return nil, nil, ErrDocumentTestIdentity
		}
		kb, err := s.knowledgeBaseRepo.GetKnowledgeBaseByIDAndTenant(ctx, cfg.KnowledgeBaseID, cfg.TenantID)
		if err != nil || kb == nil || kb.ID != cfg.KnowledgeBaseID || kb.TenantID != cfg.TenantID {
			return nil, nil, ErrDocumentTestIdentity
		}
		return &types.DocumentTestSession{
			DocumentTestIdentity: account.DocumentTestIdentity,
			TenantID:             cfg.TenantID,
			KnowledgeBaseID:      cfg.KnowledgeBaseID,
			WorkspaceRole:        member.Role,
		}, member, nil
	}
	return nil, nil, ErrDocumentTestIdentity
}

func (s *userService) LoginDocumentTest(ctx context.Context, key string) (*types.LoginResponse, error) {
	cfg := s.documentTestConfig()
	if cfg == nil || key == "" {
		return nil, ErrDocumentTestIdentity
	}
	for _, account := range cfg.Accounts {
		if account.Key != key {
			continue
		}
		user, err := s.userRepo.GetUserByID(ctx, account.UserID)
		if err != nil {
			return nil, ErrDocumentTestIdentity
		}
		binding, member, err := s.resolveDocumentTestSession(ctx, key, user)
		if err != nil {
			return nil, err
		}
		tenant, err := s.tenantService.GetTenantByID(ctx, binding.TenantID)
		if err != nil || tenant == nil {
			return nil, ErrDocumentTestIdentity
		}
		sessionUser := *user
		sessionUser.DocumentTestSession = binding
		sessionUser.CanAccessAllTenants = false
		sessionUser.Tenant = nil
		access, refresh, err := s.generateTokensForTenant(ctx, &sessionUser, binding.TenantID)
		if err != nil {
			return nil, err
		}
		return &types.LoginResponse{
			Success:      true,
			User:         &sessionUser,
			ActiveTenant: tenant,
			Memberships:  []types.Membership{{TenantID: tenant.ID, TenantName: tenant.Name, Role: member.Role}},
			Token:        access,
			RefreshToken: refresh,
		}, nil
	}
	return nil, ErrDocumentTestIdentity
}
