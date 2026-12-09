# 企业知识库中台 · 最小 Demo

对应技术方案:`../artifacts/企业知识库中台技术方案.html`;详细规格见 [SPEC.md](SPEC.md),范围与取舍见 [PLAN.md](PLAN.md),实测验收结果见 [ACCEPTANCE.md](ACCEPTANCE.md)。

一句话:**去人工审核的最小闭环** —— 上传登记 → 自动加工(解析/切片/双向量索引)→ 自动发布 → 按读权检索问答(带可溯源引用)→ 换版与业务日期选版 → 撤权即时生效 → 按读者范围拆分的 Wiki 页面。

## 1. 运行

前置:Docker(已在跑)、8080 WeKnora 实例(提供模型配置)、`WeKnora-step0-seaweedfs` 容器(提供 S3,127.0.0.1:18333)、本机 Go ≥ 1.24。

```bash
cd mini-demo

# 1) 起基础设施(PostgreSQL + Qdrant + Redis)
docker compose up -d

# 2) 导出 8080 实例的模型配置(Chat / Embedding / Rerank)
bash scripts/fetch-models.sh models.json

# 3) 跑应用(首次自动建表 + 播种种子数据)
go run ./cmd/server -seed

# 4) 打开 http://localhost:18080
```

配置走 `.env`(从 `.env.example` 复制)或环境变量,默认指向 compose 暴露的端口:
`127.0.0.1:15432`(PG)、`127.0.0.1:16333`(Qdrant)、`127.0.0.1:16379`(Redis)、`127.0.0.1:18333`(SeaweedFS)。

> 向量库存放 Qdrant:`mini_chunks` 集合用命名向量 `dense`(Embedding,余弦)+ `sparse`(词项 ID → BM25 权重),
> `mini_wiki` 集合存放按读者范围拆分的主题页向量;权限过滤以 filter 形式下推到 Qdrant(见 SPEC §4.2/§15)。
> 应用本体以宿主机 Go 运行(本机 Docker 直连 registry-1.docker.io 不通,拉不到 golang 镜像);
> 有镜像仓库时可 `docker compose up -d --build` 构建 app 镜像(见 Dockerfile)。

## 2. 演示脚本(对照 SPEC §13 验收)

| # | 操作 | 预期 |
|---|---|---|
| 1 | 左侧「文档」查看《员工差旅制度》 | V1(2025 版)已发布、V2(2026 版)已发布;V1 生效区间被截断为 2025-01-01 ~ 2025-12-31 |
| 2 | 左下角切到「李小」,问「北京住宿上限是多少?」 | 答 **650 元**(当前日期命中 2026 版),带引用角标,meta 显示 dense/sparse 召回数与重排状态 |
| 3 | 业务日期选 `2025-12-28` 再问 | 答 **500 元**,引用 2025 版,抽屉标注「历史版本」 |
| 4 | 问「发票审核流程是什么?」 | 「未找到可用依据」;切到「王芳」(财务)再问 → 命中《财务审核手册》 |
| 5 | 「Wiki」页签 | 李小只见《差旅报销》全员页(不含财务页);王芳两页都可见 |
| 6 | 切「系统管理员」→「文档」→《员工差旅制度》→授权管理 → 加一行 拒绝/用户 li | 保存后立即生效:李小检索不到、旧答案引用打开 404、员工差旅 Wiki 页对李小消失;王芳不受影响 |
| 7 | 「上传文档」:选任意 md 文件 | 标题自动填入文件名(去扩展名)、生效日期默认今天;**没有密级下拉**——可见范围旁绿色提示「密级由可见范围自动推导:公开/内部」(全员可见=公开,限定对象=内部) |
| 8 | 点引用角标/引用 chip | **右侧滑出文档面板**(不离开问答页):文档引用显示原文全文并高亮命中片段、自动滚动到位;维基引用显示主题页与来源清单,来源行「打开原文」在面板内切换 |

## 3. 演示身份

| 用户 | 部门 | 角色 | 密级许可 | 说明 |
|---|---|---|---|---|
| 系统管理员 admin | 平台组 | admin | 3 | 上传/换版/授权管理 |
| 李小 li | 综合部 | employee | 2(内部) | 普通员工视角,受读权约束;可见全员文档,财务文档无授权即不可见 |
| 王芳 wang | 财务部 | employee, finance | 2(内部) | 可见《财务审核手册》 |

## 4. 配置

环境变量见 [.env.example](.env.example);compose 中已注入默认值。关键项:

- `MINI_MODEL_SOURCE`:`file`(默认,读 models.json)/ `weknora-db`(宿主机直跑时 `docker exec` 读 8080 实例 models 表)/ `env`
- `MINI_S3_*`:SeaweedFS 接入参数;`MINI_RERANK_TIMEOUT_MS`:重排超时(超时回退 wRRF 原序)
- `MINI_RECALL_LIMIT` / `MINI_EVIDENCE_N`:每路召回上限 / 进入模型的证据条数

### 关于生成模型的延迟

默认复用 8080 实例的 Chat 模型(`deepseek-flash` @ `sun.uguard.cloud`)。实测该网关是**推理模型网关**,
单次问答 37–75s(检索与重排均在 1s 内,耗时全在生成)。演示建议切到 SiliconFlow 的非推理模型:

```bash
MINI_CHAT_BASE_URL=https://api.siliconflow.cn/v1 \
MINI_CHAT_API_KEY=<models.json 里 embedding/rerank 的同一把 key> \
MINI_CHAT_MODEL=deepseek-ai/DeepSeek-V3 \
go run ./cmd/server
```

同样 1.6s 左右出答案;去掉这三个变量即回到 8080 的默认模型。

## 5. 与正式方案的差异

- 无人工审核与质检规则引擎(解析成功且有切片即自动发布)
- 无 FAQ 库 / 数据分析师 / 智能推理(只有快速问答、维基问答)
- 问答单轮,无问题改写、无 HyDE;重排模型复用 8080 配置,失败回退 wRRF 原序
- 原件只支持 md/markdown/txt(PDF/Office 需接 docreader,未启用)
- 分词用纯 Go 的 jiebago(正式方案为 GoJieba),避免 Windows CGO 依赖
- 索引点位不做物理清理,撤权靠读路径实时过滤(与方案 §6.1 的读路径语义一致)

## 6. 目录

```
mini-demo/
  cmd/server/main.go        启动入口(-seed 播种)
  internal/                 config store objs parse chunker tokenize embed llm index acl kb pipeline wiki qa httpapi
  web/                      单页前端(Vue3 + TDesign,vendor 离线可用)
  seed/data/                三份演示制度
  scripts/fetch-models.sh   从 8080 实例导出模型配置
  docker-compose.yml        PG + Qdrant + Redis + app
  SPEC.md / PLAN.md         规格与方案
```
