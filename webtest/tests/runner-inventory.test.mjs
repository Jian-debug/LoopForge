import test from 'node:test';
import assert from 'node:assert/strict';
import { loadApp, settle } from '../lib/load-app.mjs';

function makeRunner(overrides = {}) {
  return {
    ownerUserId: 1,
    status: 'online',
    os: 'darwin',
    arch: 'arm64',
    runnerVersion: '0.10.2',
    runLimit: 0,
    lastSeenAt: new Date().toISOString(),
    createdAt: new Date(Date.now() - 86400000).toISOString(),
    runtimes: [{ provider: 'codex', status: 'online', authMode: 'local', version: '1.0', binaryPath: '/usr/local/bin/codex' }],
    ...overrides,
  };
}

async function renderRunners(t, runners, { defaultRunnerId = '', minRunnerVersion = '0.10.2' } = {}) {
  const app = await loadApp();
  t.after(app.close);
  app.router.get('/api/runners', runners);
  app.router.get('/api/runners/default', { runnerId: defaultRunnerId, cloudPool: { configured: true, online: 2 }, minRunnerVersion });
  app.router.put('/api/runners/default', { message: 'ok' });
  app.evaluate(`
    state.currentUser={id:1,loginName:'owner'};
    state.data.users=[{id:1,loginName:'owner',codexApiKeyConfigured:true}];
    state.runners=${JSON.stringify(runners)};
    state.defaultRunnerId=${JSON.stringify(defaultRunnerId)};
    state.cloudPool={configured:true,online:2};
    state.minRunnerVersion=${JSON.stringify(minRunnerVersion)};
    state.runnerFilter='';
    renderRunnersView();
  `);
  return app;
}

test('runner cards sort default, online, then name and expose last-seen and upgrade state', async (t) => {
  const app = await renderRunners(t, [
    makeRunner({ id: 'zeta', name: 'Zeta', status: 'online' }),
    makeRunner({ id: 'alpha', name: 'Alpha', status: 'offline', runnerVersion: '0.6.0', lastSeenAt: new Date(Date.now() - 3 * 86400000).toISOString() }),
    makeRunner({ id: 'default-box', name: 'Default box', status: 'offline', lastSeenAt: new Date(Date.now() - 60000).toISOString() }),
  ], { defaultRunnerId: 'default-box' });
  const list = app.document.querySelector('#runnersList');
  const names = [...list.querySelectorAll('.runner-card-name b')].map((el) => el.textContent);
  assert.deepEqual(names, ['Default box', 'Zeta', 'Alpha']);
  assert.match(list.textContent, /离线 · 1 分钟前/);
  assert.match(list.textContent, /离线 · 3 天前/);
  assert.match(list.textContent, /需升级/);
  assert.match(app.document.querySelector('#runnerCount').textContent, /1 \/ 3 台在线/);
  assert.equal(app.document.querySelector('#runnerFilters').hidden, false);
});

test('runner status filters narrow the list and keep counts in sync', async (t) => {
  const app = await renderRunners(t, [
    makeRunner({ id: 'a', name: 'Alpha', status: 'online' }),
    makeRunner({ id: 'b', name: 'Beta', status: 'offline' }),
  ]);
  const filters = app.document.querySelector('#runnerFilters');
  assert.equal(filters.querySelector('[data-runner-filter=""] [data-runner-filter-count]').textContent, '2');
  filters.querySelector('[data-runner-filter="offline"]').click();
  assert.equal(app.document.querySelectorAll('#runnersList .runner-card').length, 1);
  assert.match(app.document.querySelector('#runnersList').textContent, /Beta/);
  assert.equal(app.evaluate('state.runnerFilter'), 'offline');
  filters.querySelector('[data-runner-filter="online"]').click();
  assert.match(app.document.querySelector('#runnersList').textContent, /Alpha/);
  filters.querySelector('[data-runner-filter=""]').click();
  assert.equal(app.document.querySelectorAll('#runnersList .runner-card').length, 2);
});

test('runner detail dialog lists identity, heartbeat and CLI runtimes', async (t) => {
  const app = await renderRunners(t, [
    makeRunner({ id: 'runner-a', name: 'Studio Mac', labels: ['office'], maxConcurrency: 4 }),
  ], { defaultRunnerId: '' });
  app.document.querySelector('[data-runner-detail="runner-a"]').click();
  const modal = app.document.querySelector('#confirmModal');
  assert.ok(modal.classList.contains('open'));
  assert.equal(app.document.querySelector('#confirmTitle').textContent, 'Studio Mac');
  assert.match(app.document.querySelector('#confirmMessage').textContent, /macOS · arm64 · Runner 0\.10\.2/);
  const panel = app.document.querySelector('.runner-detail-panel');
  assert.ok(panel);
  for (const text of ['runner-a', '最后心跳', '绑定时间', '标签', 'office', '并发上限', '4 个任务', 'CLI 运行时', 'Codex', '/usr/local/bin/codex', '已启用', '账号登录']) {
    assert.ok(panel.textContent.includes(text), `detail panel is missing ${text}`);
  }
  app.document.querySelector('#confirmOkBtn').click();
  assert.equal(modal.classList.contains('open'), false);
});

test('runner detail actions set the default machine and respect the version gate', async (t) => {
  const app = await renderRunners(t, [
    makeRunner({ id: 'runner-a', name: 'Studio Mac' }),
    makeRunner({ id: 'runner-old', name: 'Old box', runnerVersion: '0.6.0' }),
  ]);
  app.document.querySelector('[data-runner-detail="runner-old"]').click();
  const disabled = app.document.querySelector('.runner-detail-panel [data-set-default]');
  assert.equal(disabled.disabled, true);
  assert.match(disabled.title, /0\.6\.0/);
  app.document.querySelector('#confirmOkBtn').click();
  app.document.querySelector('[data-runner-detail="runner-a"]').click();
  const button = app.document.querySelector('.runner-detail-panel [data-set-default]');
  assert.equal(button.disabled, false);
  button.click();
  await settle(6);
  assert.ok(app.router.calls.some((call) => call.method === 'PUT' && call.path === '/api/runners/default' && call.body.runnerId === 'runner-a'));
});

test('project scheduling summary is independent of the machine list filter', async (t) => {
  const app = await renderRunners(t, [makeRunner({ id: 'online', name: 'Studio', canUseInProject: true })]);
  app.evaluate(`state.projectFilter='work';state.data.projects=[{id:'work',ownerId:1}];
    state.runnerProjectId='work';state.platformRunner={status:'online'};state.projectRunnerMode='auto';renderRunnersView()`);
  const summary = app.document.querySelector('#runnerPoolStatus');
  const before = summary.textContent;
  assert.match(before, /2 台在线机器可用/);
  app.document.querySelector('[data-runner-filter="offline"]').click();
  assert.equal(summary.textContent, before);
  app.evaluate(`state.projectRunnerMode='';state.defaultRunnerId='online';state.projectDefaultRunnerId='online';renderRunnersView()`);
  assert.match(summary.textContent, /此项目默认 · Studio/);
});

test('shared runner detail uses project actions and respects viewer access', async (t) => {
  const app = await renderRunners(t, [makeRunner({ id: 'team', ownerUserId: 2, status: 'offline', canUseInProject: true })]);
  app.evaluate(`state.projectFilter='work';state.data.projects=[{id:'work',ownerId:1}];
    state.runnerProjectId='work';state.defaultRunnerId='team';state.projectDefaultRunnerId='team';renderRunnersView()`);
  app.document.querySelector('[data-runner-detail="team"]').click();
  const panel = app.document.querySelector('.runner-detail-panel');
  assert.doesNotMatch(panel.textContent, /移除机器|切回云端|个人默认/);
  const clear = [...panel.querySelectorAll('button')].find(b => b.textContent === '清除项目默认');
  assert.ok(clear);
  clear.click();
  await settle(8);
  const writes = app.router.calls.filter(c => c.method === 'PUT');
  assert.deepEqual(writes.map(c => [c.path, c.search, c.body.runnerId]), [['/api/runners/default', '?projectId=work', '']]);
  app.evaluate(`state.currentUser={id:3};state.runnerProjectId='work';state.projectDefaultRunnerId='team';
    state.runners=[{id:'team',ownerUserId:2,status:'offline',canUseInProject:true}];renderRunnersView()`);
  app.document.querySelector('[data-runner-detail="team"]').click();
  assert.equal(app.document.querySelector('.runner-detail-actions button'), null);
});
