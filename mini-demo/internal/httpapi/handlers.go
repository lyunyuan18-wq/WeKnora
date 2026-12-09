package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"minidemo/internal/acl"
	"minidemo/internal/kb"
	"minidemo/internal/objs"
	"minidemo/internal/qa"
	"minidemo/internal/store"
	"minidemo/internal/wiki"
)

// ---------- 登录 / 用户 ----------

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求体不是合法 JSON")
		return
	}
	user, err := s.DB.GetUser(r.Context(), body.UserID)
	if err != nil || user == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "用户不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": makeToken(user.ID), "user": user})
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.DB.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userFrom(r))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	components := map[string]string{}
	set := func(name string, err error) {
		if err != nil {
			components[name] = "error: " + err.Error()
		} else {
			components[name] = "ok"
		}
	}
	set("pg", s.DB.Ping(ctx))
	set("qdrant", s.Idx.Ping(ctx))
	set("redis", pingRedis(s.Cfg.RedisAddr))
	set("s3", s.Obj.Ping(ctx))
	components["models"] = s.ModelsNote
	status := "ok"
	for _, v := range components {
		if v != "ok" && len(v) > 5 && v[:5] == "error" {
			status = "degraded"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "components": components})
}

// ---------- 文档 ----------

type assetView struct {
	store.Asset
	CanRead  bool            `json:"can_read"`
	Versions []store.Version `json:"versions"`
}

func (s *Server) handleListDocs(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	assets, err := s.DB.ListAssets(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	admin := isAdmin(user)
	out := []assetView{}
	for _, a := range assets {
		canRead := acl.CanRead(user, &a)
		if !admin && !canRead {
			continue
		}
		versions, err := s.DB.VersionsOfAsset(r.Context(), a.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		if versions == nil {
			versions = []store.Version{}
		}
		out = append(out, assetView{Asset: a, CanRead: canRead, Versions: versions})
	}
	writeJSON(w, http.StatusOK, out)
}

func readUpload(r *http.Request) (string, []byte, error) {
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		return "", nil, err
	}
	return objs.SanitizeName(hdr.Filename), data, nil
}

func grantsFromForm(r *http.Request) ([]store.Grant, error) {
	raw := r.FormValue("grants")
	if raw == "" {
		return nil, nil
	}
	var grants []store.Grant
	if err := json.Unmarshal([]byte(raw), &grants); err != nil {
		return nil, err
	}
	return grants, nil
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if !isAdmin(user) {
		writeErr(w, http.StatusForbidden, "forbidden", "仅管理员可上传")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "表单解析失败")
		return
	}
	fileName, data, err := readUpload(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "缺少文件")
		return
	}
	grants, err := grantsFromForm(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "grants JSON 解析失败")
		return
	}
	meta := kb.UploadMeta{
		Title:         r.FormValue("title"),
		Domain:        r.FormValue("domain"),
		EffectiveFrom: r.FormValue("effective_from"),
		EffectiveTo:   r.FormValue("effective_to"),
		Grants:        grants,
	}
	assetID, versionID, err := s.KB.CreateDocument(r.Context(), fileName, data, meta, user.ID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"asset_id": assetID, "version_id": versionID})
}

func (s *Server) handleAddVersion(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if !isAdmin(user) {
		writeErr(w, http.StatusForbidden, "forbidden", "仅管理员可换版")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "表单解析失败")
		return
	}
	fileName, data, err := readUpload(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "缺少文件")
		return
	}
	meta := kb.UploadMeta{
		EffectiveFrom: r.FormValue("effective_from"),
		EffectiveTo:   r.FormValue("effective_to"),
		ReplaceLatest: r.FormValue("replace") == "true",
	}
	versionID, err := s.KB.AddVersion(r.Context(), r.PathValue("id"), fileName, data, meta)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"version_id": versionID})
}

func (s *Server) handleGrants(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	if !isAdmin(user) {
		writeErr(w, http.StatusForbidden, "forbidden", "仅管理员可管理授权")
		return
	}
	var body struct {
		Grants []store.Grant `json:"grants"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求体不是合法 JSON")
		return
	}
	if err := s.KB.ReplaceGrants(r.Context(), r.PathValue("id"), body.Grants); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- 问答 ----------

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	var body struct {
		Question     string   `json:"question"`
		Mode         string   `json:"mode"`
		BusinessDate string   `json:"business_date"`
		DocIDs       []string `json:"doc_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Question == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "question 必填")
		return
	}
	var bd *time.Time
	if body.BusinessDate != "" {
		t, err := time.ParseInLocation("2006-01-02", body.BusinessDate, time.Local)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "business_date 格式须为 YYYY-MM-DD")
			return
		}
		bd = &t
	}
	var res *qa.Result
	var err error
	if body.Mode == "wiki" {
		res, err = s.QA.AskWiki(r.Context(), user, body.Question, bd)
	} else {
		res, err = s.QA.AskQuick(r.Context(), user, body.Question, bd, body.DocIDs)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- 引用与原件 ----------

func (s *Server) handleCitationOpen(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	versionID := r.URL.Query().Get("version_id")
	chunkID := r.URL.Query().Get("chunk_id")
	notFound := func() { writeErr(w, http.StatusNotFound, "not_found", "该内容不可访问或已撤权") }

	v, err := s.DB.GetVersion(r.Context(), versionID)
	if err != nil || v == nil || v.Status != "published" {
		notFound()
		return
	}
	asset, err := s.DB.GetAsset(r.Context(), v.AssetID)
	if err != nil || asset == nil || !acl.CanRead(user, asset) {
		notFound()
		return
	}
	resp := map[string]any{
		"asset_title": asset.Title, "file_name": v.FileName, "version_no": v.VersionNo,
		"version_id": v.ID, "effective": effectiveText(v), "historical": isHistorical(v),
	}
	if chunkID != "" {
		chunks, err := s.DB.ChunksWithSource(r.Context(), []string{chunkID})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		c, ok := chunks[chunkID]
		if !ok || c.VersionID != v.ID {
			notFound()
			return
		}
		resp["heading_path"] = c.HeadingPath
		resp["page_no"] = c.PageNo
		resp["char_start"] = c.CharStart
		resp["char_end"] = c.CharEnd
		resp["snippet"] = c.Content
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	notFound := func() { writeErr(w, http.StatusNotFound, "not_found", "该内容不可访问或已撤权") }
	v, err := s.DB.GetVersion(r.Context(), r.PathValue("version_id"))
	if err != nil || v == nil || v.Status != "published" {
		notFound()
		return
	}
	asset, err := s.DB.GetAsset(r.Context(), v.AssetID)
	if err != nil || asset == nil || !acl.CanRead(user, asset) {
		notFound()
		return
	}
	data, err := s.Obj.Get(r.Context(), v.ObjectKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "读取原件失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file_name": v.FileName, "content": string(data),
		"asset_title": asset.Title, "version_no": v.VersionNo, "effective": effectiveText(v),
	})
}

func effectiveText(v *store.Version) string {
	from := ""
	if v.EffFrom != nil {
		from = v.EffFrom.Format("2006-01-02")
	}
	to := "至今"
	if v.EffTo != nil {
		to = v.EffTo.AddDate(0, 0, -1).Format("2006-01-02")
	}
	return from + " ~ " + to
}

func isHistorical(v *store.Version) bool {
	now := time.Now()
	if v.EffFrom != nil && now.Before(*v.EffFrom) {
		return true
	}
	if v.EffTo != nil && !now.Before(*v.EffTo) {
		return true
	}
	return false
}

// ---------- Wiki ----------

func (s *Server) handleWikiPages(w http.ResponseWriter, r *http.Request) {
	pages, err := s.WikiReader.VisiblePages(r.Context(), userFrom(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if pages == nil {
		pages = []wiki.PageView{}
	}
	writeJSON(w, http.StatusOK, pages)
}

func (s *Server) handleWikiPage(w http.ResponseWriter, r *http.Request) {
	pv, err := s.WikiReader.PageForUser(r.Context(), userFrom(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if pv == nil {
		writeErr(w, http.StatusNotFound, "not_found", "页面不存在")
		return
	}
	writeJSON(w, http.StatusOK, pv)
}
