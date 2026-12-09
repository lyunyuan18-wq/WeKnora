# 企业知识库中台 · 最小 Demo 技术规格书(SPEC)

版本:v1.0 · 依据 `PLAN.md` 与 `artifacts/企业知识库中台技术方案.html` 编写
实现位置:`mini-demo/`(独立 Go module,不改动原版 WeKnora 代码)

---

## 1. 目标与非目标

### 1.1 目标

在 **18080 端口**交付一个可运行、可演示的最小知识库中台:

1. 上传登记(**标题自动取文件名**/**可见范围**/生效日默认当天)→ 自动加工(解析/切片/双向量索引)→ **自动发布,无人工审核**;**密级不作为独立输入**,由可见范围推导(见 §5.1)
2. 快速问答:文档读权过滤下推 Qdrant 的稀疏+稠密混合召回 → wRRF → Rerank 精排(带回退)→ 生成带引用的答案
3. 换版与业务日期选版(daterange 生效区间,新版生效日截断旧版)
4. 撤权即时生效(检索、引用、Wiki 页全链路按当前授权判定)
5. Wiki:按读者范围拆页、整页全来源鉴权、维基问答
6. 后台任务:PG outbox + 投递器 + Asynq(Redis),幂等与重试
7. 前端:Vue3 + TDesign,风格对齐原版 WeKnora,左下角用户卡片切换用户

### 1.2 非目标(与正式方案的差异)

| 项 | 正式方案 | 本 Demo |
|---|---|---|
| 人工审核/质检规则引擎 | 有 | 无;质检=解析成功且有切片 |
| FAQ / 数据分析师 / 智能推理 | 有 | 无 |
| 分词器 | GoJieba | jiebago(纯 Go,避免 Windows CGO;搜索模式语义一致) |
| Qdrant 客户端 | gRPC 适配层 | REST API |
| 会话/多轮/问题改写/HyDE | 有 | 无(单轮问答) |
| 审计/反馈/多租户 | 有 | 无(qa_logs 仅记录) |
| GiST 排斥约束 | 有 | 应用层校验重叠(单事务内) |
| 撤权清理索引 | 后台清理失效点位 | 不清理,读路径实时过滤(点位保留) |

---

## 2. 总体架构

```
浏览器 ──► :18080 mini-demo(Go 单进程)
             ├─ 静态页 web/(embed 进二进制)
             ├─ REST /api/*          ── 登录、文档、问答、引用、Wiki
             ├─ Dispatcher(goroutine)── PG outbox(jobs) → Asynq 入队,1s 轮询补投
             └─ Asynq Server          ── queues: pipeline(权重2) / wiki(权重1)

PostgreSQL 127.0.0.1:15432(demo 容器)── 库 mini_demo:业务表 + outbox
Redis      127.0.0.1:16379(demo 容器)── Asynq 队列
Qdrant     127.0.0.1:16333(demo 容器)── mini_chunks(dense+sparse)/ mini_wiki(dense)
SeaweedFS  127.0.0.1:18333(step0 容器)── bucket mini-demo,原件与版本快照
模型       复用 8080 实例 models 表:Chat=deepseek-flash、Embedding、Rerank=bge-reranker-v2-m3
```

### 2.1 端口与容器

| 组件 | 地址 | 来源 |
|---|---|---|
| demo HTTP | `:18080` | `go run ./cmd/server -seed`(宿主机 Go ≥1.24);有镜像仓库时可构建 app 镜像后纳入 compose |
| PostgreSQL | `127.0.0.1:15432`(postgres/postgres123!@#,库 mini_demo) | `mini-demo/docker-compose.yml`(paradedb/pg17,带 pgvector) |
| Qdrant | `127.0.0.1:16333`(REST)/`16334`(gRPC 不用) | 同上,qdrant/qdrant:v1.12.5 |
| Redis | `127.0.0.1:16379` | 同上,redis:7.0-alpine |
| SeaweedFS | `127.0.0.1:18333` | 复用 `WeKnora-step0-seaweedfs` |
| 模型来源库 | `docker exec WeKnora-postgres psql -U postgres -d WeKnora` | 只读 |

---

## 3. 配置

环境变量(可放 `mini-demo/.env`,启动时读取;括号内为默认值):

| 变量 | 说明 |
|---|---|
| `MINI_PORT`(:18080) | HTTP 监听 |
| `MINI_PG_DSN`(postgres://postgres:postgres123!@#@127.0.0.1:15432/mini_demo?sslmode=disable) | 业务库 |
| `MINI_REDIS_ADDR`(127.0.0.1:16379) | Asynq |
| `MINI_QDRANT_ADDR`(http://127.0.0.1:16333) | REST |
| `MINI_S3_ENDPOINT`(http://127.0.0.1:18333) / `MINI_S3_AK` / `MINI_S3_SK` / `MINI_S3_BUCKET`(mini-demo) | SeaweedFS,path-style |
| `MINI_MODEL_SOURCE`(weknora-db) | `weknora-db` / `env` |
| `MINI_WEKNORA_CONTAINER`(WeKnora-postgres) / `MINI_WEKNORA_DB`(WeKnora) | 模型来源 |
| `MINI_SYSTEM_AES_KEY`(读根目录 .env 同名值,可为空) | 模型 api_key 解密 |
| `MINI_CHAT_BASE_URL/API_KEY/MODEL`、`MINI_EMBED_*`、`MINI_RERANK_*` | `env` 来源或覆盖 |
| `MINI_RERANK_TIMEOUT_MS`(10000)、`MINI_RERANK_TOP_N`(8) | 重排 |
| `MINI_RECALL_LIMIT`(每路 20)、`MINI_EVIDENCE_N`(6) | 召回与证据数 |
| `MINI_AVG_DL`(256) | BM25 平均块长(统计版本固定值) |

**模型加载**(三种来源,`MINI_MODEL_SOURCE` 选择;compose 默认 `file`):
1. `file`:读 `models.json`(由 `scripts/fetch-models.sh` 在宿主机执行 `docker exec <container> psql` 导出,挂载进容器)。当前实例 `SYSTEM_AES_KEY` 为空,key 为明文;脚本遇到 `enc:v1:` 前缀会告警;
2. `weknora-db`(宿主机直跑时可用):启动时 `docker exec` 读 models 表,`api_key` 按原版 `DecryptStoredSecretLenient` 逻辑解密(前缀 `enc:v1:` + base64 RawURL(nonce|密文),key=SYSTEM_AES_KEY 原始 32 字节;无前缀按明文);
3. `env`:`MINI_CHAT_* / MINI_EMBED_* / MINI_RERANK_*` 显式指定。
每类取一条(KnowledgeQA→Chat、Embedding→Embedding、Rerank→Rerank),任一缺失 → 启动报错并提示用 env 覆盖。
Embedding 维度:启动时以文本 `dim-probe` 调用一次,取返回向量长度建集合。

---

## 4. 数据模型

### 4.1 PostgreSQL DDL(启动时自动迁移,IF NOT EXISTS)

```sql
CREATE TABLE IF NOT EXISTS users (
  id          text PRIMARY KEY,            -- admin / li / wang
  name        text NOT NULL,
  dept        text NOT NULL,
  roles       text[] NOT NULL DEFAULT '{}',-- {admin} / {employee} / {finance}
  clearance   int  NOT NULL DEFAULT 1      -- 密级许可:1 公开 2 内部 3 机密
);

CREATE TABLE IF NOT EXISTS assets (
  id               uuid PRIMARY KEY,
  title            text NOT NULL,
  knowledge_domain text NOT NULL,          -- = Wiki 主题
  security_level   int  NOT NULL,          -- 1 公开 2 内部 3 机密;由可见范围推导,不由表单输入(§5.1)
  owner_id         text NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_versions (
  id            uuid PRIMARY KEY,
  asset_id      uuid NOT NULL REFERENCES assets(id),
  version_no    int  NOT NULL,
  file_name     text NOT NULL,
  object_key    text NOT NULL,             -- SeaweedFS key
  status        text NOT NULL,             -- processing / published / failed
  fail_reason   text,
  index_build_id uuid NOT NULL,
  effective     daterange,                 -- [生效日, 截止日+1);止空=无限
  replace_version_id uuid,                 -- 发布时要截断的旧版
  created_at    timestamptz NOT NULL DEFAULT now(),
  published_at  timestamptz,
  UNIQUE(asset_id, version_no)
);

CREATE TABLE IF NOT EXISTS doc_grants (
  id           bigserial PRIMARY KEY,
  asset_id     uuid NOT NULL REFERENCES assets(id),
  subject_type text NOT NULL,              -- all / dept / role / user
  subject_id   text NOT NULL DEFAULT '',   -- all 时为空
  effect       text NOT NULL DEFAULT 'allow', -- allow / deny
  UNIQUE(asset_id, subject_type, subject_id, effect)
);

CREATE TABLE IF NOT EXISTS chunks (
  id           uuid PRIMARY KEY,
  version_id   uuid NOT NULL REFERENCES asset_versions(id),
  seq          int  NOT NULL,
  heading_path text NOT NULL DEFAULT '',   -- "第三章 > 住宿标准"
  content      text NOT NULL,
  page_no      int,                        -- md/txt 为 NULL
  char_start   int  NOT NULL,              -- 在解析全文中的 Unicode 字符偏移
  char_end     int  NOT NULL
);

CREATE TABLE IF NOT EXISTS term_dict (
  term    text PRIMARY KEY,
  term_id bigint NOT NULL UNIQUE,          -- 由 sequence 分配
  df      int NOT NULL DEFAULT 0           -- 文档(切片)频率
);
CREATE SEQUENCE IF NOT EXISTS term_dict_id_seq;

CREATE TABLE IF NOT EXISTS jobs (           -- outbox
  id         bigserial PRIMARY KEY,
  type       text NOT NULL,                -- doc:process / wiki:sync
  payload    jsonb NOT NULL,
  dedupe_key text NOT NULL,                -- 如 doc:process:<version_id>
  status     text NOT NULL DEFAULT 'pending', -- pending / dispatched
  created_at timestamptz NOT NULL DEFAULT now(),
  dispatched_at timestamptz
);

CREATE TABLE IF NOT EXISTS wiki_pages (
  id               uuid PRIMARY KEY,
  knowledge_domain text NOT NULL,
  reader_scope_key text NOT NULL,          -- §5.3
  security_level   int  NOT NULL,
  current_revision_id uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE(knowledge_domain, reader_scope_key)
);

CREATE TABLE IF NOT EXISTS wiki_revisions (
  id                 uuid PRIMARY KEY,
  page_id            uuid NOT NULL REFERENCES wiki_pages(id),
  rev_no             int  NOT NULL,
  title              text NOT NULL,
  aliases            text[] NOT NULL DEFAULT '{}',
  summary            text NOT NULL DEFAULT '',
  body_md            text NOT NULL,
  source_version_ids uuid[] NOT NULL,      -- 完整来源清单
  grants_hash        text NOT NULL,        -- 合成时读者范围指纹
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE(page_id, rev_no)
);

CREATE TABLE IF NOT EXISTS qa_logs (
  id            bigserial PRIMARY KEY,
  request_id    uuid NOT NULL,
  user_id       text NOT NULL,
  mode          text NOT NULL,             -- quick / wiki
  question      text NOT NULL,
  business_date date,
  result        text NOT NULL,             -- answered / zero_hit / insufficient / error
  meta          jsonb NOT NULL DEFAULT '{}',
  created_at    timestamptz NOT NULL DEFAULT now()
);
```

### 4.2 Qdrant 集合

**mini_chunks**(启动时创建;维度不符则删除重建并告警——demo 便利项):

```json
{
  "vectors": {"dense": {"size": "<启动探测>", "distance": "Cosine"}},
  "sparse_vectors": {"sparse": {}}
}
```

Point:
- `id`:UUIDv5(namespace=固定, name=version_id + "/" + chunk_id)——确定性,重复投递不产生重复点
- `vector.dense`:切片向量;`vector.sparse`:{indices: [term_id...], values: [bm25_doc_weight...]}
- `payload`:{asset_id, version_id, chunk_id, index_build_id, knowledge_domain, security_level}

**mini_wiki**:仅 dense;Point id = revision_id;payload {page_id, revision_id, knowledge_domain}。

### 4.3 SeaweedFS 对象键

`{asset_id}/{version_id}/{原始文件名}`(PUT 时 Content-Type 按扩展名);bucket 启动时确保存在。

---

## 5. 领域规则

### 5.1 读权判定 `CanRead(user, asset) bool`

按顺序:
1. `roles` 含 `admin` → 允许(管理需要);
2. `asset.security_level > user.clearance` → 拒绝;
3. 该资产 grants 中任一 **deny** 命中(user:id / dept:用户部门 / role:用户角色)→ 拒绝;
4. 存在 **allow** 命中(`all` / user / dept / role)→ 允许;否则拒绝。

**密级与可见范围的关系(推导,非双输入)**:密级不再由上传者单独选择——存在「全员 allow」→ `security_level=1`(公开),
否则 → `2`(内部);`ReplaceGrants` 在同一事务内刷新 `assets.security_level`。判定顺序保持「密级 → deny → allow」,
因此密级只是**上限**:被授权者 clearance 不低于资产密级时才可能通过第 2 步,deny 仍一票否决。
用户 clearance 与可见范围的默认值需配套(种子数据里普通用户 clearance ≥ 2),否则会出现"已授权但读不到"。

### 5.2 业务日期选版 `PickVersion(asset, date)`

`status='published' AND effective @> date`,按 `lower(effective)` 降序取 1;无 → 该资产当日不可用(空档/未发布)。普通问题 date=今天;请求带 `business_date` 时用指定日期。**读权永远按当前判定**,业务日期只影响选版。

### 5.3 读者范围标识(Wiki)

```
canonical = security_level + "|" + join(sort([
  effect + ":" + subject_type + ":" + subject_id  for each grant
]), ",")
reader_scope_key = sha1(canonical)[:16]
grants_hash      = sha1(canonical)          -- 完整值,存 wiki_revisions
```

规则等价才同页;成员恰好相同不构成等价(与方案 §4.7 一致)。

### 5.4 版本发布与截断(在发布事务内)

发布 version V(带 `replace_version_id` 时):
1. 锁定该 asset 的全部 published 版本行(`SELECT ... FOR UPDATE`);
2. 若指定 replace 旧版 O:`O.effective` 与 `V.effective` 相交且 `lower(V) > lower(O)` → `O.effective = [lower(O), lower(V))`;不相交或 V 起点不晚于 O 起点 → 不截断;
3. 校验 V 与剩余 published 版本区间无重叠 → 有重叠:发布失败,`status=failed`,`fail_reason=版本区间冲突:<冲突版本号>`;
4. `V.status=published, published_at=now()`;同事务写 outbox `wiki:sync {domain}`。

---

## 6. 加工流水线(无人工审核)

### 6.1 状态机

`processing → published | failed(原因)`。修订重传=新版本号+新 index_build_id,重新走流水线。

### 6.2 任务链路(outbox + Asynq)

1. **上传**(`POST /api/docs` / `/versions`):同一 PG 事务写 assets/asset_versions(processing)/doc_grants/chunks 无/jobs(`doc:process {version_id}`,dedupe_key=`doc:process:<version_id>`);事务提交前原件已 PUT 至 SeaweedFS(先 PUT 成功再开事务)。
2. **Dispatcher**:每 1s `SELECT ... WHERE status='pending' ORDER BY id LIMIT 50 FOR UPDATE SKIP LOCKED` → `asynq.Enqueue(task, asynq.TaskID(dedupe_key), asynq.MaxRetry(3), asynq.Queue(queueOf(type)))` → 置 `dispatched`。Redis 不可用:本轮跳过,下轮补投(补投语义)。
3. **Asynq Server**:queues `pipeline`(doc:process)、`wiki`(wiki:sync);TaskTimeout 5min。

### 6.3 doc:process 处理步骤

入参 `{version_id}`。幂等:开头读版本,`status != 'processing'` → 直接成功返回(重复投递安全)。

1. **取原件**:SeaweedFS GetObject(object_key)。
2. **解析**:`.md/.markdown/.txt` → UTF-8 文本(原生);其他扩展 → `status=failed, fail_reason=不支持的格式(demo 仅支持 md/txt)`。
3. **切片**:
   - 按 Markdown 标题(`#{1,4}`)切节,维护 `heading_path`(父标题以 " > " 连接);
   - 节内按段落(空行)聚合,目标 500 字、上限 800 字;单段落超 800 字按句号/换行硬切;
   - 记录每片 `char_start/char_end`(全文 Unicode 字符偏移)与 `heading_path`;`page_no=NULL`;
   - 质检(简化):全文去空白后为空 或 切片数=0 → failed(正文为空/无可用切片)。
4. **稠密向量**:输入 = `标题 + "\n" + heading_path + "\n" + content`(截断 2000 字符),每批 ≤32 条调 Embedding;校验返回条数与维度。
5. **稀疏向量**:
   - jieba `CutForSearch` 分词 → 小写 → 去首尾空白 → 去长度<2 字符的词 → 去重;
   - 词项 ID:`INSERT INTO term_dict ... ON CONFLICT (term) DO NOTHING` 后批量查回(新词由 sequence 分配);本版本全部词项 df+1(按切片去重统计,同事务);
   - 文档侧权重(不带 IDF):`w = tf*(k1+1) / (tf + k1*(1-b+b*dl/avgdl))`,k1=1.2,b=0.75,avgdl=MINI_AVG_DL;
   - 无可映射词项 → 该片不写 sparse(仅 dense)。
6. **入库**:每 64 点一批 `PUT /collections/mini_chunks/points?wait=true`;payload 见 §4.2。
7. **对账**:`POST /points/count` filter `index_build_id=...` == len(chunks),不等 → 重试 Upsert 一次,仍不等 → failed(索引对账失败)。
8. **发布事务**:按 §5.4;成功提交后任务完成。

任一步骤出错:瞬时错误(网络/5xx/超时)返回 error 交给 Asynq 重试(最多 3 次);业务性失败(格式/空文/冲突)置 failed 并**返回 nil**(不重试)。最终 failed 由最后一次重试或业务失败写入。

### 6.4 wiki:sync 处理步骤

入参 `{domain}`。幂等(重复事件只重建同一批页面):

1. 取该 domain 全部 `published` 版本(含资产、grants);
2. 按 §5.3 分组;每组:
   - 来源指纹 = sort(source_version_ids) + grants_hash;与页面当前修订一致 → 跳过;
   - 组装材料:组内各版本切片(按 seq,总量截断 6000 字符)→ LLM 合成(§8.2 prompt)→ 解析 JSON;
   - get-or-create `wiki_pages(domain, reader_scope_key)`;写新 `wiki_revisions(rev_no=prev+1)`;更新 `current_revision_id`;Upsert mini_wiki 点(embed title+aliases+summary);
3. 清理:该 domain 已有页面中,来源集合为空(全部来源不再是 published 或已改属他组)→ `current_revision_id = NULL`(页面隐藏,历史修订保留)。

### 6.5 触发 wiki:sync 的时机

- 版本发布事务(§5.4)
- 授权变更事务(`POST /grants` → 同事务写 outbox)

---

## 7. 检索与问答

### 7.1 快速问答 `POST /api/chat {mode:"quick"}`

流程(任一阶段失败按 qa_logs.result 记录):

1. **身份与范围**:解析 token → user;`doc_ids`(可选,@指定)∈ 可读资产校验。
2. **选版**:对每个可读资产按 §5.2 选版 → `allowed_version_ids`(空 → 直接 zero_hit)。
3. **双路召回**(Qdrant `/points/query`,filter `{"must":[{"key":"version_id","match":{"any":allowed}}]}`,各 limit=MINI_RECALL_LIMIT,各超时 5s):
   - dense:问题 Embedding → `using=dense`;
   - sparse:jieba 分词(同 §6.3-5 处理)→ 查 term_dict 得 IDs → 查询权重 = IDF:`ln(1 + (N - df + 0.5)/(df + 0.5))`,N=term_dict 总 df 和(取 `count(chunks)`),新词用缺省 IDF=ln(1+(N+0.5)/1.5) → `using=sparse` query {indices, values};无词项 → 该路空结果。
   - 两路都失败 → 返回服务异常;单路失败 → 记 meta 继续。
4. **判空**:两路均正常且合并 0 条 → `zero_hit`,答案固定文案「未找到可用依据」,跳过重排与生成。
5. **wRRF 融合**:score(c)=Σ_path 1/(60+rank);按 chunk_id 去重合并,记两路名次。
6. **重排**:取前 20 候选调 Rerank(§3 配置,超时 MINI_RERANK_TIMEOUT_MS)→ 按 relevance_score 排序取前 MINI_EVIDENCE_N;**超时/失败 → 回退 wRRF 原序前 N**,meta 记 `rerank: "fallback:<原因>"`。
7. **生成**:证据编号 [1..N](内容截 1200 字符),prompt(§8.1)→ Chat;解析答案中的 [n] → citations(必须属于本次证据集,否则丢弃该编号)。
8. **交付**:`answer_md + citations[]`;citations 元素:`{n, asset_id, asset_title, version_id, version_no, chunk_id, heading_path, page_no, char_start, char_end, snippet(命中片段前120字), effective}`。写 qa_logs。

### 7.2 维基问答 `POST /api/chat {mode:"wiki"}`

1. 计算当前用户**可见页面集**(§8.3)得 `visible_page_ids`(空 → zero_hit);
2. 问题 Embedding → mini_wiki `/points/query`(dense,filter page_id any visible_page_ids,limit 3);
3. 命中修订逐一**复核整页鉴权**(§8.3,防生成期间撤权)→ 取前 2 页;
4. 证据 = 每页 `title+summary+body_md(截 2000)`;生成同 §7.1-7;citations 元素:`{n, type:"wiki", page_id, revision_id, title, rev_no, sources:[{version_id, asset_title, version_no}]}`(sources 为修订的完整来源清单);
5. 零命中/复核后无页 → zero_hit 固定文案。

### 7.3 引用打开 `GET /api/citations/open?version_id=&chunk_id=`

1. 重验:版本存在且 published;`CanRead(user, asset)`;不通过 → **404(与不存在一致)**;
2. 返回 `{asset_title, file_name, version_no, effective, historical(effective 不含今天), page_no, heading_path, char_start, char_end, snippet(±80字)}`;
3. 前端另可 `GET /api/files/{version_id}`(同样重验)流式下载原件预览。

---

## 8. Wiki 与生成契约

### 8.1 问答生成 prompt

system:
```
你是企业知识库问答助手。只依据给定证据回答,不得使用外部知识。
每条结论后在句末标注证据编号,如 [1]、[2]。
证据不足以回答时,只回答:「依据不足:<缺少什么>」。
金额、日期、适用对象必须与证据原文一致。
```
user:
```
业务日期:{date}
问题:{question}
证据:
[1](《标题》版本N,生效区间)内容...
[2]...
```

### 8.2 Wiki 合成 prompt

system:
```
你是知识整理助手。根据给定材料,输出一个 JSON 对象(不要输出其他内容):
{"title":"页面标题","aliases":["别名"],"summary":"80字内摘要","body_md":"Markdown 正文"}
要求:正文分小节;只写材料中有依据的内容;金额日期与材料一致;不要编造来源。
```
user:`主题域:{domain}\n材料:\n{chunk 拼接}`

解析:去 ```json 围栏 → json.Unmarshal;失败 → 任务报错重试。

### 8.3 整页鉴权 `PageVisible(user, page) bool`

1. `page.current_revision_id` 非空;
2. 取当前修订 `source_version_ids`;**空集 → 不可见**;
3. 每个来源版本:status=published 且 `CanRead(user, 其 asset)` 且 security_level ≤ clearance;任一失败 → 整页不可见;
4. 目录、计数、搜索、问答、直接打开全部走此判定;不可见与不存在对外一致(404)。

### 8.4 Wiki 目录/阅读 API

- `GET /api/wiki/pages` → 当前用户可见页面 `[{page_id, title, aliases, summary, domain, rev_no, source_count}]`
- `GET /api/wiki/pages/{id}` → 整页鉴权后 `{title, aliases, summary, body_md, rev_no, sources:[{version_id, asset_title, version_no, file_name}]}`

---

## 9. API 总表

统一约定:除 login 外都需 `Authorization: Bearer <token>`;错误 `{ "error": {"code":"...","message":"..."} }`;权限失败一律 404(不泄露存在性),登录失败 401,参数错误 400。

| 方法/路径 | 请求 | 响应 | 说明 |
|---|---|---|---|
| POST /api/login | `{user_id}` | `{token, user:{id,name,dept,roles,clearance}}` | token=HMAC(user_id),demo 固定密钥 |
| GET /api/users | — | `[user...]` | 用户切换器用 |
| GET /api/me | — | `user` | |
| GET /api/health | — | `{status, components:{pg,qdrant,redis,s3,models}}` | 各组件 ping |
| POST /api/docs | multipart:`file`, `title`, `domain`, `effective_from`, `effective_to?`, `grants`(JSON 数组字符串) | `{asset_id, version_id}` | admin;同事务 outbox;**无 `security_level` 字段**(由 grants 推导,§5.1) |
| GET /api/docs | — | `[{asset_id,title,domain,security_level,grants[],versions:[{version_id,version_no,status,fail_reason,effective,published_at,file_name}], can_read}]` | admin 全量;普通用户仅可读资产 |
| POST /api/docs/{asset_id}/versions | multipart:`file`,`effective_from`,`effective_to?`,`replace`(bool,替换当前最新版) | `{version_id}` | admin |
| POST /api/docs/{asset_id}/grants | `{grants:[{subject_type,subject_id,effect}]}`(全量替换) | `{ok}` | admin;同事务 outbox wiki:sync |
| POST /api/chat | `{question, mode, business_date?, doc_ids?[]}` | §7.1-8 `{request_id, answer_md, citations[], meta:{mode,business_date,recall:{dense,sparse,fused},rerank,zero_hit,elapsed_ms}}` | |
| GET /api/citations/open | query 见 §7.3 | 见 §7.3 | |
| GET /api/files/{version_id} | — | 原件流(Content-Disposition) | 重验读权 |
| GET /api/wiki/pages / {id} | — | §8.4 | |

---

## 10. 前端规格(web/,embed 进二进制)

### 10.1 技术与主题

- Vue 3(global build)+ tdesign-vue-next(UMD)+ marked,全部 vendor 到 `web/vendor/`,离线可用;
- `style.css` 引入原版 token(light):品牌绿 `--td-brand-color:#07c05f` 系、灰阶、`--td-bg-color-sidebar:#f9f9f9`、页面底 `#eee`、容器 `#fff`、圆角 3/6/9、阴影 1/2/3、字体族与原版一致。

### 10.2 布局(对齐原版)

```
┌────────────┬──────────────────────────────────┐
│ Logo 标题   │  顶栏:视图标题 + 健康状态点        │
│ 导航菜单    │                                  │
│  问答       │  主区(随视图切换)                │
│  文档       │                                  │
│  Wiki      │                                  │
│            │                                  │
│ ┌────────┐ │                                  │
│ │头像 小李│ │  ← 左下角用户卡片,点击弹出       │
│ │ 综合部 ▲│ │    用户列表,点击即切换(重新登录)│
│ └────────┘ │                                  │
└────────────┴──────────────────────────────────┘
```

### 10.3 视图

**问答**:模式切换(t-radio-group:快速问答/维基问答)+ 业务日期(t-date-picker,可清空)+ @文档多选(可选);消息流(用户右/助手左);助手消息:marked 渲染、引用角标 [n] 与引用 chip 可点击 → **右侧滑出文档面板**(fixed 定位,宽 min(640px,44%),不离开问答页):文档引用显示《标题》V 版本 + 生效区间/章节路径 + **原文全文(命中片段高亮并自动滚动到位)**;维基引用显示主题页(别名/摘要/正文/来源清单),来源行「打开原文」在面板内切到文档视图,另有「在 Wiki 页签打开」跳转;面板可 ✕ 关闭,再点其他引用即替换内容;答案下方 meta 行(召回 dense/sparse/fused、rerank 状态、耗时);zero_hit 显示空态插画文案。

**文档**:t-table 列=标题/知识域/密级(展示推导结果)/我的权限/版本(状态 tag:processing 转圈、published 绿、failed 红+原因 tooltip、生效区间);行操作(admin):上传新版本(弹窗:文件+生效日默认当天+「替换当前版本」开关)、授权管理(弹窗:grants 行编辑,type=all/dept/role/user + allow/deny,增删行,提示行实时显示推导密级);顶部「上传文档」按钮(弹窗:选文件后标题自动取文件名去扩展名、生效日期默认当天、**无密级选择器**、可见范围标题旁绿色提示「密级由可见范围自动推导:公开/内部」)。processing 版本 2s 轮询刷新。

**授权对象选择(grant-rows 组件)**:subject_id 不再手输——按类型渲染下拉:部门=用户表去重部门、角色=用户表去重角色、用户=`姓名(id)`;均可输入过滤(filterable)。切换类型时自动给默认值:**部门默认当前登录用户的部门**,角色/用户默认候选首项;选「全员」清空 subject_id。候选来自 `GET /api/users`,与后端判定所用的 dept/roles/id 完全一致,杜绝手输错值。

**Wiki**:左目录(可见页面列表:标题+摘要+来源数)右阅读(标题/别名 tag/摘要/正文 marked 渲染/来源清单,来源行可「打开原文」);空态「暂无可见页面」。

### 10.4 交互细节

- 切换用户:清 token → login(新 user)→ 重载全部数据;
- 引用打开 404 → t-message「该内容不可访问或已撤权」;
- 所有时间显示 YYYY-MM-DD;生效区间显示 `2026-01-01 ~ 至今`。

---

## 11. 一致性与幂等

| 场景 | 语义 |
|---|---|
| Redis 宕机 | outbox 滞留 pending,恢复后 dispatcher 补投 |
| 任务重复投递 | Asynq TaskID=dedupe_key 去重;Worker 入口校验 status 幂等;Qdrant 点 ID 确定性 |
| 加工中重复上传 | 每次上传新 version_no + 新 index_build_id,互不覆盖 |
| 生成期间撤权 | 引用打开/页面阅读实时重验;检索 filter 每次现算 |
| Wiki 并发建页 | `UNIQUE(domain, reader_scope_key)` + upsert 冲突回读 |

---

## 12. 种子数据与演示

compose 默认 `MINI_SEED=1`,首次启动自动执行(幂等:同名资产已存在则跳过);也可 `go run ./cmd/server -seed`:

- 用户:`admin`(系统管理员,平台组,clearance 3)、`li` 李小(clearance **2**,综合部,roles {employee})、`wang` 王芳(clearance 2,财务部,roles {employee, finance})
- 文档(经内部服务层走完整流水线,非 SQL 直插;密级按 §5.1 由可见范围推导):
  1. `seed/员工差旅制度-2025版.md`:住宿上限 500 元/晚,全员 allow → **公开(1)**,effective `[2025-01-01, 2026-01-01)`(上传时 effective_to=2025-12-31)
  2. `seed/员工差旅制度-2026版.md`:650 元/晚,全员 allow → **公开(1)**,effective_from=2026-01-01,replace=2025 版
  3. `seed/财务审核手册.md`:发票审核流程,`role:finance` allow → **内部(2)**,effective `[2025-06-01, ∞)`

  李小 clearance 取 2 而非 1:推导出的密级只有 1/2 两档,若普通用户 clearance=1 则「被授权但密级不过」会重演两套输入的冲突(§15.14)。
- 等待流水线完成(轮询 status 直至全部 published/failed,输出结果)

---

## 13. 验收标准

> 实测结果见 [ACCEPTANCE.md](ACCEPTANCE.md)(A1–A10 全部通过,含缺陷修复记录与已知限制)。

| # | 场景 | 预期 |
|---|---|---|
| A1 | seed 完成 | 3 文档 published;向量点落库;Wiki 生成 2 页(全员页 + 财务页) |
| A2 | li 问「北京住宿上限」(默认今天) | 答 650,引用 2026 版;meta 有召回/重排统计 |
| A3 | li 带 business_date=2025-12-28 问同上 | 答 500,引用 2025 版,historical 标记 |
| A4 | li 问「发票审核流程」 | 依据不足/zero_hit;Wiki 目录无财务页 |
| A5 | wang 问「发票审核流程」 | 命中手册;Wiki 目录两页可见 |
| A6 | admin 对差旅制度加 `deny user:li` | li 立即可读列表消失该文档、再问 zero_hit、旧答案引用打开 404、全员差旅 Wiki 页对 li 不可见;wang 不受影响 |
| A7 | 引用点击 | 右侧滑出文档面板:版本/生效区间/章节 + 原文全文高亮命中片段;维基引用显示主题页,面板内可打开来源原文 |
| A8 | 停 Redis 后上传,再启动 Redis | outbox 补投,版本最终 published,旧版区间自动截断 |
| A9 | 前端 | 左侧栏 + 左下角用户卡片切换;风格 token 与原版一致 |
| A10 | 上传表单 | 选文件后标题自动取文件名、生效日期默认当天;无密级下拉,可见范围旁实时显示推导密级;全员可见的资产 `security_level=1`,限定对象=2 |

---

## 14. 目录结构

```
mini-demo/
  PLAN.md / SPEC.md / README.md / .env.example / docker-compose.yml / Dockerfile / models.json
  go.mod
  cmd/server/main.go            # 启动 + -seed
  internal/
    config/config.go            # env + weknora-db 模型加载 + AES-GCM 解密
    store/store.go migrate.go   # pgx 池、迁移、各表查询
    objs/s3.go                  # minio-go:EnsureBucket/Put/Get
    parse/parse.go              # md/txt
    chunker/chunker.go          # 标题分节 + 段落聚合 + 偏移
    tokenize/tokenize.go + dict.txt  # jiebago 封装:CutForSearch + 归一化(词典内嵌)
    embed/client.go             # OpenAI 兼容 embeddings
    llm/chat.go                 # chat/completions + SiliconFlow /rerank
    index/qdrant.go             # REST:collections/points/query/count
    acl/acl.go                  # CanRead/PickVersion/ReaderScopeKey
    kb/service.go               # 上传/换版/授权(写侧)
    pipeline/dispatcher.go worker.go  # outbox→asynq→加工/发布
    wiki/sync.go read.go        # 分组/合成/鉴权/目录
    qa/quick.go wikiqa.go wrrf.go prompts.go
    httpapi/server.go auth.go handlers.go
  web/index.html app.js style.css vendor/(vue/tdesign/marked)
  seed/seed.go + data/*.md
  scripts/fetch-models.sh       # 从 8080 实例导出模型配置
```

---

## 15. 实现落地差异(相对上文规格的落地说明)

1. **原件格式**:仅 `md / markdown / txt`(原生 UTF-8 解析);PDF/Office 需接 docreader,本次未启用。
2. **分词**:jiebago `v0.3.2`(纯 Go jieba 移植),`CutForSearch` 返回 channel,封装层统一收集;词典 `dict.txt`(5MB)内嵌进二进制,启动时释放到临时目录加载。正式方案用 GoJieba(CGO),语义一致但依赖不同。
3. **Qdrant 客户端**:REST(非 gRPC);集合为命名向量 `dense` + `sparse`;对账用 `points/count` + `index_build_id` 过滤(非 scroll 逐点比对)。
4. **对象键**:`{asset_id}/{version_id}/{文件名}`(换版时版本号在事务内才最终确定,故用 version_id)。
5. **切片重试幂等**:重投任务先 `DELETE chunks WHERE version_id` 再写入;df 计数在重试时可能重复累加(demo 可接受,不影响召回)。
6. **撤权后的索引清理**:不物理删除 Qdrant 点位,读路径按版本集合实时过滤(与方案 §6.1 的读路径语义一致)。
7. **Wiki 同步**:仅在「版本发布」「授权变更」两个时机触发;分组键 = 授权规则指纹(§5.3),指纹变化的旧页面隐藏并按新指纹重建页面。
8. **模型来源**:compose 默认 `file` 模式(`models.json`,由 `scripts/fetch-models.sh` 从 8080 实例导出);`weknora-db` 模式仅在宿主机直跑时可用。
9. **向量库**:Qdrant(`qdrant/qdrant:v1.12.5`,compose 内 `127.0.0.1:16333`),与 §4.2 集合设计一致。
   - `mini_chunks`:命名向量 `dense`(Embedding,余弦)+ `sparse`(词项 ID → BM25 权重),payload 带
     `version_id / chunk_id / index_build_id / knowledge_domain`;权限过滤下推为 Qdrant filter
     `{"must":[{"key":"version_id","match":{"any":[...]}}]}`;对账用 `points/count` + `index_build_id` 过滤。
   - `mini_wiki`:命名向量 `dense`,承载按读者范围拆分的主题页向量;检索时按当前用户可见 `page_id` 过滤。
   - 实现位置 `internal/index/qdrant.go`(REST 客户端,非 gRPC);点位 ID 由 `version_id+chunk_id` 确定性生成。
   - 部署备注:本机 Docker 直连 registry-1.docker.io 不通,需先把镜像拉到本地(`docker pull` 走镜像站)
     再由 compose 以本地镜像启动;应用本体仍以宿主机 Go 运行(无 golang 镜像)。
   - 历史:镜像不可达期间曾临时用 PostgreSQL(pgvector)承载索引,现已切回 Qdrant,索引语义不变。
10. **Wiki 选源口径**:页面来源只取「当前业务日期生效」的版本(方案 §4.7 的选源口径),换版生效后由发布事件触发重生成,旧修订保留;否则页面会同时包含新旧两版,导致维基问答引用到历史版本。
11. **wiki:sync 事件键**:同一知识域的多次同步是不同事件(每次版本发布/授权变更各一次),事件键必须唯一
    (`wiki:sync:<domain>:<纳秒>`);若用固定键,Asynq 的 TaskID 去重会把后续事件整体吞掉(表现为页面不更新)。
12. **同域串行**:同一知识域的 wiki 同步串行执行(域级锁),避免「撤权 → 恢复」两次同步并发导致中间态页面残留。
13. **文件名清洗**:上传文件名统一清洗为合法 UTF-8(Windows 客户端可能送 GBK 文件名),非法字节替换为 `_`,并去掉路径分隔符。
14. **密级并入可见范围(单一输入)**:上传表单不再提供「密级」下拉——两套输入必然出现「授权给了某人,但密级又把他挡在门外」的矛盾
    (用户反馈原话:密级和可见范围是不是有点冲突)。落地为:`store.DeriveSecurityLevel(grants)` 存在「全员 allow」→ 1(公开),
    否则 → 2(内部);`CreateDocument` 登记时计算,`ReplaceGrants` 在同一事务内 `UPDATE assets SET security_level`,
    前端在「可见范围」标题旁以 `.derived-hint` 实时回显推导结果。种子用户里普通用户 clearance 提到 2,保证任何被授权者
    都能通过第 2 步密级判定,冲突不再发生。
15. **表单默认值**:选文件后 `onPickFile` 自动把文件名(去扩展名)填入标题(可改);上传/换版的生效日期默认当天(`todayStr()`)。
16. **授权对象下拉化**:subject_id 由手输改为按类型下拉(部门/角色候选取自用户表去重值,用户为 `姓名(id)`),
    切换类型时自动填默认值——部门默认当前登录用户的部门,角色/用户默认首项;候选与后端判定口径一致,避免手输错值导致授权无效。
17. **引用打开改为右侧文档面板**:问答页点引用角标/chip 不再跳 Wiki 页签或弹 t-drawer,改为 fixed 右侧滑出面板
    (min(640px,44%),无遮罩,可继续提问):文档引用拉 `/api/citations/open` + `/api/files/{version}` 显示原文全文,
    命中片段 `<mark>` 高亮并 scrollIntoView;维基引用拉 `/api/wiki/pages/{id}` 显示主题页,来源行「打开原文」面板内切换到文档视图。
    撤权语义不变:两个接口各自再验读权,失败即 404,面板提示「该内容不可访问或已撤权」。
