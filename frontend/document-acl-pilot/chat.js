'use strict';

function createPilotChat(jsonRequest, expired) {
  const turns = document.querySelector('#turns');
  const form = document.querySelector('#ask-form');
  const question = document.querySelector('#question');
  const submit = document.querySelector('#ask');
  const status = document.querySelector('#chat-status');
  const preview = document.querySelector('#reference-preview');
  const previewBody = document.querySelector('#preview-body');
  const citationTag = /<kb\s+doc="([^"]*)"\s+chunk_id="([^"]+)"(?:\s+kb_id="([^"]*)")?\s*\/>/g;
  let session = null;
  let previewRequest;
  let objectURL;

  function clearPreview() {
    previewRequest?.abort();
    previewRequest = undefined;
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = undefined;
    previewBody.replaceChildren();
  }

  function closePreview() {
    preview.close();
    clearPreview();
  }

  function close() {
    session?.controller.abort();
    session = null;
    closePreview();
    turns.replaceChildren();
    form.reset();
    submit.disabled = false;
    status.textContent = '';
  }

  function open(identity, token) {
    close();
    session = {
      controller: new AbortController(),
      headers: { Authorization: `Bearer ${token}` },
      kbID: identity.knowledge_base_id,
      id: null,
    };
  }

  function addTurn(text) {
    const item = document.createElement('li');
    const input = document.createElement('p');
    const output = document.createElement('p');
    const references = document.createElement('ul');
    input.className = 'question';
    output.className = 'answer';
    input.textContent = text;
    references.hidden = true;
    item.append(input, output, references);
    turns.append(item);
    return { output, references };
  }

  async function showOriginal(id, name) {
    if (!session) return;
    clearPreview();
    const current = session;
    const request = new AbortController();
    previewRequest = request;
    document.querySelector('#preview-heading').textContent = name || '原文预览';
    previewBody.textContent = '正在加载原文…';
    if (!preview.open) preview.showModal();
    try {
      const response = await fetch(`/api/v1/knowledge/${encodeURIComponent(id)}/preview`, {
        headers: current.headers, signal: request.signal, cache: 'no-store',
      });
      if (request.signal.aborted) return;
      if (!response.ok) {
        previewBody.textContent = response.status === 404 ? '文档不存在或不可访问。' : '原文暂时无法预览。';
        return;
      }
      const kind = (response.headers.get('content-type') || '').split(';')[0].trim();
      if (kind.startsWith('text/') && kind !== 'text/html') {
        const content = await response.text();
        if (request.signal.aborted) return;
        const text = document.createElement('pre');
        text.textContent = content;
        previewBody.replaceChildren(text);
      } else if (kind === 'application/pdf') {
        const data = new Uint8Array(await response.arrayBuffer());
        await renderPilotPdf(previewBody, data, request.signal);
      } else if (/^image\/(png|jpeg|gif|webp|avif)$/.test(kind)) {
        const contents = await response.blob();
        if (request.signal.aborted) return;
        objectURL = URL.createObjectURL(contents);
        const viewer = document.createElement('img');
        viewer.alt = name;
        viewer.src = objectURL;
        previewBody.replaceChildren(viewer);
      } else {
        previewBody.textContent = '此文件格式在试点页面中暂不支持预览。';
      }
    } catch {
      if (!request.signal.aborted) previewBody.textContent = '原文加载失败，请重试。';
    }
  }

  function renderReferences(list, entries) {
    const seen = new Set();
    for (const entry of entries) {
      const id = entry.knowledge_id;
      if (!id || seen.has(id)) continue;
      seen.add(id);
      const title = entry.knowledge_filename || entry.knowledge_title || '查看引用原文';
      const item = document.createElement('li');
      const button = document.createElement('button');
      button.type = 'button';
      button.textContent = title;
      button.addEventListener('click', () => showOriginal(id, title));
      item.append(button);
      list.append(item);
    }
    list.hidden = !list.childElementCount;
  }

  function citedDocuments(answer, candidates) {
    const entries = candidates.filter(entry => entry?.knowledge_id);
    const cited = [];
    for (const [, doc, chunkID, kbID] of answer.matchAll(citationTag)) {
      const matching = entries.filter(entry => !kbID || entry.knowledge_base_id === kbID);
      const chunk = matching.find(entry => entry.id === chunkID || entry.sub_chunk_id?.includes(chunkID));
      if (chunk) {
        cited.push(chunk);
        continue;
      }
      // Expanded passages can have their own chunk IDs. Only recover an
      // exact, unambiguous document title from the same knowledge base.
      if (!doc || !kbID) continue;
      const entities = { amp: '&', lt: '<', gt: '>', '#34': '"', '#39': "'" };
      const title = doc.replace(/&(amp|lt|gt|#34|#39);/g, (_, entity) => entities[entity]);
      const byDocument = new Map(matching.filter(entry =>
        entry.knowledge_title === title || entry.knowledge_filename === title
      ).map(entry => [entry.knowledge_id, entry]));
      if (byDocument.size === 1) cited.push(byDocument.values().next().value);
    }
    return cited;
  }

  async function readAnswer(response, turn) {
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffered = '';
    let answer = '';
    let candidates = [];
    try {
      while (true) {
        const { done, value } = await reader.read();
        buffered += decoder.decode(value, { stream: !done });
        const frames = buffered.split(/\r?\n\r?\n/);
        buffered = frames.pop();
        for (const frame of frames) {
          const payload = frame.split(/\r?\n/).filter(line => line.startsWith('data:')).map(line => line.slice(5).trim()).join('\n');
          if (!payload || payload === '[DONE]') continue;
          const event = JSON.parse(payload);
          if (event.response_type === 'references') {
            candidates = event.knowledge_references || [];
          } else if (event.response_type === 'answer') {
            answer += event.content || '';
            turn.output.textContent = answer.replace(citationTag, '').replace(/<(?:k(?:b(?:\s[^>]*)?)?)?$/, '');
          } else if (event.response_type === 'error') {
            throw new Error('QA failed');
          }
        }
        if (done) {
          turn.output.textContent = answer.replace(citationTag, '');
          renderReferences(turn.references, citedDocuments(answer, candidates));
          return;
        }
      }
    } finally {
      reader.releaseLock();
    }
  }

  form.addEventListener('submit', async event => {
    event.preventDefault();
    const message = question.value.trim();
    if (!session || !message || submit.disabled) return;
    const current = session;
    const signal = current.controller.signal;
    const headers = { ...current.headers, 'Content-Type': 'application/json' };
    const turn = addTurn(message);
    submit.disabled = true;
    question.value = '';
    status.textContent = '正在检索知识库…';
    try {
      if (!current.id) {
        const reply = await jsonRequest('/api/v1/sessions', {
          method: 'POST', headers, signal, body: JSON.stringify({ title: '试点问答' }),
        });
        current.id = reply.data.id;
      }
      const response = await fetch(`/api/v1/knowledge-chat/${encodeURIComponent(current.id)}`, {
        method: 'POST', headers, signal,
        body: JSON.stringify({ query: message, knowledge_base_ids: [current.kbID], disable_title: true }),
      });
      if (response.status === 401) {
        expired();
        return;
      }
      if (!response.ok || !response.body) throw new Error('QA unavailable');
      await readAnswer(response, turn);
      if (session !== current) return;
      if (!turn.output.textContent) throw new Error('Empty answer');
      status.textContent = '';
    } catch (error) {
      if (session !== current) return;
      if (error.status === 401) expired();
      else status.textContent = '本次问答未完成，请重试。';
    } finally {
      if (session === current) submit.disabled = false;
    }
  });

  document.querySelector('#close-preview').addEventListener('click', closePreview);
  preview.addEventListener('cancel', clearPreview);
  preview.addEventListener('close', () => {
    if (!preview.open) clearPreview();
  });
  return { open, close, showOriginal };
}
