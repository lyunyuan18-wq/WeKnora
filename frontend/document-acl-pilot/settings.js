'use strict';

function createPilotSettings(jsonRequest, expired) {
  const form = document.querySelector('#settings-form');
  const status = document.querySelector('#settings-status');
  const model = document.querySelector('#answer-model');
  const chunkSize = document.querySelector('#chunk-size');
  const overlap = document.querySelector('#chunk-overlap');
  const save = document.querySelector('#save-settings');
  let session = null;

  function close() {
    session?.controller.abort();
    session = null;
    save.disabled = true;
    form.reset();
    model.replaceChildren();
    status.textContent = '';
  }

  async function open(identity, token) {
    close();
    const current = {
      controller: new AbortController(),
      headers: { Authorization: `Bearer ${token}` },
      path: `/api/v1/knowledge-bases/${encodeURIComponent(identity.knowledge_base_id)}`,
    };
    session = current;
    const options = { headers: current.headers, signal: current.controller.signal };
    status.textContent = '正在加载试点配置…';
    try {
      const [kb, models] = await Promise.all([
        jsonRequest(current.path, options),
        jsonRequest('/api/v1/models', options),
      ]);
      if (session !== current) return;
      current.kb = kb.data;
      const candidates = models.data.filter(entry => entry.type === 'KnowledgeQA');
      model.replaceChildren(...candidates.map(entry => new Option(entry.display_name || entry.name, entry.id)));
      model.value = current.kb.summary_model_id;
      chunkSize.value = current.kb.chunking_config?.chunk_size || 300;
      overlap.value = current.kb.chunking_config?.chunk_overlap ?? 0;
      save.disabled = !candidates.length;
      status.textContent = candidates.length ? '' : '试点工作区暂无回答模型。';
    } catch (error) {
      if (session !== current) return;
      if (error.status === 401) expired();
      else status.textContent = '试点配置加载失败。';
    }
  }

  form.addEventListener('submit', async event => {
    event.preventDefault();
    if (!session?.kb || save.disabled) return;
    const current = session;
    if (Number(overlap.value) >= Number(chunkSize.value)) {
      status.textContent = '切片重叠必须小于切片大小。';
      return;
    }
    save.disabled = true;
    status.textContent = '正在保存试点配置…';
    try {
      const response = await jsonRequest(current.path, {
        method: 'PUT',
        headers: { ...current.headers, 'Content-Type': 'application/json' },
        signal: current.controller.signal,
        body: JSON.stringify({
          name: current.kb.name,
          description: current.kb.description,
          config: {
            summary_model_id: model.value,
            chunking_config: {
              ...current.kb.chunking_config,
              chunk_size: Number(chunkSize.value),
              chunk_overlap: Number(overlap.value),
            },
          },
        }),
      });
      if (session !== current) return;
      current.kb = response.data;
      status.textContent = '已保存。新上传和重新处理使用此切片配置。';
    } catch (error) {
      if (session !== current) return;
      if (error.status === 401) expired();
      else status.textContent = '保存失败，请检查模型与切片设置。';
    } finally {
      if (session === current) save.disabled = false;
    }
  });

  return { open, close };
}
