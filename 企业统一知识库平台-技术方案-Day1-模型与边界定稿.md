# 企业统一知识库平台 详细技术方案 · Day 1：模型与边界定稿

| 项 | 内容 |
|---|---|
| 文档状态 | 评审稿 V0.1（Day 1 交付，待内部评审） |
| 调研日期 | 2026-12-04 |
| 需求基线 | 《企业统一知识库平台产品需求说明书》V1.0 评审稿（2026-11-26） |
| 源码基线 | 本地 WeKnora 0.9.1，Git 提交 `2936e4404`，工作区无源码改动 |
| 上游输入 | `企业统一知识库平台-Go语言选型调研报告.md`（静态核查结论） |
| 决策口径 | 已确定基于 WeKnora 二次开发；Go 为主后端；外部平台提供解析 / Embedding / Rerank / 生成 / 业务 Agent 编排 |
| 工期口径 | 5 个工作日纯技术方案（本文件为 Day 1）；PoC 实测数据后置校准，相关数值标注「待 PoC」 |

> 本文件只覆盖 Day 1 的四个地基模型：二开边界矩阵、资产与版本状态机、权限判定模型、撤权传播模型。它不是完整技术方案；Day 2~5 分别覆盖接入加工、检索生成接口、横切运营、回填评审。所有「已证实」结论均来自本轮源码核查（附录 B），未核实项显式列入待核定清单，不以静态结论冒充运行验收。

---

## 0. 本日范围与验收口径

### 0.1 「每个环节细节实现」的 8 件套

本方案对每一项功能需求（FR）与每一个模型，均按 8 件交付，缺一不算完成：

| # | 件 | 本日对应章节 |
|---|---|---|
| 1 | 数据模型（表 / 字段 / 唯一键 / 索引） | §3 |
| 2 | 状态机（状态、迁移条件、失败回退） | §4 |
| 3 | 接口契约（请求 / 响应 / 错误码） | §7 |
| 4 | 权限与版本判定点（落到具体层与文件） | §5.4、§5.5 |
| 5 | WeKnora 源码改动点（复用 / 改造 / 新增 / 裁剪，标到包与文件） | §2 |
| 6 | 幂等、重试、补偿、死信 | §6.4、§8 |
| 7 | 贯穿字段（request_id / asset_id / version_id / chunk_id / authz_epoch） | §3.5 |
| 8 | 验收用例（映射到 AC-01~12） | §9 |

### 0.2 本日交付物清单

- 源码事实基线（As-is），区分「已证实存在 / 已证实不存在 / 本轮未覆盖待核定」。
- 二开边界矩阵：四类动作落到具体包与文件。
- 三套可编码模型：DDL、状态迁移表、判定伪代码。
- 撤权全链路六段设计与 60 秒验收口径。

### 0.3 本日不产出（明确边界）

- 不写 25 项 FR 的逐链路 LLD（Day 2~4）。
- 不产出性能实测值、改造人日、组件兼容矩阵实测（Day 5 / PoC 档）。
- 不改动任何源码、不建表、不启动服务。

---

## 1. 源码事实基线（As-is）

### 1.1 核查方法

对 `D:/workspace/WeKnora` 做定向符号检索与关键结构体读取，覆盖类型定义、文档处理收尾、检索目标组装、权限检查、对象存储预签名、异步任务、数据源替换七处入口。凡本轮未逐文件覆盖的路径，不写「已证实不存在」，统一列入 §1.3。

### 1.2 已证实的事实表

| # | 证据位置 | 现状（As-is） | 对 PRD 的影响 |
|---|---|---|---|
| F-01 | `internal/types/knowledge.go:168-251` | `Knowledge` 为单体实体：`ID / TenantID / KnowledgeBaseID / ParseStatus / EnableStatus / Metadata(JSON) / CustomMetadata / DeletedAt(gorm.DeletedAt 软删)`。无独立资产表、无不可变版本表 | PRD 5.1 要求 Source / Asset / Version / Chunk 分层，需拆分 |
| F-02 | `internal/types/knowledge.go:46-72` | `ParseStatus` 常量：pending / processing / finalizing / completed / failed / deleting / cancelled | 是「加工状态」不是「发布治理状态」，缺草稿 / 待审 / 已发布 / 已过期 / 已撤回 |
| F-03 | `internal/types/knowledge.go:324,357,374` | `Version int` 仅存在于 metadata，默认 1，用于手工 Markdown 版本 | 非跨来源统一的不可变版本，无法支撑 V1/V2 并存与原子切换 |
| F-04 | `internal/types/knowledge.go:204` | `EnableStatus string`，取值 `enabled` | 单一开关，无「加工成功」与「允许对外服务」分离 |
| F-05 | `internal/application/service/knowledge_process.go:165,296,506` | 索引收尾直接把 `EnableStatus` 置为 `enabled`；`:419` 用 `EnableStatus || StorageSize>0 || ProcessedAt!=nil` 判断已处理 | 索引完成即等于可服务，V2 部分索引 / 待审时无法保证 V1 仍为唯一默认版本（AC-04 / AC-09） |
| F-06 | `internal/application/service/knowledge_process.go:649` | 处理中有「删除旧的索引数据」步骤 | 就地替换，不是双索引隔离 + 原子切换（FR-025 / AC-11） |
| F-07 | `internal/application/service/knowledge_datasource_replace.go:44-50,69-126` | 数据源替换为：先 `planKnowledgeDelete` 软删旧行 → INSERT 新行（`ReplaceKnowledge`）→ 提交后才 `executeKnowledgeDelete` / `HardDeleteKnowledge`。注释明确「Never run the delete cascade before the INSERT commits」「committed replacement is immediately discoverable on retry」 | 替换语义是「旧行退休 + 新行立即可发现」，而新行解析仍异步；待审 V2 存在提前可见与「无已发布版本」空窗风险 |
| F-08 | `internal/application/service/session_knowledge_qa.go:70-146,278-305` | `resolveKnowledgeBases` → `buildSearchTargets`，按 `knowledgeBaseIDs / knowledgeIDs` 组装范围；权限检查为 `kbReadPermissions(...).Check(kb.ID, kb.TenantID, OrgRoleViewer)` | 权限粒度是知识库级角色，不是源系统文件 ACL（PRD 5.3） |
| F-09 | `internal/handler/knowledge.go:121-217,362-372` | `requireKBOwnershipOrAdmin` / `validateKnowledgeBaseAccess` / `access.ResolveKB` / `access.RequireKBWrite`，角色为 `OrgRoleAdmin / Editor / Viewer` | 库级 RBAC + 资源归属，缺文档级源 ACL、密级、场景授权交集 |
| F-10 | `internal/application/service/knowledgebase_search.go:328,545,575,586` | `params.KnowledgeIDs` 分别下推到向量路与关键词路；`:228-247` 注释说明 `GetKnowledgeBaseByIDs` 为 tenant-agnostic、授权在别处 | 已有「按文档 ID 限定范围」的过滤通道，可作为权限下推的落点；但当前过滤条件是请求方给定的 ID 集合，需改为服务端强制生成 |
| F-11 | `internal/application/service/file/s3.go:384-403` | `GetFileURL` 用 `s3.WithPresignExpires(24*time.Hour)` | 预签名链接 24 小时有效，撤权后旧链接仍可取原文（AC-03 旁路） |
| F-12 | `config/config.yaml:16` | `fallback_strategy: "model"` | 仓库默认「模型兜底」，与 PRD FR-017 证据不足应拒答冲突 |
| F-13 | `internal/router/task.go:25-51,73-134` | Asynq 多 Server（core / postProcess / enrichment / maintenance / shared / wiki）、`DeadLetterRepo`、`asynqRetryDelayFunc`、重试退避 | 有任务重试与死信基础，但无 epoch / fencing；撤权后旧任务可复活可见性 |
| F-14 | `internal/application/service/session_knowledge_qa.go:90-93` | `FallbackStrategy` 从配置读取，默认 `FallbackStrategyFixed`；配置实际值为 `model` | 需在权威场景强制改为拒答，且不可被场景配置覆盖放大 |

### 1.3 本轮未覆盖、Day 1 源码精读待逐文件核定

以下结论**不能**仅凭现有调研报告下断言，需在 Day 1 精读时确认后再定稿（影响 §5.4 判定点清单与 §2 改造点）：

| 待核定项 | 要回答的问题 | 影响 |
|---|---|---|
| 问答 / 检索缓存实现位置与键构成 | 是否存在 `chat_pipeline` 或 SDK 层结果缓存；键里是否含用户 / 场景 / 版本 | §6.5 缓存键是否需从零建 |
| 会话历史引用与上下文复用 | `agent_history.go` / `chat_pipeline` 命中历史引用时是否重新查权限 | §5.6 逐轮复核落点 |
| 引用定位接口 | `citations` 端点是否独立重鉴权 | §5.4 判定点 P7 |
| MCP / IM / Widget / Agent 工具入口 | 是否共用 `resolveKnowledgeBases` 与 PDP | §5.4 判定点 P8~P11 是否需新增收口 |
| 派生数据清单 | 摘要 / FAQ / 问题生成 / 图谱 / Wiki chunk 的落库表与索引写入点 | §6.7 失效覆盖面 |
| 审计与日志 | `audit_log.go` 记录的字段，是否含 query 正文 | §6.9 侧信道与脱敏 |

> 上表任何一项若核定为「已有但不符合」，计入改造；「没有」，计入新增。Day 1 结束前必须逐项勾销，否则 §5.4 / §6.7 只能标注「待定」，不满足 8 件套。

---

## 2. 二开边界矩阵

四类动作定义：**复用**=保留不改或仅配置；**改造**=在现有文件内改语义；**新增**=新建包 / 表 / 服务；**裁剪**=首期禁用或隔离，防止非权威来源进入正式答案。

### 2.1 复用（Reuse）

| 能力 | 现有位置 | 复用方式 | 备注 |
|---|---|---|---|
| Qdrant / 关键词 / 多后端检索适配 | `internal/application/repository/retriever/` | 保留驱动与批量写入、滚动、按文档过滤 | 仅替换 payload 与强制过滤条件来源 |
| S3 对象读写删 | `internal/application/service/file/s3.go:288` 等 | 保留 `GetObject` / 上传 / 删除 | 仅改 `GetFileURL`（见改造 R-07） |
| 外部解析 HTTP 协议 | `internal/infrastructure/docparser/http_parser.go` | 保留 Markdown / 图片引用 / 位置块解析契约 | 需补解析器版本、页码、表格结构字段 |
| 模型 API 适配 | `internal/models/api` | 保留生成 / Embedding / Rerank 的 Go 协议适配 | 版本信息须进入 `retrieval_log` |
| 异步任务框架 | `internal/router/task.go`（Asynq + Redis + 死信） | 保留队列、Worker、重试退避、DLQ | 增加 fencing 校验（改造 R-08） |
| 处理阶段日志 | `internal/types/knowledge_span.go`、五类阶段 | 保留解析 / 切片 / 向量化 / 多模态 / 后处理阶段记录 | 阶段日志不等于引用可追踪，需补贯穿字段 |
| 可观测导出 | `internal/tracing/langfuse/exporter.go`、`events.go` | 保留 OTLP → Langfuse | 升级后回归兼容性 |
| 前端管理页骨架 | `frontend/src` | 保留 console 框架与角色路由 | 页面级验收在 Day 4 |

### 2.2 改造（Modify）

| ID | 位置 | 改动 | 对应 PRD / AC |
|---|---|---|---|
| R-01 | `internal/types/knowledge.go` | 单体 `Knowledge` 拆为「资产 + 版本」引用；`Metadata.Version(int)` 退役，改由 `knowledge_version` 表管理 | FR-007 / AC-04 |
| R-02 | `internal/application/service/knowledge_process.go:165,296,506` | 取消「索引收尾即 `enabled`」；改为写 `index_status=completed` 后由发布编排器判定，只有 `publish` 事务才切换 `asset.current_version_id` | FR-012 / AC-04 / AC-09 |
| R-03 | `internal/application/service/knowledge_datasource_replace.go` | 数据源替换由「软删旧 + 插新 + 清理」改为「新建 V(n+1) 待审版本 + V(n) 保持 current，直至发布原子切换」 | FR-007 / AC-04 / AC-09 |
| R-04 | `internal/application/service/session_knowledge_qa.go:70-146` | `resolveKnowledgeBases` 之后插入统一 PDP，强制生成 `allowed_asset_ids`；`FallbackStrategy` 在权威场景锁为 `reject`，禁止 model 兜底 | FR-013 / FR-017 / AC-02 / AC-07 |
| R-05 | `internal/application/service/knowledgebase_search.go:545,575` | 两路 `KnowledgeIDs` 由「请求方入参」改为「PDP 输出的服务端强制条件」；召回后增加二次复核 | FR-013 / AC-02 |
| R-06 | `internal/handler/knowledge.go:145-217` | `validateKnowledgeBaseAccess` 保留库级 RBAC 作第一道，之后叠加文档级源 ACL + 密级 + 场景授权交集 | FR-009 / AC-02 |
| R-07 | `internal/application/service/file/s3.go:384-403` | 预签名由 `24*time.Hour` 改为短时效（`<= 60s`，待 PoC 定值）或改为业务网关代理取流、每次重鉴权 | FR-016 / AC-03 |
| R-08 | `internal/router/task.go` 及任务 handler | 任务载荷携带 `base_authz_epoch`，写入 / 启用前比对权威 epoch，落后即丢弃并补偿 | AC-05 |
| R-09 | `config/config.yaml:16` | `fallback_strategy` 默认值改为 `reject`；按场景白名单显式开启其他策略 | FR-017 |

### 2.3 新增（Add）

| ID | 新增内容 | 落点 | 对应 |
|---|---|---|---|
| A-01 | 资产 / 版本 / ACL / 场景视图 / 撤权事件 / 索引记录 / 检索日志 / 引用 / 反馈任务等表 | `migrations/` + `internal/types/` + `internal/application/repository/` | §3 |
| A-02 | 统一权限判定点 PDP（`Authorize` / `AllowedAssets` / `Reverify`） | 新增 `internal/application/service/authz/` | §5 |
| A-03 | 发布编排器（构建 → 校验 → 原子切换 → 回滚） | 新增 `internal/application/service/publish/` | §4 |
| A-04 | 撤权分发器（事件 → 逻辑失效 → 派生清理 → 补偿） | 新增 `internal/application/service/revocation/` | §6 |
| A-05 | 撤权权威状态与 `authz_epoch` 单调计数器 | `asset_authz_state` 表 + PG 序列 | §3.2 |
| A-06 | 对账 / 巡检 Worker（扫 Qdrant、缓存、PG 孤立点） | 挂 `maintenance` 队列 | §6.8 |
| A-07 | Owner 审核工作流、有效期 / 冲突治理、评测门禁、反馈闭环 | `internal/application/service/governance/`（Day 3 展开 LLD） | FR-008 / 010 / 021 / 022 |
| A-08 | 六类标准服务接口与统一错误码 | `internal/handler/` + `internal/router/`（Day 3 展开 LLD） | FR-020 |

### 2.4 裁剪（Cut / 首期隔离）

PRD 3.5 明确非目标：平台不做全局路由、模型训练、业务 Agent 编排、通用网盘、个人长期记忆。WeKnora 自带能力需在首期**隔离**，防止非权威来源进入正式制度答案：

| 能力 | 现有位置 | 首期处置 | 风险 |
|---|---|---|---|
| Agent 多步 / 工具 / 技能 / 沙箱 / 浏览器 | `internal/agent/`、`internal/application/service/builtin_skills/` | 正式知识服务链路不启用；仅在独立评测环境验证 | 工具 / 联网 / 记忆把非权威来源带入答案 |
| Wiki / 知识图谱 | `internal/agent/` wiki、`internal/application/repository` graph | FR-019 归 P1，基础检索验收前不启用 | 派生数据撤权覆盖面扩大 |
| 跨会话长期记忆 | agent memory | 交由全域用户记忆中心，不纳入权威知识 | 生成内容被误当权威 |
| 网站 / 网络搜索兜底 | web search provider | 权威场景禁用 | 与 FR-017 拒答冲突 |
| IM 频道 / Widget 直接问答 | channel 适配 | 若保留，必须接同一 PDP（见 §5.4 P9~P11 待核定） | 旁路越权 |
| 模型兜底 | `fallback_strategy` | 改 `reject`（R-09） | 幻觉 |

> 二开策略结论：Go 主服务内「复用检索 / 任务 / 追踪骨架，改造版本与权限语义，新增治理与撤权层，裁剪非权威能力」。这是「深度二开」而非「配置化接入」，改造集中在 `types / knowledge_process / datasource_replace / session_knowledge_qa / knowledgebase_search / handler / s3 / task` 八处核心文件，也是二开风险与工时的主来源。

---

## 3. 数据模型（可编码）

### 3.1 设计原则

1. **内容与权限解耦**：资产 / 版本表只存内容与治理状态；权限权威状态单独存 `asset_authz_state`，撤权时只改一处。
2. **单一事实源**：PostgreSQL 为权威；Qdrant、缓存、对象存储、会话均为派生，只可滞后、不可领先。
3. **不可变版本**：`knowledge_version` 一旦发布不可修改，更新只能新建版本。
4. **派生继承**：每个 chunk / 索引 payload 携带 `asset_id + version_id + authz_epoch`，任何读路径可离线判定陈旧。
5. **场景只存引用**：`scene_view_asset` 只存 asset 引用与过滤策略，不复制正文 / 切片 / 向量（PRD 9.4）。

### 3.2 PostgreSQL DDL（核心表）

```sql
-- 全局唯一知识资产：跨场景引用同一 ID
CREATE TABLE knowledge_asset (
  asset_id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         BIGINT NOT NULL,
  domain_id         UUID NOT NULL,               -- 知识域
  source_system     VARCHAR(128) NOT NULL,      -- 权威来源系统标识
  source_object_id  VARCHAR(512) NOT NULL,      -- 源系统内文件/条目 ID
  owner_id          VARCHAR(128) NOT NULL,      -- 业务 Owner
  title             VARCHAR(1024) NOT NULL,
  classification    SMALLINT NOT NULL,          -- 密级：数值越大越受限
  authority_level   SMALLINT NOT NULL DEFAULT 0,-- 权威来源等级（冲突裁决用）
  current_version_id UUID,                      -- 当前对外服务版本（原子切换点）
  state             VARCHAR(32) NOT NULL,       -- 见 §4.1
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, source_system, source_object_id)   -- 全局去重 FR-006
);
CREATE INDEX idx_asset_domain ON knowledge_asset(domain_id, state);

-- 不可变版本
CREATE TABLE knowledge_version (
  version_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  asset_id          UUID NOT NULL REFERENCES knowledge_asset(asset_id),
  version_no        INT NOT NULL,
  content_uri       TEXT NOT NULL,               -- 原始快照（SeaweedFS key）
  content_hash      VARCHAR(128) NOT NULL,
  parser_version    VARCHAR(64) NOT NULL,       -- 解析器版本
  chunk_policy_ver  VARCHAR(64) NOT NULL,       -- 切片策略版本
  effective_from    TIMESTAMPTZ,
  effective_to      TIMESTAMPTZ,
  review_state      VARCHAR(32) NOT NULL,       -- draft/reviewing/approved/rejected
  reviewer_id       VARCHAR(128),
  index_status      VARCHAR(32) NOT NULL,       -- building/partial/complete/failed
  published_at      TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (asset_id, version_no)
);
-- 部分唯一索引：同一资产最多一个「已发布且有效」版本
CREATE UNIQUE INDEX uq_one_published_version
  ON knowledge_version(asset_id)
  WHERE review_state='approved' AND index_status='complete'
        AND published_at IS NOT NULL AND effective_to IS NULL;

-- 源系统 ACL 快照（权限权威来源，只收窄不放大）
CREATE TABLE asset_acl (
  asset_id       UUID NOT NULL REFERENCES knowledge_asset(asset_id),
  principal_type VARCHAR(16) NOT NULL,          -- user / group / role / org_unit
  principal_id   VARCHAR(256) NOT NULL,
  permission     VARCHAR(16) NOT NULL,          -- read
  src_epoch      BIGINT NOT NULL,               -- 源系统权限版本号
  synced_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (asset_id, principal_type, principal_id)
);

-- 权限权威状态：单调 epoch 是撤权传播与 fencing 的锚
CREATE TABLE asset_authz_state (
  asset_id      UUID PRIMARY KEY REFERENCES knowledge_asset(asset_id),
  authz_epoch   BIGINT NOT NULL DEFAULT 1,
  tombstone     BOOLEAN NOT NULL DEFAULT FALSE, -- 撤回/删除标记
  state         VARCHAR(24) NOT NULL DEFAULT 'active', -- active/revoking/revoked
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 场景视图：只存引用
CREATE TABLE scene_view (
  view_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   BIGINT NOT NULL,
  scene_code  VARCHAR(128) NOT NULL,
  strategy_ver VARCHAR(64) NOT NULL,            -- 检索/重排/拒答策略版本
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, scene_code)
);
CREATE TABLE scene_view_asset (
  view_id   UUID NOT NULL REFERENCES scene_view(view_id),
  asset_id  UUID NOT NULL REFERENCES knowledge_asset(asset_id),
  filters   JSONB,                             -- 额外收窄条件，不得放大
  PRIMARY KEY (view_id, asset_id)
);

-- 撤权事件（审计 + 驱动）
CREATE TABLE revocation_event (
  event_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  event_type    VARCHAR(32) NOT NULL,           -- acl_tighten/asset_withdraw/asset_delete/scene_revoke
  asset_id      UUID,
  principal_id  VARCHAR(256),
  scene_code    VARCHAR(128),
  src_epoch     BIGINT,
  accepted_at   TIMESTAMPTZ NOT NULL DEFAULT now(),  -- T0：60s 口径起点
  applied_at    TIMESTAMPTZ,                        -- T1：权威状态生效
  propagated_at TIMESTAMPTZ,                        -- T2：所有读路径拒绝
  status        VARCHAR(24) NOT NULL DEFAULT 'pending',
  detail        JSONB
);
CREATE INDEX idx_revoke_status ON revocation_event(status, accepted_at);

-- 索引记录（构建/切换/回滚可追踪）
CREATE TABLE index_record (
  index_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  version_id   UUID NOT NULL REFERENCES knowledge_version(version_id),
  index_type   VARCHAR(24) NOT NULL,            -- vector / keyword / graph
  model_id     VARCHAR(128),                   -- Embedding 模型版本
  expected_cnt INT NOT NULL,
  actual_cnt   INT,
  state        VARCHAR(24) NOT NULL,           -- building/verifying/active/retired/failed
  authz_epoch  BIGINT NOT NULL,                -- 构建时快照
  built_at     TIMESTAMPTZ
);

-- 检索日志（决策还原）
CREATE TABLE retrieval_log (
  request_id    VARCHAR(128) NOT NULL,
  user_hash     VARCHAR(128) NOT NULL,         -- 不存明文身份
  scene_code    VARCHAR(128) NOT NULL,
  query_hash    VARCHAR(128) NOT NULL,         -- 正文按密级脱敏
  asset_id      UUID,
  version_id    UUID,
  chunk_id      UUID,
  authz_epoch   BIGINT,
  decision      VARCHAR(32),                  -- allow/deny/reject_no_evidence/conflict
  reason_code   VARCHAR(48),                  -- 对齐 PRD 9.5
  latency_ms    INT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_retrieval_req ON retrieval_log(request_id);

-- 引用（点击重鉴权）
CREATE TABLE citation (
  citation_id  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  request_id   VARCHAR(128) NOT NULL,
  asset_id     UUID NOT NULL,
  version_id   UUID NOT NULL,
  chunk_id     UUID NOT NULL,
  section_path TEXT,
  page_no      INT,
  effective_from TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE feedback_task (
  task_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  request_id  VARCHAR(128) NOT NULL,
  asset_id    UUID,
  version_id  UUID,
  owner_id    VARCHAR(128),
  state       VARCHAR(24) NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 3.3 从现有 `Knowledge` 迁移映射

| 现有字段 | 目标 | 处置 |
|---|---|---|
| `ID / TenantID / KnowledgeBaseID` | `knowledge_asset.asset_id / tenant_id / domain_id` | KB 归并为知识域，保留映射表 |
| `Source / FileHash / FilePath` | `source_system + source_object_id` / `content_hash` / `content_uri` | 拆分并规范化 |
| `Metadata.Version(int)` | `knowledge_version.version_no` | 退役 |
| `ParseStatus` | `knowledge_version.index_status` | 语义收窄为「加工状态」 |
| `EnableStatus` | `knowledge_asset.state` + `current_version_id` | 由发布事务统一切换 |
| `DeletedAt` | `asset_authz_state.tombstone` + `state=revoked` | 逻辑失效优先，物理清理异步 |
| `Tags / CustomMetadata` | 受控元数据字段 | 缺必填项阻止发布（FR-005） |

迁移策略（Day 4 细化）：双写过渡 → 存量一次性回填 → 校验切片 / 向量数一致 → 切读 → 停写旧模型。回滚点为切读开关。

### 3.4 Qdrant payload schema（强制字段）

```json
{
  "chunk_id": "uuid",
  "asset_id": "uuid",
  "version_id": "uuid",
  "domain_id": "uuid",
  "classification": 3,
  "authority_level": 2,
  "effective_from": "2026-01-01T00:00:00Z",
  "effective_to": null,
  "review_state": "approved",
  "index_status": "complete",
  "authz_epoch": 17,
  "section_path": "3.2 报销标准",
  "page_no": 12,
  "acl_digest": "sha256(...)"
}
```

- `acl_digest`：源 ACL 快照摘要，用于判定向量点是否与权威 ACL 一致。
- 两路检索（向量 + 关键词）必须都能按 `asset_id / version_id / classification / effective_* / authz_epoch` 下推过滤。
- payload 里**不存**用户级授权清单：授权是请求时计算，避免 ACL 变更需批量改写向量点。

### 3.5 贯穿字段字典

| 字段 | 生成点 | 必须出现的环节 |
|---|---|---|
| `request_id` | 接口入口 | 检索日志、引用、撤权对账、链路追踪、审计 |
| `asset_id` | 资产注册 | 版本、切片、索引、引用、日志、缓存键 |
| `version_id` | 版本创建 | 切片、索引、答案、引用、缓存键 |
| `chunk_id` | 切片 | 索引、召回、上下文、引用 |
| `authz_epoch` | `asset_authz_state` 单调递增 | 索引 payload、任务载荷、缓存键、in-flight 快照、对账 |
| `view_id / scene_code` | 场景授权 | PDP 判定、缓存键、检索日志 |
| `src_epoch` | 源系统 | ACL 同步幂等、乱序事件丢弃 |

---

## 4. 资产与版本状态机

### 4.1 状态定义（对齐 PRD 6.1）

| 状态 | 含义 | 检索与问答 |
|---|---|---|
| `draft` 草稿 | 已提交未加工完 | 仅贡献者 / 审核人可见，不进正式 |
| `reviewing` 待审核 | 自动检查完成待 Owner / 审核人 | 不得进入正式场景 |
| `building` 更新中 | 已有线上版本，新版本解析 / 索引中 | **线上继续使用当前 `current_version_id`** |
| `published` 已发布 | 审核通过且索引完整 | 按权限与场景参与服务 |
| `expired` 已过期 | 超过 `effective_to` 或被新版替代 | 默认不用于当前答案 |
| `withdrawn` 已撤回 / 归档 | 错误 / 风险 / 删除 / 撤权 | 新请求不可检索 |

`knowledge_version.index_status` 独立子状态：`building / partial / complete / failed`，与资产状态正交——这是「加工成功」与「允许对外服务」分离的关键（R-02）。

### 4.2 迁移条件表

| From | To | 触发 | 前置条件 | 失败回退 |
|---|---|---|---|---|
| — | `draft` | 来源注册 / 文件上传 | 来源、Owner、密级、可见范围齐全，否则拒收 | 不建版本 |
| `draft` | `reviewing` | 自动质量检查通过 | 解析器版本、切片策略、结构完整性、必填元数据 | 退回 `draft` 并记录原因 |
| `reviewing` | `rejected` | 审核退回 | 记录退回原因 / 会签 / 超时 | 保留草稿 |
| `reviewing` | `building` | 审核通过 | 生成 `version_no = max+1`，内容快照冻结 | 中止，不建索引 |
| `building` | `building` | 索引部分完成 / 失败重试 | `index_status=partial/failed`，**不改 `current_version_id`** | 重试、告警、DLQ；V1 继续服务 |
| `building` | `published` | 索引完整 + 权限校验 + 抽样检索通过 | 见 §4.3 原子切换 | 任一不满足则留在 building |
| `published` | `expired` | `effective_to` 到期 / 被新版替代 | 新版已 published | 保留可追溯 |
| `published` | `withdrawn` | 撤回 / 删除 / 撤权事件 | 见 §6 逻辑失效优先 | 不可自动恢复 |
| `any` | `withdrawn` | 撤权事件 | 优先级高于普通更新（PRD 10.2） | — |

### 4.3 原子切换（发布事务）

发布是**单一 PG 事务**内的指针切换，答案与引用同时指向新版本：

```sql
BEGIN;
  -- 1. 校验新版本具备发布资格
  SELECT index_status, review_state INTO v FROM knowledge_version
    WHERE version_id = $new FOR UPDATE;
  IF v.index_status <> 'complete' OR v.review_state <> 'approved' THEN ROLLBACK; END IF;

  -- 2. 唯一已发布版本约束保证不出现双活
  UPDATE knowledge_version SET effective_to = now()
    WHERE asset_id = $asset AND effective_to IS NULL AND published_at IS NOT NULL;

  UPDATE knowledge_version
     SET published_at = now(), effective_from = COALESCE(effective_from, now())
   WHERE version_id = $new;

  -- 3. 单一指针原子切换
  UPDATE knowledge_asset SET current_version_id = $new, state = 'published'
   WHERE asset_id = $asset;

  -- 4. 索引记录切换（active / retired）
  UPDATE index_record SET state='retired' WHERE version_id = $old;
  UPDATE index_record SET state='active'  WHERE version_id = $new;
COMMIT;
```

- 切换前校验：切片数 == 预期数、向量写入数一致、无重复 chunk、`authz_epoch` 一致、抽样黄金问题通过。
- 任何一步失败 → 整体回滚，`current_version_id` 仍指向 V1（AC-04 / AC-09）。
- 答案与引用都从 `current_version_id` 解析，因此切换后两者同步；旧引用携带旧 `version_id`，点击时经 PDP 判为 `VERSION_UNAVAILABLE` 或 `PERMISSION_DENIED`。

### 4.4 与现有实现的桥接

- `knowledge_process.go` 的 `EnableStatus='enabled'` 改为写 `knowledge_version.index_status='complete'`，**不再**触发对外可见（R-02）。
- `knowledge_datasource_replace.go` 的「软删旧 + 插新」改为「插 V(n+1) 待审 + 保持 V(n) current」（R-03）；现有 `planKnowledgeDelete` 的清理顺序经验（先提交 INSERT 再清理）保留为清理阶段参考，但目标对象由「行」变为「退役版本的索引与对象」。
- V2 待审 / 索引失败 / 部分同步时，`current_version_id` 不变 → V1 是唯一默认版本（AC-04 / AC-09）。

### 4.5 幂等键

| 操作 | 幂等键 |
|---|---|
| 来源同步事件 | `(tenant_id, source_system, source_object_id, src_epoch)` |
| 版本创建 | `(asset_id, version_no)` 唯一约束 |
| 切片 / 向量写入 | `(version_id, chunk_id, index_type, model_id)` |
| 发布切换 | `(asset_id, version_no)` + 事务锁 |
| 撤权事件 | `(event_type, asset_id, principal_id, src_epoch)` |

---

## 5. 权限判定模型

### 5.1 判定公式（只收窄，不放大）

对请求 `(user u, scene s)` 与候选切片 `c`，允许进入模型上下文当且仅当：

```
Allow(u, s, c) =
    SourceACL(c.asset_id, u)                      -- 源系统文件权限
  AND SceneGrant(s, c.asset_id)                  -- 场景授权视图（只能收窄）
  AND Clearance(u) >= c.classification           -- 密级
  AND DomainScope(s, c.domain_id)                -- 知识域
  AND c.version.review_state = 'approved'
  AND c.version.index_status = 'complete'
  AND c.asset.current_version_id = c.version_id  -- 有效版本
  AND c.effective_from <= now() < c.effective_to -- 有效期
  AND c.authz_epoch = current_authz_epoch(c.asset_id)  -- 未撤权
  AND NOT tombstone(c.asset_id)
```

**核心约束**：源 ACL 是上界，平台补充的场景授权 / 密级 / 版本 / epoch 只能让集合变小。任何「OR」或「兜底放开」都是缺陷。已明确废弃「库内文件统一继承知识库权限」的错误设计。

### 5.2 五类输入

| 输入 | 来源 | 同步方式 | 陈旧处理 |
|---|---|---|---|
| 源系统 ACL | 权威来源系统 | 事件推送优先 + 定时全量对账 | `src_epoch` 落后即拒绝服务该资产 |
| 用户身份 / 组织 / 岗位 | 企业 IAM | 请求上下文透传（不落库明文） | 令牌失效即拒 |
| 场景授权 | `scene_view` | 配置变更走撤权事件 | epoch 递增 |
| 密级 / 权威等级 | 受控元数据 | 随版本冻结 | 缺字段阻止发布 |
| 有效期 / 版本状态 | `knowledge_version` | PG 事务 | 实时读权威状态 |

### 5.3 统一判定点 PDP（新增 A-02）

```go
// internal/application/service/authz/pdp.go
type Decision struct {
    Allowed         bool
    AllowedAssetIDs []string   // 供两路检索下推的服务端强制集合
    EpochSnapshot   int64      // 本次请求采用的 authz epoch 快照
    ReasonCode      string     // 对齐 PRD 9.5
}

// 请求入口调用一次：生成强制过滤集合
func (p *PDP) Authorize(ctx context.Context, u User, s Scene, q Query) (Decision, error)

// 召回后调用：对候选逐条二次复核（防过滤下推遗漏 / 缓存候选）
func (p *PDP) Reverify(ctx context.Context, d Decision, chunks []Chunk) ([]Chunk, error)

// 每次引用点击 / 原文访问 / 每轮会话调用
func (p *PDP) ReverifyOne(ctx context.Context, u User, s Scene, ref Ref) (Decision, error)
```

- `Authorize` 输出 `AllowedAssetIDs`，由服务端强制注入 `knowledgebase_search.go` 两路过滤（R-05），**不接受**请求方传入的 `knowledge_ids` 作为授权依据。
- `EpochSnapshot` 供 §6.6 in-flight 复核；`ReasonCode` 供审计与拒答。
- 空授权集 → 直接返回 `NO_RELEVANT_KNOWLEDGE` / `PERMISSION_DENIED`，不发起检索。

### 5.4 判定点清单（每个读路径在哪调用）

| P# | 读路径 | 落点 | 调用 | 状态 |
|---|---|---|---|---|
| P1 | 检索 / 混合召回 | `knowledgebase_search.go:545,575` | `Authorize` 下推 + `Reverify` 二次复核 | 待改造 R-05 |
| P2 | RAG 问答流水线 | `session_knowledge_qa.go:70-146` | `Authorize` + 拒答策略锁定 | 待改造 R-04 |
| P3 | 搜索资产 / 摘要 | `POST /v1/knowledge/search` | `Authorize` | Day 3 |
| P4 | 智能体检索接口 | `POST /v1/knowledge/retrieve` | `Authorize` + `Reverify` | Day 3 |
| P5 | 资产详情 | `GET /v1/knowledge/assets/{id}` | `ReverifyOne` + 按权限裁剪字段 | Day 3 |
| P6 | 原文 / 对象下载 | `s3.go GetFileURL` | `ReverifyOne`，短时效链接 | 待改造 R-07 |
| P7 | 引用定位 | `GET /v1/knowledge/citations/{id}` | `ReverifyOne`（点击重鉴权） | §1.3 待核定 |
| P8 | Agent 工具 / MCP | `internal/agent`、`cli/internal/mcp` | 必须接同一 PDP | §1.3 待核定 |
| P9 | IM 频道 | channel 适配 | 同上 | §1.3 待核定 |
| P10 | Widget / 发布集成 | embed channel | 同上 | §1.3 待核定 |
| P11 | 全局搜索 / @ 提及 | 全局检索入口 | `Authorize` | §1.3 待核定 |
| P12 | 多轮会话每轮 | `agent_history.go` / chat_pipeline | `ReverifyOne` 逐条 | §1.3 待核定 |

> P7~P12 是否在现有代码中已有独立鉴权，是 §1.3 待核定的最高优先级项。任何一处未收口到 PDP，撤权链路就不完整。

### 5.5 召回后二次复核

即使过滤条件下推正确，仍需 `Reverify`：

- 防关键词路 / 向量路过滤实现不一致（F-10 显示两路分别传 `KnowledgeIDs`）。
- 防缓存候选、跨租户共享 KB（`knowledgebase_search.go:228-247` 明确 tenant-agnostic）。
- 防 `authz_epoch` 在检索过程中已变化（in-flight）。

`Reverify` 逐条重算 §5.1 公式，剔除不合格候选后再进入重排与上下文组装。

### 5.6 多轮逐轮复核

- 会话只存**引用 ID**（`request_id / citation_id / asset_id / version_id / chunk_id`），不存可复用正文。
- 每轮开始重新 `Authorize` + 对历史引用逐条 `ReverifyOne`（AC-10）。
- 权限 / 版本 / epoch 任一变化 → 丢弃该历史引用，不进入本轮上下文（PRD 5.3 逐轮复核）。

### 5.7 侧信道防护

- 无权与不存在返回**同构**响应：`PERMISSION_DENIED`，不区分「资产存在但无权」与「不存在」。
- 不通过错误文案、耗时差异、搜索建议、标题、切片数、日志调试接口泄露无权资产。
- `retrieval_log.user_hash / query_hash` 不存明文；正文按密级控制留存（PRD 10.3）。

### 5.8 判定伪代码（请求主链路）

```go
d, err := pdp.Authorize(ctx, u, scene, q)          // P1/P2 入口
if err != nil { return Err(reason) }
if !d.Allowed || len(d.AllowedAssetIDs) == 0 {
    return Reject(d.ReasonCode)                    // 不发起检索，杜绝侧信道
}
params.KnowledgeIDs = d.AllowedAssetIDs             // 服务端强制注入，覆盖请求入参
candidates := hybridSearch(ctx, params)            // 向量 + 关键词两路下推
safe := pdp.Reverify(ctx, d, candidates)           // 召回后二次复核
if len(safe) == 0 { return Reject("NO_RELEVANT_KNOWLEDGE") } // FR-017，禁用 model 兜底
ctx2 := assemble(safe)
if curEpoch(ctx2.AssetIDs) != d.EpochSnapshot {     // in-flight 复核，见 §6.6
    return Reject("PERMISSION_DENIED")
}
answer := llm.Generate(ctx2)                        // 逐项关联证据
return WithCitations(answer, safe)                  // 引用带 asset/version/chunk/生效时间
```

---

## 6. 撤权传播模型（本日重点）

### 6.1 三类撤权事件与 schema

| 事件 | 触发 | 影响范围 |
|---|---|---|
| `acl_tighten` | 源系统用户 / 组 / 岗位权限收紧 | 单资产 + 单 principal，或批量 |
| `asset_withdraw` / `asset_delete` | 来源删除 / 撤回 / 归档 | 整资产所有版本、切片、索引、缓存 |
| `scene_revoke` | 场景授权撤销 | 单场景视图 |

```json
{
  "event_id": "uuid",
  "event_type": "acl_tighten",
  "asset_id": "uuid",
  "principal_id": "u_12345",
  "scene_code": null,
  "src_epoch": 42,
  "accepted_at": "2026-12-04T07:00:00.000Z",
  "source": "iam-webhook"
}
```

乱序防护：`src_epoch < 当前已应用 epoch` 的事件直接丢弃并记审计，避免旧事件把已收紧的权限恢复。

### 6.2 六段链路

| 段 | 内容 | 落地章节 |
|---|---|---|
| S1 | 事件源与权威状态：单一事实源 PG，`authz_epoch` 单调递增 | §3.2 / §6.3 |
| S2 | 派生数据失效：逻辑失效优先、物理清理异步 | §6.3 / §6.7 |
| S3 | 读路径统一收口：P1~P12 全过 PDP | §5.4 |
| S4 | 缓存与会话：缓存键含权限摘要，逐轮复核 | §6.5 |
| S5 | in-flight 请求：epoch 快照复核，中止或降级 | §6.6 |
| S6 | 对账与验收：巡检 Worker + 60s 口径 + 侧信道 | §6.8 / §6.9 |

### 6.3 逻辑失效优先 + 物理清理异步

撤权事件处理的**第一步**是改权威状态，而非删数据：

```sql
BEGIN;
  INSERT INTO revocation_event(...) RETURNING event_id, accepted_at;   -- T0
  UPDATE asset_authz_state
     SET authz_epoch = authz_epoch + 1,
         tombstone   = CASE WHEN $event IN ('asset_withdraw','asset_delete') THEN TRUE ELSE tombstone END,
         state       = 'revoking',
         updated_at  = now()
   WHERE asset_id = $asset;                                             -- T1：此后所有 PDP 判定立即拒绝
  -- 同步失效场景授权（scene_revoke）
COMMIT;
```

- T1 之后，`Allow()` 因 `authz_epoch` 不匹配 / `tombstone` 为真而拒绝，**无需等待** Qdrant 删除、缓存清理、对象删除。
- 物理清理（删向量点、删缓存键、隔离对象、清派生数据）由异步任务执行，允许滞后；只要 PDP 在，滞后不产生泄露。
- `state` 由 `revoking` → `revoked` 在清理完成后更新，`propagated_at` 记为 T2。

### 6.4 tombstone + fencing（防异步任务复活）

WeKnora 的 Asynq 任务在撤权后可能仍执行索引写入 / 重建（F-13）。所有任务载荷携带构建时的 `base_authz_epoch`，写入前比对：

```go
func commitIndex(ctx context.Context, task IndexTask) error {
    cur, err := repo.CurrentAuthzEpoch(ctx, task.AssetID)
    if err != nil { return err }
    if task.BaseEpoch < cur || task.Tombstoned {
        // 撤权已发生：丢弃写入，不补偿重试，记审计
        log.Audit("index_drop_stale", task.RequestID, task.BaseEpoch, cur)
        return nil
    }
    // 双检：写入事务内再次比对，防 TOCTOU
    return repo.WithTx(ctx, func(tx) error {
        cur2 := tx.CurrentAuthzEpoch(task.AssetID)
        if task.BaseEpoch < cur2 { return ErrStaleEpoch }
        return tx.UpsertChunksAndVectors(task)
    })
}
```

- `tombstone` 为真时，任何重建 / 重试 / 补偿任务都不得把 `state` 改回 `active`、不得重新启用版本（AC-05）。
- 撤权事件走**高优先级队列**，优先于普通更新与缓存刷新（PRD 10.2）。
- 补偿重试只针对「清理未完成」，不针对「内容重建」；失败进 DLQ 并告警。

### 6.5 缓存键规范

问答 / 检索 / 场景视图 / 原文缓存键必须包含权限摘要、场景、有效版本、模型策略（PRD 6.5）：

```
ans:{tenant}:{user_hash}:{scene_code}:{view_ver}:{asset_set_hash}:{current_version_hash}:{authz_epoch}:{model_policy_ver}:{query_hash}
```

- `authz_epoch` 与 `current_version_hash` 任一变化，旧键自然失效，**不依赖 TTL**。
- 场景视图缓存键含 `view_ver`；场景撤权递增该版本。
- 原文不走 24h 预签名直链（R-07）：改为短时效（目标 `<= 60s`，待 PoC 定值）或业务网关代理取流，每次 `ReverifyOne`。
- 禁用「仅按 query 缓存」的快捷路径：那是撤权后旧答案继续返回的最常见原因。

### 6.6 in-flight 请求中止

- 请求入口 `Authorize` 记 `EpochSnapshot`（§5.3）。
- 生成完成 / 返回前复核：若当前 epoch != 快照 → 中止或降级为 `PERMISSION_DENIED` / 拒答。
- 流式回答已吐出的 token 无法收回，只能保证「事件后不再新增」：在 SSE 每个 chunk 写出前检查 epoch，变化即关闭流并写审计。
- 复核点：召回后、上下文组装后、生成前、流式写出前，共四处。

### 6.7 派生数据失效清单

| 派生数据 | 失效方式 | 是否需物理清理 |
|---|---|---|
| 切片 / 向量 / 关键词索引 | PDP 拒绝 + 异步删点 | 是 |
| 摘要 / 自动生成问题 / FAQ chunk | 随版本失效 | 是 |
| 知识图谱 / Wiki 页面 | 首期裁剪；启用时按 asset 级联 | 启用后需要 |
| 问答缓存 / 检索结果缓存 / 场景缓存 | 缓存键含 epoch 自然失效 | 可懒清理 |
| 会话历史引用 | 逐轮 `ReverifyOne`，不进上下文 | 否（引用保留可追溯） |
| 引用记录 / 反馈任务 | 保留审计，点击重鉴权 | 否 |
| 评测集 / 黄金问题关联 | 标记失效，不参与门禁 | 否 |
| 对象存储原文 | 隔离 / 延迟删除，网关重鉴权 | 按合规策略 |
| 日志 / 追踪 | 脱敏，不因撤权删除审计 | 否 |

> 派生数据清单中「摘要 / 问题生成 / 图谱 / Wiki 落库表」需 §1.3 精读核定后补全，否则此表不完整。

### 6.8 对账 / 巡检 Worker（A-06）

挂 `maintenance` 队列，周期 + 撤权事件后触发：

1. 扫 Qdrant：`authz_epoch < 当前` 或 `tombstone=true` 资产的点 → 删除并记数。
2. 扫缓存：含旧 `authz_epoch` 的键 → 清理。
3. 扫 PG：`revocation_event.status != 'propagated'` 超时事件 → 重试 / 告警。
4. 扫 `index_record`：`state='active'` 但版本已撤回 → 标记 retired。
5. 输出对账报告：孤立点数、清理耗时、未收敛事件数（作为 AC-03 / AC-05 证据）。

### 6.9 60 秒验收口径与埋点

PRD 10.1：高风险撤权后 60 秒内阻止新检索与缓存命中。口径定义：

```
T0 = revocation_event.accepted_at          （事件被平台接收）
T1 = asset_authz_state 更新提交            （权威状态生效，PDP 开始拒绝）
T2 = 所有读路径均返回拒绝的最晚时间        （含缓存命中 / 旧引用 / 旧会话 / MCP / IM / Widget）
目标：max(T2 - T0) <= 60s；其中 T1 - T0 应接近实时（逻辑失效优先）
```

必须分别测量的入口（对应 AC-02 / AC-03 / AC-10）：新检索、缓存命中、旧引用链接、旧会话追问、对象原文链接、MCP / IM / Widget、Agent 工具。每个入口记录 `T0` 后首次拒绝时间。侧信道检查：拒绝响应同构、无标题 / 耗时 / 建议泄露。

> 60s 是 PRD 建议基线，本方案不承诺实测达标；实测口径、样本数、并发条件在 Day 5 定义，数值待 PoC 校准。

### 6.10 撤权时序（正常路径）

| 时刻 | 动作 | 责任 | 可观测 |
|---|---|---|---|
| T0 | 接收事件，写 `revocation_event` | 撤权分发器 | event_id, accepted_at |
| T0+ | 事务内递增 epoch / 置 tombstone / 场景失效 | PG | applied_at=T1, authz_epoch |
| T1 | PDP 立即拒绝（无需等清理） | 所有读路径 | decision=deny, reason_code |
| T1+ | 异步：删向量 / 清缓存 / 隔离对象 / 清派生 | Worker | 各步耗时、失败进 DLQ |
| T1+ | in-flight 请求中止 / 流式关断 | 请求链路 | audit=epoch_changed |
| T2 | 对账收敛，事件置 propagated | 巡检 Worker | propagated_at=T2 |
| — | 输出 60s 报告与侧信道检查 | Day 5 评测 | AC-03 证据 |

---

## 7. 接口与错误码契约（Day 1 部分）

### 7.1 PDP 与撤权事件接口（内部契约）

| 接口 | 请求 | 响应 | 说明 |
|---|---|---|---|
| `PDP.Authorize` | user, scene, query, request_id | Decision（allowed_asset_ids, epoch, reason） | 请求入口一次 |
| `PDP.Reverify` | Decision, chunks | 过滤后 chunks | 召回后 |
| `PDP.ReverifyOne` | user, scene, ref | Decision | 引用 / 原文 / 每轮 |
| `POST /internal/revocations` | revocation_event schema | event_id, accepted_at | 高优先级，幂等 |
| `GET /internal/authz/epoch?asset_id=` | asset_id | authz_epoch, state | 对账 / fencing 用 |

六类标准服务接口（`search / retrieve / answer / assets / citations / feedback`）的完整 request/response schema 在 Day 3 定义；本日只锁定其**必须**先过 PDP、且 `knowledge_ids` 类参数不得作为授权依据。

### 7.2 错误码映射（PRD 9.5）

| 错误码 | 触发 | 本方案判定点 |
|---|---|---|
| `PERMISSION_DENIED` | 源 ACL / 场景 / 密级 / epoch 不通过 | §5.1 `Allow=false` |
| `NO_RELEVANT_KNOWLEDGE` | 授权范围内零召回 | §5.8 空候选，禁用 model 兜底 |
| `LOW_CONFIDENCE` | 有候选但证据不足 | §5.8 重排后阈值（Day 3） |
| `KNOWLEDGE_CONFLICT` | 多份有效来源实质冲突 | §5.1 权威等级裁决（Day 3） |
| `VERSION_UNAVAILABLE` | 版本未发布 / 过期 / 撤回 | §4.1 状态判定 |
| `REVIEW_REQUIRED` | 未满足发布审核 | §4.1 reviewing |
| `INDEX_NOT_READY` | 索引构建 / 校验中 | §4.3 保持上一良好版本 |
| `SOURCE_SYNC_FAILED` | 来源或权限同步失败 | §5.2 src_epoch 落后 |

所有拒绝响应同构（§5.7），不泄露无权资产是否存在。

---

## 8. 幂等与补偿

| 场景 | 幂等 / 补偿机制 |
|---|---|
| 撤权事件重复投递 | `(event_type, asset_id, principal_id, src_epoch)` 唯一，重复直接返回已存在 event_id |
| 撤权事件乱序 | `src_epoch` 落后丢弃并审计 |
| 异步清理失败 | 高优先级重试 + DLQ + 对账 Worker 兜底；只补清理，不重建内容 |
| 索引写入与撤权并发 | `base_authz_epoch` fencing + 事务内双检（§6.4） |
| 发布切换部分失败 | 单事务回滚，`current_version_id` 不变（§4.3） |
| 版本创建重试 | `(asset_id, version_no)` 唯一约束 |
| 向量 / 切片重复写入 | `(version_id, chunk_id, index_type, model_id)` 唯一 |

---

## 9. 验收用例映射（本日模型支撑）

| AC | 场景 | 本日提供的模型保证 | 待补 |
|---|---|---|---|
| AC-01 | 三场景复用同一资产 | `scene_view_asset` 只存引用、全局 `asset_id` | 接入前后索引条数实测 |
| AC-02 | 无权限查询 | §5.1 交集公式 + §5.7 侧信道 + P1/P2 下推 | P3~P12 收口核定 |
| AC-03 | 撤权后重查 | §6.3 逻辑失效优先 + §6.5 缓存键 + R-07 短链 | 60s 实测 |
| AC-04 | 新版原子切换 | §4.3 单事务指针切换 | 抽样黄金问题 |
| AC-05 | 撤回与任务重试并发 | §6.4 tombstone + fencing | 故障注入 |
| AC-07 | 无答案拒答 | §5.8 禁用 model 兜底 + R-09 | 阈值配置 |
| AC-08 | 规则冲突 | `authority_level` 裁决字段 | Day 3 冲突策略 |
| AC-09 | 部分同步 / 索引失败 | §4.2 V1 保持 current | 失败样例 |
| AC-10 | 多轮期间权限 / 版本变化 | §5.6 逐轮复核 + 会话只存引用 | 会话链路核定 |
| AC-11 | Embedding 升级 | `index_record` 双索引状态 | Day 4 迁移 |
| AC-12 | 纠错闭环 | `feedback_task` 关联 request/version | Day 3 工作流 |
| AC-06 | 扫描件跨页表格 | 不在本日范围（Day 2 解析契约） | — |

---

## 10. 待拍板决策与后续契约

### 10.1 阻塞 §1.3 的前置输入（仍待用户确认）

1. 工期档位已定（5 天纯方案）；PoC 数据是否后置校准 → 影响所有「待 PoC」数值。
2. 试点知识域、源 ACL 样例、撤权事件推送 or 拉取 → 影响 §5.2 与 §6.1。
3. 外部解析 / Embedding / Rerank / 路由接口契约，及 SeaweedFS S3 / PG / Qdrant / Redis 版本 → 影响 §2.1 复用确认与 §6.5 短时效定值。

### 10.2 与 Day 2~5 的接口

| Day | 依赖本日的输出 | 需回填给本日的内容 |
|---|---|---|
| Day 2 接入加工 | 资产 / 版本 / ACL DDL、幂等键、解析器版本字段 | 解析契约能否提供页码 / 表格结构；索引 schema 实测 |
| Day 3 治理检索生成接口 | PDP 接口、状态机、错误码、六类接口授权前置 | 冲突裁决、拒答阈值、引用 schema |
| Day 4 横切运营 | 缓存键规范、派生数据清单、审计字段 | 缓存实现位置、部署拓扑、迁移双写 |
| Day 5 回填评审 | 60s 口径、对账报告、AC 映射 | 实测数据、人日、侧信道检查结论 |

---

## 附录 A：8 件套自检（Day 1 四模型）

| 模型 | 数据模型 | 状态机 | 接口契约 | 权限判定点 | 源码改动点 | 幂等补偿 | 贯穿字段 | 验收用例 |
|---|---|---|---|---|---|---|---|---|
| 边界矩阵 | §2（映射到文件） | — | — | — | 已完成 | — | — | §2.4 裁剪验收 |
| 资产/版本 | §3.2 DDL | §4.2 迁移表 | §4.3 事务 | §4.3 切换点 | R-01/02/03 | §4.5 / §8 | §3.5 | AC-04/09/11 |
| 权限判定 | §3.2 ACL/视图表 | §5.1 公式 | §7.1 PDP | §5.4 P1~P12 | R-04/05/06 | §5.8 | §3.5 | AC-02/07/10 |
| 撤权传播 | §3.2 epoch/事件表 | §6.3 状态 | §7.1 事件接口 | §6.2 六段 / §6.6 | R-07/08/09 | §6.4 / §8 | authz_epoch | AC-03/05 |

> 尚未勾销项：§1.3 六项待核定（P7~P12 收口、缓存实现、派生数据落库表、审计字段）。Day 1 源码精读完成后需把本表「权限判定点」列全部落为具体文件 + 行号，否则不满足 8 件套第 4 件。

## 附录 B：本轮源码核查证据索引

| 证据 | 路径:行 |
|---|---|
| Knowledge 结构体 / 软删 / 状态字段 | `internal/types/knowledge.go:168-251` |
| ParseStatus 常量 | `internal/types/knowledge.go:46-72` |
| Version(int) 默认 1 | `internal/types/knowledge.go:324,357,374` |
| 索引收尾置 enabled | `internal/application/service/knowledge_process.go:165,296,506` |
| 删除旧索引 | `internal/application/service/knowledge_process.go:649` |
| 数据源替换顺序 | `internal/application/service/knowledge_datasource_replace.go:44-50,69-126` |
| 检索范围与库级权限 | `internal/application/service/session_knowledge_qa.go:70-146,278-305` |
| 库级 RBAC | `internal/handler/knowledge.go:121-217,362-372` |
| 两路 KnowledgeIDs 下推 | `internal/application/service/knowledgebase_search.go:328,545,575,586` |
| tenant-agnostic 说明 | `internal/application/service/knowledgebase_search.go:228-247` |
| 24h 预签名 | `internal/application/service/file/s3.go:384-403` |
| 模型兜底配置 | `config/config.yaml:16` |
| Asynq / 死信 / 重试 | `internal/router/task.go:25-51,73-134` |
| FallbackStrategy 默认 | `internal/application/service/session_knowledge_qa.go:90-93` |

---

*本稿为 Day 1 评审稿。所有「待 PoC」「待核定」「Day 2~5」标注项为显式未决，不作已验收结论。*
