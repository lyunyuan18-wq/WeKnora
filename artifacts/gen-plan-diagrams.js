// 企业统一知识库平台 · 技术方案配图生成器
const fs = require('fs');
const path = require('path');

const OUT = path.join(__dirname, 'plan-media');
fs.mkdirSync(OUT, { recursive: true });

const FF = 'font-family="Microsoft YaHei, Segoe UI, sans-serif"';
const C = {
  ink: '#182c2c', dark: '#142d2c', green: '#1c6655', greenMid: '#2d7a63', greenLt: '#e8f2eb',
  greenBd: '#9fbeac', line: '#dce6df', muted: '#52645f', faint: '#8a9a95',
  blue: '#285372', blueLt: '#edf4f8', blueBd: '#c6d9e5',
  amber: '#8a5a12', amberLt: '#fdf4e3', amberBd: '#e5c98f',
  rose: '#8c2f39', roseLt: '#fdeef0', roseBd: '#e8b4bb',
  violet: '#5b3f86', violetLt: '#f4f0fb', violetBd: '#cbbce4',
  paper: '#ffffff', wash: '#f7faf7',
};

function esc(s) { return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); }
function textW(s, size) {
  let w = 0;
  for (const ch of String(s)) w += /[⺀-鿿＀-￯　-〿]/.test(ch) ? size : size * 0.55;
  return w;
}

const DEFS = `
<defs>
  <marker id="aG" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.green}"/></marker>
  <marker id="aB" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.blue}"/></marker>
  <marker id="aR" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.rose}"/></marker>
  <marker id="aV" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.violet}"/></marker>
  <marker id="aA" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.amber}"/></marker>
  <marker id="aGl" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${C.faint}"/></marker>
</defs>`;

function T(x, y, text, o = {}) {
  return `<text x="${x}" y="${y}" text-anchor="${o.anchor || 'start'}" ${FF} font-size="${o.size || 12}"${o.weight ? ` font-weight="${o.weight}"` : ''} fill="${o.fill || C.ink}">${esc(text)}</text>`;
}

function card(x, y, w, h, title, o = {}) {
  const fill = o.fill || C.paper, stroke = o.stroke || C.line, sw = o.sw || 1.4;
  const items = o.items || (o.sub ? [o.sub] : []);
  const tcol = o.tc || C.ink, icol = o.ic || C.muted;
  let s = `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${o.rx || 8}" fill="${fill}" stroke="${stroke}" stroke-width="${sw}"${o.dash ? ` stroke-dasharray="${o.dash}"` : ''}/>`;
  if (o.accent) s += `<rect x="${x}" y="${y}" width="4" height="${h}" rx="2" fill="${o.accent}"/>`;
  const tx = x + (o.accent ? 16 : 13);
  s += T(tx, y + (items.length ? 24 : h / 2 + 5), title, { size: o.ts || 13.5, fill: tcol, weight: '700' });
  items.forEach((t, i) => { s += T(tx, y + 41 + i * 14.5, t, { size: o.ss || 10.8, fill: icol }); });
  return s;
}

function chip(cx, y, text, o = {}) {
  const size = o.size || 10, fill = o.fill || C.paper, stroke = o.stroke || C.line, tc = o.tc || C.ink;
  const w = textW(text, size) + 20, h = o.h || 22;
  let s = `<rect x="${cx - w / 2}" y="${y - h / 2}" width="${w}" height="${h}" rx="${h / 2}" fill="${fill}" stroke="${stroke}" stroke-width="1.3"/>`;
  s += T(cx, y + size * 0.36, text, { size, anchor: 'middle', fill: tc, weight: o.weight || '600' });
  return s;
}

function band(x, y, w, h, fill, stroke, dash) {
  return `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="10" fill="${fill}" stroke="${stroke}" stroke-width="1.5"${dash ? ` stroke-dasharray="${dash}"` : ''}/>`;
}
function line(x1, y1, x2, y2, o = {}) {
  const c = o.color || C.green, w = o.w || 1.5;
  const dash = o.dash ? ` stroke-dasharray="${o.dash}"` : '';
  const mk = o.head === false ? '' : ` marker-end="url(#${o.mk || 'aG'})"`;
  return `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="${c}" stroke-width="${w}"${dash}${mk}/>`;
}
function arc(d, o = {}) {
  const c = o.color || C.green, w = o.w || 1.5;
  const dash = o.dash ? ` stroke-dasharray="${o.dash}"` : '';
  return `<path d="${d}" fill="none" stroke="${c}" stroke-width="${w}"${dash} marker-end="url(#${o.mk || 'aG'})"/>`;
}
function chev(x, y, w, h, fill, stroke) {
  return `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="7" fill="${fill}" stroke="${stroke}" stroke-width="1.4"/>`;
}
function svg(w, h, body) {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
${DEFS}
<rect width="${w}" height="${h}" fill="${C.paper}"/>
${body}
</svg>`;
}

/* ============ P1 目标架构图 ============ */
function p1() {
  const W = 1620, H = 980;
  let s = '';

  s += T(40, 34, '① 接入层', { size: 13, weight: '700', fill: C.green });
  const ent = [
    ['企业知识来源', ['文档系统 / 业务系统 / 数据平台', '事件推送 + 定时全量对账']],
    ['知识管理控制台', ['知识 Owner / 贡献者 / 审核人', '治理、配置、反馈纠错']],
    ['知识服务调用方', ['员工门户 / 业务应用', '统一智能体平台（带身份转发）']],
  ];
  [40, 560, 1080].forEach((x, i) => {
    s += card(x, 46, 500, 74, ent[i][0], { items: ent[i][1], accent: C.greenMid, fill: C.paper, stroke: C.greenBd });
  });
  [290, 810, 1330].forEach(x => s += line(x, 120, x, 176, { color: C.green }));
  s += T(40, 168, '② 平台层 · Go / WeKnora 深度二开', { size: 13, weight: '700', fill: C.green });

  s += band(40, 178, 1540, 458, C.wash, C.line);
  s += card(60, 196, 500, 118, '接入与加工', {
    items: ['连接器 · 解析编排（页码 / 表格结构）', '清洗去重 · 结构切片（父子分块）', '多模态 OCR / VLM 描述 · 图片子块'],
    fill: C.paper, stroke: C.greenBd, accent: C.greenMid,
  });
  s += card(580, 196, 500, 118, '资产治理与版本', {
    items: ['资产 / 版本 双层 · 不可变版本', 'Owner 审核 · 有效期 · 冲突裁决', '发布编排：构建→校验→原子切换→回滚'],
    fill: C.paper, stroke: C.greenBd, accent: C.greenMid,
  });
  s += card(1100, 196, 460, 118, '检索与问答', {
    items: ['授权混合召回（向量 + 关键词）', '重排 · 证据组装 · 拒答', '原文引用（点击重鉴权）'],
    fill: C.paper, stroke: C.greenBd, accent: C.greenMid,
  });

  s += band(60, 336, 1500, 96, C.blueLt, C.blueBd, '8 5');
  s += T(80, 362, '统一权限判定点 PDP　·　只收窄、不放大', { size: 15, weight: '700', fill: C.blue });
  s += T(80, 384, 'Allow(u, s, c) = 源ACL ∩ 场景授权 ∩ 密级 ∩ 知识域 ∩ 已审且已索引 ∩ 有效版本 ∩ 有效期 ∩ authz_epoch 一致 ∩ 非 tombstone',
    { size: 11.4, fill: C.blue });
  s += T(80, 404, '请求入口 Authorize → 强制过滤下推两路召回；召回后 Reverify 二次复核；每轮会话 ReverifyOne 逐条复核；引用点击再鉴权',
    { size: 11.4, fill: C.blue });
  s += T(80, 422, '判定点覆盖 12 条读路径（P1~P12）　·　无权与不存在返回同构响应，不泄露侧信道',
    { size: 11, fill: C.muted });

  s += band(60, 448, 1500, 86, C.violetLt, C.violetBd);
  s += T(80, 474, '撤权传播六段链路　·　逻辑失效优先、物理清理异步　·　60 秒验收口径', { size: 14, weight: '700', fill: C.violet });
  const seg = ['S1 事件与权威状态\nauthz_epoch 单调递增', 'S2 派生数据失效\n逻辑先行·清理异步', 'S3 读路径收口\nP1~P12 全过 PDP',
    'S4 缓存与会话\n键含权限摘要', 'S5 in-flight 复核\nepoch 快照比对', 'S6 对账与验收\n巡检 Worker'];
  seg.forEach((t, i) => {
    const x = 80 + i * 246;
    const parts = t.split('\n');
    s += chev(x, 486, 214, 40, C.paper, C.violetBd);
    s += T(x + 107, 502, parts[0], { size: 10.8, anchor: 'middle', weight: '700', fill: C.violet });
    s += T(x + 107, 517, parts[1], { size: 9.8, anchor: 'middle', fill: C.muted });
    if (i < 5) s += line(x + 216, 506, x + 240, 506, { color: C.violet, mk: 'aV', w: 1.3 });
  });

  s += band(60, 550, 1500, 72, C.roseLt, C.roseBd, '6 4');
  s += T(80, 573, '首期裁剪 · 隔离区（不进入正式答案）', { size: 13, weight: '700', fill: C.rose });
  s += T(80, 594, 'Agent 多步 / 工具 / 技能 / 沙箱　·　Wiki / 知识图谱　·　跨会话长期记忆　·　网络搜索兜底　·　IM 频道直答　·　模型兜底（fallback_strategy → reject）',
    { size: 11, fill: C.rose });
  s += T(80, 611, '裁剪理由统一为：防止非权威来源进入正式答案。保留 IM / Widget / Agent 入口的前提是接同一 PDP（P8~P11 待核定）。',
    { size: 10.4, fill: C.muted });

  s += T(40, 672, '③ 数据与任务基础设施', { size: 13, weight: '700', fill: C.green });
  const store = [
    ['PostgreSQL', ['资产 / 版本 / ACL / 场景视图', '发布记录 · 检索日志 · 引用'], C.blue],
    ['SeaweedFS (S3)', ['受控原件与版本对象', '预签名短时效 ≤ 60s'], C.ink],
    ['Qdrant', ['可重建派生索引', 'payload 强制过滤字段'], C.violet],
    ['Redis + Asynq', ['六池异步任务 · 死信', '撤权事件高优先级队列'], C.green],
  ];
  [40, 415, 790, 1165].forEach((x, i) => {
    s += card(x, 684, 355, 92, store[i][0], { items: store[i][1], accent: store[i][2], stroke: C.line, ts: 13, ss: 10.6 });
  });
  s += T(40, 800, '派生索引与原文为可重建数据；权威状态在 PostgreSQL。Qdrant payload 不存用户级授权清单 —— 授权一律请求时计算，ACL 变更无需批量改写向量点。',
    { size: 11.2, fill: C.muted });

  s += T(40, 848, '④ 外部平台', { size: 13, weight: '700', fill: C.green });
  const ext = [
    ['企业 IAM', ['用户 / 组织 / 岗位', '源 ACL 映射']],
    ['统一大模型平台', ['Embedding · Rerank', '生成 · VLM']],
    ['多模态解析引擎', ['结构 · 页码 · 表格位置']],
    ['外部任务与定时器', ['源 ACL 同步 · 对账巡检']],
  ];
  [40, 415, 790, 1165].forEach((x, i) => {
    s += card(x, 860, 355, 82, ext[i][0], { items: ext[i][1], fill: C.paper, stroke: C.blueBd, ts: 12.5, ss: 10.4 });
  });

  [200, 600, 1000, 1400].forEach(x => s += line(x, 636, x, 682, { color: C.faint, mk: 'aGl', dash: '4 4' }));
  s += line(1340, 776, 1340, 856, { color: C.faint, mk: 'aGl', dash: '4 4' });

  return svg(W, H, s);
}

/* ============ P2 资产与版本状态机 ============ */
function p2() {
  const W = 1560, H = 660;
  let s = '';

  s += T(40, 34, '版本状态机（knowledge_version）　·　资产指针原子切换', { size: 13.5, weight: '700', fill: C.green });

  const nodes = [
    ['draft', '草稿', ['Owner 编辑中', '不对外服务'], C.paper, C.line, C.ink],
    ['indexed', '已索引', ['切片与向量就绪', '未获授权不得对外'], C.blueLt, C.blueBd, C.blue],
    ['approved', '已审核', ['Owner 审核通过', '可发布'], C.greenLt, C.greenBd, C.green],
    ['published', '已发布', ['成为 current_version_id', '唯一生效版本'], C.green, C.greenBd, '#ffffff'],
    ['superseded', '已取代', ['被 V(n+1) 原子切换取代', '保留可追溯'], C.paper, C.line, C.muted],
    ['expired', '已过期', ['effective_to 已过', '自动退出生效集合'], C.amberLt, C.amberBd, C.amber],
    ['withdrawn', '已撤回', ['源系统删除或撤回', 'tombstone 置真'], C.roseLt, C.roseBd, C.rose],
  ];
  const PITCH = 216, BW = 168;
  const lbls = ['索引完成', 'Owner 审核', '发布事务', '被新版取代'];
  nodes.forEach((n, i) => {
    const x = 40 + i * PITCH;
    s += card(x, 52, BW, 96, n[1], { items: n[2], fill: n[3], stroke: n[4], tc: n[5], ic: n[5] === '#ffffff' ? '#eaf3ee' : C.muted, ts: 14, ss: 9.6 });
    s += T(x + BW / 2, 141, n[0], { size: 9.6, anchor: 'middle', fill: C.faint });
    if (i < 4) {
      s += line(x + BW + 2, 100, x + PITCH - 4, 100, { color: C.green, mk: 'aG' });
      s += chip(x + BW + (PITCH - BW) / 2, 176, lbls[i], { size: 9.8, fill: C.greenLt, stroke: C.greenBd, tc: C.green, h: 20 });
    }
  });

  s += arc('M 706 150 L 706 216 L 1204 216 L 1204 150', { color: C.amber, mk: 'aA', dash: '5 4' });
  s += T(940, 232, 'effective_to 到期', { size: 10, anchor: 'middle', fill: C.amber });
  s += arc('M 728 150 L 728 252 L 1420 252 L 1420 150', { color: C.rose, mk: 'aR', dash: '5 4' });
  s += T(1090, 268, '源系统撤回 / 删除', { size: 10, anchor: 'middle', fill: C.rose });

  s += band(40, 286, 1480, 128, C.wash, C.line);
  s += T(60, 312, '发布原子切换（单事务，指针切换）', { size: 13.5, weight: '700', fill: C.green });
  const steps = ['BEGIN', '校验 V(n+1) 索引完整性', '校验审核状态与有效期', 'asset.current_version_id ← V(n+1)', 'V(n) → superseded', 'COMMIT'];
  steps.forEach((t, i) => {
    const x = 60 + i * 240;
    s += chev(x, 326, 208, 40, C.paper, C.greenBd);
    s += T(x + 104, 351, t, { size: 10.6, anchor: 'middle', weight: '600', fill: C.green });
    if (i < 5) s += line(x + 210, 346, x + 234, 346, { color: C.green, mk: 'aG', w: 1.3 });
  });
  s += T(60, 398, '切换前 V(n) 始终是唯一生效版本：V(n+1) 在完成解析、切片、向量化与完整性校验前不可见，索引失败或审核未完成不影响在服版本。',
    { size: 11.2, fill: C.muted });

  s += band(40, 434, 1480, 190, C.roseLt, C.roseBd);
  s += T(60, 460, '现状 As-is 与目标的差距', { size: 13.5, weight: '700', fill: C.rose });
  const gap = [
    ['现状', 'ParseStatus 是加工态（pending / processing / finalizing / completed …），不含草稿 / 待审 / 已发布 / 已过期 / 已撤回'],
    ['现状', '索引收尾即 EnableStatus = enabled —— 加工完成等于可服务，无法区分「加工成功」与「允许对外」'],
    ['现状', '数据源替换 = 旧行软删 + 新行立即可发现，新版本解析异步，存在提前可见与「无已发布版本」空窗'],
    ['目标', '加工状态与发布状态分离；发布由单事务指针切换，失败可回滚，V1 / V2 并存期间 V1 始终唯一生效'],
  ];
  gap.forEach((g, i) => {
    const y = 490 + i * 32;
    const isNow = g[0] === '现状';
    s += `<rect x="60" y="${y - 15}" width="46" height="20" rx="4" fill="${isNow ? C.roseBd : C.greenBd}"/>`;
    s += T(83, y, g[0], { size: 10.5, anchor: 'middle', weight: '700', fill: isNow ? C.rose : C.green });
    s += T(120, y, g[1], { size: 11.2, fill: C.ink });
  });

  return svg(W, H, s);
}

/* ============ P3 PDP 收口与判定链路 ============ */
function p3() {
  const W = 1560, H = 1020;
  let s = '';

  s += T(40, 32, '统一权限判定点 PDP　·　12 条读路径全部收口', { size: 13.5, weight: '700', fill: C.green });

  const TOP = 76, BOT = 660;
  const LX = 40, LW = 430, MX = 500, MW = 520, RX = 1050, RW = 470;

  s += T(LX, 60, '读路径（判定点）', { size: 12, weight: '700', fill: C.blue });
  const paths = [
    ['P1', '检索 / 混合召回', 'Authorize 下推 + Reverify', 1],
    ['P2', 'RAG 问答流水线', 'Authorize + 拒答锁定', 1],
    ['P3', '搜索资产 / 摘要', 'Authorize', 0],
    ['P4', '智能体检索接口', 'Authorize + Reverify', 0],
    ['P5', '资产详情', 'ReverifyOne + 字段裁剪', 0],
    ['P6', '原文 / 对象下载', 'ReverifyOne + 短时效链接', 0],
    ['P7', '引用定位', 'ReverifyOne（点击重鉴权）', -1],
    ['P8', 'Agent 工具 / MCP', '必须接同一 PDP', -1],
    ['P9', 'IM 频道', '同上', -1],
    ['P10', 'Widget / 发布集成', '同上', -1],
    ['P11', '全局搜索 / @ 提及', 'Authorize', -1],
    ['P12', '多轮会话每轮', 'ReverifyOne 逐条', -1],
  ];
  paths.forEach((p, i) => {
    const y = TOP + i * 46;
    const st = p[3];
    const done = st === 1, todo = st === -1;
    const stroke = done ? C.blueBd : todo ? C.amberBd : C.line;
    const fill = done ? C.paper : todo ? C.amberLt : C.wash;
    s += card(LX, y, LW, 38, `${p[0]}　${p[1]}`, { fill, stroke, ts: 12.2, accent: done ? C.blue : todo ? C.amber : C.faint });
    s += T(LX + LW - 12, y + 24, p[2], { size: 10.4, anchor: 'end', fill: done ? C.blue : todo ? C.amber : C.faint });
    s += line(LX + LW + 4, y + 19, MX - 4, y + 19, { color: done ? C.blue : todo ? C.amber : C.faint, mk: done ? 'aB' : todo ? 'aA' : 'aGl', w: 1.3 });
  });
  s += chip(LX + 120, 644, 'P1 / P2 已定位待改造', { size: 9.8, fill: C.blueLt, stroke: C.blueBd, tc: C.blue, h: 20 });
  s += chip(LX + 330, 644, 'P7~P12 源码精读待核定', { size: 9.8, fill: C.amberLt, stroke: C.amberBd, tc: C.amber, h: 20 });

  s += band(MX, TOP, MW, BOT - TOP, C.blueLt, C.blueBd, '8 5');
  s += T(MX + 22, 96, 'PDP　统一权限判定点', { size: 15, weight: '700', fill: C.blue });
  s += T(MX + 22, 118, 'internal/application/service/authz/', { size: 11, fill: C.muted });
  const api = [
    ['Authorize', '请求入口一次 → 输出 AllowedAssetIDs 与 EpochSnapshot'],
    ['Reverify', '召回后逐条重算九项交集，剔除不合格候选'],
    ['ReverifyOne', '引用定位 / 原文访问 / 多轮会话逐条复核'],
  ];
  api.forEach((a, i) => {
    const y = 136 + i * 78;
    s += card(MX + 22, y, MW - 44, 62, a[0], { items: [a[1]], fill: C.paper, stroke: C.blueBd, ts: 12.8, ss: 10.4, accent: C.blue });
  });
  s += T(MX + 22, 396, 'AllowedAssetIDs 由服务端强制注入两路召回过滤；', { size: 11, fill: C.blue });
  s += T(MX + 22, 414, '不接受请求方传入的 knowledge_ids 作为授权依据。', { size: 11, fill: C.blue });
  s += T(MX + 22, 438, '空授权集 → 直接 PERMISSION_DENIED / NO_RELEVANT_KNOWLEDGE，', { size: 11, fill: C.rose });
  s += T(MX + 22, 456, '不发起检索，不退化为整库查询。', { size: 11, fill: C.rose });
  s += band(MX + 22, 476, MW - 44, 168, C.paper, C.blueBd);
  s += T(MX + 38, 500, '在飞请求的四处复核点', { size: 11.8, weight: '700', fill: C.blue });
  ['① 召回后 —— Reverify 剔除不合格候选', '② 上下文组装后 —— 比对当前 epoch', '③ 生成前 —— 不一致则中止或降级', '④ 流式写出前 —— SSE 逐 chunk 检查，变化即关流']
    .forEach((t, i) => { s += T(MX + 38, 524 + i * 26, t, { size: 10.6, fill: C.ink }); });

  s += band(RX, TOP, RW, BOT - TOP, C.paper, C.line);
  s += T(RX + 20, 96, '判定公式（九项交集）', { size: 13.5, weight: '700', fill: C.green });
  const terms = [
    'SourceACL(asset, user)　源系统文件权限',
    'SceneGrant(scene, asset)　场景授权视图',
    'Clearance(user) ≥ classification　密级',
    'DomainScope(scene, domain)　知识域',
    "review_state = 'approved'",
    "index_status = 'complete'",
    'asset.current_version_id = version_id',
    'effective_from ≤ now < effective_to',
    'authz_epoch 一致 且 非 tombstone',
  ];
  terms.forEach((t, i) => {
    const y = 124 + i * 26;
    s += T(RX + 20, y, '∧', { size: 12, fill: C.green });
    s += T(RX + 42, y, t, { size: 11, fill: C.ink });
  });
  s += band(RX + 20, 368, RW - 40, 120, C.greenLt, C.greenBd);
  s += T(RX + 36, 394, '核心约束：源 ACL 是上界', { size: 12, weight: '700', fill: C.green });
  s += T(RX + 36, 416, '平台补充的场景授权 / 密级 / 版本 / epoch 只能让集合变小。', { size: 10.8, fill: C.ink });
  s += T(RX + 36, 436, '任何「OR」或「兜底放开」都是缺陷。', { size: 10.8, weight: '600', fill: C.rose });
  s += T(RX + 36, 456, '已废弃「库内文件统一继承知识库权限」的错误设计。', { size: 10.6, fill: C.muted });
  s += T(RX + 36, 476, '无权与不存在返回同构响应，不泄露侧信道。', { size: 10.6, fill: C.muted });
  s += band(RX + 20, 500, RW - 40, 144, C.wash, C.line);
  s += T(RX + 36, 524, '五类输入与陈旧处理', { size: 11.8, weight: '700', fill: C.ink });
  [['源系统 ACL', '事件推送 + 定时对账，src_epoch 落后即拒'], ['用户身份', 'IAM 请求上下文透传，不落明文'], ['场景授权', '配置变更走撤权事件，epoch 递增'],
   ['密级 / 权威等级', '随版本冻结，缺字段阻止发布'], ['有效期 / 版本状态', 'PG 事务实时读权威状态']]
    .forEach((t, i) => {
      s += T(RX + 36, 546 + i * 20, t[0], { size: 10, weight: '600', fill: C.green });
      s += T(RX + 170, 546 + i * 20, t[1], { size: 10, fill: C.muted });
    });

  s += band(40, 684, 1480, 186, C.wash, C.line);
  s += T(60, 710, '为什么过滤下推之后还要二次复核', { size: 13.5, weight: '700', fill: C.green });
  const why = [
    ['两路过滤实现不一致', '关键词路与向量路分别传 KnowledgeIDs，需确认下推条件等价'],
    ['缓存候选', '检索层可能命中缓存候选，绕过本次请求的过滤条件'],
    ['跨租户共享 KB', '知识库加载为 tenant-agnostic，授权在别处判定'],
    ['in-flight 期间权限变化', 'authz_epoch 在检索过程中递增，需按请求快照复核'],
  ];
  why.forEach((w, i) => {
    const x = 60 + i * 362;
    s += card(x, 724, 340, 72, w[0], { items: [w[1]], fill: C.paper, stroke: C.line, ts: 12, ss: 10.4, accent: C.amber });
  });
  s += T(60, 822, '侧信道防护：无权与不存在返回同构响应（PERMISSION_DENIED）；不通过错误文案、耗时差异、搜索建议、标题、切片数或调试接口泄露无权资产。',
    { size: 11, fill: C.muted });
  s += T(60, 844, '多轮会话：会话只存引用 ID，不存可复用正文；每轮重新 Authorize 并对历史引用逐条 ReverifyOne，权限 / 版本 / epoch 任一变化即丢弃该引用。',
    { size: 11, fill: C.muted });

  s += band(40, 890, 1480, 98, C.amberLt, C.amberBd);
  s += T(60, 916, '未收口项（阻塞撤权链路完整性）', { size: 13, weight: '700', fill: C.amber });
  s += T(60, 940, 'P7~P12 是否在现有代码中已有独立鉴权，属源码精读待核定项，是当前最高优先级。若任一读路径未收口到 PDP，撤权链路即不完整 —— 用户可通过该旁路继续读取已撤权资产。',
    { size: 11.2, fill: C.ink });
  s += T(60, 962, 'Day 1 结束前必须逐项勾销（判定点落为具体文件 + 行号），否则不满足「每个环节细节实现」的 8 件套第 4 件。',
    { size: 11.2, fill: C.ink });

  return svg(W, H, s);
}

/* ============ P4 撤权传播时序 ============ */
function p4() {
  const W = 1560, H = 960;
  let s = '';

  s += T(40, 32, '撤权传播时序　·　逻辑失效优先、物理清理异步', { size: 13.5, weight: '700', fill: C.green });

  const lanes = [
    { x: 60, w: 230, name: '源系统 / IAM' },
    { x: 330, w: 250, name: '权威状态（PG）' },
    { x: 620, w: 250, name: '读路径 / PDP' },
    { x: 910, w: 250, name: '派生数据' },
    { x: 1200, w: 320, name: '对账与验收' },
  ];
  lanes.forEach(l => {
    s += `<rect x="${l.x}" y="48" width="${l.w}" height="38" rx="7" fill="${C.greenLt}" stroke="${C.greenBd}" stroke-width="1.3"/>`;
    s += T(l.x + l.w / 2, 72, l.name, { size: 11.8, anchor: 'middle', weight: '700', fill: C.green });
    s += line(l.x + l.w / 2, 86, l.x + l.w / 2, 486, { color: '#e6ece8', w: 1, head: false });
  });
  const ctr = i => lanes[i].x + lanes[i].w / 2;
  const step = (y, f, t, label, color, dash) => {
    s += line(ctr(f), y, ctr(t), y, { color, mk: 'aG', dash, w: 1.5 });
    if (label) s += T((ctr(f) + ctr(t)) / 2, y - 8, label, { size: 10.2, anchor: 'middle', fill: color });
  };

  step(112, 0, 1, '撤权事件 acl_tighten / asset_withdraw / scene_revoke', C.green);
  s += chip(ctr(1), 152, 'T0 · 写入 revocation_event', { size: 10, fill: C.greenLt, stroke: C.greenBd, tc: C.green, h: 24 });
  s += chip(ctr(1), 194, 'T1 · authz_epoch += 1；置 tombstone', { size: 10, fill: C.roseLt, stroke: C.roseBd, tc: C.rose, h: 24 });
  s += chip(ctr(1), 236, 'state = revoking（权威状态生效）', { size: 10, fill: C.roseLt, stroke: C.roseBd, tc: C.rose, h: 24 });
  step(282, 1, 2, 'epoch 不一致 → PDP 立即拒绝', C.blue);
  step(324, 2, 3, 'S2 派生数据失效：异步派发', C.violet);
  s += chip(ctr(3), 366, '删向量 / 清缓存 / 隔离对象', { size: 10, fill: C.violetLt, stroke: C.violetBd, tc: C.violet, h: 24 });
  step(410, 3, 1, '清理完成 → state = revoked（T2）', C.violet);
  s += chip(ctr(2), 452, 'S5 比对 EpochSnapshot，不一致则中止', { size: 10, fill: C.blueLt, stroke: C.blueBd, tc: C.blue, h: 24 });
  s += chip(ctr(4), 452, '告警与补发清理事件', { size: 10, fill: C.greenLt, stroke: C.greenBd, tc: C.green, h: 24 });
  step(494, 1, 4, 'S6 对账 Worker 巡检', C.green);

  s += band(40, 510, 1480, 118, C.wash, C.line);
  s += T(60, 536, 'T0 / T1 / T2 口径与 7 类必测入口', { size: 13.5, weight: '700', fill: C.green });
  const ts = [
    ['T0', 'revocation_event.accepted_at', '事件被平台接收', C.green],
    ['T1', 'asset_authz_state 提交生效', '权威状态生效，PDP 开始拒绝', C.rose],
    ['T2', '所有读路径均返回拒绝的最晚时间', '含缓存命中 / 旧引用 / 旧会话等入口', C.violet],
  ];
  ts.forEach((t, i) => {
    const x = 60 + i * 240;
    s += `<rect x="${x}" y="550" width="220" height="62" rx="7" fill="${C.paper}" stroke="${t[3]}B" stroke-width="1.3"/>`;
    s += T(x + 14, 572, t[0], { size: 14, weight: '700', fill: t[3] });
    s += T(x + 44, 572, t[1], { size: 10.4, fill: C.ink });
    s += T(x + 14, 592, t[2], { size: 10, fill: C.muted });
    if (i < 2) s += line(x + 222, 581, x + 236, 581, { color: C.faint, mk: 'aGl', w: 1.3 });
  });
  s += T(800, 570, '目标：max(T2 − T0) ≤ 60s；其中 T1 − T0 应接近实时（逻辑失效优先）。', { size: 11.4, weight: '600', fill: C.green });
  s += T(800, 592, '60s 是 PRD 建议基线，本方案不承诺实测达标 —— 口径、样本数与并发条件在 Day 5 定义，数值待 PoC 校准。', { size: 10.6, fill: C.muted });
  s += T(800, 612, '必须分别测量的 7 类入口：新检索 · 缓存命中 · 旧引用链接 · 旧会话追问 · 对象原文链接 · MCP / IM / Widget · Agent 工具。', { size: 10.6, fill: C.muted });

  s += band(40, 650, 720, 156, C.amberLt, C.amberBd);
  s += T(60, 676, 'tombstone + fencing　防止异步任务复活资产', { size: 13, weight: '700', fill: C.amber });
  s += T(60, 698, 'WeKnora 的 Asynq 任务在撤权后仍可能执行索引写入或重建（F-13）。', { size: 10.8, fill: C.ink });
  s += T(60, 716, '所有任务载荷携带构建时的 base_authz_epoch，写入前比对当前 epoch：', { size: 10.8, fill: C.ink });
  s += `<rect x="60" y="726" width="680" height="52" rx="6" fill="${C.paper}" stroke="${C.amberBd}" stroke-width="1"/>`;
  s += T(74, 746, 'if task.BaseEpoch < cur || task.Tombstoned {', { size: 10.2, fill: C.rose });
  s += T(74, 762, '    丢弃写入，不补偿重试，记审计　// 写入事务内再次比对，防 TOCTOU', { size: 10.2, fill: C.rose });
  s += T(60, 794, 'tombstone 为真时，任何重建 / 重试 / 补偿任务都不得把 state 改回 active。', { size: 10.8, fill: C.ink });

  s += band(800, 650, 720, 156, C.paper, C.line);
  s += T(820, 676, '缓存键规范　·　不依赖 TTL 自然失效', { size: 13, weight: '700', fill: C.green });
  s += `<rect x="820" y="686" width="680" height="42" rx="6" fill="${C.wash}" stroke="${C.line}" stroke-width="1"/>`;
  s += T(834, 702, 'ans:{tenant}:{user_hash}:{scene_code}:{view_ver}:{asset_set_hash}:', { size: 9.8, fill: C.ink });
  s += T(834, 718, '{current_version_hash}:{authz_epoch}:{model_policy_ver}:{query_hash}', { size: 9.8, fill: C.ink });
  s += T(820, 748, 'authz_epoch 或 current_version_hash 任一变化，旧键自然失效。', { size: 10.8, fill: C.ink });
  s += T(820, 770, '禁用「仅按 query 缓存」的快捷路径 —— 那是撤权后旧答案继续返回的最常见原因。', { size: 10.8, fill: C.rose });
  s += T(820, 792, '原文不走 24h 预签名直链：改为短时效（目标 ≤ 60s）或业务网关代理取流，每次 ReverifyOne。', { size: 10.8, fill: C.ink });

  s += band(40, 826, 1480, 96, C.greenLt, C.greenBd);
  s += T(60, 852, '60 秒验收口径（AC-03 / AC-05）', { size: 13, weight: '700', fill: C.green });
  const kpi = [
    ['≤ 1s', 'PDP 拒绝生效', 'T1 提交后立即生效，不等待物理清理'],
    ['≤ 60s', '派生数据失效', '向量点删除、缓存键失效、对象隔离完成'],
    ['≤ 60s', '对账无残留', '巡检 Worker 扫描 Qdrant / 缓存 / PG 无孤立点'],
    ['全程', '并发安全', '撤权与任务重试并发时不得复活（fencing）'],
  ];
  kpi.forEach((k, i) => {
    const x = 60 + i * 358;
    s += `<rect x="${x}" y="862" width="340" height="46" rx="6" fill="${C.paper}" stroke="${C.greenBd}" stroke-width="1"/>`;
    s += T(x + 14, 883, k[0], { size: 13, weight: '700', fill: C.green });
    s += T(x + 74, 883, k[1], { size: 11, weight: '600', fill: C.ink });
    s += T(x + 14, 900, k[2], { size: 9.8, fill: C.muted });
  });

  return svg(W, H, s);
}

/* ============ P5 检索问答时序 ============ */
function p5() {
  const W = 1560, H = 830;
  let s = '';

  s += T(40, 32, '授权检索与问答时序　·　从请求到引用', { size: 13.5, weight: '700', fill: C.green });

  const lanes = [
    { x: 40, w: 210, name: '调用方' },
    { x: 300, w: 250, name: '服务层' },
    { x: 600, w: 260, name: 'PDP 判定' },
    { x: 910, w: 280, name: '检索 / 索引' },
    { x: 1240, w: 280, name: '生成与引用' },
  ];
  lanes.forEach(l => {
    s += `<rect x="${l.x}" y="48" width="${l.w}" height="38" rx="7" fill="${C.greenLt}" stroke="${C.greenBd}" stroke-width="1.3"/>`;
    s += T(l.x + l.w / 2, 72, l.name, { size: 11.8, anchor: 'middle', weight: '700', fill: C.green });
    s += line(l.x + l.w / 2, 86, l.x + l.w / 2, 462, { color: '#e6ece8', w: 1, head: false });
  });
  const ctr = i => lanes[i].x + lanes[i].w / 2;
  const step = (y, f, t, label, color, dash) => {
    s += line(ctr(f), y, ctr(t), y, { color, mk: 'aG', dash, w: 1.4 });
    if (label) s += T((ctr(f) + ctr(t)) / 2, y - 8, label, { size: 10.2, anchor: 'middle', fill: color });
  };

  step(112, 0, 1, '提问（携带员工身份与场景标识）', C.green);
  step(150, 1, 2, 'Authorize：输出 AllowedAssetIDs + EpochSnapshot', C.blue);
  step(188, 2, 1, '服务端强制注入过滤条件', C.blue);
  step(226, 1, 3, '两路并行召回：向量路 + 关键词路', C.green);
  step(264, 3, 2, 'Reverify：逐条重算九项交集', C.blue, '5 4');
  step(302, 2, 1, '放行候选集合', C.blue);
  step(348, 1, 4, '重排 → 证据组装 → 上下文渲染', C.green);

  s += arc('M 425 312 L 425 330 L 199 330 L 199 350', { color: C.rose, mk: 'aR', dash: '4 4' });
  s += T(305, 324, '若授权交集为空', { size: 9.8, anchor: 'middle', fill: C.rose });
  s += `<rect x="44" y="352" width="310" height="54" rx="6" fill="${C.roseLt}" stroke="${C.roseBd}" stroke-width="1.3"/>`;
  s += T(199, 374, '授权交集为空', { size: 11, anchor: 'middle', weight: '700', fill: C.rose });
  s += T(199, 392, 'PERMISSION_DENIED，不发起检索', { size: 9.8, anchor: 'middle', fill: C.ink });

  step(432, 4, 0, 'SSE 流式返回答案', C.green);
  step(464, 0, 4, '点击引用 → ReverifyOne 重鉴权 → 短时效原文链接', C.violet, '5 4');

  s += band(40, 486, 740, 186, C.wash, C.line);
  s += T(60, 512, '多轮会话：只存引用，不存正文', { size: 13, weight: '700', fill: C.green });
  const m = [
    ['会话落库内容', 'request_id / citation_id / asset_id / version_id / chunk_id'],
    ['每轮开始', '重新 Authorize，并对历史引用逐条 ReverifyOne'],
    ['变化处理', '权限 / 版本 / epoch 任一变化 → 丢弃该历史引用'],
    ['效果', '上一轮可读的资产，本轮撤权后不再进入上下文'],
  ];
  m.forEach((it, i) => {
    const y = 538 + i * 32;
    s += T(60, y, '·', { size: 12, fill: C.green, weight: '700' });
    s += T(78, y, it[0], { size: 11, weight: '600', fill: C.ink });
    s += T(190, y, it[1], { size: 10.8, fill: C.muted });
  });

  s += band(820, 486, 700, 186, C.blueLt, C.blueBd);
  s += T(840, 512, '拒答与冲突：证据不足就说不知道', { size: 13, weight: '700', fill: C.blue });
  const r = [
    ['证据不足', 'NO_RELEVANT_KNOWLEDGE，走可解释的固定提示'],
    ['禁止兜底', '权威场景 fallback_strategy 锁定 reject，禁用 model 兜底（F-12 / F-14）'],
    ['规则冲突', '按 authority_level 裁决字段说明冲突或转人工'],
    ['侧信道', '无权与不存在返回同构响应，不泄露资产存在性'],
  ];
  r.forEach((it, i) => {
    const y = 538 + i * 32;
    s += T(840, y, '·', { size: 12, fill: C.blue, weight: '700' });
    s += T(858, y, it[0], { size: 11, weight: '600', fill: C.ink });
    s += T(950, y, it[1], { size: 10.6, fill: C.muted });
  });

  s += band(40, 692, 1480, 96, C.amberLt, C.amberBd);
  s += T(60, 718, '贯穿字段', { size: 12.5, weight: '700', fill: C.amber });
  s += T(160, 718, 'request_id　·　asset_id　·　version_id　·　chunk_id　·　authz_epoch　·　view_id / scene_code　·　src_epoch',
    { size: 11.4, fill: C.ink });
  s += T(60, 744, '每个字段都有明确的生成点与必须出现的环节（检索日志、引用、撤权对账、链路追踪、审计）；缺字段即无法完成端到端归因与撤权验收。',
    { size: 10.8, fill: C.muted });
  s += T(60, 768, 'retrieval_log 存 user_hash / query_hash，不存明文身份与明文正文；正文按密级控制留存。',
    { size: 10.8, fill: C.muted });

  return svg(W, H, s);
}

const files = {
  'p1-target-architecture.svg': p1(),
  'p2-asset-version-state.svg': p2(),
  'p3-pdp-authorization.svg': p3(),
  'p4-revocation-sequence.svg': p4(),
  'p5-retrieval-qa-sequence.svg': p5(),
};
for (const [name, content] of Object.entries(files)) {
  fs.writeFileSync(path.join(OUT, name), content, 'utf8');
  console.log('svg:', name);
}
