import { copyFileSync, mkdirSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { copyPdfJsAssets } from '../scripts/copy-pdfjs-wasm.mjs';

const [pilotDirectory, packageDirectory = fileURLToPath(new URL('../node_modules/pdfjs-dist/', import.meta.url))] = process.argv.slice(2);
if (!pilotDirectory) {
  throw new Error('Usage: node stage-pdfjs.mjs <staged pilot directory> [pdfjs-dist package directory]');
}

const target = resolve(pilotDirectory, 'pdfjs');
mkdirSync(target, { recursive: true });
// Serve module and worker with a JavaScript MIME type on the pilot static server.
copyFileSync(resolve(packageDirectory, 'legacy/build/pdf.mjs'), resolve(target, 'pdf.js'));
copyFileSync(resolve(packageDirectory, 'legacy/build/pdf.worker.min.mjs'), resolve(target, 'pdf.worker.js'));
copyFileSync(resolve(packageDirectory, 'LICENSE'), resolve(target, 'LICENSE'));
copyPdfJsAssets(packageDirectory, target);
