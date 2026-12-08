'use strict';

async function renderPilotPdf(container, data, signal) {
  signal.throwIfAborted();
  const assetRoot = new URL('/document-acl-pilot/pdfjs/', location.origin);
  const { getDocument, GlobalWorkerOptions, AnnotationMode } = await import(new URL('pdf.js', assetRoot).href);
  signal.throwIfAborted();
  GlobalWorkerOptions.workerSrc = new URL('pdf.worker.js', assetRoot).href;
  const loading = getDocument({
    data,
    cMapUrl: new URL('cmaps/', assetRoot).href,
    cMapPacked: true,
    standardFontDataUrl: new URL('standard_fonts/', assetRoot).href,
    wasmUrl: new URL('wasm/', assetRoot).href,
  });

  let rendering;
  const dispose = () => {
    rendering?.cancel();
    loading.destroy().catch(() => {});
  };
  signal.addEventListener('abort', dispose, { once: true });

  try {
    const pdf = await loading.promise;
    signal.throwIfAborted();
    let pageNumber = 1;
    let busy = false;
    const controls = document.createElement('div');
    controls.className = 'toolbar pdf-pages';
    const previous = document.createElement('button');
    previous.type = 'button';
    previous.textContent = '上一页';
    const next = document.createElement('button');
    next.type = 'button';
    next.textContent = '下一页';
    const status = document.createElement('span');
    const frame = document.createElement('div');
    frame.className = 'pdf-page';
    controls.append(previous, status, next);
    container.replaceChildren(controls, frame);

    async function showPage(number) {
      if (busy || signal.aborted) return;
      busy = true;
      previous.disabled = next.disabled = true;
      status.textContent = `正在加载第 ${number} 页…`;
      try {
        const page = await pdf.getPage(number);
        signal.throwIfAborted();
        const size = page.getViewport({ scale: 1 });
        const pixelRatio = Math.min(window.devicePixelRatio || 1, 2);
        const scale = Math.min(frame.clientWidth * pixelRatio / size.width, 2400 / Math.max(size.width, size.height));
        const viewport = page.getViewport({ scale });
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(viewport.width));
        canvas.height = Math.max(1, Math.round(viewport.height));
        canvas.setAttribute('role', 'img');
        canvas.setAttribute('aria-label', `PDF 第 ${number} 页`);
        rendering = page.render({ canvas, viewport, annotationMode: AnnotationMode.DISABLE });
        try {
          await rendering.promise;
        } finally {
          rendering = undefined;
          page.cleanup();
        }
        signal.throwIfAborted();
        frame.replaceChildren(canvas);
        frame.scrollTop = 0;
        pageNumber = number;
        status.textContent = `第 ${pageNumber} 页，共 ${pdf.numPages} 页`;
      } finally {
        busy = false;
        previous.disabled = pageNumber <= 1;
        next.disabled = pageNumber >= pdf.numPages;
      }
    }

    const turnPage = number => showPage(number).catch(() => {
      if (!signal.aborted) status.textContent = `第 ${number} 页加载失败，当前为第 ${pageNumber} 页。`;
    });
    previous.addEventListener('click', () => turnPage(pageNumber - 1));
    next.addEventListener('click', () => turnPage(pageNumber + 1));
    await showPage(pageNumber);
  } catch (error) {
    if (!signal.aborted) {
      signal.removeEventListener('abort', dispose);
      dispose();
    }
    throw error;
  }
}
