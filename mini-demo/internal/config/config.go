// Package config 加载 mini-demo 运行配置,含从 8080 WeKnora 实例 models 表复用模型的逻辑。
package config

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type ModelConf struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

type ModelsFile struct {
	Chat      ModelConf `json:"chat"`
	Embedding ModelConf `json:"embedding"`
	Rerank    ModelConf `json:"rerank"`
}

type Config struct {
	Port        string
	PGDSN       string
	RedisAddr   string
	QdrantAddr  string
	S3Endpoint  string
	S3AK        string
	S3SK        string
	S3Bucket    string
	ModelsFile  string
	ModelSource string

	Chat      ModelConf
	Embedding ModelConf
	Rerank    ModelConf

	RerankTimeoutMS int
	RerankTopN      int
	RecallLimit     int
	EvidenceN       int
	AvgDL           int
	Seed            bool
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// Load 读取配置;先尝试加载同目录 .env(不覆盖已存在的环境变量)。
func Load() (*Config, error) {
	loadDotEnv(".env")
	cfg := &Config{
		Port:        getenv("MINI_PORT", ":18080"),
		PGDSN:       getenv("MINI_PG_DSN", "postgres://postgres:postgres123!%40%23@127.0.0.1:15432/mini_demo?sslmode=disable"),
		RedisAddr:   getenv("MINI_REDIS_ADDR", "127.0.0.1:16379"),
		QdrantAddr:  strings.TrimRight(getenv("MINI_QDRANT_ADDR", "http://127.0.0.1:16333"), "/"),
		S3Endpoint:  getenv("MINI_S3_ENDPOINT", "http://127.0.0.1:18333"),
		S3AK:        getenv("MINI_S3_AK", "weknora-step0-s3"),
		S3SK:        getenv("MINI_S3_SK", "c9c12fc42be248bc926e1a746bc4bd11"),
		S3Bucket:    getenv("MINI_S3_BUCKET", "mini-demo"),
		ModelsFile:  getenv("MINI_MODELS_FILE", "models.json"),
		ModelSource: getenv("MINI_MODEL_SOURCE", "file"),

		RerankTimeoutMS: getenvInt("MINI_RERANK_TIMEOUT_MS", 10000),
		RerankTopN:      getenvInt("MINI_RERANK_TOP_N", 8),
		RecallLimit:     getenvInt("MINI_RECALL_LIMIT", 20),
		EvidenceN:       getenvInt("MINI_EVIDENCE_N", 6),
		AvgDL:           getenvInt("MINI_AVG_DL", 256),
		Seed:            getenv("MINI_SEED", "0") == "1",
	}
	if err := cfg.loadModels(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) loadModels() error {
	switch c.ModelSource {
	case "env":
		c.Chat = ModelConf{getenv("MINI_CHAT_BASE_URL", ""), getenv("MINI_CHAT_API_KEY", ""), getenv("MINI_CHAT_MODEL", "")}
		c.Embedding = ModelConf{getenv("MINI_EMBED_BASE_URL", ""), getenv("MINI_EMBED_API_KEY", ""), getenv("MINI_EMBED_MODEL", "")}
		c.Rerank = ModelConf{getenv("MINI_RERANK_BASE_URL", ""), getenv("MINI_RERANK_API_KEY", ""), getenv("MINI_RERANK_MODEL", "")}
	case "weknora-db":
		if err := c.loadModelsFromWeknoraDB(); err != nil {
			return err
		}
	default: // file
		data, err := os.ReadFile(c.ModelsFile)
		if err != nil {
			return fmt.Errorf("读取 models 文件 %s 失败: %w(可用 scripts/fetch-models.sh 生成,或 MINI_MODEL_SOURCE=env 显式配置)", c.ModelsFile, err)
		}
		var mf ModelsFile
		if err := json.Unmarshal(data, &mf); err != nil {
			return fmt.Errorf("解析 models 文件失败: %w", err)
		}
		c.Chat, c.Embedding, c.Rerank = mf.Chat, mf.Embedding, mf.Rerank
	}
	// env 显式值优先覆盖
	if v := getenv("MINI_CHAT_BASE_URL", ""); v != "" {
		c.Chat = ModelConf{v, getenv("MINI_CHAT_API_KEY", c.Chat.APIKey), getenv("MINI_CHAT_MODEL", c.Chat.Model)}
	}
	if v := getenv("MINI_EMBED_BASE_URL", ""); v != "" {
		c.Embedding = ModelConf{v, getenv("MINI_EMBED_API_KEY", c.Embedding.APIKey), getenv("MINI_EMBED_MODEL", c.Embedding.Model)}
	}
	if v := getenv("MINI_RERANK_BASE_URL", ""); v != "" {
		c.Rerank = ModelConf{v, getenv("MINI_RERANK_API_KEY", c.Rerank.APIKey), getenv("MINI_RERANK_MODEL", c.Rerank.Model)}
	}
	if c.Chat.BaseURL == "" || c.Embedding.BaseURL == "" {
		return fmt.Errorf("Chat/Embedding 模型未配置(MINI_MODEL_SOURCE=%s)", c.ModelSource)
	}
	if c.Rerank.BaseURL == "" {
		fmt.Println("[config] 警告: 未配置 Rerank 模型,重排将始终回退 wRRF 原序")
	}
	return nil
}

// loadModelsFromWeknoraDB 通过 docker exec 读取 8080 实例 models 表(仅宿主机直跑可用)。
func (c *Config) loadModelsFromWeknoraDB() error {
	container := getenv("MINI_WEKNORA_CONTAINER", "WeKnora-postgres")
	db := getenv("MINI_WEKNORA_DB", "WeKnora")
	q := `SELECT DISTINCT ON (type) type, name, parameters->>'base_url', parameters->>'api_key'
	      FROM models WHERE deleted_at IS NULL AND type IN ('KnowledgeQA','Embedding','Rerank')
	        AND COALESCE(parameters->>'base_url','') <> ''
	      ORDER BY type, (COALESCE(parameters->>'api_key','') <> '') DESC,
	        (parameters->>'provider' = 'siliconflow') DESC, created_at DESC`
	out, err := exec.Command("docker", "exec", container, "psql", "-U", "postgres", "-d", db, "-At", "-F", "\t", "-c", q).Output()
	if err != nil {
		return fmt.Errorf("docker exec 读取 models 表失败: %w", err)
	}
	aesKey := []byte(os.Getenv("MINI_SYSTEM_AES_KEY"))
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 4 {
			continue
		}
		mc := ModelConf{BaseURL: parts[2], APIKey: decryptLenient(parts[3], aesKey), Model: parts[1]}
		switch parts[0] {
		case "KnowledgeQA":
			c.Chat = mc
		case "Embedding":
			c.Embedding = mc
		case "Rerank":
			c.Rerank = mc
		}
	}
	return nil
}

const encPrefix = "enc:v1:"

// decryptLenient 与原版 DecryptStoredSecretLenient 一致:无 enc:v1: 前缀按明文;
// 有前缀则用 SYSTEM_AES_KEY(原始 32 字节)AES-GCM 解密,失败返回空串。
func decryptLenient(v string, key []byte) string {
	if v == "" || !strings.HasPrefix(v, encPrefix) {
		return v
	}
	if len(key) != 32 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(v, encPrefix))
	if err != nil {
		return ""
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return ""
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}
