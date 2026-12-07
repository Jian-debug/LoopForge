import assert from 'node:assert/strict';
import test from 'node:test';
import { loadApp, settle } from '../lib/load-app.mjs';

const endpoint = '/api/health';
const sha = '0123456789abcdef0123456789abcdef01234567';
const startedAt = '2026-10-20T10:00:00Z';

async function openApp(t, options) {
  const app = await loadApp({ hash: 'issues', ...options });
  t.after(app.close);
  const element = suffix => app.document.getElementById('healthStatus' + suffix);
  return { app, element, state: () => element('Wrap').dataset.healthState };
}

test('health status shows the current version, details and keyboard dismissal', async t => {
  const { app, element, state } = await openApp(t);
  app.evaluate('initHealthStatus()');
  const probes = app.router.calls.filter(call => call.path === endpoint);
  assert.equal(probes.length, 1);
  assert.equal(probes[0].options.cache, 'no-store');
  assert.equal(state(), 'online');
  assert.equal(element('Short').textContent, sha.slice(0, 7));

  const trigger = element('Btn');
  trigger.click();
  await settle();
  assert.equal(element('Popover').hidden, false);
  assert.equal(trigger.getAttribute('aria-expanded'), 'true');
  assert.equal(element('Commit').textContent, sha);
  assert.match(element('Value').textContent, /ok/);
  assert.equal(element('StartedAt').dateTime, startedAt);
  assert.equal(element('StartedAt').title, startedAt);
  assert.equal(element('Uptime').textContent, '1 小时 1 分');

  element('Copy').focus();
  element('Copy').dispatchEvent(new app.window.KeyboardEvent('keydown', { bubbles: true, key: 'Escape' }));
  assert.equal(app.document.activeElement, trigger);
  assert.equal(trigger.getAttribute('aria-expanded'), 'false');
  trigger.click();
  app.document.body.click();
  assert.equal(element('Popover').hidden, true);
});

test('loading, failure and malformed responses recover without retaining an old SHA', async t => {
  let complete;
  const { app, element, state } = await openApp(t, {
    routes: [{ path: endpoint, body: () => new Promise(resolve => { complete = resolve; }) }],
  });
  element('Btn').click();
  assert.equal(state(), 'loading');
  assert.match(element('Message').textContent, /正在获取/);
  assert.equal(app.router.calls.filter(call => call.path === endpoint).length, 1);
  complete({ status: 'ok', commit: sha });
  await settle();
  assert.equal(state(), 'online');

  app.router.get(endpoint, { error: 'unavailable' }, 503);
  element('Refresh').click();
  await settle();
  assert.equal(state(), 'offline');
  assert.equal(element('Commit').textContent, '—');
  assert.match(element('Message').textContent, /上次探测成功/);
  assert.equal(element('Refresh').textContent, '立即重试');

  app.router.get(endpoint, 'not JSON');
  element('Refresh').click();
  await settle();
  assert.equal(state(), 'offline');

  app.router.get(endpoint, () => { throw new Error('Network unavailable'); });
  element('Refresh').click();
  await settle();
  assert.equal(state(), 'offline');

  app.router.get(endpoint, { status: 'degraded', commit: sha });
  element('Refresh').click();
  await settle();
  assert.equal(state(), 'abnormal');
  assert.equal(element('Value').textContent, 'degraded');
  assert.equal(element('Copy').disabled, true);

  app.router.get(endpoint, { status: 'ok', commit: 'abcdef0123456789' });
  app.document.dispatchEvent(new app.window.Event('visibilitychange'));
  await settle();
  assert.equal(state(), 'online');
  assert.equal(element('Short').textContent, 'abcdef0');
  assert.equal(element('Message').hidden, true);
});

test('older backend leaves details available with version and timing placeholders', async t => {
  const { element, state } = await openApp(t, {
    routes: [{ path: endpoint, body: { status: 'ok' } }],
  });
  element('Btn').click();
  await settle();
  assert.equal(state(), 'online');
  assert.equal(element('Short').textContent, '版本未提供');
  assert.equal(element('Copy').disabled, true);
  assert.equal(element('StartedAt').textContent, '—');
  assert.equal(element('Uptime').textContent, '—');
});

test('dev is copied verbatim and feedback depends on clipboard success', async t => {
  const { app, element } = await openApp(t, {
    lang: 'en', routes: [{ path: endpoint, body: { status: 'ok', commit: 'dev', uptimeSeconds: 0 } }],
  });
  Object.defineProperty(app.window, 'isSecureContext', { value: true });
  const clipboard = app.window.navigator.clipboard;
  let value;
  element('Btn').click();
  await settle();
  assert.equal(element('Short').textContent, 'dev');
  assert.equal(element('Uptime').textContent, '0s');

  clipboard.writeText = async () => { throw new Error('Clipboard denied'); };
  app.document.execCommand = () => false;
  element('Copy').click();
  await settle();
  assert.equal(element('Copy').textContent, 'Copy');
  assert.equal(element('Commit').textContent, 'dev');

  clipboard.writeText = async text => { value = text; };
  element('Copy').click();
  await settle();
  assert.equal(value, 'dev');
  assert.equal(element('Copy').textContent, 'Copied');
});

test('uptime formats unit boundaries and rejects invalid values', async t => {
  const { app } = await openApp(t);
  const values = [0, 59, 60, 3599, 3600, 86400, -1, 0.5, null];
  const expected = ['0 秒', '59 秒', '1 分 0 秒', '59 分 59 秒', '1 小时 0 分', '1 天 0 小时', '—', '—', '—'];
  for (const [index, value] of values.entries()) {
    assert.equal(app.evaluate(`formatHealthUptime(${value})`), expected[index]);
  }
});
