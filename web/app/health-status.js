function formatHealthUptime(seconds) {
  if (!Number.isInteger(seconds) || seconds < 0) return '—';
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);
  if (days) return lfT(`${days} 天 ${hours % 24} 小时`, `${days}d ${hours % 24}h`);
  if (hours) return lfT(`${hours} 小时 ${minutes % 60} 分`, `${hours}h ${minutes % 60}m`);
  if (minutes) return lfT(`${minutes} 分 ${seconds % 60} 秒`, `${minutes}m ${seconds % 60}s`);
  return lfT(`${seconds} 秒`, `${seconds}s`);
}

function formatHealthStartedAt(value) {
  if (!value) return '—';
  if (!Number.isFinite(Date.parse(value))) return value;
  return new Intl.DateTimeFormat(document.documentElement.lang, {
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
  }).format(new Date(value));
}

function initHealthStatus() {
  const wrap = $('#healthStatusWrap');
  if (!wrap || wrap.dataset.initialized) return;
  wrap.dataset.initialized = 'true';

  const trigger = $('#healthStatusBtn');
  const popover = $('#healthStatusPopover');
  const refresh = $('#healthStatusRefresh');
  const copy = $('#healthStatusCopy');
  const message = $('#healthStatusMessage');
  const label = lfT('运行版本与健康状态', 'Runtime version and health');
  const copyLabel = lfT('复制', 'Copy');
  let view = 'loading';
  let commit = '';
  let lastSuccess = null;
  let pending;
  let pollTimer;
  let copyTimer;

  $('#healthStatusTitle').textContent = label;
  $('#healthStatusLabel').textContent = lfT('服务状态', 'Service status');
  $('#healthStatusStartedLabel').textContent = lfT('启动时间', 'Started at');
  $('#healthStatusUptimeLabel').textContent = lfT('运行时长', 'Uptime');

  function render(nextView, payload = {}, errorText = '') {
    const previousCommit = commit;
    view = nextView;
    const online = view === 'online';
    commit = online && typeof payload?.commit === 'string' ? payload.commit.trim() : '';
    const labels = {
      loading: lfT('正在获取服务状态', 'Checking service health'),
      online: lfT('在线', 'Online'),
      abnormal: lfT('状态异常', 'Unhealthy'),
      offline: lfT('离线', 'Offline'),
    };
    const missing = lfT('版本未提供', 'Version unavailable');
    const short = online ? commit.slice(0, 7) || lfT('版本未提供', 'No SHA') : {
      loading: '…', abnormal: lfT('异常', 'Error'), offline: labels.offline,
    }[view];
    const summary = online ? `${labels.online} · ${commit ? short : missing}` : labels[view];
    trigger.setAttribute('aria-label', `${label} · ${summary}`);
    trigger.dataset.tooltip = summary;
    wrap.dataset.healthState = view;
    $('#healthStatusShort').textContent = short;

    $('#healthStatusDetails').hidden = view === 'loading' || view === 'offline';
    const status = typeof payload?.status === 'string' ? payload.status : '';
    $('#healthStatusValue').textContent = online ? `${labels.online} · ${status}` : status || '—';
    $('#healthStatusCommit').textContent = commit || '—';
    const startedAt = online && typeof payload?.startedAt === 'string' ? payload.startedAt : '';
    const time = $('#healthStatusStartedAt');
    time.textContent = formatHealthStartedAt(startedAt);
    time.title = startedAt;
    time.dateTime = startedAt;
    $('#healthStatusUptime').textContent = formatHealthUptime(online ? payload.uptimeSeconds : undefined);
    copy.disabled = !commit;
    if (commit !== previousCommit || !copy.textContent) resetCopy();
    refresh.textContent = view === 'offline' || view === 'abnormal'
      ? lfT('立即重试', 'Retry now') : lfT('刷新', 'Refresh');
    const note = {
      loading: lfT('正在获取服务状态…', 'Checking service health…'),
      abnormal: lfT('服务已响应，但健康状态异常。', 'The service responded with an unhealthy status.'),
      offline: errorText,
      online: commit ? '' : missing,
    }[view];
    const lastCheck = view === 'offline' && lastSuccess
      ? ` ${lfT('上次探测成功', 'Last successful check')} · ${formatHealthStartedAt(lastSuccess)}` : '';
    message.textContent = note + lastCheck;
    message.hidden = !note;
  }

  async function probe() {
    if (document.hidden || pending) return;
    const controller = new AbortController();
    pending = controller;
    refresh.setAttribute('aria-disabled', 'true');
    const timeout = setTimeout(() => controller.abort(), 5000);
    try {
      const payload = await api('/api/health', {
        silent: true, strictJSON: true, cache: 'no-store', signal: controller.signal,
      });
      if (pending !== controller) return;
      const healthy = payload?.status === 'ok';
      if (healthy) lastSuccess = new Date().toISOString();
      render(healthy ? 'online' : 'abnormal', payload);
    } catch {
      if (pending !== controller) return;
      render('offline', {}, controller.signal.aborted
        ? lfT('探测超时，请重试。', 'The health check timed out. Try again.')
        : lfT('无法获取健康状态，请重试。', 'Could not retrieve service health. Try again.'));
    } finally {
      clearTimeout(timeout);
      if (pending === controller) {
        pending = null;
        refresh.removeAttribute('aria-disabled');
      }
    }
  }

  function schedulePoll() {
    clearInterval(pollTimer);
    if (document.hidden) return;
    void probe();
    pollTimer = setInterval(probe, 30000);
  }

  function setOpen(open) {
    trigger.setAttribute('aria-expanded', String(open));
    popover.hidden = !open;
    if (open) void probe();
  }

  function resetCopy() {
    clearTimeout(copyTimer);
    copy.textContent = copyLabel;
  }

  trigger.addEventListener('click', () => setOpen(popover.hidden));
  refresh.addEventListener('click', probe);
  copy.addEventListener('click', async () => {
    const value = commit;
    if (!value) return;
    const copied = await copyText(value, lfT('已复制 Commit SHA', 'Commit SHA copied'));
    if (!copied || value !== commit) return;
    clearTimeout(copyTimer);
    copy.textContent = lfT('已复制', 'Copied');
    copyTimer = setTimeout(resetCopy, 1500);
  });
  document.addEventListener('click', event => {
    if (!popover.hidden && !wrap.contains(event.target)) setOpen(false);
  }, true);
  document.addEventListener('keydown', event => {
    if (popover.hidden) return;
    if (event.key === 'Escape') {
      setOpen(false);
      trigger.focus();
    } else if ((event.key === 'Enter' || event.key === ' ') && event.target === $('#userBadge')) {
      setOpen(false);
    }
  });
  document.addEventListener('visibilitychange', schedulePoll);
  window.addEventListener('pagehide', () => {
    clearInterval(pollTimer);
    const controller = pending;
    pending = null;
    controller?.abort();
    refresh.removeAttribute('aria-disabled');
    resetCopy();
  });
  window.addEventListener('pageshow', event => {
    if (event.persisted) schedulePoll();
  });
  render('loading');
  schedulePoll();
}
