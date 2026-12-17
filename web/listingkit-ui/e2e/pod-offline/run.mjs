// The sole entry point for the two opt-in POD browser fixtures.
import {spawn,spawnSync} from "node:child_process";
import {randomBytes,createHash} from "node:crypto";
import {existsSync,lstatSync,mkdtempSync,writeFileSync,rmSync,createWriteStream,readFileSync,realpathSync,rmdirSync,symlinkSync} from "node:fs";
import {tmpdir} from "node:os";
import {dirname,join,resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {createServer} from "node:net";
const here=dirname(fileURLToPath(import.meta.url)),sourceUI=resolve(here,"../..");
const execPath=process.execPath;
const lane=process.argv[2];
const dry=process.argv[3]==="default";
if(lane==="all"){
 for(const name of ["draft","readiness"]){
  const result=spawnSync(execPath,[fileURLToPath(import.meta.url),name],{stdio:"inherit",windowsHide:true});
  if(result.status!==0)process.exit(result.status??1);
 }
 process.exit(0);
}
const draft=lane==="draft";
if(!draft&&lane!=="readiness") throw Error("Usage: node .../run.mjs draft|readiness|all [normal … | off | default]");
const allowed=["PATH","PATHEXT","SYSTEMROOT","WINDIR","TEMP","TMP","USERPROFILE","APPDATA","LOCALAPPDATA","COMSPEC","HOMEDRIVE","HOMEPATH","PROGRAMFILES","PROGRAMFILES(X86)"];
const base=Object.fromEntries(Object.entries(process.env).filter(([k])=>allowed.includes(k.toUpperCase())));
function exec(name,args,cwd,env=base,silent=false){
 const r=spawnSync(name,args,{cwd,env,encoding:"utf8",stdio:silent?"pipe":"inherit",windowsHide:true});
 if(r.error||r.status!==0)throw Error("isolated command failed: "+name+" ("+r.status+")");
 return r.stdout?.trim();
}
const source=exec("git",["rev-parse","--show-toplevel"],sourceUI,base,true);
const exact=exec("git",["rev-parse","HEAD"],source,base,true);
const packages=join(sourceUI,"node_modules");
if(!existsSync(join(packages,"next/dist/bin/next")))throw Error("Use the existing UI developer dependency installation; runner never downloads dependencies.");
const tmp=mkdtempSync(join(realpathSync(tmpdir()),"shuomi-pod-e2e-"));
const repo=join(tmp,"repo"),ui=join(repo,"web","listingkit-ui"),linked=join(ui,"node_modules");
const identity=join(tmp,"identity.json"),stop=join(tmp,"stop"),fault=join(tmp,"fault"),exe=join(tmp,"fixture.exe");
const png=process.env.SHUOMI_POD_APPROVED_PNG||join(tmpdir(),"shuomi-pod-reader-readonly-identity","shuomi-pod-qa-ivory-tee-display.png");
const pngSHA="ea4bea8d0641172da9fa8d9bb9dfb8f851e48e277c39622c72550aee9cf28920";
const suite=draft?["normal","lost","before_claim","stale","head","revoke","image"]:
 ["normal","mobile","missing","binding","role","expired","shop","installation","app","scope_write","scope_unknown","credential_write","credential_unknown","credential_expired","undefined","legacy","owner","public","mid_revoke","version"];
const requested=process.argv.slice(3),cases=requested.length?requested:suite,off=cases.length===1&&cases[0]==="off";
if(cases.some(s=>!suite.includes(s))&&!dry&&!off)throw Error("unknown/mixed cases; use off or default separately");
const secret=()=>randomBytes(32).toString("hex");
const broker=secret(),session=secret(),nextLog=join(tmp,"next.log");
const delay=ms=>new Promise(r=>setTimeout(r,ms));
const port=async()=>await new Promise((yes,no)=>{const srv=createServer().listen(0,"127.0.0.1",()=>{const p=srv.address().port;srv.close(()=>yes(p))});srv.on("error",no)});
function running(name,args,cwd,env,log,tee=false){
 const child=spawn(name,args,{cwd,env,stdio:["ignore","pipe","pipe"],windowsHide:true});
 const f=createWriteStream(log);child.stdout.pipe(f,{end:false});child.stderr.pipe(f,{end:false});
 child.once("close",()=>f.end());
 if(tee){child.stdout.pipe(process.stdout,{end:false});child.stderr.pipe(process.stderr,{end:false})}
 return child;
}
async function waitReady(child,probe,limit=160){
 for(let i=0;i<limit;i++){
  if(child.exitCode!==null||child.signalCode!==null)throw Error("isolated process exited prematurely");
  try{if(await probe())return}catch{}
  await delay(200);
 }
 throw Error("isolated readiness timeout");
}
async function waitExit(child,limit){
 for(let i=0;i<limit;i++){if(child.exitCode!==null||child.signalCode!==null)return;await delay(200)}
 throw Error("isolated process exit timeout");
}
const kill=c=>{
 if(c?.exitCode===null) spawnSync("taskkill",["/PID",String(c.pid),"/T","/F"],{env:base,stdio:"ignore",windowsHide:true});
};
const rr={normal:[1,1],mobile:[1,1],off:[0,0],missing:[0,0],binding:[0,0],role:[0,0],expired:[0,0],
 credential_write:[0,0],credential_unknown:[0,0],credential_expired:[0,0],shop:[1,0],app:[1,0],installation:[1,0],scope_write:[1,0],scope_unknown:[1,0],mid_revoke:[1,0],version:[1,0],undefined:[1,1],legacy:[1,1],owner:[1,1],public:[1,1]};
let next,worker,browser,dockerName;
function container(user,database){
 const pass=secret();dockerName="pod-offline-"+randomBytes(5).toString("hex");
 exec("docker",["run","--pull=never","--rm","-d","--name",dockerName,"-e","POSTGRES_PASSWORD","-e","POSTGRES_USER="+user,"-e","POSTGRES_DB="+database,"-p","127.0.0.1::5432","postgres:17.2-alpine"],ui,{...base,POSTGRES_PASSWORD:pass},true);
 return (async()=>{
  for(let i=0;i<30;i++){try{exec("docker",["exec",dockerName,"pg_isready","-h","127.0.0.1","-U",user,"-d",database],ui,base,true);break}catch{if(i===29)throw Error("disposable PostgreSQL unavailable");await delay(200)}}
  const pg=exec("docker",["port",dockerName,"5432"],ui,base,true).split(":").at(-1);
  return "postgresql://"+user+":"+pass+"@127.0.0.1:"+pg+"/"+database+"?sslmode=disable";
 })();
}
function stopDB(){
 if(dockerName){exec("docker",["stop",dockerName],ui,base,true);dockerName=undefined}
}
try{
 if(process.platform!=="win32")throw Error("Current reviewed Edge runner uses the Windows developer fixture");
 exec("git",["worktree","add","--detach","--quiet",repo,exact],source);
 writeFileSync(join(tmp,".pod-e2e-scratch"),exact);
 symlinkSync(packages,linked,"junction");
 for(const file of [".env",".env.local",".env.test",".env.test.local",".env.development",".env.development.local",".env.production",".env.production.local"])if(existsSync(join(ui,file)))throw Error("fixture refuses dotenv");
 const work=join(ui,"e2e","pod-offline");
 if(dry){
  exec(execPath,["node_modules/next/dist/bin/next","typegen","--webpack"],ui,{...base,NEXT_TELEMETRY_DISABLED:"1"});
  const types=readFileSync(join(ui,".next","types","routes.d.ts"),"utf8");
  if(/pod-offline-preview|pod-readiness-offline/.test(types)||!types.includes("/workbench/listing/[stage]"))throw Error("unexpected default route exposure");
  console.log("default: Listing route present; both fixture namespaces absent",exact);
 }else{
  if(draft&&createHash("sha256").update(readFileSync(png)).digest("hex")!==pngSHA)throw Error("the approved local PNG is required for the draft lane");
  const wp=await port(),gp=await port(),web="http://127.0.0.1:"+wp,goOrigin="http://127.0.0.1:"+gp;
  const app={...base,POD_PREVIEW_UI:"isolated",NODE_OPTIONS:"--require="+JSON.stringify(join(work,"no-egress.cjs")),NEXT_TELEMETRY_DISABLED:"1",
   AUTH_SECRET:secret(),LISTINGKIT_PUBLIC_BASE_URL:web,POD_PREVIEW_SESSION_KEY:session,
   POD_PREVIEW_BROKER_KEY:broker,POD_PREVIEW_GO_ORIGIN:goOrigin,POD_PREVIEW_IDENTITY_FILE:identity,POD_PREVIEW_CONFIRM_FAULT_FILE:fault};
  exec(execPath,[join(work,"materialize.mjs"),lane,tmp],ui,app);
  const tags=draft?"podformaloffline podbrowserpreview":"podbrowserreadonly";
  const test=draft?"^TestPODFormalOfflineThroughExistingProductOwners$":"^TestPODReadinessFixtureServer$";
  exec("go",["test","-tags",tags,"-c","-o",exe,"./internal/app/listing"],repo,{...base,GOPROXY:"off",GOSUMDB:"off"});
  next=running(execPath,["node_modules/next/dist/bin/next","dev","--webpack","-H","127.0.0.1","-p",String(wp)],ui,{...app,POD_PREVIEW_UI:off?"disabled":"isolated"},nextLog);
  const api=draft?"/api/workbench/pod-offline-preview/receipt":"/api/workbench/pod-readiness-offline/check";
  await waitReady(next,async()=>(await fetch(web+api)).status===404);
  for(const scenario of cases){
   const log=join(tmp,scenario+".go.log");
   rmSync(stop,{force:true});rmSync(fault,{force:true});
   if(scenario==="before_claim")writeFileSync(fault,"fixture pre-claim failure");
   const mode={stale:"before_first",head:"during_confirmed_read",revoke:"during_confirmed_revoke",image:"during_confirmed_image"}[scenario]??"";
   const extra=draft?{POD_PREP_TEST_DSN:await container("issue398_owner","pod_prep_fixture"),POD_SELECTED_PNG:png,POD_FORMAL_HEAD_MODE:mode,POD_PREVIEW_LOST_ACK:scenario==="lost"?"true":"false"}:{POD_READINESS_SCENARIO:scenario};
   worker=running(exe,["-test.run="+test,"-test.count=1","-test.v"],repo,{...base,...extra,
    POD_PREVIEW_GO_ADDR:"127.0.0.1:"+gp,POD_PREVIEW_BROKER_KEY:broker,POD_PREVIEW_IDENTITY_FILE:identity,POD_PREVIEW_STOP_FILE:stop},log);
   try{
    await waitReady(worker,()=>existsSync(identity));
    browser=running(execPath,[join(work,lane,"smoke.mjs")],ui,{...base,
     PREVIEW_TEST_ORIGIN:web,PREVIEW_TEST_SCENARIO:scenario,PREVIEW_TEST_SESSION_KEY:session,PREVIEW_TEST_IDENTITY_FILE:identity},join(tmp,scenario+".browser.log"),true);
    await waitExit(browser,550);
    if(browser.exitCode!==0)throw Error("browser fixture failed: "+scenario);
    browser=undefined;
   }finally{
    writeFileSync(stop,"stop");await waitExit(worker,75);await delay(100);
    const output=readFileSync(log,"utf8");
    if(worker.exitCode!==0)throw Error("Go fixture failed");
    if(draft){
     const m=output.match(/offline effects: ticket=(\d+) upload=(\d+) create=(\d+) original-read=(\d+)/);
     const n=["before_claim","stale","off"].includes(scenario)?0:1;
     if(!m||[+m[1],+m[2],+m[3]].some(v=>v!==n))throw Error("unexpected draft effect count");
     console.log(JSON.stringify({scenario,tickets:+m[1],uploads:+m[2],drafts:+m[3],reads:+m[4],pgPoolReopened:output.includes("new backend connection verified")}));
    }else{
     const m=output.match(/readonly provider queries: installation=(\d+) definition=(\d+)/);
     if(!m||[+m[1],+m[2]].some((v,i)=>v!==rr[scenario][i]))throw Error("unexpected readiness query count");
     console.log(JSON.stringify({scenario,installationQueries:+m[1],definitionQueries:+m[2],providerMutations:0}));
    }
    stopDB();worker=undefined;
   }
  }
  if(draft&&!off){
   const dsn=await container("pod_formal_owner","pod_formal_fixture");
   exec(exe,["-test.run=^TestPODFormalOfflinePG$","-test.count=1","-test.v"],repo,{...base,POD_FORMAL_DSN:dsn,POD_FORMAL_MODE:"complete",POD_SELECTED_PNG:png});
   stopDB();
  }
 }
}catch(e){
 if(existsSync(nextLog))console.error(readFileSync(nextLog,"utf8").split(/\r?\n/).filter(l=>/Error:|Compilation error|GET \/workbench|GET \/api\/workbench|POST \/api\/workbench/.test(l)).join("\n"));
 throw e;
}finally{
 kill(browser);kill(worker);kill(next);
 if(dockerName)spawnSync("docker",["stop",dockerName],{env:base,stdio:"ignore",windowsHide:true});
 if(resolve(tmp).startsWith(join(realpathSync(tmpdir()),"shuomi-pod-e2e-"))){
  if(existsSync(linked)){
   if(!lstatSync(linked).isSymbolicLink())throw Error("refusing to remove an unexpected node_modules path");
   rmdirSync(linked);
  }
  if(existsSync(repo)){
   const result=spawnSync("git",["worktree","remove","--force",repo],{cwd:source,env:base,stdio:"inherit",windowsHide:true});
   if(result.status!==0)throw Error("scratch worktree cleanup failed");
  }
  rmSync(tmp,{recursive:true,force:true});
 }
}
