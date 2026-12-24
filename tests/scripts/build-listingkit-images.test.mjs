import assert from 'node:assert/strict';
import { test } from 'node:test';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, copyFileSync, existsSync, rmSync, symlinkSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const scripts = path.join(repo, 'scripts/release');
const wrapper = `param([string]$BuildScript,[string]$OutputDirectory,[string]$SourceRef='HEAD',[string]$Component='All',[string]$BackendTarget='')
$global:revision=''; $global:tree=''; $global:builtImage=''; $global:builtTargetLabel=''
function global:docker {
 $a=@($args); $global:LASTEXITCODE=0
 if($a[0] -eq 'build') {
  $context=$a[-1]; $global:builtImage=$a[[array]::IndexOf($a,'--tag')+1]; $global:builtTargetLabel=''
  foreach($v in $a) {if($v -like 'org.opencontainers.image.revision=*'){$global:revision=$v.Split('=')[1]};if($v -like 'org.opencontainers.image.tree=*'){$global:tree=$v.Split('=')[1]};if($v -like 'io.shuomi.build.backend-target=*'){$global:builtTargetLabel=$v.Split('=')[1]}}
  [ordered]@{arguments=$a;tracked=(Get-Content -LiteralPath (Join-Path $context 'marker') -Raw);privatePresent=(Test-Path -LiteralPath (Join-Path $context 'private.json'))} | ConvertTo-Json -Compress -Depth 5 | Add-Content -LiteralPath $env:FIXTURE_CALLS
  if($env:FIXTURE_FAULT -eq 'build'){$global:LASTEXITCODE=23}; return
 }
 if($a[0] -eq 'image') {
  $targetLabel=if($env:FIXTURE_FAULT -eq 'target'){'incorrect-target'}else{$global:builtTargetLabel}
  $revisionLabel=if($env:FIXTURE_FAULT -eq 'revision'){'0'*40}else{$global:revision}
  $treeLabel=if($env:FIXTURE_FAULT -eq 'tree'){'0'*40}else{$global:tree}
  $imageId=switch($env:FIXTURE_FAULT){'missing-id' {''}; 'invalid-id' {'local/current-application:mutable-tag'}; default {('sha256:' + ('1'*64))}}
  @([ordered]@{Id=$imageId;Size=1234;RootFS=@{Layers=@('base','app')};Config=@{Labels=@{'org.opencontainers.image.revision'=$revisionLabel;'org.opencontainers.image.tree'=$treeLabel;'io.shuomi.build.backend-target'=$targetLabel}}}) | ConvertTo-Json -Depth 6 -Compress; return
 }
 if($a[0] -eq 'history') {
  if($env:FIXTURE_FAULT -notin @('missing-id','invalid-id') -and $a[-1] -ne ('sha256:' + ('1'*64))){throw 'History must inspect the exact image ID, not a mutable tag'}
  $copy=if($global:builtImage -like '*current-application*'){'COPY /out/current-application /usr/local/bin/current-application # buildkit'}else{'COPY /app/.next/standalone ./ # buildkit'}
  @{CreatedBy=$copy} | ConvertTo-Json -Compress
  if($env:FIXTURE_FAULT -eq 'stacked'){@{CreatedBy=$copy}|ConvertTo-Json -Compress}; return
 }
 throw ('Unexpected Docker operation: '+($a -join ' '))
}
$selection=@{}; if($BackendTarget){$selection.BackendTarget=$BackendTarget}
& $BuildScript -SourceRef $SourceRef -Component $Component -OutputDirectory $OutputDirectory @selection
`;

function fixture(run) {
  const dir = mkdtempSync(path.join(tmpdir(), 'listingkit-build-test-'));
  try {
    mkdirSync(path.join(dir, 'scripts/release'), { recursive: true });
    mkdirSync(path.join(dir, 'deployments/docker'), { recursive: true });
    copyFileSync(path.join(scripts, 'build-listingkit-images.ps1'), path.join(dir, 'scripts/release/build.ps1'));
    for (const name of ['Dockerfile.account-compose', 'Dockerfile.listingkit-ui']) {
      copyFileSync(path.join(repo, 'deployments/docker', name), path.join(dir, 'deployments/docker', name));
    }
    writeFileSync(path.join(dir, 'marker'), 'committed source');
    const git = (...args) => execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
    git('init'); git('add', '.');
    git('-c', 'user.name=Build Test', '-c', 'user.email=build-test@example.invalid', 'commit', '-m', 'fixture');
    const revision = git('rev-parse', 'HEAD');
    const tree = git('rev-parse', 'HEAD^{tree}');
    writeFileSync(path.join(dir, 'marker'), 'dirty source must not be built');
    writeFileSync(path.join(dir, 'private.json'), 'untracked private fixture');
    writeFileSync(path.join(dir, 'invoke.ps1'), wrapper);
    const output = path.join(dir, 'receipts');
    const calls = path.join(dir, 'calls.jsonl');
    const invoke = (fault = '', source = 'HEAD', component = 'All', backendTarget = '') => spawnSync('pwsh', [
      '-NoProfile', '-File', path.join(dir, 'invoke.ps1'), '-BuildScript', path.join(dir, 'scripts/release/build.ps1'),
      '-OutputDirectory', output, '-SourceRef', source, '-Component', component, '-BackendTarget', backendTarget,
    ], { encoding: 'utf8', env: { ...process.env, FIXTURE_CALLS: calls, FIXTURE_FAULT: fault } });
    run({ dir, output, calls, revision, tree, invoke });
  } finally {
    assert.equal(path.dirname(path.resolve(dir)), path.resolve(tmpdir()));
    assert.match(path.basename(dir), /^listingkit-build-test-/);
    rmSync(dir, { recursive: true, force: true });
  }
}

test('builds both canonical targets from committed source, excluding dirty and private files', () => fixture(({ output, calls, revision, tree, invoke }) => {
  const result = invoke();
  assert.equal(result.status, 0, result.stderr);
  const operations = readFileSync(calls, 'utf8').trim().split(/\r?\n/).map(JSON.parse);
  assert.equal(operations.length, 2);
  for (const op of operations) {
    assert.equal(op.tracked, 'committed source');
    assert.equal(op.privatePresent, false);
    assert.equal(existsSync(op.arguments.at(-1)), false, 'temporary source cleaned');
    assert.equal(op.arguments.includes('--push'), false);
  }
  assert.ok(operations[0].arguments.includes('data-services-runtime'));
  assert.match(operations[1].arguments.join(' '), /Dockerfile.listingkit-ui/);
  const receipt = JSON.parse(readFileSync(path.join(output, `build-${revision}-All.json`)));
  assert.equal(receipt.sourceCommit, revision);
  assert.equal(receipt.sourceTree, tree);
  assert.equal(receipt.images.length, 2);
  for (const image of receipt.images) assert.equal(image.imageId, `sha256:${'1'.repeat(64)}`);
  assert.equal(receipt.images[0].sizeBytes, 1234);
  assert.equal(receipt.images[0].target, 'data-services-runtime');
  assert.equal(receipt.images[0].tag, `local/current-application:git-${revision}`);
}));

test('explicit runtime has separate backend artifacts while retaining the same UI', () => fixture(({ output, calls, revision, invoke }) => {
  assert.equal(invoke().status, 0);
  const defaultPath = path.join(output, `build-${revision}-All.json`);
  const previous = readFileSync(defaultPath, 'utf8');
  const result = invoke('', 'HEAD', 'All', 'runtime');
  assert.equal(result.status, 0, result.stderr);
  assert.equal(readFileSync(defaultPath, 'utf8'), previous);
  const defaults = JSON.parse(previous);
  const receipt = JSON.parse(readFileSync(path.join(output, `build-${revision}-All-runtime.json`)));
  assert.equal(receipt.images[0].target, 'runtime');
  assert.equal(receipt.images[0].tag, `local/current-application:git-${revision}-runtime`);
  assert.equal(receipt.images[1].tag, defaults.images[1].tag);
  const operations = readFileSync(calls, 'utf8').trim().split(/\r?\n/).map(JSON.parse);
  assert.equal(operations.length, 4);
  const args = operations[2].arguments;
  assert.equal(args[args.indexOf('--target') + 1], 'runtime');
  assert.ok(args.includes('io.shuomi.build.backend-target=runtime'));
  assert.equal(operations[3].arguments.includes('--target'), false);
}));

test('explicit target failure stops without fallback or a success receipt', () => fixture(({ output, calls, revision, invoke }) => {
  const result = invoke('build', 'HEAD', 'All', 'runtime');
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /image build failed/);
  const operations = readFileSync(calls, 'utf8').trim().split(/\r?\n/).map(JSON.parse);
  assert.equal(operations.length, 1);
  assert.equal(operations[0].arguments[operations[0].arguments.indexOf('--target') + 1], 'runtime');
  assert.equal(existsSync(path.join(output, `build-${revision}-All-runtime.json`)), false);
  assert.equal(existsSync(path.join(output, `build-${revision}-All.json`)), false);
}));

test('UI-only build ignores the backend selection for tags and receipts', () => fixture(({ output, calls, revision, invoke }) => {
  const result = invoke('', 'HEAD', 'UI', 'runtime');
  assert.equal(result.status, 0, result.stderr);
  const operations = readFileSync(calls, 'utf8').trim().split(/\r?\n/).map(JSON.parse);
  assert.equal(operations.length, 1);
  assert.equal(operations[0].arguments.includes('--target'), false);
  const receipt = JSON.parse(readFileSync(path.join(output, `build-${revision}-UI.json`)));
  assert.equal(receipt.images[0].tag, `local/listingkit-ui:git-${revision}`);
  assert.equal(receipt.images[0].target, undefined);
}));

for (const [name, fault, source, error, component = 'All'] of [
  ['unknown source', '', 'missing-ref', /SourceRef must resolve/],
  ['Docker failure', 'build', 'HEAD', /image build failed/],
  ['incorrect commit label', 'revision', 'HEAD', /Image source labels do not match/],
  ['incorrect tree label', 'tree', 'HEAD', /Image source labels do not match/],
  ['missing image ID', 'missing-id', 'HEAD', /Image ID must be a full sha256 digest/],
  ['invalid image ID', 'invalid-id', 'HEAD', /Image ID must be a full sha256 digest/],
  ['incorrect backend target label', 'target', 'HEAD', /Backend image target label does not match/],
  ['historical application layers', 'stacked', 'HEAD', /exactly one application COPY/],
  ['historical UI layers', 'stacked', 'HEAD', /exactly one application COPY/, 'UI'],
]) {
  test(`rejects ${name} without writing a success receipt`, () => fixture(({ output, revision, invoke }) => {
    const result = invoke(fault, source, component);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, error);
    assert.equal(existsSync(path.join(output, `build-${revision}-${component}.json`)), false);
  }));
}

test('does not overwrite a previous success receipt', () => fixture(({ output, revision, invoke }) => {
  assert.equal(invoke().status, 0);
  const filename = path.join(output, `build-${revision}-All.json`);
  const previous = readFileSync(filename, 'utf8');
  const result = invoke();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /receipt already exists/);
  assert.equal(readFileSync(filename, 'utf8'), previous);
}));

test('browser base excludes application source and canonical serving target adds one binary', () => {
  const dockerfile = readFileSync(path.join(repo, 'deployments/docker/Dockerfile.account-compose'), 'utf8');
  const stages = dockerfile.split(/^FROM /m);
  const installer = stages.find(x => x.startsWith('go-modules AS playwright-installer-builder'));
  assert.ok(installer);
  assert.doesNotMatch(installer, /COPY (internal|cmd\/current-application)/);
  const base = stages.find(x => x.includes(' AS data-services-runtime-base'));
  assert.ok(base);
  assert.doesNotMatch(base, /\/out\/current-application/);
  const serving = stages.find(x => x.startsWith('data-services-runtime-base AS data-services-runtime'));
  assert.equal((serving.match(/^COPY /gm) || []).length, 1);
  assert.match(serving, /--from=current-application-builder/);
});

function accountComposeBuildGraph() {
  const deployments = path.join(repo, 'deployments/docker');
  const stages = new Map(readFileSync(path.join(deployments, 'Dockerfile.account-compose'), 'utf8')
    .split(/^FROM /m).slice(1).map(block => {
      const [header] = block.split('\n');
      const [, base, name] = /^(\S+) AS (\S+)$/.exec(header.trim());
      return [name, { base, block }];
    }));
  const closure = (name, visited = new Set()) => {
    if (!stages.has(name) || visited.has(name)) return visited;
    visited.add(name);
    const {base, block} = stages.get(name);
    closure(base, visited);
    for (const match of block.matchAll(/--from=(\S+)/g)) closure(match[1], visited);
    return visited;
  };
  return { deployments, stages, closure };
}

test('#36 trial artifacts are reachable only from its schema-init target', () => {
  const { deployments, stages, closure } = accountComposeBuildGraph();
  const trial = new Set(['issue36-trial-builder','issue36-trial-init']);
  for (const [name, {block}] of stages) {
    if (trial.has(name)) continue;
    assert.doesNotMatch(block, /issue36-local-trial-init|issue36-trial-init\.sh|issue36-listing-schema\.sql/);
    assert.ok([...closure(name)].every(stage => !trial.has(stage)), name);
  }
  assert.ok(closure('issue36-trial-init').has('schema-init'));
  assert.ok(closure('issue36-trial-init').has('issue36-trial-builder'));
  assert.match(stages.get('issue36-trial-init').block, /issue36-local-trial-init[\s\S]+issue36-listing-schema\.sql[\s\S]+issue36-trial-init\.sh/);
  const composeDir=path.join(deployments,'account');
  const compose=readFileSync(path.join(composeDir,'base.yaml'),'utf8');
  const overlay=readFileSync(path.join(repo,'tools/dev/account-trials/docker-compose.issue36-trial.yml'),'utf8');
  assert.match(compose, /^  schema-init:\s+build: \{[^}]+target: schema-init \}/m);
  assert.match(overlay, /^  schema-init:\s+build:\s+target: issue36-trial-init\s+environment:\s+ACCOUNT_ISSUE36_LOCAL_TRIAL: ISOLATED_TRIAL_ONLY/m);
  assert.doesNotMatch(overlay, /(?:bootstrap|business-db|listingkit-ui):\s+build:/);
  const init=readFileSync(path.join(deployments,'database/init.sh'),'utf8');
  const helper=readFileSync(path.join(repo,'tools/dev/account-trials/issue36-trial-init.sh'),'utf8');
  assert.doesNotMatch(init, /-mode (?:schema|seed)|GRANT[^\n]+issue36_trial_runtime/);
  assert.match(helper, /if \[ -f "\$state\/\.init-complete" \]; then return; fi[\s\S]+-mode schema[\s\S]+-mode seed/);
});

test('#36 init opt-in fails closed and retained rehearsals do not reseed', () => {
  const dir = mkdtempSync(path.join(tmpdir(),'issue36-init-gate-'));
  const sh = process.env.ACCOUNT_TEST_SH ?? (process.platform==='win32' ? path.join(process.env.ProgramFiles ?? 'C:/Program Files','Git','bin','sh.exe') : 'sh');
  const source = readFileSync(path.join(repo,'deployments/docker/database/init.sh'),'utf8');
  const guard = source.slice(source.indexOf('# Select the isolated installer'),source.indexOf('read_bootstrap_user_id()'))
    .replaceAll('/usr/local/lib/account-compose/issue36-trial-init.sh','./issue36-helper')
    .replaceAll('/usr/local/bin/issue36-local-trial-init','./issue36-binary.exe')
    .replaceAll('/etc/issue36-listing-schema.sql','./issue36.sql')
    .replaceAll('/secrets/issue36-trial-runtime','./trial-secret');
  const helper = readFileSync(path.join(repo,'tools/dev/account-trials/issue36-trial-init.sh'),'utf8');
  assert.match(guard, /case "\$\{ACCOUNT_ISSUE36_LOCAL_TRIAL:-\}"/);
  try {
    mkdirSync(path.join(dir,'state'));
    mkdirSync(path.join(dir,'trial-secret'));
    const manifest=path.join(dir,'current-application.json');
    const localTrial={enabled:true,database:{database:'store_center',user:'issue36_trial_runtime',port:5433}};
    // Windows does not ship jq. Exercise the actual file and reject bad JSON in
    // the narrow fallback, and execute the real predicates whenever jq exists.
    writeFileSync(path.join(dir,'gate-jq.cjs'), String.raw`
      const fs = require('node:fs');
      const [opts, filter, file] = process.argv.slice(2);
      try {
        const obj = JSON.parse(fs.readFileSync(file, 'utf8'));
        const shape = obj && typeof obj === 'object' && !Array.isArray(obj);
        let ok = false;
        if (opts === '-es' && filter === 'length == 1 and (.[0] | type == "object")') ok = shape;
        else if (opts === '-e' && filter === 'has("localTrial") | not') ok = shape && !Object.hasOwn(obj,'localTrial');
        else if (opts === '-e' && filter.startsWith('.localTrial.enabled == true')) {
          const t=obj?.localTrial, d=t?.database;
          ok = t?.enabled === true && d?.database === 'store_center' && d?.user === 'issue36_trial_runtime' && d?.port === 5433;
        }
        process.exit(ok ? 0 : 1);
      } catch { process.exit(1); }
    `);
    writeFileSync(path.join(dir,'gate.sh'),[
      'set -eu',
      'state=./state; runtime=.; work=.; store_owner_secret=.',
      'if ! command -v jq >/dev/null; then jq() { node ./gate-jq.cjs "$@"; }; fi',
      guard,
      'if [ -f "$state/.init-complete" ] || [ -z "$ACCOUNT_ISSUE36_LOCAL_TRIAL" ]; then initialize_issue36_trial; fi',
      source.split('\n').find(line => line.includes('local initialization is incomplete')),
      'echo admitted',
    ].join('\n'));
    const run = (trial,topology='missing',other={}) => {
      if (topology === 'missing') rmSync(manifest,{force:true});
      else if (topology === 'linked') symlinkSync('absent-manifest-target.json',manifest);
      else {
        const content={ordinary:'{}',trial:JSON.stringify({localTrial}),wrong:JSON.stringify({localTrial:{...localTrial,enabled:false}}),
          malformed:'{',empty:'',array:'[]',multiple:'{} {}'};
        writeFileSync(manifest,content[topology]);
      }
      return spawnSync(sh,['gate.sh'],{
        cwd:dir,encoding:'utf8',env:{...process.env,ACCOUNT_ISSUE36_LOCAL_TRIAL:trial,
          ACCOUNT_PUBLIC_TRIAL:'',ACCOUNT_IMAGE_AGENT_TRIAL:'',ACCOUNT_DATA_SERVICES_ENABLED:'',...other},
      });
    };
    const denied = (result,message) => {
      assert.equal(result.status,1,result.error?.message??result.stderr);
      assert.match(result.stderr,message);
      assert.doesNotMatch(result.stdout,/admitted/);
    };
    const ordinary=run(''); assert.equal(ordinary.status,0,ordinary.error?.message??ordinary.stderr); assert.match(ordinary.stdout,/admitted/);
    denied(run('','malformed'),/missing or invalid current application manifest/);
    denied(run('','ordinary'),/does not match the schema initialization volume/);
    writeFileSync(path.join(dir,'state','.init-complete'),'');
    assert.match(run('','ordinary').stdout,/admitted/);
    denied(run(''),/missing or invalid current application manifest/);
    denied(run('','trial'),/retained #36 trial/);
    rmSync(path.join(dir,'state','.init-complete'));
    denied(run('unknown'),/invalid #36/);
    denied(run('ISOLATED_TRIAL_ONLY'),/dedicated schema-init image/);
    writeFileSync(path.join(dir,'issue36-binary.exe'),'#!/bin/sh\nexit 99\n',{mode:0o755});
    writeFileSync(path.join(dir,'issue36.sql'),'synthetic');
    writeFileSync(path.join(dir,'issue36-helper'),helper);
    denied(run(''),/require the original overlay/);
    denied(run('ISOLATED_TRIAL_ONLY'),/runtime role credential unavailable/);
    writeFileSync(path.join(dir,'trial-secret','password'),'synthetic');
    for(const mode of ['ACCOUNT_PUBLIC_TRIAL','ACCOUNT_DATA_SERVICES_ENABLED']){
      denied(run('ISOLATED_TRIAL_ONLY','missing',{[mode]:'1'}),/without other trial profiles/);
    }
    // An old overlay must fail before either ordinary or #36 initialization.
    for(const trial of ['', 'ISOLATED_TRIAL_ONLY']){
      denied(run(trial,'missing',{ACCOUNT_IMAGE_AGENT_TRIAL:'ISOLATED_TRIAL_ONLY'}),/image trial is retired/);
    }
    assert.match(run('ISOLATED_TRIAL_ONLY').stdout,/admitted/);
    denied(run('ISOLATED_TRIAL_ONLY','malformed'),/missing or invalid current application manifest/);
    denied(run('ISOLATED_TRIAL_ONLY','ordinary'),/does not match the schema initialization volume/);
    denied(run('ISOLATED_TRIAL_ONLY','trial'),/does not match the schema initialization volume/);
    writeFileSync(path.join(dir,'state','.init-started'),'');
    denied(run('ISOLATED_TRIAL_ONLY','ordinary'),/local initialization is incomplete/);
    rmSync(path.join(dir,'state','.init-started'));
    writeFileSync(path.join(dir,'state','.init-complete'),'');
    denied(run('ISOLATED_TRIAL_ONLY'),/missing or invalid current application manifest/);
    denied(run('ISOLATED_TRIAL_ONLY','ordinary'),/trial topology changed/);
    denied(run('ISOLATED_TRIAL_ONLY','wrong'),/trial topology changed/);
    denied(run('ISOLATED_TRIAL_ONLY','trial'),/sample record unavailable/);
    writeFileSync(path.join(dir,'issue36-sample.json'),'{}');
    for (const invalid of ['malformed','empty','array','multiple']) {
      denied(run('',invalid),/missing or invalid current application manifest/);
      denied(run('ISOLATED_TRIAL_ONLY',invalid),/missing or invalid current application manifest/);
    }
    // POSIX CI checks dangling symlinks; Windows symlink creation requires
    // developer mode or elevated privileges, neither needed for this suite.
    if (process.platform !== 'win32') {
      rmSync(manifest,{force:true});
      denied(run('ISOLATED_TRIAL_ONLY','linked'),/missing or invalid current application manifest/);
      rmSync(manifest,{force:true});
    }
    // Uses the actual helper function on a retained trial. It must return
    // before trying to read the absent owner password or invoke psql/seed.
    assert.match(run('ISOLATED_TRIAL_ONLY','trial').stdout,/admitted/);
  } finally {
    rmSync(dir,{force:true,recursive:true});
  }
});

test('the local AI trial grant tool is opt-in and cannot leak into the default API build', () => {
  const source = readFileSync(path.join(repo, 'deployments/docker/Dockerfile.product-listing-api'), 'utf8');
  const raw = [...source.matchAll(/^FROM\s+(\S+)(?:\s+AS\s+(\S+))?\s*$/gmi)];
  const stages = new Map(raw.map(([line, base, alias], index) => [
    alias ?? 'runtime',
    {base, body: source.slice(raw[index].index + line.length, raw[index + 1]?.index)},
  ]));
  const closure = name => {
    const found = new Set();
    const visit = stage => {
      if (found.has(stage) || !stages.has(stage)) return;
      found.add(stage);
      const {base, body} = stages.get(stage);
      visit(base);
      for (const [, origin] of body.matchAll(/--from=(\S+)/g)) visit(origin);
    };
    visit(name);
    return found;
  };
  assert.equal(raw.at(-1)[1], '${API_RUNTIME_BASE_IMAGE}');
  const tool = 'local-ai-trial-grant';
  const toolBuilder = tool + '-builder';
  assert.deepEqual([...closure('runtime')], ['runtime', 'builder', 'go-modules']);
  assert.deepEqual([...closure(tool)], [tool, toolBuilder, 'go-modules']);
  for (const stage of closure('runtime')) assert.doesNotMatch(stages.get(stage).body, /local-ai-trial-grant/);
  assert.match(stages.get(toolBuilder).body, /go build[^\n]*\.\/cmd\/local-ai-trial-grant/);
  assert.match(stages.get(tool).body, /ENTRYPOINT \["\/app\/local-ai-trial-grant"\]/);
  assert.match(stages.get('runtime').body, /CMD \["\/app\/current-application"\]/);
  for (const binary of ['current-application', 'product-agent-runtime-prepare', 'image-agent-temporal-worker', 'image-agent-schema-init']) {
    assert.ok(stages.get('runtime').body.includes('/out/' + binary + ' /app/' + binary), binary);
    assert.ok(!stages.get(tool).body.includes('/app/' + binary), binary);
  }
});

test('account acceptance fixture is built only for the opt-in acceptance target', () => {
  const { deployments, stages, closure } = accountComposeBuildGraph();
  const isolated = new Set(['account-acceptance-builder', 'acceptance']);
  for (const [name, { block }] of stages) {
    if (isolated.has(name)) continue;
    assert.doesNotMatch(block, /account-acceptance-fixture/, name);
    assert.ok([...closure(name)].every(stage => !isolated.has(stage)), name);
  }
  assert.deepEqual([...closure('acceptance')].sort(), ['acceptance', 'account-acceptance-builder', 'go-modules']);
  assert.match(stages.get('account-acceptance-builder').block,
    /^COPY cmd\/account-acceptance-fixture \.\/cmd\/account-acceptance-fixture$/m);
  assert.match(stages.get('account-acceptance-builder').block,
    /go build[^\n]+-o \/out\/account-acceptance-fixture \.\/cmd\/account-acceptance-fixture/);
  assert.match(stages.get('acceptance').block,
    /^COPY --from=account-acceptance-builder \/out\/account-acceptance-fixture \/usr\/local\/bin\/account-acceptance-fixture$/m);
  assert.match(stages.get('acceptance').block, /^ENTRYPOINT \["\/usr\/local\/bin\/account-acceptance-fixture"\]$/m);

  const binaries = [...stages.get('schema-init').block.matchAll(/^COPY --from=go-builder \/out\/([\w-]+) \/usr\/local\/bin\/\1$/gm)]
    .map(match => match[1]).sort();
  assert.deepEqual(binaries, [
    'account-audit-ledger-schema-init', 'agent-configuration-schema-init', 'agent-customization-schema-init',
    'ai-workbench-schema-init', 'commercial-owner-schema-migrate', 'ecoservices-schema-init',
    'knowledge-schema-init', 'notification-center-schema-init',
    'organization-membership-schema-init', 'product-acquisition-init', 'product-agent-runtime-prepare', 'project-center-schema-init',
    'referral-schema-init', 'report-center-schema-init', 'source-account-registry-schema-init', 'store-center-schema-init',
  ]);

  const compose = readFileSync(path.join(deployments, 'account/base.yaml'), 'utf8');
  assert.match(compose, /^  acceptance-fixture:\s+build: \{[^}]+target: acceptance \}\s+profiles: \[acceptance\]/m);
});

test('Research schema owner is reused by fresh installation and standalone maintenance, never serving', () => {
  const { stages, closure } = accountComposeBuildGraph();
  const isolated = ['market-research-schema-builder', 'market-research-schema-tool'];
  for (const [name, { block }] of stages) {
    if (isolated.includes(name) || name === 'schema-init') continue;
    assert.doesNotMatch(block, /market-research-schema-init/, name);
    if (!closure(name).has('schema-init')) assert.ok([...closure(name)].every(dep => !isolated.includes(dep)), name);
  }
  assert.deepEqual([...closure('market-research-schema-tool')].sort(), ['go-modules', ...isolated]);
  assert.match(stages.get(isolated[0]).block, /go build[^\n]+\/out\/market-research-schema-init \.\/cmd\/market-research-schema-init/);
  const tool = stages.get(isolated[1]).block;
  assert.match(tool, /COPY --from=market-research-schema-builder \/out\/market-research-schema-init \/usr\/local\/bin\/market-research-schema-init/);
  assert.match(tool, /ENTRYPOINT \["\/usr\/local\/bin\/market-research-schema-init"\]/);
  assert.match(stages.get('schema-init').block, /COPY --from=market-research-schema-builder \/out\/market-research-schema-init \/usr\/local\/bin\/market-research-schema-init/);
  assert.match(stages.get('go-builder').block, /go build[^\n]+\/out\/product-agent-runtime-prepare \.\/cmd\/product-agent-runtime-prepare/);
  assert.ok(!closure('runtime').has('go-builder') && !closure('data-services-runtime').has('go-builder'));
});
