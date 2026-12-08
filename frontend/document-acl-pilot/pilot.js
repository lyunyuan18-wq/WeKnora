'use strict';

const select = document.querySelector('#identity');
const status = document.querySelector('#status');
const credential = document.querySelector('#credential');
const authorize = document.querySelector('#authorize');
const retry = document.querySelector('#retry');
const main = document.querySelector('main');
const heading = document.querySelector('#heading');
const nav = document.querySelector('#workspace-nav');
const panels = {
  chat: document.querySelector('#chat'),
  documents: document.querySelector('#documents'),
  settings: document.querySelector('#settings'),
};
const workspacePath = '/document-acl-pilot/workspace';
const sessionKey = 'weknora_document_acl_pilot_access';
const gateKey = 'weknora_document_acl_pilot_gate';
const departmentNames = {
  sales: '销售部',
  editorial: '编辑部',
  security_services: '安服部',
  development: '开发部',
  board: '董事部',
};
const roleNames = {
  system_admin: '系统管理员',
  department_admin: '部门管理员',
  department_user: '部门用户',
};

let selectionRequest;
let activeIdentity = null;
let activeToken = '';
let activePanel = '';
let permittedPanels = [];
const chat = createPilotChat(jsonRequest, sessionExpired);
const settings = createPilotSettings(jsonRequest, sessionExpired);
const workspace = createDocumentWorkspace({
  jsonRequest,
  departmentNames,
  expired: sessionExpired,
  setUploadBusy: busy => { select.disabled = busy; },
  previewDocument: chat.showOriginal,
});

async function jsonRequest(url, options) {
  const response = await fetch(url, { cache: 'no-store', ...options });
  if (!response.ok) throw Object.assign(new Error(`HTTP ${response.status}`), { status: response.status });
  return response.json();
}

function operatorHeader() {
  return { 'X-WeKnora-Document-Test-Token': sessionStorage.getItem(gateKey) };
}

function closeWorkbench() {
  activePanel = '';
  activeIdentity = null;
  activeToken = '';
  permittedPanels = [];
  nav.hidden = true;
  for (const panel of Object.values(panels)) panel.hidden = true;
  workspace.close();
  chat.close();
  settings.close();
}

function showPanel(name) {
  if (!permittedPanels.includes(name) || activePanel === name) return;
  activePanel = name;
  for (const [id, panel] of Object.entries(panels)) {
    panel.hidden = id !== name;
    const button = document.querySelector(`#show-${id}`);
    button.hidden = !permittedPanels.includes(id);
    button.setAttribute('aria-pressed', String(id === name));
  }
  if (name === 'settings') settings.open(activeIdentity, activeToken);
}

function sessionExpired() {
  showEntry('当前会话已失效，请重新选择测试账号。');
  select.disabled = false;
}

function showEntry(message = '') {
  closeWorkbench();
  sessionStorage.removeItem(sessionKey);
  select.value = '';
  main.classList.remove('workbench');
  heading.textContent = '切换测试身份';
  document.title = '切换测试身份 · WeKnora';
  status.textContent = message;
  if (location.pathname === workspacePath) history.replaceState(null, '', '/login');
}

function requestAuthorization(message) {
  selectionRequest?.abort();
  sessionStorage.removeItem(gateKey);
  showEntry(message);
  select.replaceChildren(new Option('请选择账号', ''));
  select.disabled = true;
  retry.hidden = true;
  authorize.hidden = false;
}

async function currentIdentity(token, signal) {
  const { data } = await jsonRequest('/api/v1/auth/me', {
    headers: { Authorization: `Bearer ${token}` },
    signal,
  });
  const identity = data?.document_test_identity;
  if (!identity || !Array.from(select.options).some(option => option.value === identity.identity_key)) {
    throw new Error('Unknown test identity');
  }
  return identity;
}

function showIdentity(identity, token) {
  main.classList.add('workbench');
  heading.textContent = '试点工作台';
  document.title = '试点工作台 · WeKnora';
  if (location.pathname !== workspacePath) history.replaceState(null, '', workspacePath);
  select.value = identity.identity_key;
  const department = departmentNames[identity.department];
  const role = roleNames[identity.role];
  status.textContent = ['当前身份', ...new Set([identity.display_name, department, role].filter(Boolean))].join(' · ');
  activeIdentity = identity;
  activeToken = token;
  permittedPanels = ['chat'];
  chat.open(identity, token);
  if (workspace.open(identity, token)) permittedPanels.push('documents');
  if (identity.role === 'system_admin') permittedPanels.push('settings');
  nav.hidden = permittedPanels.length === 1;
  showPanel(permittedPanels.includes('documents') ? 'documents' : 'chat');
}

async function loadIdentities() {
  if (!sessionStorage.getItem(gateKey)) {
    requestAuthorization('首次使用请选择本机试点授权文件。');
    return;
  }
  select.disabled = true;
  retry.hidden = true;
  authorize.hidden = true;
  status.textContent = '正在加载测试账号…';
  try {
    const { data } = await jsonRequest('/api/v1/auth/test-identities', {
      headers: operatorHeader(),
    });
    if (!Array.isArray(data) || !data.length) throw new Error('No test identities');
    select.replaceChildren(new Option('请选择账号', ''), ...data.map(
      identity => new Option(identity.display_name, identity.identity_key),
    ));
  } catch (error) {
    if (error.status === 401) {
      requestAuthorization('授权文件未通过验证，请重新选择。');
      return;
    }
    status.textContent = '无法加载测试账号。';
    retry.hidden = false;
    return;
  }

  const token = sessionStorage.getItem(sessionKey);
  status.textContent = '';
  if (token) {
    try {
      showIdentity(await currentIdentity(token), token);
    } catch {
      showEntry('请重新选择测试账号。');
    }
  } else {
    showEntry();
  }
  select.disabled = false;
}

async function changeIdentity() {
  selectionRequest?.abort();
  sessionStorage.removeItem(sessionKey);
  const key = select.value;
  closeWorkbench();
  if (!key) {
    showEntry();
    return;
  }
  const controller = new AbortController();
  selectionRequest = controller;
  status.textContent = '正在切换身份…';
  try {
    const login = await jsonRequest('/api/v1/auth/test-login', {
      method: 'POST',
      headers: { ...operatorHeader(), 'Content-Type': 'application/json' },
      body: JSON.stringify({ identity_key: key }),
      signal: controller.signal,
    });
    const identity = await currentIdentity(login.token, controller.signal);
    if (controller.signal.aborted) return;
    if (identity.identity_key !== key) throw new Error('Unexpected test identity');
    sessionStorage.setItem(sessionKey, login.token);
    showIdentity(identity, login.token);
  } catch (error) {
    if (controller.signal.aborted) return;
    if (error.status === 401) {
      requestAuthorization('授权已失效，请重新选择本机授权文件。');
    } else {
      showEntry('身份切换失败，请重新选择账号。');
    }
  }
}

async function authorizeBrowser() {
  const file = credential.files[0];
  credential.value = '';
  if (!file) return;
  try {
    if (file.size > 128) throw new Error('Invalid file size');
    const token = (await file.text()).trim();
    if (!/^[0-9a-f]{64}$/i.test(token)) throw new Error('Invalid token format');
    sessionStorage.setItem(gateKey, token);
    await loadIdentities();
  } catch {
    requestAuthorization('请选择本机试点的 operator.token 文件。');
  }
}

select.addEventListener('change', changeIdentity);
for (const id of Object.keys(panels)) {
  document.querySelector(`#show-${id}`).addEventListener('click', () => showPanel(id));
}
authorize.addEventListener('click', () => credential.click());
credential.addEventListener('change', authorizeBrowser);
retry.addEventListener('click', loadIdentities);
loadIdentities();
