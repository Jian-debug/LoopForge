import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { JSDOM } from 'jsdom';

test('preview picker localizes its tab title on load and when the parent changes language', async t => {
  const dom = new JSDOM('<iframe></iframe>', { url: 'https://preview.example', runScripts: 'outside-only' });
  t.after(() => dom.window.close());
  const frame = dom.window.document.querySelector('iframe').contentWindow;
  const zh = '选择预览站点 · 招商路检·AI开发协作平台';
  const en = 'Choose a preview site · 招商路检·AI开发协作平台';
  frame.document.title = zh;
  frame.localStorage.setItem('loopforge.lang', 'en');
  frame.eval(await readFile(new URL('../../web/previewui/theme.js', import.meta.url), 'utf8'));
  frame.document.dispatchEvent(new frame.Event('DOMContentLoaded'));
  assert.equal(frame.document.title, en);
  for (const [lang, expected] of [['zh', zh], ['en', en]]) {
    frame.dispatchEvent(new frame.MessageEvent('message', {
      source: dom.window, origin: 'https://preview.example', data: { type: 'loopforge:preview-theme', lang },
    }));
    assert.equal(frame.document.title, expected);
  }
});
