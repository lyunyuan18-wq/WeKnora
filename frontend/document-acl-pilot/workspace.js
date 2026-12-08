'use strict';

function createDocumentWorkspace({ jsonRequest, departmentNames, expired, setUploadBusy, previewDocument }) {
  const documents = document.querySelector('#documents');
  const rows = document.querySelector('#document-rows');
  const listStatus = document.querySelector('#list-status');
  const reload = document.querySelector('#reload-list');
  const pagination = document.querySelector('#pagination');
  const previous = document.querySelector('#prev-page');
  const next = document.querySelector('#next-page');
  const pageStatus = document.querySelector('#page-status');
  const form = document.querySelector('#upload-form');
  const file = document.querySelector('#document-file');
  const scope = document.querySelector('#document-scope');
  const upload = document.querySelector('#upload-button');
  const uploadStatus = document.querySelector('#upload-status');
  const hint = document.querySelector('#scope-hint');
  const actionStatus = document.querySelector('#document-action-status');
  const editor = document.querySelector('#document-editor');
  const editForm = document.querySelector('#edit-form');
  const editTitle = document.querySelector('#edit-title');
  const editDescription = document.querySelector('#edit-description');
  const editStatus = document.querySelector('#edit-status');
  const saveEdit = document.querySelector('#save-edit');
  const scopeLabels = { general: '通用', ...departmentNames };
  const parseLabels = {
    pending: '待处理', processing: '处理中', parsing: '解析中', indexing: '索引中',
    completed: '已完成', failed: '处理失败', deleting: '删除中',
  };
  const pageSize = 6;

  let session = null;
  let listRequest = null;
  let page = 1;
  let editedID = null;
  let mutating = false;

  function close() {
    session?.controller.abort();
    listRequest?.abort();
    session = null;
    documents.hidden = true;
    pagination.hidden = true;
    rows.replaceChildren();
    listStatus.textContent = '';
    uploadStatus.textContent = '';
    actionStatus.textContent = '';
    editStatus.textContent = '';
    editedID = null;
    mutating = false;
    editor.close();
    reload.disabled = false;
    upload.disabled = false;
    saveEdit.disabled = false;
    form.reset();
    scope.replaceChildren();
    setUploadBusy(false);
  }

  function open(identity, token) {
    close();
    let scopes = [];
    if (identity.role === 'system_admin' || identity.department === 'board') {
      scopes = Object.keys(scopeLabels);
    } else if (identity.role === 'department_admin' && departmentNames[identity.department]) {
      scopes = ['general', identity.department];
    }
    if (!scopes.length) {
      return false;
    }
    session = {
      controller: new AbortController(),
      headers: { Authorization: `Bearer ${token}` },
      path: `/api/v1/knowledge-bases/${encodeURIComponent(identity.knowledge_base_id)}/knowledge`,
    };
    scope.replaceChildren(...scopes.map(value => new Option(scopeLabels[value], value)));
    if (scopes.length === 2) scope.value = identity.department;
    hint.hidden = scope.value !== 'general';
    documents.hidden = false;
    page = 1;
    loadDocuments(page);
    return true;
  }

  function actionButton(text, action) {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = text;
    button.addEventListener('click', action);
    return button;
  }

  function beginMutation() {
    if (!session || mutating) return false;
    mutating = true;
    upload.disabled = true;
    saveEdit.disabled = true;
    setUploadBusy(true);
    return true;
  }

  function finishMutation(current) {
    if (session !== current) return;
    mutating = false;
    upload.disabled = false;
    saveEdit.disabled = false;
    setUploadBusy(false);
  }

  async function maintain(method, id, values, message, indicator = actionStatus) {
    if (!beginMutation()) return false;
    const current = session;
    const suffix = method === 'POST' ? '/reparse' : '';
    const path = `/api/v1/knowledge/${encodeURIComponent(id)}${suffix}`;
    indicator.textContent = '正在提交…';
    try {
      await jsonRequest(path, {
        method,
        headers: values ? { ...current.headers, 'Content-Type': 'application/json' } : current.headers,
        body: values ? JSON.stringify(values) : undefined,
        signal: current.controller.signal,
      });
      if (session !== current) return false;
      actionStatus.textContent = message;
      loadDocuments(method === 'DELETE' ? 1 : page);
      return true;
    } catch (error) {
      if (session !== current) return false;
      if (error.status === 401) expired();
      else if (error.status === 404) indicator.textContent = '文档不存在或不可维护。';
      else if (error.status === 403) indicator.textContent = '当前账号没有维护权限。';
      else indicator.textContent = '操作提交失败，请重试。';
      return false;
    } finally {
      finishMutation(current);
    }
  }

  async function loadDocuments(requestedPage) {
    if (!session) return;
    listRequest?.abort();
    const request = new AbortController();
    listRequest = request;
    const current = session;
    const query = new URLSearchParams({ page: requestedPage, page_size: pageSize });
    listStatus.textContent = '正在加载文档…';
    reload.disabled = true;
    previous.disabled = true;
    next.disabled = true;
    try {
      const response = await jsonRequest(`${current.path}?${query}`, {
        headers: current.headers,
        signal: request.signal,
      });
      if (request.signal.aborted) return;
      const entries = Array.isArray(response.data) ? response.data : [];
      const total = Number(response.total) || 0;
      page = requestedPage;
      rows.replaceChildren(...entries.map(entry => {
        const row = document.createElement('tr');
        for (const value of [
          entry.title || entry.file_name || '未命名文档',
          scopeLabels[entry.visibility_scope] || '未标注',
          parseLabels[entry.parse_status] || entry.parse_status || '未知',
        ]) {
          const cell = row.insertCell();
          cell.textContent = value;
        }
        const actions = row.insertCell();
        const title = entry.title || entry.file_name || '未命名文档';
        actions.className = 'document-actions';
        actions.append(
          actionButton('预览', () => previewDocument(entry.id, title)),
          actionButton('编辑', () => {
            if (mutating) return;
            editedID = entry.id;
            editTitle.value = title;
            editDescription.value = entry.description || '';
            editStatus.textContent = '';
            editor.showModal();
          }),
          actionButton('重新处理', () => maintain('POST', entry.id, null, '已提交重新处理，请刷新查看状态。')),
          actionButton('删除', () => {
            if (!mutating && window.confirm(`删除文档「${title}」？`)) {
              maintain('DELETE', entry.id, null, '已提交删除，请刷新查看状态。');
            }
          }),
        );
        return row;
      }));
      const pages = Math.max(1, Math.ceil(total / pageSize));
      listStatus.textContent = total ? `可查看 ${total} 份文档` : '暂无可查看的文档';
      pagination.hidden = pages === 1;
      pageStatus.textContent = `${page} / ${pages}`;
      previous.disabled = page <= 1;
      next.disabled = page >= pages;
    } catch (error) {
      if (request.signal.aborted) return;
      if (error.status === 401) {
        expired();
      } else {
        rows.replaceChildren();
        pagination.hidden = true;
        listStatus.textContent = '文档列表加载失败，请刷新。';
      }
    } finally {
      if (listRequest === request && session === current) reload.disabled = false;
    }
  }

  form.addEventListener('submit', async event => {
    event.preventDefault();
    if (!file.files[0] || !scope.value || !beginMutation()) return;
    const current = session;
    const data = new FormData();
    data.set('file', file.files[0]);
    data.set('visibility_scope', scope.value);
    uploadStatus.textContent = '正在上传…';
    try {
      await jsonRequest(`${current.path}/file`, {
        method: 'POST',
        headers: current.headers,
        body: data,
        signal: current.controller.signal,
      });
      if (session !== current) return;
      file.value = '';
      uploadStatus.textContent = '上传成功，文件已提交处理。';
      loadDocuments(1);
    } catch (error) {
      if (session !== current) return;
      if (error.status === 401) {
        expired();
      } else {
        const messages = {
          400: '请检查文件格式、大小和可见范围。',
          403: '当前账号无法上传到所选范围。',
          409: '此文件内容与库中的文档重复。',
          413: '文件超过上传大小限制。',
        };
        uploadStatus.textContent = messages[error.status] || '上传失败，请重试。';
      }
    } finally {
      finishMutation(current);
    }
  });

  scope.addEventListener('change', () => { hint.hidden = scope.value !== 'general'; });
  document.querySelector('#cancel-edit').addEventListener('click', () => { if (!mutating) editor.close(); });
  editor.addEventListener('cancel', event => { if (mutating) event.preventDefault(); });
  editForm.addEventListener('submit', async event => {
    event.preventDefault();
    if (editedID && await maintain('PUT', editedID, {
      title: editTitle.value.trim(), description: editDescription.value,
    }, '文档已更新。', editStatus)) {
      editor.close();
    }
  });
  reload.addEventListener('click', () => loadDocuments(page));
  previous.addEventListener('click', () => loadDocuments(page - 1));
  next.addEventListener('click', () => loadDocuments(page + 1));
  return { open, close };
}
