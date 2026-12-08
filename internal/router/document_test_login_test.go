package router

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	sessionhandler "github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	documentTestWorkspace = uint64(42)
	documentTestOther     = uint64(43)
	documentTestKB        = "fixture-kb"
	documentTestGate      = "X-WeKnora-Document-Test-Token"
)

type documentTestUsers struct {
	interfaces.UserRepository
	rows map[string]*types.User
}

func (u documentTestUsers) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return u.rows[id], nil
}

func (u documentTestUsers) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	for _, user := range u.rows {
		if user.Email == email {
			return user, nil
		}
	}
	return nil, nil
}

type documentTestTokens struct {
	interfaces.AuthTokenRepository
	rows map[string]types.AuthToken
}

func (r documentTestTokens) CreateToken(_ context.Context, token *types.AuthToken) error {
	r.rows[token.Token] = *token
	return nil
}

func (r documentTestTokens) GetTokenByValue(_ context.Context, token string) (*types.AuthToken, error) {
	row, ok := r.rows[token]
	if !ok {
		return nil, nil
	}
	return &row, nil
}

func (r documentTestTokens) UpdateToken(ctx context.Context, token *types.AuthToken) error {
	return r.CreateToken(ctx, token)
}

type documentTestTenants struct {
	interfaces.TenantService
}

func (documentTestTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "fixture-workspace"}, nil
}

func (s documentTestTenants) GetTenantsByIDs(ctx context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	tenants := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		tenant, err := s.GetTenantByID(ctx, id)
		if err != nil {
			return nil, err
		}
		tenants[id] = tenant
	}
	return tenants, nil
}

type documentTestMembers struct {
	interfaces.TenantMemberService
	rows map[string][]*types.TenantMember
}

func (m documentTestMembers) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, member := range m.rows[userID] {
		if member.TenantID == tenantID {
			return member, nil
		}
	}
	return nil, nil
}

func (m documentTestMembers) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	return m.rows[userID], nil
}

type documentTestKBRepository struct {
	interfaces.KnowledgeBaseRepository
	kb types.KnowledgeBase
}

func (r *documentTestKBRepository) GetKnowledgeBaseByIDAndTenant(_ context.Context, id string, tenantID uint64) (*types.KnowledgeBase, error) {
	if r.kb.ID != id || r.kb.TenantID != tenantID {
		return nil, nil
	}
	return &r.kb, nil
}

type documentTestSessions struct {
	interfaces.SessionRepository
	rows map[string]*types.Session
}

func (s documentTestSessions) Create(_ context.Context, session *types.Session) (*types.Session, error) {
	session.ID = uuid.NewString()
	s.rows[session.ID] = session
	return session, nil
}

func (s documentTestSessions) Get(_ context.Context, tenantID uint64, userID, id string) (*types.Session, error) {
	row := s.rows[id]
	// Match the real repository's visibility for legacy ownerless rows.
	if row == nil || row.TenantID != tenantID || (row.UserID != "" && row.UserID != userID) {
		return nil, apperrors.ErrSessionNotFound
	}
	return row, nil
}

type documentTestFixture struct {
	users    documentTestUsers
	tokens   documentTestTokens
	members  documentTestMembers
	kb       *documentTestKBRepository
	sessions documentTestSessions
}

func (f documentTestFixture) router(cfg *config.Config) *gin.Engine {
	tenantSvc := documentTestTenants{}
	userSvc := service.NewUserService(cfg, f.users, f.tokens, tenantSvc, f.members, nil, f.kb)
	authH := handler.NewAuthHandler(cfg, userSvc, tenantSvc, nil, nil)
	sessionSvc := service.NewSessionService(
		cfg, f.sessions, nil, nil, nil, nil, nil, tenantSvc,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		service.HostSandboxManager{}, nil, nil, nil, nil, nil,
	)
	sessionH := sessionhandler.NewHandler(sessionSvc,
		nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	engine := gin.New()
	engine.Use(middleware.ErrorHandler(), middleware.Auth(tenantSvc, userSvc, f.members, nil, cfg))
	v1 := engine.Group("/api/v1")
	guards := newRBACGuards(cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	v1.Use(guards.apiKeyAuthorizer.Middleware())
	RegisterAuthRoutes(v1, authH, guards)
	RegisterSessionRoutes(v1, sessionH, nil, guards)
	v1.GET("/knowledge-bases/:id/knowledge", func(c *gin.Context) { c.Status(http.StatusOK) })
	return engine
}

func TestDocumentTestLoginHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gate := make([]byte, 32)
	_, err := rand.Read(gate)
	require.NoError(t, err)
	gateToken := hex.EncodeToString(gate)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("FixturePassword12"), bcrypt.MinCost)
	require.NoError(t, err)
	accounts := []config.DocumentTestAccount{
		{UserID: "u-sys", DocumentTestIdentity: types.DocumentTestIdentity{Key: "sys", DisplayName: "System admin", Role: types.DocumentTestSystemAdmin}},
		{UserID: "u-sales-admin", DocumentTestIdentity: types.DocumentTestIdentity{Key: "sales-admin", DisplayName: "Sales admin", Role: types.DocumentTestDepartmentAdmin, Department: types.KnowledgeVisibilitySales}},
		{UserID: "u-sales-user", DocumentTestIdentity: types.DocumentTestIdentity{Key: "sales-user", DisplayName: "Sales user", Role: types.DocumentTestDepartmentUser, Department: types.KnowledgeVisibilitySales}},
		{UserID: "u-board-1", DocumentTestIdentity: types.DocumentTestIdentity{Key: "board-1", DisplayName: "Board 1", Role: types.DocumentTestDepartmentUser, Department: types.KnowledgeVisibilityBoard}},
		{UserID: "u-board-2", DocumentTestIdentity: types.DocumentTestIdentity{Key: "board-2", DisplayName: "Board 2", Role: types.DocumentTestDepartmentUser, Department: types.KnowledgeVisibilityBoard}},
	}
	f := documentTestFixture{
		users:   documentTestUsers{rows: map[string]*types.User{}},
		tokens:  documentTestTokens{rows: map[string]types.AuthToken{}},
		members: documentTestMembers{rows: map[string][]*types.TenantMember{}},
		kb:      &documentTestKBRepository{kb: types.KnowledgeBase{ID: documentTestKB, TenantID: documentTestWorkspace}},
		sessions: documentTestSessions{rows: map[string]*types.Session{
			"legacy": {ID: "legacy", TenantID: documentTestWorkspace},
		}},
	}
	for _, account := range accounts {
		f.users.rows[account.UserID] = &types.User{
			ID: account.UserID, Email: account.Key + "@example.test", Username: account.Key,
			TenantID: documentTestOther, IsActive: true, IsSystemAdmin: account.Role == types.DocumentTestSystemAdmin,
			CanAccessAllTenants: account.Role == types.DocumentTestSystemAdmin, PasswordHash: string(passwordHash),
		}
		f.members.rows[account.UserID] = []*types.TenantMember{
			{UserID: account.UserID, TenantID: documentTestWorkspace, Status: types.TenantMemberStatusActive, Role: types.TenantRoleAdmin},
			{UserID: account.UserID, TenantID: documentTestOther, Status: types.TenantMemberStatusActive, Role: types.TenantRoleAdmin},
		}
	}
	payload, err := json.Marshal(config.DocumentTestConfig{
		TenantID: documentTestWorkspace, KnowledgeBaseID: documentTestKB, Accounts: accounts,
	})
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "identities.json")
	require.NoError(t, os.WriteFile(path, payload, 0o600))
	t.Setenv(config.DocumentTestGateEnv, gateToken)
	t.Setenv(config.DocumentTestConfigEnv, path)
	t.Setenv(config.DocumentTestEnabledEnv, "true")
	pilot, err := config.LoadDocumentTestConfig()
	require.NoError(t, err)

	configFor := func(pilot *config.DocumentTestConfig) *config.Config {
		return &config.Config{
			Auth: &config.AuthConfig{}, Tenant: &config.TenantConfig{EnableCrossTenantAccess: true},
			DocumentTest: pilot,
		}
	}
	engine := f.router(configFor(pilot))
	send := func(engine *gin.Engine, method, path, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			req.Header.Add(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	status := func(w *httptest.ResponseRecorder, expected int) {
		t.Helper()
		require.Equal(t, expected, w.Code, "%s", w.Body.String())
	}
	unmarshal := func(w *httptest.ResponseRecorder, out any) {
		t.Helper()
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
	}
	testLogin := func(key string) *httptest.ResponseRecorder {
		return send(engine, http.MethodPost, "/auth/test-login", `{"identity_key":"`+key+`"}`, documentTestGate, gateToken)
	}
	refresh := func(engine *gin.Engine, token string) *httptest.ResponseRecorder {
		return send(engine, http.MethodPost, "/auth/refresh", `{"refreshToken":"`+token+`"}`)
	}
	read := func(engine *gin.Engine, path, token string, extra ...string) *httptest.ResponseRecorder {
		return send(engine, http.MethodGet, path, "", append([]string{"Authorization", "Bearer " + token}, extra...)...)
	}
	var listed struct {
		Data []map[string]any `json:"data"`
	}
	w := send(engine, http.MethodGet, "/auth/test-identities", "")
	status(w, http.StatusUnauthorized)
	status(send(engine, http.MethodPost, "/auth/test-login", `{"identity_key":"sys"}`), http.StatusUnauthorized)
	w = send(engine, http.MethodGet, "/auth/test-identities", "", documentTestGate, gateToken)
	status(w, http.StatusOK)
	unmarshal(w, &listed)
	require.Len(t, listed.Data, len(accounts))
	for _, identity := range listed.Data {
		require.Len(t, identity, 4)
		for _, k := range []string{"identity_key", "display_name", "role", "department"} {
			require.Contains(t, identity, k)
		}
	}
	initialTokenCount := len(f.tokens.rows)
	status(testLogin("unconfigured"), http.StatusForbidden)
	status(send(engine, http.MethodPost, "/auth/test-login", `{"identity_key":"sys","user_id":"u-board-1"}`, documentTestGate, gateToken), http.StatusBadRequest)
	require.Len(t, f.tokens.rows, initialTokenCount)

	results := map[string]dto.AuthLoginResponse{}
	for _, account := range accounts {
		w := testLogin(account.Key)
		status(w, http.StatusOK)
		var login dto.AuthLoginResponse
		unmarshal(w, &login)
		require.Equal(t, account.UserID, login.User.ID)
		require.Equal(t, account.DocumentTestIdentity, login.DocumentTestIdentity.DocumentTestIdentity)
		require.Len(t, login.Memberships, 1)
		w = read(engine, "/auth/me", login.Token)
		status(w, http.StatusOK)
		var me struct{ Data handler.CurrentUserData }
		unmarshal(w, &me)
		require.Equal(t, account.UserID, me.Data.User.ID)
		require.Equal(t, account.DocumentTestIdentity, me.Data.DocumentTestIdentity.DocumentTestIdentity)
		require.Equal(t, documentTestWorkspace, me.Data.DocumentTestIdentity.TenantID)
		require.Equal(t, documentTestKB, me.Data.DocumentTestIdentity.KnowledgeBaseID)
		require.Len(t, me.Data.Memberships, 1)
		t.Logf("auth/me identity=%s user=%s role=%s department=%q workspace=%d kb=%s", account.Key, me.Data.User.ID,
			me.Data.DocumentTestIdentity.Role, me.Data.DocumentTestIdentity.Department, me.Data.DocumentTestIdentity.TenantID, me.Data.DocumentTestIdentity.KnowledgeBaseID)
		results[account.Key] = login
	}
	sales := results["sales-user"]
	sys := results["sys"]
	status(read(engine, "/auth/me", sys.Token, "X-Tenant-ID", "43"), http.StatusForbidden)
	status(read(engine, "/auth/me", sales.Token, "X-Tenant-ID", "42"), http.StatusOK)
	status(send(engine, http.MethodPost, "/auth/switch-tenant", `{"tenant_id":43}`, "Authorization", "Bearer "+sys.Token), http.StatusForbidden)
	status(read(engine, "/knowledge-bases/other/knowledge", sys.Token), http.StatusForbidden)
	w = send(engine, http.MethodPost, "/sessions", `{"title":"Sales fixture"}`, "Authorization", "Bearer "+sales.Token)
	status(w, http.StatusCreated)
	var created struct{ Data types.Session }
	unmarshal(w, &created)
	require.Equal(t, "u-sales-user", created.Data.UserID)
	status(read(engine, "/sessions/"+created.Data.ID, sales.Token), http.StatusOK)
	status(read(engine, "/sessions/"+created.Data.ID, sys.Token), http.StatusNotFound)
	status(read(engine, "/sessions/legacy", sys.Token), http.StatusNotFound)

	w = refresh(engine, sales.RefreshToken)
	status(w, http.StatusOK)
	var rotated struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	unmarshal(w, &rotated)
	require.NotEqual(t, sales.RefreshToken, rotated.Refresh)
	status(read(engine, "/auth/me", rotated.Access, "X-Tenant-ID", "42"), http.StatusOK)
	status(read(engine, "/auth/me", rotated.Access, "X-Tenant-ID", "43"), http.StatusForbidden)
	status(refresh(engine, sales.RefreshToken), http.StatusUnauthorized)

	f.members.rows["u-board-1"][0].Status = types.TenantMemberStatusSuspended
	status(testLogin("board-1"), http.StatusForbidden)
	status(read(engine, "/auth/me", results["board-1"].Token), http.StatusUnauthorized)
	status(refresh(engine, results["board-1"].RefreshToken), http.StatusUnauthorized)
	f.users.rows["u-board-2"].IsActive = false
	status(testLogin("board-2"), http.StatusForbidden)
	status(read(engine, "/auth/me", results["board-2"].Token), http.StatusUnauthorized)
	status(refresh(engine, results["board-2"].RefreshToken), http.StatusUnauthorized)
	f.kb.kb.TenantID = documentTestOther
	status(testLogin("sys"), http.StatusForbidden)
	status(read(engine, "/auth/me", sys.Token), http.StatusUnauthorized)
	status(refresh(engine, sys.RefreshToken), http.StatusUnauthorized)
	f.kb.kb.TenantID = documentTestWorkspace

	w = send(engine, http.MethodPost, "/auth/login", `{"email":"sales-user@example.test","password":"FixturePassword12"}`)
	status(w, http.StatusOK)
	var regular dto.AuthLoginResponse
	unmarshal(w, &regular)
	require.Nil(t, regular.DocumentTestIdentity)
	t.Setenv(config.DocumentTestEnabledEnv, "")
	disabled, err := config.LoadDocumentTestConfig()
	require.NoError(t, err)
	require.Nil(t, disabled)
	restarted := f.router(configFor(disabled))
	status(send(restarted, http.MethodGet, "/auth/test-identities", "", documentTestGate, gateToken), http.StatusNotFound)
	status(send(restarted, http.MethodPost, "/auth/test-login", `{"identity_key":"sys"}`, documentTestGate, gateToken), http.StatusNotFound)
	status(read(restarted, "/auth/me", sys.Token), http.StatusUnauthorized)
	status(refresh(restarted, sys.RefreshToken), http.StatusUnauthorized)
	status(read(restarted, "/auth/me", rotated.Access), http.StatusUnauthorized)
	status(refresh(restarted, rotated.Refresh), http.StatusUnauthorized)
	status(read(restarted, "/auth/me", regular.Token), http.StatusOK)
	status(refresh(restarted, regular.RefreshToken), http.StatusOK)
	status(send(restarted, http.MethodPost, "/auth/login", `{"email":"sales-user@example.test","password":"FixturePassword12"}`), http.StatusOK)

	t.Setenv(config.DocumentTestEnabledEnv, "true")
	reloaded, err := config.LoadDocumentTestConfig()
	require.NoError(t, err)
	status(read(f.router(configFor(reloaded)), "/auth/me", sys.Token), http.StatusUnauthorized)
}
