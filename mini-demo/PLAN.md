# 企业知识库中台 · 最小可实现 Demo 方案

- 端口:**18080**(Go 单进程同时出 REST API 与静态页面)
- 技术路线:独立 Go module(`mini-demo/`),**不改动原版 WeKnora 任何代码**
- 依据:`artifacts/企业知识库中台技术方案.html`,行为对齐方案 §4.6 / §4.7 / §5.2 / §6.1 的验收例
- 明确去除:**人工审核**。质检简化为「解析成功且有可用切片即自动进入索引与发布」

## 1. 范围

### 保留(演示价值高)

| 能力 | 对应方案章节 | Demo 实现要点 |
|---|---|---|
| 上传登记元数据 | §4.1 | 标题、知识域、密级、可见范围、生效日期,保留原件 |
| 自动加工流水线 | §4.2–4.5 | 解析(docreader)→ 切片 → 稠密+稀疏双向量 → Qdrant → 点数对账 → **自动发布** |
| 文档读权过滤 | §5.2 | 服务端算员工可读版本集合,作为 filter 下推 Qdrant 双路召回 |
| 快速问答 + 引用 | §5.2 / §5.6 | 混合召回 + wRRF + LLM 生成;引用绑定 version_id/chunk_id/锚点,点击重验权限后定位原文 |
| 换版 + 业务日期选版 | §4.6 | daterange 生效区间,新版生效日截断旧版;查询按业务日期选唯一适用版本 |
| 撤权即时生效 | §6.1 | 读路径每次按当前授权状态校验:检索、问答证据、引用打开、Wiki 页面 |
| Redis/Asynq 后台任务 | §4.8 | PG 事件表 outbox + Go 投递器补投 → Asynq(Redis)队列;Worker 幂等消费、失败重试 |
| 重排模型 | §5.2 | 复用 8080 实例「模型设置」中的 `BAAI/bge-reranker-v2-m3`(SiliconFlow `/rerank`);超时/失败回退 wRRF 原序 |
| SeaweedFS 原件存储 | §3 | 复用 step0 容器(127.0.0.1:18333,S3 API),bucket `mini-demo` 存原件与版本快照,引用打开按 object_key 取回 |
| Wiki 页面(最小版) | §4.7 | 主题=知识域;按读者范围拆页;整页全来源鉴权;维基问答模式 |
| 内置测试用户 | — | 模拟企业 IAM:管理员 / 员工小李 / 财务小王 |
| 前端对齐原版风格 | — | Vue3 + TDesign(与原版同一组件库),主题 token 取自原版 `theme.css`(品牌绿 #07c05f 系),左侧栏布局,**用户切换放左下角用户卡片** |

### 去掉 / 降级

- ❌ 人工审核、审核快照、质检规则引擎、GiST 排期冲突处理
- ❌ FAQ 问答库、数据分析师、智能推理(只留快速问答 / 维基问答两个模式)
- ❌ HyDE、问题改写、多轮会话(单轮问答,可后加)
- ❌ 审计、反馈闭环、多租户

## 2. 架构与依赖

```
浏览器 ──► :18080 Go 服务(mini-demo)
              ├─ 静态页 web/(Vue3 + TDesign,风格对齐原版)
              ├─ REST /api/*
              ├─ 投递器(PG outbox → Asynq 补投)
              └─ Asynq Server(queues: pipeline / wiki)
依赖:
  PostgreSQL(demo 自带容器,宿主 127.0.0.1:15432)── 库 mini_demo,存业务表 + outbox 事件
  Redis(demo 自带容器,宿主 127.0.0.1:16379)── Asynq 队列与任务状态
  Qdrant(demo 自带容器,宿主 127.0.0.1:16333)── collection: mini_chunks(dense+sparse 双向量)、mini_wiki(dense)
      ※ 主栈 RETRIEVE_DRIVER=postgres 没有可用 Qdrant,故 demo 自带
  SeaweedFS(复用 step0 容器,127.0.0.1:18333 S3 API)── bucket mini-demo 存原件与版本快照
  docreader(可选)── 解析 PDF/Office;Markdown/TXT 由 Go 原生解析,种子数据不依赖它
模型(复用 8080 实例「模型设置」,已核实配置存在):
  启动时经 docker exec WeKnora-postgres 读 models 表:
    Chat=deepseek-flash、Embedding=text-embedding-3-small / bge-m3、Rerank=BAAI/bge-reranker-v2-m3(SiliconFlow)
  SYSTEM_AES_KEY 为空时按原版 DecryptStoredSecretLenient 逻辑作明文处理;亦可用 demo 环境变量显式覆盖
```

## 3. 数据模型(PostgreSQL,库 `mini_demo`)

| 表 | 关键字段 |
|---|---|
| `users` | id, name, dept, roles[](种子:admin / 小李 / 财务小王) |
| `assets` | id, title, knowledge_domain(=Wiki 主题), security_level, owner_id |
| `asset_versions` | id, asset_id, version_no, object_key, status(processing/published/failed), effective daterange, index_build_id |
| `doc_grants` | id, asset_id, subject_type(all/dept/role/user), subject_id, effect(allow/deny) |
| `chunks` | id, version_id, parent_id, seq, content, page_no, char_start, char_end |
| `term_dict` | term, term_id, df(BM25/IDF 词项表,稀疏向量用) |
| `jobs`(outbox) | id, type(doc:process/wiki:sync), payload jsonb, status(pending/dispatched), created_at — 与业务写同事务登记,投递器补投 Asynq,消费端幂等 |
| `wiki_pages` | id, knowledge_domain, reader_scope_key, security_level, current_revision_id |
| `wiki_revisions` | id, page_id, rev_no, title, aliases, summary, body_md, source_version_ids[], grants_hash |
| `qa_logs` | request_id, user_id, question, mode, business_date, hit_version_ids, citations jsonb, result |

## 4. 核心流程

### 4.1 上传 → 自动发布(无人工环节)

1. `POST /api/docs` multipart:文件 + 元数据 + 可见范围 + 生效日;写 `assets`/`asset_versions`(processing)/`doc_grants`,原件写入 SeaweedFS(bucket `mini-demo`)并记录 object_key
2. worker 领取 `parse` job:docreader 解析 → 按标题/段落切片(约 512 字,带页码与偏移锚点)→ 简化质检(空文档/零切片 → failed 并给原因)
3. 批量 embedding(稠密)+ GoJieba 分词算 BM25 文档侧权重(稀疏)→ Upsert Qdrant 同一数据点双向量,payload 带 `asset_id/version_id/security_level/index_build_id`
4. 点数对账(Scroll 对照 chunks 清单)→ 通过后置 `published`,按生效日维护 daterange(新版生效日落在旧版区间内时自动截断旧版)

### 4.2 快速问答(:18080 单轮)

1. 登录态解析员工 → 计算可读 `(asset, version)` 集合(allow/deny + 密级 + 业务日期选版,默认当天)
2. 双路召回:GoJieba 分词 + IDF 稀疏向量查 `using=sparse`;问题 embedding 查 `using=dense`;两路同一 filter(`version_id in [...]`)
3. wRRF 融合 → 调 Rerank 模型精排(超时或失败按 §5.2 回退:保留复核后的 wRRF 原序前 N 条,记录回退原因)→ 取 Top N 切片,补父块上下文 → LLM 生成答案,要求逐结论带证据编号
4. 服务端校验引用属于本次证据集 → 返回 `answer + citations[{version_id, chunk_id, 页码, 片段}]`;零命中返回「未找到可用依据」

### 4.3 引用打开 / 撤权

- `GET /api/citations/open?version_id&chunk_id`:重验当前读权 + 版本状态 → 按 object_key 从 SeaweedFS 取回原件,返回页码与片段(前端高亮);无权 → 与「不存在」相同的对外结果
- `POST /api/docs/{id}/grants` 改授权 / 撤权:立即生效——检索 filter、问答证据、引用打开、Wiki 页面可见性全部按新状态判定;旧答案中的引用同样打不开

### 4.4 Wiki(最小版,对齐 §4.7 差旅报销验收例)

- **读者范围标识**:来源版本的授权规则排序序列化 + 密级 → 哈希;规则等价才同页(成员恰好相同不算等价)
- **合成**:版本发布后投 `wiki` job——同知识域内按读者范围分组,LLM 从组内来源切片生成 标题/别名/摘要/正文;`wiki_revisions` 保存完整 `source_version_ids` 与 `grants_hash`;组内来源变化只重建该组页面,其他组不受影响
- **整页鉴权**:目录 / 阅读 / 维基问答只出「全部来源当前可读」的页面;任一来源被撤权或撤回,整页立即不可见(对外同「不存在」)
- **维基问答**:`POST /api/chat mode=wiki` → 页面标题/摘要/正文向量召回(`mini_wiki`)→ 整页鉴权 → LLM 按页作答,引用页面修订 + 可沿锚点打开来源原文
- 验收例:全员可读《员工差旅制度》(住宿 650)与仅财务《财务审核手册》同域 → 生成两页;小李只见员工页、问发票审核无依据;小王两页都可见

## 5. API 一览(全部挂 :18080)

| 方法/路径 | 说明 |
|---|---|
| `POST /api/login` | 选测试用户,发简易 token |
| `POST /api/docs` | 上传 + 元数据(管理员) |
| `GET /api/docs` | 文档列表(按读权过滤,含加工状态) |
| `POST /api/docs/{id}/versions` | 换版(新版文件 + 生效日,自动截断旧版) |
| `POST /api/docs/{id}/grants` | 授权 / 撤权 |
| `POST /api/chat` | `{question, mode: quick\|wiki, business_date?, doc_ids?}` → 答案 + 引用 |
| `GET /api/citations/open` | 重验权限后返回原文定位(页码 + 片段) |
| `GET /api/wiki/pages` / `GET /api/wiki/pages/{id}` | Wiki 目录 / 阅读(整页鉴权) |

## 6. 目录结构

```
mini-demo/
  PLAN.md              本方案
  README.md            运行说明 + 演示脚本(第 7 步补)
  go.mod               独立 module,不依赖 weknora 主 module
  cmd/server/main.go
  internal/
    config/    配置加载 + 从 8080 实例 models 表读取 Chat/Embedding/Rerank(含明文兼容解密)
    store/     PG 访问与建表迁移
    objs/      SeaweedFS S3 客户端(原件写入/读取)
    parse/     Markdown/TXT 原生解析;PDF/Office 走 docreader(可选)
    chunker/   切片与锚点
    index/     Qdrant 双向量读写、filter 构造、对账
    embed/     Embedding API
    llm/       Chat API + Rerank API(SiliconFlow 格式)
    acl/       读权判定、业务日期选版、读者范围标识
    pipeline/  加工 worker(parse→chunk→index→publish)
    wiki/      主题分组、LLM 合成、整页鉴权
    qa/        快速问答、维基问答、wRRF、重排回退
    httpapi/   REST + 静态页 + 登录中间件
  web/         Vue3 + TDesign 单页(与原版同组件库):
               左侧栏(Logo、导航:问答/文档/Wiki)+ 左下角用户卡片点击切换用户;
               问答页对齐原版 chat 布局,引用角标点击弹原文定位;
               主题 token 复用原版 theme.css(品牌绿 #07c05f 系、灰阶、圆角、阴影)
  seed/        《员工差旅制度》新旧两版 + 《财务审核手册》Markdown、种子用户 SQL
```

## 7. 实施步骤(每步可独立验收)

1. **骨架**:go module、配置加载、demo compose(PostgreSQL:15432 + Qdrant:16333 + Redis:16379)、SeaweedFS bucket 连通检查、:18080 出静态页与健康检查
2. **登录 + 模型加载 + 上传**:种子用户;前端 TDesign 布局(左侧栏 + 左下角用户切换);从 8080 models 表加载 Chat/Embedding/Rerank;上传表单、元数据与授权落库、原件写 SeaweedFS、文档列表
3. **加工流水线**:outbox + 投递器 + Asynq Worker:解析 → 切片 → 双向量 → Qdrant → 对账 → 自动发布(状态可见,失败可重试)
4. **快速问答**:权限集合 → 双路召回 + wRRF → Rerank 精排(带回退)→ 生成 → 引用绑定与打开
5. **版本与撤权**:换版 + 业务日期选版 + daterange 截断;授权变更即时生效
6. **Wiki**:分组合成 → 目录/阅读整页鉴权 → 维基问答模式
7. **收尾**:种子数据、README 演示脚本(下面 6 条)、自测通过

## 8. 演示脚本(验收用)

1. 管理员上传《员工差旅制度》旧版(住宿 500 元,全员可读,2025-01-01 起)→ 自动发布
2. 换版上传新版(650 元,2026-01-01 生效)+ 上传仅财务可读《财务审核手册》(同知识域「差旅报销」)
3. 小李问「北京住宿上限」→ 今天答 650 并引用新版;指定业务日期 2025-12-28 → 答 500、标历史版本
4. 小李问「发票审核流程」→ 未找到可用依据;切财务小王 → 命中手册;Wiki 目录里小李只见员工页
5. 管理员撤销小李对《员工差旅制度》读权 → 小李立即检索不到、旧答案引用打不开、员工差旅 Wiki 页消失
6. 点击引用 → 重验权限后弹出原文页码与高亮片段
