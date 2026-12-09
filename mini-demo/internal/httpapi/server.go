package httpapi

import (
	"io/fs"
	"net"
	"net/http"
	"time"

	"minidemo/internal/config"
	"minidemo/internal/embed"
	"minidemo/internal/index"
	"minidemo/internal/kb"
	"minidemo/internal/objs"
	"minidemo/internal/qa"
	"minidemo/internal/store"
	"minidemo/internal/wiki"
)

type Server struct {
	Cfg        *config.Config
	DB         *store.DB
	KB         *kb.Service
	QA         *qa.Services
	WikiReader *wiki.Reader
	Obj        *objs.Store
	Idx        *index.Client
	Emb        *embed.Client
	ModelsNote string
}

func (s *Server) Handler(webFS fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("GET /api/users", s.handleUsers)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.Handle("GET /api/me", s.auth(s.handleMe))
	mux.Handle("GET /api/docs", s.auth(s.handleListDocs))
	mux.Handle("POST /api/docs", s.auth(s.handleUpload))
	mux.Handle("POST /api/docs/{id}/versions", s.auth(s.handleAddVersion))
	mux.Handle("POST /api/docs/{id}/grants", s.auth(s.handleGrants))
	mux.Handle("POST /api/chat", s.auth(s.handleChat))
	mux.Handle("GET /api/citations/open", s.auth(s.handleCitationOpen))
	mux.Handle("GET /api/files/{version_id}", s.auth(s.handleFile))
	mux.Handle("GET /api/wiki/pages", s.auth(s.handleWikiPages))
	mux.Handle("GET /api/wiki/pages/{id}", s.auth(s.handleWikiPage))
	mux.Handle("/", http.FileServerFS(webFS))
	return mux
}

// pingRedis 原生 RESP PING(避免额外依赖)。
func pingRedis(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("PING\r\n")); err != nil {
		return err
	}
	buf := make([]byte, 16)
	n, err := conn.Read(buf)
	if err != nil {
		return err
	}
	if n < 1 || buf[0] != '+' {
		return err
	}
	return nil
}
