// mini-demo 企业知识库中台最小 Demo 入口(:18080)。
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/hibiken/asynq"

	"minidemo/internal/config"
	"minidemo/internal/embed"
	"minidemo/internal/httpapi"
	"minidemo/internal/index"
	"minidemo/internal/kb"
	"minidemo/internal/llm"
	"minidemo/internal/objs"
	"minidemo/internal/pipeline"
	"minidemo/internal/qa"
	"minidemo/internal/store"
	"minidemo/internal/wiki"
	"minidemo/seed"
	"minidemo/web"
)

func fatal(err error, msg string) {
	if err != nil {
		log.Fatalf("%s: %v", msg, err)
	}
}

func main() {
	seedFlag := flag.Bool("seed", false, "启动时执行种子数据(幂等)")
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)

	cfg, err := config.Load()
	fatal(err, "加载配置失败")
	ctx := context.Background()

	db, err := store.New(ctx, cfg.PGDSN)
	fatal(err, "连接 PostgreSQL 失败")
	fatal(db.Migrate(ctx), "建表失败")
	log.Printf("[boot] PostgreSQL 就绪")

	obj, err := objs.New(cfg.S3Endpoint, cfg.S3AK, cfg.S3SK, cfg.S3Bucket)
	fatal(err, "初始化 S3 客户端失败")
	for i := 0; ; i++ {
		if err = obj.EnsureBucket(ctx); err == nil {
			break
		}
		if i >= 15 {
			fatal(err, "连接 SeaweedFS 失败")
		}
		time.Sleep(2 * time.Second)
	}
	log.Printf("[boot] SeaweedFS 就绪(bucket=%s)", cfg.S3Bucket)

	emb := embed.New(cfg.Embedding.BaseURL, cfg.Embedding.APIKey, cfg.Embedding.Model)
	var dim int
	for i := 0; ; i++ {
		dim, err = emb.Dim(ctx)
		if err == nil {
			break
		}
		if i >= 2 {
			fatal(err, "Embedding 模型探测失败(检查 models.json 或 MINI_EMBED_*)")
		}
		time.Sleep(3 * time.Second)
	}
	idx := index.New(cfg.QdrantAddr)
	fatal(idx.Ping(ctx), "连接 Qdrant 失败")
	fatal(idx.EnsureCollections(ctx, dim), "初始化 Qdrant 集合失败")
	log.Printf("[boot] Qdrant 向量索引就绪(embedding=%s dim=%d)", cfg.Embedding.Model, dim)

	chat := llm.NewChat(cfg.Chat.BaseURL, cfg.Chat.APIKey, cfg.Chat.Model)
	var rerank *llm.RerankClient
	modelsNote := "ok: chat=" + cfg.Chat.Model + " embed=" + cfg.Embedding.Model
	if cfg.Rerank.BaseURL != "" {
		rerank = llm.NewRerank(cfg.Rerank.BaseURL, cfg.Rerank.APIKey, cfg.Rerank.Model,
			time.Duration(cfg.RerankTimeoutMS)*time.Millisecond)
		modelsNote += " rerank=" + cfg.Rerank.Model
	} else {
		modelsNote += " rerank=未配置(重排回退 wRRF)"
	}

	// Asynq:队列、投递器、Worker
	asynqClient := pipeline.NewAsynqClient(cfg.RedisAddr)
	defer asynqClient.Close()
	asynqServer := pipeline.NewAsynqServer(cfg.RedisAddr)
	worker := &pipeline.Worker{DB: db, Obj: obj, Emb: emb, Idx: idx, Cfg: cfg}
	syncer := &wiki.Syncer{DB: db, Emb: emb, Chat: chat, Idx: idx, Cfg: cfg}
	asynqMux := asynq.NewServeMux()
	asynqMux.HandleFunc("doc:process", worker.HandleDocProcess)
	asynqMux.HandleFunc("wiki:sync", syncer.HandleWikiSync)
	go func() {
		if err := asynqServer.Run(asynqMux); err != nil {
			log.Printf("[asynq] server 退出: %v", err)
		}
	}()
	defer asynqServer.Shutdown()
	dispatcher := &pipeline.Dispatcher{DB: db, Client: asynqClient}
	go dispatcher.Run(ctx)
	log.Printf("[boot] Asynq 队列与投递器就绪")

	kbs := &kb.Service{DB: db, Obj: obj}
	reader := &wiki.Reader{DB: db}
	qas := &qa.Services{DB: db, Idx: idx, Emb: emb, Chat: chat, Rerank: rerank, Cfg: cfg, WikiReader: reader}
	srv := &httpapi.Server{
		Cfg: cfg, DB: db, KB: kbs, QA: qas, WikiReader: reader,
		Obj: obj, Idx: idx, Emb: emb, ModelsNote: modelsNote,
	}

	if cfg.Seed || *seedFlag {
		go seed.Run(ctx, db, kbs)
	}

	log.Printf("[boot] mini-demo 已启动: http://localhost%s", cfg.Port)
	fatal(http.ListenAndServe(cfg.Port, srv.Handler(web.FS)), "HTTP 服务退出")
}
