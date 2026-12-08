package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/types"
)

const documentTestGateHeader = "X-WeKnora-Document-Test-Token"

func (h *AuthHandler) authorizeDocumentTest(c *gin.Context) *config.DocumentTestConfig {
	c.Header("Cache-Control", "no-store")
	if h.configInfo == nil || h.configInfo.DocumentTest == nil {
		c.Status(http.StatusNotFound)
		return nil
	}
	cfg := h.configInfo.DocumentTest
	if !cfg.GateAllows(c.GetHeader(documentTestGateHeader)) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Document test access requires a valid operator token"})
		return nil
	}
	return cfg
}

func (h *AuthHandler) ListDocumentTestIdentities(c *gin.Context) {
	cfg := h.authorizeDocumentTest(c)
	if cfg == nil {
		return
	}
	identities := make([]types.DocumentTestIdentity, 0, len(cfg.Accounts))
	for _, account := range cfg.Accounts {
		identities = append(identities, account.DocumentTestIdentity)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": identities})
}

func (h *AuthHandler) LoginDocumentTestIdentity(c *gin.Context) {
	if h.authorizeDocumentTest(c) == nil {
		return
	}
	var request struct {
		Key string `json:"identity_key"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	var extra json.RawMessage
	if err := decoder.Decode(&request); err != nil || request.Key == "" || decoder.Decode(&extra) != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Expected a JSON object containing identity_key"})
		return
	}

	login, ok := h.userService.(interface {
		LoginDocumentTest(context.Context, string) (*types.LoginResponse, error)
	})
	if !ok {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	resp, err := login.LoginDocumentTest(c.Request.Context(), request.Key)
	switch {
	case errors.Is(err, service.ErrDocumentTestIdentity):
		c.JSON(http.StatusForbidden, gin.H{"error": "Document test identity is unavailable"})
	case err != nil:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Could not create document test session"})
	default:
		result := dto.NewAuthLoginResponse(resp)
		result.DocumentTestIdentity = resp.User.DocumentTestSession
		c.JSON(http.StatusOK, result)
	}
}
