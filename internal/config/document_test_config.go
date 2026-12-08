package config

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	DocumentTestEnabledEnv = "WEKNORA_DOCUMENT_ACL_POC_ENABLED"
	DocumentTestConfigEnv  = "WEKNORA_DOCUMENT_ACL_POC_CONFIG_FILE"
	DocumentTestGateEnv    = "WEKNORA_DOCUMENT_ACL_POC_GATE_TOKEN"
)

type DocumentTestAccount struct {
	types.DocumentTestIdentity
	UserID string `json:"user_id"`
}

type DocumentTestConfig struct {
	TenantID        uint64                `json:"tenant_id"`
	KnowledgeBaseID string                `json:"knowledge_base_id"`
	Accounts        []DocumentTestAccount `json:"identities"`
	gateToken       []byte
	signingKey      [32]byte
}

// LoadDocumentTestConfig loads the opt-in test fixture and creates a
// process-local signing key so an ordinary deployment rejects pilot JWTs.
func LoadDocumentTestConfig() (*DocumentTestConfig, error) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv(DocumentTestEnabledEnv)), "true") {
		return nil, nil
	}
	gate, err := hex.DecodeString(os.Getenv(DocumentTestGateEnv))
	if err != nil || len(gate) != 32 {
		return nil, fmt.Errorf("%s must contain a random 32-byte token encoded as hex", DocumentTestGateEnv)
	}
	file, err := os.ReadFile(os.Getenv(DocumentTestConfigEnv))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", DocumentTestConfigEnv, err)
	}
	cfg := &DocumentTestConfig{gateToken: gate}
	if err := json.Unmarshal(file, cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", DocumentTestConfigEnv, err)
	}
	if cfg.TenantID == 0 || strings.TrimSpace(cfg.KnowledgeBaseID) == "" || len(cfg.Accounts) == 0 {
		return nil, fmt.Errorf("%s requires a workspace, a knowledge base and at least one identity", DocumentTestConfigEnv)
	}
	keys := make(map[string]bool)
	users := make(map[string]bool)
	for i, account := range cfg.Accounts {
		if strings.TrimSpace(account.Key) == "" || strings.TrimSpace(account.UserID) == "" ||
			strings.TrimSpace(account.DisplayName) == "" || types.IsSyntheticUserID(account.UserID) ||
			keys[account.Key] || users[account.UserID] || !validDocumentTestRole(account) {
			return nil, fmt.Errorf("%s: invalid or duplicate identity at position %d", DocumentTestConfigEnv, i+1)
		}
		keys[account.Key], users[account.UserID] = true, true
	}
	if _, err := rand.Read(cfg.signingKey[:]); err != nil {
		return nil, fmt.Errorf("generate document test signing key: %w", err)
	}
	return cfg, nil
}

func validDocumentTestRole(account DocumentTestAccount) bool {
	switch account.Role {
	case types.DocumentTestSystemAdmin:
		return account.Department == "" || account.Department.IsDepartment()
	case types.DocumentTestDepartmentAdmin, types.DocumentTestDepartmentUser:
		return account.Department.IsDepartment()
	default:
		return false
	}
}

func (c *DocumentTestConfig) GateAllows(header string) bool {
	if len(c.gateToken) != 32 || len(header) != 64 {
		return false
	}
	provided, err := hex.DecodeString(header)
	return err == nil && subtle.ConstantTimeCompare(c.gateToken, provided) == 1
}

func (c *DocumentTestConfig) SigningKey() [32]byte { return c.signingKey }
