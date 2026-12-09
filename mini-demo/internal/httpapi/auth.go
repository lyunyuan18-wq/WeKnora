// Package httpapi REST API 与静态页服务(:18080)。
package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"minidemo/internal/store"
)

const tokenSecret = "mini-demo-secret"

func makeToken(uid string) string {
	mac := hmac.New(sha256.New, []byte(tokenSecret))
	mac.Write([]byte(uid))
	return uid + "." + hex.EncodeToString(mac.Sum(nil))[:32]
}

func parseToken(token string) (string, bool) {
	uid, sig, ok := strings.Cut(token, ".")
	if !ok {
		return "", false
	}
	mac := hmac.New(sha256.New, []byte(tokenSecret))
	mac.Write([]byte(uid))
	if !hmac.Equal([]byte(sig), []byte(hex.EncodeToString(mac.Sum(nil))[:32])) {
		return "", false
	}
	return uid, true
}

type ctxKey string

const ctxUser ctxKey = "user"

func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(ctxUser).(*store.User)
	return u
}

func isAdmin(u *store.User) bool {
	for _, r := range u.Roles {
		if r == "admin" {
			return true
		}
	}
	return false
}

func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		uid, ok := parseToken(auth)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "未登录或凭证无效")
			return
		}
		user, err := s.DB.GetUser(r.Context(), uid)
		if err != nil || user == nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "用户不存在")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, user)
		next(w, r.WithContext(ctx))
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": errCode, "message": msg}})
}
