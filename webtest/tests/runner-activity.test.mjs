import test from 'node:test';
import assert from 'node:assert/strict';
import { loadApp, settle } from '../lib/load-app.mjs';

async function fixture(t){
  const app=await loadApp();
  t.after(app.close);
  app.router.get('/api/runners',[
    {id:'mine',ownerUserId:1,name:'Laptop',status:'offline',sopDefault:{kind:'codex',name:'Codex',model:'gpt-mine',effort:'low',credentialSource:'runner_login',selectionSource:'runner_login',configured:true}},
    {id:'shared',ownerUserId:2,name:'Shared',status:'online',canUseInProject:true}
  ]);
  app.router.get('/api/runners/default',{});
  app.router.post('/api/runners/bind-codes',{code:'TEST',expiresAt:'2099-01-01T00:00:00Z'});
  await app.evaluate("state.currentUser={id:1};state.data.projects=[{id:'one',name:'One'}];state.projectFilter='one';refreshRunners()");
  return app;
}

test('runner activity shows task metadata, distinguishes unknown usage and links to the run',async t=>{
  const app=await fixture(t);
  const $=selector=>app.document.querySelector(selector);
  const defaults=$('.runner-sop-default').textContent;
  for(const text of ['Codex','gpt-mine','low','Runner 本机登录','执行机器账号默认']) assert.ok(defaults.includes(text),text);
  const row={id:'task-A',runId:'run 1',workflowName:'Delivery',nodeId:'test',projectName:'One',initiator:'<a>甲',provider:'codex',model:'gpt-test',requestedModel:'gpt-requested',effort:'high',selectionSource:'role',credentialSource:'local',tokens:1234,status:'running'};
  const endpoint='/api/runners/shared/activity';
  app.router.get(endpoint,({url})=>{
    if(url.searchParams.get('view')==='current')return {items:[row]};
    if(url.searchParams.get('page')==='2')return {items:[{...row,id:'last',provider:'claude-code',tokens:0,status:'success',credentialSource:'personal'}]};
    return {items:[{...row,model:'',requestedModel:'test-model',initiator:'',responsible:'乙',status:'failed',tokens:null,runId:''}],hasMore:true};
  });
  $('[data-runner-activity="shared"][data-activity-view="current"]').click();
  await settle();
  assert.equal(app.router.calls.find(c=>c.path===endpoint).url.searchParams.get('projectId'),'one');
  const body=()=>$('.runner-activity tbody');
  for(const text of ['Delivery','One','<a>甲','Codex','gpt-test','Runner 本机登录','1,234','执行中']) assert.ok(body().textContent.includes(text),text);
  assert.equal(body().querySelectorAll('a').length,1);
  assert.match(body().textContent,/gpt-test.*配置 · gpt-requested.*high.*角色指定/s);
  assert.equal(body().querySelector('a').hash,'#/runs/run%201');
  $('.runner-activity [data-activity-view="history"]').click();
  await settle();
  assert.match(body().textContent,/未记录.*责任人 · 乙/s);
  assert.match(body().textContent,/test-model（配置）/);
  assert.match(body().textContent,/high.*角色指定/s);
  assert.equal(body().querySelector('a'),null);
  assert.equal(body().rows[0].cells[5].textContent,'未上报');
  $('.runner-activity [data-next]').click();
  await settle();
  assert.match(body().textContent,/last/);
  assert.equal(body().rows[0].cells[5].textContent,'0');
  assert.equal(body().rows[0].cells[4].textContent,'个人凭据');
  assert.equal($('.runner-activity [data-next]').disabled,true);
  body().querySelector('a').click();
  assert.equal($('.runner-activity'),null);
});

test('offline history can recover from an error and ignores a stale page',async t=>{
  const app=await fixture(t);
  let finish;
  const $=selector=>app.document.querySelector(selector);
  const endpoint='/api/runners/mine/activity';
  app.router.get(endpoint,{error:'Failed to load tasks'},500);
  $('[data-runner-activity="mine"][data-activity-view="history"]').click();
  await settle();
  assert.match($('.runner-activity [role=status]').textContent,/Failed to load tasks/);
  app.router.get(endpoint,({url})=>url.searchParams.get('view')==='history'?new Promise(resolve=>{finish=resolve}):{items:[]});
  $('.runner-activity [data-refresh]').click();
  await settle();
  $('.runner-activity [data-activity-view="current"]').click();
  await settle();
  finish({items:[{id:'stale',status:'success'}]});
  await settle();
  assert.match($('.runner-activity-body').textContent,/当前没有/);
  $('.runner-activity [data-close]').click();
  assert.equal($('.runner-activity'),null);
});
