// Package store 提供 mini-demo 全部 PostgreSQL 访问(pgx)。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type User struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Dept      string   `json:"dept"`
	Roles     []string `json:"roles"`
	Clearance int      `json:"clearance"`
}

type Grant struct {
	SubjectType string `json:"subject_type"` // all / dept / role / user
	SubjectID   string `json:"subject_id"`
	Effect      string `json:"effect"` // allow / deny
}

// DeriveSecurityLevel 由可见范围推导密级:存在「全员允许」即公开(1),否则内部(2)。
// 密级是可见范围的派生属性,不再单独填写,避免与授权规则冲突(demo 简化,见 SPEC §15)。
func DeriveSecurityLevel(grants []Grant) int {
	for _, g := range grants {
		if g.Effect == "allow" && g.SubjectType == "all" {
			return 1
		}
	}
	return 2
}

type Asset struct {
	ID            string    `json:"asset_id"`
	Title         string    `json:"title"`
	Domain        string    `json:"knowledge_domain"`
	SecurityLevel int       `json:"security_level"`
	OwnerID       string    `json:"owner_id"`
	CreatedAt     time.Time `json:"created_at"`
	Grants        []Grant   `json:"grants"`
}

type Version struct {
	ID               string     `json:"version_id"`
	AssetID          string     `json:"asset_id"`
	VersionNo        int        `json:"version_no"`
	FileName         string     `json:"file_name"`
	ObjectKey        string     `json:"object_key"`
	Status           string     `json:"status"`
	FailReason       string     `json:"fail_reason,omitempty"`
	IndexBuildID     string     `json:"index_build_id"`
	EffFrom          *time.Time `json:"eff_from"`
	EffTo            *time.Time `json:"eff_to"` // 排他上界;nil=无限
	ReplaceVersionID string     `json:"replace_version_id,omitempty"`
	PublishedAt      *time.Time `json:"published_at"`
	CreatedAt        time.Time  `json:"created_at"`
}

type Chunk struct {
	ID          string `json:"chunk_id"`
	VersionID   string `json:"version_id"`
	Seq         int    `json:"seq"`
	HeadingPath string `json:"heading_path"`
	Content     string `json:"content"`
	PageNo      *int   `json:"page_no"`
	CharStart   int    `json:"char_start"`
	CharEnd     int    `json:"char_end"`
}

// ChunkWithSource 拼接了版本与资产信息的切片(问答证据用)。
type ChunkWithSource struct {
	Chunk
	AssetID    string `json:"asset_id"`
	AssetTitle string `json:"asset_title"`
	VersionNo  int    `json:"version_no"`
	Status     string `json:"status"`
}

type Job struct {
	ID        int64
	Type      string
	Payload   []byte
	DedupeKey string
}

type WikiPage struct {
	ID                string  `json:"page_id"`
	Domain            string  `json:"knowledge_domain"`
	ScopeKey          string  `json:"reader_scope_key"`
	SecurityLevel     int     `json:"security_level"`
	CurrentRevisionID *string `json:"current_revision_id"`
}

type WikiRevision struct {
	ID               string    `json:"revision_id"`
	PageID           string    `json:"page_id"`
	RevNo            int       `json:"rev_no"`
	Title            string    `json:"title"`
	Aliases          []string  `json:"aliases"`
	Summary          string    `json:"summary"`
	BodyMD           string    `json:"body_md"`
	SourceVersionIDs []string  `json:"source_version_ids"`
	GrantsHash       string    `json:"grants_hash"`
	CreatedAt        time.Time `json:"created_at"`
}

type DB struct{ Pool *pgxpool.Pool }

func New(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if err = pool.Ping(ctx); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("连接 PostgreSQL 失败: %w", err)
		}
		time.Sleep(2 * time.Second)
	}
	return &DB{Pool: pool}, nil
}

func (db *DB) Ping(ctx context.Context) error { return db.Pool.Ping(ctx) }

// ---------- users ----------

func (db *DB) UpsertUser(ctx context.Context, u User) error {
	_, err := db.Pool.Exec(ctx, `INSERT INTO users(id,name,dept,roles,clearance) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT(id) DO UPDATE SET name=$2,dept=$3,roles=$4,clearance=$5`,
		u.ID, u.Name, u.Dept, u.Roles, u.Clearance)
	return err
}

func (db *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id,name,dept,roles,clearance FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Dept, &u.Roles, &u.Clearance); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (db *DB) GetUser(ctx context.Context, id string) (*User, error) {
	var u User
	err := db.Pool.QueryRow(ctx, `SELECT id,name,dept,roles,clearance FROM users WHERE id=$1`, id).
		Scan(&u.ID, &u.Name, &u.Dept, &u.Roles, &u.Clearance)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

// ---------- assets / versions ----------

const versionCols = `v.id::text, v.asset_id::text, v.version_no, v.file_name, v.object_key, v.status,
	COALESCE(v.fail_reason,''), v.index_build_id::text, lower(v.effective), upper(v.effective),
	COALESCE(v.replace_version_id::text,''), v.published_at, v.created_at`

func scanVersion(row interface{ Scan(...any) error }) (*Version, error) {
	var v Version
	err := row.Scan(&v.ID, &v.AssetID, &v.VersionNo, &v.FileName, &v.ObjectKey, &v.Status,
		&v.FailReason, &v.IndexBuildID, &v.EffFrom, &v.EffTo, &v.ReplaceVersionID, &v.PublishedAt, &v.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// CreateDocument 一个事务写入资产、首个版本、授权与 outbox 任务。
func (db *DB) CreateDocument(ctx context.Context, a *Asset, v *Version, jobType string, jobPayload []byte, dedupeKey string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO assets(id,title,knowledge_domain,security_level,owner_id) VALUES($1::uuid,$2,$3,$4,$5)`,
		a.ID, a.Title, a.Domain, a.SecurityLevel, a.OwnerID); err != nil {
		return err
	}
	if err = insertVersion(ctx, tx, v); err != nil {
		return err
	}
	if err = insertGrants(ctx, tx, a.ID, a.Grants); err != nil {
		return err
	}
	if err = insertJob(ctx, tx, jobType, jobPayload, dedupeKey); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertVersion(ctx context.Context, tx pgx.Tx, v *Version) error {
	var replace any
	if v.ReplaceVersionID != "" {
		replace = v.ReplaceVersionID
	}
	return tx.QueryRow(ctx, `INSERT INTO asset_versions(id,asset_id,version_no,file_name,object_key,status,index_build_id,effective,replace_version_id)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,'processing',$6::uuid,daterange($7::date,$8::date),$9::uuid) RETURNING created_at`,
		v.ID, v.AssetID, v.VersionNo, v.FileName, v.ObjectKey, v.IndexBuildID,
		v.EffFrom, v.EffTo, replace).Scan(&v.CreatedAt)
}

func insertGrants(ctx context.Context, tx pgx.Tx, assetID string, grants []Grant) error {
	for _, g := range grants {
		if _, err := tx.Exec(ctx, `INSERT INTO doc_grants(asset_id,subject_type,subject_id,effect) VALUES($1::uuid,$2,$3,$4)
			ON CONFLICT DO NOTHING`, assetID, g.SubjectType, g.SubjectID, g.Effect); err != nil {
			return err
		}
	}
	return nil
}

func insertJob(ctx context.Context, tx pgx.Tx, jobType string, payload []byte, dedupeKey string) error {
	_, err := tx.Exec(ctx, `INSERT INTO jobs(type,payload,dedupe_key) VALUES($1,$2,$3)`, jobType, payload, dedupeKey)
	return err
}

// AddVersion 计算新 version_no 并写入版本 + outbox 任务。
func (db *DB) AddVersion(ctx context.Context, v *Version, jobType string, jobPayload []byte, dedupeKey string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT 1 FROM assets WHERE id=$1::uuid FOR UPDATE`, v.AssetID); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_no),0)+1 FROM asset_versions v WHERE asset_id=$1::uuid`, v.AssetID).
		Scan(&v.VersionNo); err != nil {
		return err
	}
	if err = insertVersion(ctx, tx, v); err != nil {
		return err
	}
	if err = insertJob(ctx, tx, jobType, jobPayload, dedupeKey); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReplaceGrants 全量替换授权,同事务登记 wiki:sync 事件。
func (db *DB) ReplaceGrants(ctx context.Context, assetID, domain string, grants []Grant) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM doc_grants WHERE asset_id=$1::uuid`, assetID); err != nil {
		return err
	}
	if err = insertGrants(ctx, tx, assetID, grants); err != nil {
		return err
	}
	// 密级是可见范围的派生属性,授权变更后同步刷新
	if _, err = tx.Exec(ctx, `UPDATE assets SET security_level=$2 WHERE id=$1::uuid`,
		assetID, DeriveSecurityLevel(grants)); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"domain": domain})
	if err = insertJob(ctx, tx, "wiki:sync", payload, wikiSyncKey(domain)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (db *DB) Grants(ctx context.Context, assetID string) ([]Grant, error) {
	rows, err := db.Pool.Query(ctx, `SELECT subject_type,subject_id,effect FROM doc_grants WHERE asset_id=$1::uuid ORDER BY id`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		var g Grant
		if err := rows.Scan(&g.SubjectType, &g.SubjectID, &g.Effect); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (db *DB) GetAsset(ctx context.Context, id string) (*Asset, error) {
	var a Asset
	err := db.Pool.QueryRow(ctx, `SELECT id::text,title,knowledge_domain,security_level,owner_id,created_at FROM assets WHERE id=$1::uuid`, id).
		Scan(&a.ID, &a.Title, &a.Domain, &a.SecurityLevel, &a.OwnerID, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.Grants, err = db.Grants(ctx, a.ID)
	return &a, err
}

func (db *DB) ListAssets(ctx context.Context) ([]Asset, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id::text,title,knowledge_domain,security_level,owner_id,created_at FROM assets ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		var a Asset
		if err := rows.Scan(&a.ID, &a.Title, &a.Domain, &a.SecurityLevel, &a.OwnerID, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Grants, err = db.Grants(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (db *DB) VersionsOfAsset(ctx context.Context, assetID string) ([]Version, error) {
	rows, err := db.Pool.Query(ctx, `SELECT `+versionCols+` FROM asset_versions v WHERE asset_id=$1::uuid ORDER BY version_no DESC`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (db *DB) GetVersion(ctx context.Context, id string) (*Version, error) {
	v, err := scanVersion(db.Pool.QueryRow(ctx, `SELECT `+versionCols+` FROM asset_versions v WHERE id=$1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// PickVersion 按业务日期选版:该日唯一适用的已发布版本。
func (db *DB) PickVersion(ctx context.Context, assetID string, date time.Time) (*Version, error) {
	v, err := scanVersion(db.Pool.QueryRow(ctx, `SELECT `+versionCols+` FROM asset_versions v
		WHERE v.asset_id=$1::uuid AND v.status='published' AND v.effective @> $2::date
		ORDER BY lower(v.effective) DESC LIMIT 1`, assetID, date.Format("2006-01-02")))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// LatestPublishedVersion 返回资产当前最新的已发布版本(按生效起点)。
func (db *DB) LatestPublishedVersion(ctx context.Context, assetID string) (*Version, error) {
	v, err := scanVersion(db.Pool.QueryRow(ctx, `SELECT `+versionCols+` FROM asset_versions v
		WHERE v.asset_id=$1::uuid AND v.status='published' ORDER BY lower(v.effective) DESC NULLS LAST LIMIT 1`, assetID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// PublishedSourcesByDomain Wiki 合成用:某知识域全部已发布版本 + 资产 + 授权。
type PublishedSource struct {
	Version Version
	Asset   Asset
	Grants  []Grant
}

func (db *DB) PublishedSourcesByDomain(ctx context.Context, domain string) ([]PublishedSource, error) {
	rows, err := db.Pool.Query(ctx, `SELECT `+versionCols+`, a.id::text,a.title,a.knowledge_domain,a.security_level,a.owner_id,a.created_at
		FROM asset_versions v JOIN assets a ON a.id=v.asset_id
		WHERE a.knowledge_domain=$1 AND v.status='published' ORDER BY v.published_at`, domain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishedSource
	for rows.Next() {
		var s PublishedSource
		if err := rows.Scan(&s.Version.ID, &s.Version.AssetID, &s.Version.VersionNo, &s.Version.FileName,
			&s.Version.ObjectKey, &s.Version.Status, &s.Version.FailReason, &s.Version.IndexBuildID,
			&s.Version.EffFrom, &s.Version.EffTo, &s.Version.ReplaceVersionID, &s.Version.PublishedAt, &s.Version.CreatedAt,
			&s.Asset.ID, &s.Asset.Title, &s.Asset.Domain, &s.Asset.SecurityLevel, &s.Asset.OwnerID, &s.Asset.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Grants, err = db.Grants(ctx, out[i].Asset.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PublishVersion 发布事务(方案 §4.6 简化):锁资产已发布版本,按 replace 截断旧版,
// 校验无重叠后置 published 并登记 wiki:sync。返回 (domain, 业务失败原因, error)。
func (db *DB) PublishVersion(ctx context.Context, versionID string) (string, string, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)

	var v Version
	err = tx.QueryRow(ctx, `SELECT `+versionCols+` FROM asset_versions v WHERE id=$1::uuid FOR UPDATE`, versionID).
		Scan(&v.ID, &v.AssetID, &v.VersionNo, &v.FileName, &v.ObjectKey, &v.Status,
			&v.FailReason, &v.IndexBuildID, &v.EffFrom, &v.EffTo, &v.ReplaceVersionID, &v.PublishedAt, &v.CreatedAt)
	if err != nil {
		return "", "", err
	}
	if v.Status != "processing" {
		return "", "", nil // 幂等:已发布或已失败
	}
	var domain string
	if err = tx.QueryRow(ctx, `SELECT knowledge_domain FROM assets WHERE id=$1::uuid`, v.AssetID).Scan(&domain); err != nil {
		return "", "", err
	}

	// 锁定同资产全部已发布版本
	rows, err := tx.Query(ctx, `SELECT id::text, version_no, lower(effective), upper(effective)
		FROM asset_versions v WHERE asset_id=$1::uuid AND status='published' FOR UPDATE`, v.AssetID)
	if err != nil {
		return "", "", err
	}
	type pub struct {
		id       string
		no       int
		from, to *time.Time
	}
	var pubs []pub
	for rows.Next() {
		var p pub
		if err := rows.Scan(&p.id, &p.no, &p.from, &p.to); err != nil {
			rows.Close()
			return "", "", err
		}
		pubs = append(pubs, p)
	}
	rows.Close()

	// 按批准的替换关系截断旧版
	if v.ReplaceVersionID != "" && v.EffFrom != nil {
		for i := range pubs {
			p := &pubs[i]
			if p.id != v.ReplaceVersionID || p.from == nil {
				continue
			}
			overlap := (p.to == nil || v.EffFrom.Before(*p.to)) && !v.EffFrom.Before(*p.from)
			if overlap && v.EffFrom.After(*p.from) {
				if _, err = tx.Exec(ctx, `UPDATE asset_versions SET effective=daterange(lower(effective), $2::date) WHERE id=$1::uuid`,
					p.id, v.EffFrom.Format("2006-01-02")); err != nil {
					return "", "", err
				}
				p.to = v.EffFrom
			}
		}
	}

	// 重叠校验
	failReason := ""
	if v.EffFrom != nil {
		for _, p := range pubs {
			overlap := (p.to == nil || v.EffFrom.Before(*p.to)) && (v.EffTo == nil || p.from == nil || p.from.Before(*v.EffTo))
			if overlap {
				failReason = fmt.Sprintf("版本区间冲突:与已发布版本 V%d 生效区间重叠", p.no)
				break
			}
		}
	}
	if failReason != "" {
		if _, err = tx.Exec(ctx, `UPDATE asset_versions SET status='failed', fail_reason=$2 WHERE id=$1::uuid`, v.ID, failReason); err != nil {
			return "", "", err
		}
		return domain, failReason, tx.Commit(ctx)
	}

	if _, err = tx.Exec(ctx, `UPDATE asset_versions SET status='published', published_at=now() WHERE id=$1::uuid`, v.ID); err != nil {
		return "", "", err
	}
	payload, _ := json.Marshal(map[string]string{"domain": domain})
	if err = insertJob(ctx, tx, "wiki:sync", payload, wikiSyncKey(domain)); err != nil {
		return "", "", err
	}
	return domain, "", tx.Commit(ctx)
}

func (db *DB) MarkVersionFailed(ctx context.Context, versionID, reason string) error {
	_, err := db.Pool.Exec(ctx, `UPDATE asset_versions SET status='failed', fail_reason=$2 WHERE id=$1::uuid AND status='processing'`, versionID, reason)
	return err
}

// ---------- chunks / terms ----------

func (db *DB) InsertChunks(ctx context.Context, chunks []Chunk) error {
	_, err := db.Pool.CopyFrom(ctx, pgx.Identifier{"chunks"},
		[]string{"id", "version_id", "seq", "heading_path", "content", "page_no", "char_start", "char_end"},
		pgx.CopyFromSlice(len(chunks), func(i int) ([]any, error) {
			c := chunks[i]
			return []any{c.ID, c.VersionID, c.Seq, c.HeadingPath, c.Content, c.PageNo, c.CharStart, c.CharEnd}, nil
		}))
	return err
}

func (db *DB) ChunksByVersion(ctx context.Context, versionID string) ([]Chunk, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id::text,version_id::text,seq,heading_path,content,page_no,char_start,char_end
		FROM chunks WHERE version_id=$1::uuid ORDER BY seq`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Chunk
	for rows.Next() {
		var c Chunk
		if err := rows.Scan(&c.ID, &c.VersionID, &c.Seq, &c.HeadingPath, &c.Content, &c.PageNo, &c.CharStart, &c.CharEnd); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChunksWithSource 按 ID 批量取切片并拼接版本/资产信息(问答证据)。
func (db *DB) ChunksWithSource(ctx context.Context, ids []string) (map[string]ChunkWithSource, error) {
	rows, err := db.Pool.Query(ctx, `SELECT c.id::text,c.version_id::text,c.seq,c.heading_path,c.content,c.page_no,c.char_start,c.char_end,
		a.id::text,a.title,v.version_no,v.status
		FROM chunks c JOIN asset_versions v ON v.id=c.version_id JOIN assets a ON a.id=v.asset_id
		WHERE c.id = ANY($1::text[]::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ChunkWithSource{}
	for rows.Next() {
		var c ChunkWithSource
		if err := rows.Scan(&c.ID, &c.VersionID, &c.Seq, &c.HeadingPath, &c.Content, &c.PageNo, &c.CharStart, &c.CharEnd,
			&c.AssetID, &c.AssetTitle, &c.VersionNo, &c.Status); err != nil {
			return nil, err
		}
		out[c.ID] = c
	}
	return out, rows.Err()
}

func (db *DB) ChunkCount(ctx context.Context) (int, error) {
	var n int
	err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM chunks`).Scan(&n)
	return n, err
}

// EnsureTerms 登记新词项并返回 term→term_id 映射。
func (db *DB) EnsureTerms(ctx context.Context, terms []string) (map[string]int64, error) {
	if len(terms) == 0 {
		return map[string]int64{}, nil
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO term_dict(term,term_id)
		SELECT t, nextval('term_dict_id_seq') FROM unnest($1::text[]) AS t ON CONFLICT (term) DO NOTHING`, terms); err != nil {
		return nil, err
	}
	rows, err := db.Pool.Query(ctx, `SELECT term, term_id FROM term_dict WHERE term = ANY($1::text[])`, terms)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var t string
		var id int64
		if err := rows.Scan(&t, &id); err != nil {
			return nil, err
		}
		out[t] = id
	}
	return out, rows.Err()
}

// TermStats 返回词项 id 与 df(查询侧 IDF 用);不存在的词项不在返回中。
func (db *DB) TermStats(ctx context.Context, terms []string) (map[string][2]int64, error) {
	rows, err := db.Pool.Query(ctx, `SELECT term, term_id, df FROM term_dict WHERE term = ANY($1::text[])`, terms)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][2]int64{}
	for rows.Next() {
		var t string
		var id, df int64
		if err := rows.Scan(&t, &id, &df); err != nil {
			return nil, err
		}
		out[t] = [2]int64{id, df}
	}
	return out, rows.Err()
}

// BumpDF 按词频计数批量 df+=cnt(ids 与 counts 等长对应)。
func (db *DB) BumpDF(ctx context.Context, tx pgx.Tx, termIDs []int64, counts []int) error {
	if len(termIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE term_dict t SET df = t.df + u.cnt
		FROM (SELECT unnest($1::bigint[]) AS tid, unnest($2::int[]) AS cnt) u
		WHERE t.term_id = u.tid`, termIDs, counts)
	return err
}

// ReplaceChunksWithDF 一个事务内重建某版本的切片(重试幂等)并更新词项 df。
func (db *DB) ReplaceChunksWithDF(ctx context.Context, versionID string, chunks []Chunk, dfTermIDs []int64, dfCounts []int) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM chunks WHERE version_id=$1::uuid`, versionID); err != nil {
		return err
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"chunks"},
		[]string{"id", "version_id", "seq", "heading_path", "content", "page_no", "char_start", "char_end"},
		pgx.CopyFromSlice(len(chunks), func(i int) ([]any, error) {
			c := chunks[i]
			return []any{c.ID, c.VersionID, c.Seq, c.HeadingPath, c.Content, c.PageNo, c.CharStart, c.CharEnd}, nil
		}))
	if err != nil {
		return err
	}
	if err = db.BumpDF(ctx, tx, dfTermIDs, dfCounts); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---------- jobs (outbox) ----------

// ClaimPendingJobs 在一个事务中取出待投递任务并回调投递,成功后标记 dispatched。
func (db *DB) ClaimPendingJobs(ctx context.Context, limit int, deliver func(Job) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,type,payload,dedupe_key FROM jobs WHERE status='pending' ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return err
	}
	var jobs []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Type, &j.Payload, &j.DedupeKey); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if len(jobs) == 0 {
		return tx.Commit(ctx)
	}
	for _, j := range jobs {
		if err := deliver(j); err != nil {
			return err // 回滚,下轮补投
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET status='dispatched', dispatched_at=now() WHERE id=$1`, j.ID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ---------- wiki ----------

func (db *DB) GetOrCreatePage(ctx context.Context, domain, scopeKey string, level int) (*WikiPage, error) {
	if _, err := db.Pool.Exec(ctx, `INSERT INTO wiki_pages(id,knowledge_domain,reader_scope_key,security_level)
		VALUES(gen_random_uuid(),$1,$2,$3) ON CONFLICT (knowledge_domain,reader_scope_key) DO NOTHING`, domain, scopeKey, level); err != nil {
		return nil, err
	}
	var p WikiPage
	err := db.Pool.QueryRow(ctx, `SELECT id::text,knowledge_domain,reader_scope_key,security_level,current_revision_id::text
		FROM wiki_pages WHERE knowledge_domain=$1 AND reader_scope_key=$2`, domain, scopeKey).
		Scan(&p.ID, &p.Domain, &p.ScopeKey, &p.SecurityLevel, &p.CurrentRevisionID)
	return &p, err
}

func (db *DB) PagesByDomain(ctx context.Context, domain string) ([]WikiPage, error) {
	rows, err := db.Pool.Query(ctx, `SELECT id::text,knowledge_domain,reader_scope_key,security_level,current_revision_id::text
		FROM wiki_pages WHERE knowledge_domain=$1`, domain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WikiPage
	for rows.Next() {
		var p WikiPage
		if err := rows.Scan(&p.ID, &p.Domain, &p.ScopeKey, &p.SecurityLevel, &p.CurrentRevisionID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (db *DB) GetPage(ctx context.Context, id string) (*WikiPage, error) {
	var p WikiPage
	err := db.Pool.QueryRow(ctx, `SELECT id::text,knowledge_domain,reader_scope_key,security_level,current_revision_id::text
		FROM wiki_pages WHERE id=$1::uuid`, id).Scan(&p.ID, &p.Domain, &p.ScopeKey, &p.SecurityLevel, &p.CurrentRevisionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

const revisionCols = `id::text,page_id::text,rev_no,title,aliases,summary,body_md,source_version_ids::text[],grants_hash,created_at`

func (db *DB) GetRevision(ctx context.Context, id string) (*WikiRevision, error) {
	var r WikiRevision
	err := db.Pool.QueryRow(ctx, `SELECT `+revisionCols+` FROM wiki_revisions WHERE id=$1::uuid`, id).
		Scan(&r.ID, &r.PageID, &r.RevNo, &r.Title, &r.Aliases, &r.Summary, &r.BodyMD, &r.SourceVersionIDs, &r.GrantsHash, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// InsertRevisionAndSetCurrent 写入新修订(rev_no 自增)并切换页面当前修订。
func (db *DB) InsertRevisionAndSetCurrent(ctx context.Context, r *WikiRevision) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = tx.QueryRow(ctx, `INSERT INTO wiki_revisions(id,page_id,rev_no,title,aliases,summary,body_md,source_version_ids,grants_hash)
		VALUES(gen_random_uuid(),$1::uuid,(SELECT COALESCE(MAX(rev_no),0)+1 FROM wiki_revisions WHERE page_id=$1::uuid),$2,$3,$4,$5,$6::text[]::uuid[],$7)
		RETURNING id::text, rev_no`, r.PageID, r.Title, r.Aliases, r.Summary, r.BodyMD, r.SourceVersionIDs, r.GrantsHash).
		Scan(&r.ID, &r.RevNo); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE wiki_pages SET current_revision_id=$2::uuid WHERE id=$1::uuid`, r.PageID, r.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (db *DB) ClearCurrentRevision(ctx context.Context, pageID string) error {
	_, err := db.Pool.Exec(ctx, `UPDATE wiki_pages SET current_revision_id=NULL WHERE id=$1::uuid`, pageID)
	return err
}

// PageWithRevision 目录/阅读用:页面 + 当前修订。
type PageWithRevision struct {
	Page     WikiPage
	Revision *WikiRevision
}

func (db *DB) PagesWithCurrentRevisions(ctx context.Context) ([]PageWithRevision, error) {
	rows, err := db.Pool.Query(ctx, `SELECT p.id::text,p.knowledge_domain,p.reader_scope_key,p.security_level,p.current_revision_id::text,
		r.id::text,r.page_id::text,r.rev_no,r.title,r.aliases,r.summary,r.body_md,r.source_version_ids::text[],r.grants_hash,r.created_at
		FROM wiki_pages p JOIN wiki_revisions r ON r.id = p.current_revision_id ORDER BY p.knowledge_domain, r.title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PageWithRevision
	for rows.Next() {
		var pr PageWithRevision
		var rev WikiRevision
		if err := rows.Scan(&pr.Page.ID, &pr.Page.Domain, &pr.Page.ScopeKey, &pr.Page.SecurityLevel, &pr.Page.CurrentRevisionID,
			&rev.ID, &rev.PageID, &rev.RevNo, &rev.Title, &rev.Aliases, &rev.Summary, &rev.BodyMD, &rev.SourceVersionIDs, &rev.GrantsHash, &rev.CreatedAt); err != nil {
			return nil, err
		}
		pr.Revision = &rev
		out = append(out, pr)
	}
	return out, rows.Err()
}

// ---------- qa_logs ----------

func (db *DB) InsertQALog(ctx context.Context, requestID, userID, mode, question string, businessDate *time.Time, result string, meta any) {
	data, _ := json.Marshal(meta)
	var bd any
	if businessDate != nil {
		bd = businessDate.Format("2006-01-02")
	}
	_, _ = db.Pool.Exec(ctx, `INSERT INTO qa_logs(request_id,user_id,mode,question,business_date,result,meta)
		VALUES($1::uuid,$2,$3,$4,$5::date,$6,$7)`, requestID, userID, mode, question, bd, result, data)
}

// wikiSyncKey 每次 wiki 同步事件使用唯一键:同一 domain 的多次同步是不同事件
// (版本发布/授权变更各触发一次),不能用固定键,否则 Asynq 的 TaskID 去重会把后续事件吞掉。
func wikiSyncKey(domain string) string {
	return fmt.Sprintf("wiki:sync:%s:%d", domain, time.Now().UnixNano())
}
