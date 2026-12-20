const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const source = name => fs.readFileSync(path.join(__dirname, 'app', name+'.js'), 'utf8');
const flows = source('flows');
const issues = source('issue-drawer');
let seq = 0;
const state = {workflow:{projectId:'p',nodes:[],edges:[]},data:{repositories:[]}};
const ctx = vm.createContext({
  state, uid:()=>String(++seq), lfT:s=>s, catalogGeneric:()=>false, statusText:s=>s,
  workflowAgents:()=>[{id:'reviewer',name:'Review',artifactOutputs:[{name:'verify-report'}]}],
  escapeHTML:s=>String(s).replaceAll('<','&lt;'), flowFold:(id,title,hint,body)=>body
});
vm.runInContext(flows.slice(flows.indexOf('function codeupReviewSteps('),flows.indexOf('function renderProperties(')),ctx);
vm.runInContext(issues.slice(issues.indexOf('function codeupReviewStep('),issues.indexOf('function issueCodeupPanel(')),ctx);
const parent = {id:'push',type:'script',position:{x:0,y:0}};
assert.equal(ctx.codeupReviewPane(parent),'');
state.data.repositories.push({projectId:'p',cloneUrl:'https://codeup.aliyun.com/org/repo.git'});
assert.match(ctx.codeupReviewPane(parent),/data-add-codeup/);
const {nodes,edges} = ctx.codeupReviewSteps(parent,'reviewer');
assert.equal(nodes.map(n=>n.id).join(','),'intake,verify,quick,merge-pr');
assert.equal(nodes[1].agentId,'reviewer');
// Runner patch inventory intent-adds untracked sources before quick checks HEAD.
for (const [name,path] of [['candidate','candidate.json'],['review-diff','review.diff']]) {
  const output=nodes[0].artifactOutputs.find(a=>a.name===name);
  assert.equal(output.path,'.agentflow/codeup/'+path);
  assert.ok(nodes[0].script.includes('> '+output.path));
}
assert.ok(nodes[2].artifactOutputs.some(a=>a.name==='quick-tests' && a.path==='codeup-junit.xml'));
assert.equal(edges.filter(e=>e.target==='merge-pr'&&e.when==='success').length,2);
assert.equal(nodes[3].codeupMergeTarget,undefined);
Object.assign(state.workflow,{nodes,edges});
assert.match(ctx.codeupReviewPane(nodes[2]),/data-p="codeupQuickCheck"/);
assert.match(ctx.codeupReviewPane(nodes[3]),/data-p="codeupMergeTarget"/);
assert.match(ctx.codeupReviewPane(nodes[3]),/data-p="codeupTrustProtection"/);
assert.ok(!nodes[3].codeupTrustProtection);
assert.match(ctx.codeupReviewPane(nodes[3]),/可能合入未审查的提交.*留空目标分支，仅启用审查/);
const run={id:'run-1',workflowSnapshot:state.workflow,nodes:{verify:{status:'succeeded'},quick:{status:'failed',error:'<unsafe>'}}};
assert.match(ctx.codeupReviewProgress(run),/仅审查/);
const slim={...run,workflowSnapshot:{nodes:nodes.map(n=>({...n,script:undefined}))}};
assert.match(ctx.codeupReviewProgress(slim),/仅审查/);
nodes[3].codeupMergeTarget='accept/test';
const html=ctx.codeupReviewProgress(run);
assert.match(html,/accept\/test/);
assert.match(html,/快检 · failed/);
assert.match(html,/合并 · pending/);
assert.doesNotMatch(html,/<unsafe>/);
assert.equal(ctx.codeupReviewProgress({}),'');

// Run the generated intake twice in one checkout, with a transient helper failure.
const {spawnSync} = require('node:child_process');
const cwd = fs.mkdtempSync(path.join(require('node:os').tmpdir(),'lf-intake-'));
const sh = process.platform==='win32' ? path.join(process.env.ProgramFiles,'Git','bin','sh.exe') : 'sh';
const intake = nodes[0].script;
const fixture = `set -euC
base=aaa head=bbb work=test target=main path=org/project AGENTFLOW_RUN_ID=run
git() { printf '%s\\n' 'test change'; }
helper=mr
mr() { [ "$FAIL" = 0 ] || return 7; echo https://codeup.aliyun.com/org/project/change/17; }
` + intake.slice(intake.indexOf('test ! -L .agentflow'));
const attempt = fail => spawnSync(sh,['-c',fixture],{cwd,encoding:'utf8',env:{...process.env,FAIL:String(fail)}});
try {
  const failed=attempt(1);
  assert.equal(failed.status,7,failed.stderr);
  const retried=attempt(0);
  assert.equal(retried.status,0,retried.stderr);
  assert.equal(JSON.parse(retried.stdout).pr,17);
  assert.notEqual(attempt(0).status,0);
  assert.equal(fs.readFileSync(path.join(cwd,'.agentflow/codeup/review.diff'),'utf8').trim(),'test change');
} finally {
  fs.rmSync(cwd,{recursive:true,force:true});
}
