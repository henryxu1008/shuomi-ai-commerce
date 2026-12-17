import { createServer } from 'node:http';
import { randomUUID, randomBytes, generateKeyPairSync, createHash, sign, verify } from 'node:crypto';
import { spawn } from 'node:child_process';
import { readFile, unlink,writeFile } from 'node:fs/promises';
import { setTimeout as sleep } from 'node:timers/promises';
import { resolve } from 'node:path';
import {fileURLToPath} from 'node:url';
import { chromium } from '@playwright/test';
let stage='init',go,next,browser,server,sockets=new Set();
const ui=fileURLToPath(new URL('../',import.meta.url)); const loc=process.env.SHUOMI_TITLE_QA_RUN; if(process.platform!=='win32'||!loc||!process.env.SHUOMI_TITLE_QA_TEST_BINARY||!process.env.ISSUE398_TEST_DSN)throw new Error('Use the isolated PowerShell runner');
const clean=Object.fromEntries(Object.entries(process.env).filter(([k])=>/^(PATH|SYSTEMROOT|WINDIR|TEMP|TMP|USERPROFILE|APPDATA|LOCALAPPDATA|COMSPEC|PATHEXT|PROGRAMFILES.*|NUMBER_OF_PROCESSORS)$/i.test(k)));
const bind=server=>new Promise((res,rej)=>{server.once('error',rej);server.listen(0,'127.0.0.1',()=>res(server.address().port))});
const uuid=randomUUID, actor=uuid(), otherActor=uuid(), org=uuid(), member=uuid(), store=uuid(), client=uuid(), secret=randomBytes(32).toString('hex');
const {publicKey,privateKey}=generateKeyPairSync('rsa',{modulusLength:2048});
const b64=x=>Buffer.from(JSON.stringify(x)).toString('base64url');
const claim='urn:zitadel:iam:user:resourceowner:id', codes=new Map(), issued=new Set(), kid=uuid();
const grantInfo={token:0,inspect:0,valid:0};
let issuer,web,redirect,issuedToken,stop,ready,issuedActor=actor;
const json=(r,x,status=200)=>{r.writeHead(status,{'content-type':'application/json','cache-control':'no-store'});r.end(JSON.stringify(x))};
const jwt=(now,kind,subject,nonce)=>{const payload={iss:issuer,sub:subject,aud:client,iat:now,exp:now+180,jti:uuid(),[claim]:org,preferred_username:'isolated-qa',name:'Isolated QA',...(nonce?{nonce}:{})};const body=b64({alg:'RS256',kid,typ:kind})+'.'+b64(payload);return body+'.'+sign('RSA-SHA256',Buffer.from(body),privateKey).toString('base64url')};
const body=async req=>{let x='';for await(const d of req){x+=d;if(x.length>16384)throw 1}return new URLSearchParams(x)};
const basic=req=>req.headers.authorization==='Basic '+Buffer.from(client+':'+secret).toString('base64');
function tokenClaims(t){try{const [h,p,s,...extra]=t.split('.');if(extra.length||!verify('RSA-SHA256',Buffer.from(h+'.'+p),publicKey,Buffer.from(s,'base64url')))return null;const hdr=JSON.parse(Buffer.from(h,'base64url'));const c=JSON.parse(Buffer.from(p,'base64url'));if(hdr.typ!=='at+jwt'||hdr.kid!==kid||c.iss!==issuer||c.aud!==client||![actor,otherActor].includes(c.sub)||c[claim]!==org||c.exp<=Date.now()/1000||!issued.has(c.jti))return null;return c}catch{return null}}
try{
 const reserve=createServer();const wp=await bind(reserve);await new Promise(res=>reserve.close(res));
 web='http://localhost:'+wp;redirect=web+'/api/auth/callback/zitadel';
 server=createServer(async(req,res)=>{try{
  const u=new URL(req.url,issuer);
  if(u.pathname==='/.well-known/openid-configuration')return json(res,{issuer,authorization_endpoint:issuer+'/authorize',token_endpoint:issuer+'/token',jwks_uri:issuer+'/jwks',userinfo_endpoint:issuer+'/userinfo',introspection_endpoint:issuer+'/introspect',response_types_supported:['code'],subject_types_supported:['public'],id_token_signing_alg_values_supported:['RS256'],token_endpoint_auth_methods_supported:['client_secret_basic','client_secret_post'],code_challenge_methods_supported:['S256']});
  if(u.pathname==='/jwks')return json(res,{keys:[{...publicKey.export({format:'jwk'}),kid,alg:'RS256',use:'sig'}]});
  if(req.method==='GET'&&u.pathname==='/authorize'){
   const q=u.searchParams;if(q.get('client_id')!==client||q.get('redirect_uri')!==redirect||q.get('response_type')!=='code'||q.get('code_challenge_method')!=='S256'||!/^[A-Za-z0-9_-]{43}$/.test(q.get('code_challenge')))return json(res,{},400);
   const code=uuid();codes.set(code,{challenge:q.get('code_challenge'),nonce:q.get('nonce'),subject:issuedActor,ttl:Date.now()+30000});const callback=new URL(redirect);callback.searchParams.set('code',code);if(q.has('state'))callback.searchParams.set('state',q.get('state'));res.writeHead(302,{location:callback.href});return res.end();
  }
  if(req.method==='POST'&&u.pathname==='/token'){
   const q=await body(req),code=codes.get(q.get('code'));codes.delete(q.get('code'));
   if(!(basic(req)||(q.get('client_id')===client&&q.get('client_secret')===secret))||!code||code.ttl<Date.now()||q.get('grant_type')!=='authorization_code'||q.get('redirect_uri')!==redirect||createHash('sha256').update(q.get('code_verifier')??'').digest('base64url')!==code.challenge)return json(res,{error:'invalid_grant'},400);
   const now=Math.floor(Date.now()/1000),access=jwt(now,'at+jwt',code.subject);issued.add(JSON.parse(Buffer.from(access.split('.')[1],'base64url')).jti);grantInfo.token++; if(code.subject===actor)issuedToken=access;
   return json(res,{token_type:'Bearer',expires_in:180,access_token:access,id_token:jwt(now,'JWT',code.subject,code.nonce)});
  }
  if(req.method==='POST'&&u.pathname==='/introspect'){
   if(!basic(req))return json(res,{},401);
   grantInfo.inspect++;const c=tokenClaims((await body(req)).get('token'));if(c)grantInfo.valid++;return json(res,c?{...c,active:true}:{active:false});
  }
  if(['/userinfo','/oidc/v1/userinfo'].includes(u.pathname)){
   const c=tokenClaims(req.headers.authorization?.slice(7));return c?json(res,c):json(res,{},401);
  }return json(res,{},404);
 }catch{return json(res,{},400)}});
 server.on('connection',s=>{sockets.add(s);s.once('close',()=>sockets.delete(s))});
 issuer='http://127.0.0.1:'+await bind(server);
 stage='go-probe'; ready=resolve(loc,'title-bridge-budget-ready.txt');stop=resolve(loc,'title-bridge-budget-stop.txt');await unlink(stop).catch(e=>{if(e.code!=='ENOENT')throw e});
 await unlink(ready).catch(e=>{if(e.code!=='ENOENT')throw e});
 go=spawn(process.env.SHUOMI_TITLE_QA_TEST_BINARY,['-test.run=^TestShopTitleReceiptsBrowser$','-test.v','-test.timeout=5m'],{env:{...clean,ISSUE398_TEST_DSN:process.env.ISSUE398_TEST_DSN,SHUOMI_TITLE_QA_ISSUER:issuer,SHUOMI_TITLE_QA_ID:client,SHUOMI_TITLE_QA_SECRET:secret,SHUOMI_TITLE_QA_READY:ready,SHUOMI_TITLE_QA_STOP:stop,SHUOMI_TITLE_QA_ACTOR:actor,SHUOMI_TITLE_QA_ORG:org,SHUOMI_TITLE_QA_MEMBER:member,SHUOMI_TITLE_QA_STORE:store},stdio:'ignore',windowsHide:true});
 let addr;for(let i=0;i<350&&!addr;i++){if(go.exitCode!==null)break;addr=await readFile(ready,'utf8').catch(()=>null);if(!addr)await sleep(200)}if(!addr||!addr.startsWith('127.0.0.1:'))throw 1;
 stage='next';

 next=spawn(process.execPath,[resolve(ui,'node_modules/next/dist/bin/next'),'dev','-H','127.0.0.1','-p',String(wp)],{cwd:ui,env:{...clean,NEXT_TELEMETRY_DISABLED:'1',AUTH_SECRET:randomBytes(32).toString('hex'),AUTH_URL:web,LISTINGKIT_PUBLIC_BASE_URL:web,ZITADEL_ISSUER_URL:issuer,ZITADEL_CLIENT_ID:client,ZITADEL_CLIENT_SECRET:secret,ZITADEL_REDIRECT_URI:redirect,LISTINGKIT_SERVICE_API_BASE:'http://'+addr+'/api/v1'},stdio:'ignore',windowsHide:true});
 let live=false;for(let i=0;i<45&&!live;i++){live=await fetch(web+'/api/auth/providers',{signal:AbortSignal.timeout(2500)}).then(r=>r.ok).catch(()=>false);if(!live)await sleep(1000)}if(!live)throw 1;
 stage='browser-login';
 browser=await chromium.launch({executablePath:'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',headless:true,args:['--disable-background-networking','--disable-component-update','--no-proxy-server']});
 const c=await browser.newContext({serviceWorkers:'block'});await c.route('**/*',r=>[web,issuer].includes(new URL(r.request().url()).origin)?r.continue():r.abort());
 const p=await c.newPage();let seen=new Set();p.on('request',r=>seen.add(new URL(r.url()).pathname));
 const target='/workbench/account/profile';await p.goto(web+'/login?returnTo='+encodeURIComponent(target),{timeout:90000});
 await p.waitForURL(u=>u.origin===web&&u.pathname===target,{timeout:40000});
 if(!['/login','/api/zitadel-auth/login','/api/auth/callback/zitadel'].every(x=>seen.has(x))||grantInfo.token!==1)throw 1;
 console.log('PASS actual browser login, issuer enforced one-shot code+S256, signed callback');
 stage='actual-session';const session=await (await c.request.get(web+'/api/auth/session')).json();
 if(session.identity?.userId!==actor||session.identity?.tenantId!==org||session.error)throw 1;
 console.log('PASS public session identity = signed synthetic issuer principal');
 stage='BFF-to-Go';const before=grantInfo.valid;
 const profile=await c.request.get(web+'/api/account/profile',{headers:{'X-Expected-User-ID':actor,'X-Expected-Organization-ID':org}});
 const pg=await fetch('http://'+addr+'/api/v1/account/profile');console.log('actual account profile BFF='+profile.status()+' Go no Bearer='+pg.status+' issuer re-verifications='+(grantInfo.valid-before));
 if(pg.status!==401||grantInfo.valid<=before||profile.status()!==200)throw 1; const profileBody=await profile.json(); if(profileBody.userId!==actor||profileBody.homeOrganizationId!==org)throw 1;
 console.log('PASS actual Auth.js server session reaches production Go verifier and issuer revalidates identical principal');
 stage="real-context-selection";
 const orgSelection=await c.request.put(web+"/api/workbench/context/effective-organization",{headers:{Origin:web,Accept:"application/json"},data:{organizationId:org}});
 const organization=await orgSelection.json();
 console.log("real org context selection="+orgSelection.status()+" / "+(organization.code??"OK"));
 if(orgSelection.status()!==200||organization.effectiveOrganizationId!==org||organization.effectiveMemberId!==member)throw 1;
 stage="real-PG-anchor-seed";const bff=web+"/api/workbench/chat/conversations", seedHeaders={"X-Expected-User-ID":actor,"X-Expected-Organization-ID":org,"X-Expected-Member-ID":member};
 async function read(url){return c.request.get(url,{headers:seedHeaders})}
 const opts=await read(bff+"/scopes?kind=general"), opt=await opts.json();console.log("real BFF GET general options="+opts.status()+" / "+(opt.code??"OK"));
 if(opts.status()!==200||opt.options?.length!==1)throw 1;
 async function createAnchor(){
  const r=await c.request.post(bff,{headers:{...seedHeaders,Origin:web,"Idempotency-Key":uuid()},data:{scopeSelection:{kind:"general"},scopeConfirmation:opt.options[0].confirmation,favorite:false}});
  const a=await r.json();console.log("real BFF create general anchor="+r.status()+" / "+(a.code??"OK"));
  if(r.status()!==200||a.conversation?.Scope?.ActorID!==actor||a.conversation?.Scope?.OrganizationID!==org)throw 1;
  return a.conversation.ID;
 }
 const original=await createAnchor(), anchor=await createAnchor(); if(original===anchor)throw 1;
 stage="real-store-choice";const stores=await read(bff+"/scopes?kind=store&storeId="+store), optStore=await stores.json();console.log("real BFF authorized shop scope="+stores.status()+" / "+(optStore.code??"OK"));
 if(stores.status()!==200||optStore.options?.length!==1)throw 1;
 const q=new URLSearchParams({storeId:store,scopeConfirmation:optStore.options[0].confirmation,connectionVersion:"1"});
 stage="real-title-read";
 const route=bff+"/"+anchor+"/title-receipts";const result=await read(route+"?"+q), list=await result.json();
 console.log("real existing BFF Gin PG receipt list="+result.status()+" / "+(list.code??"OK"));
 if(result.status()!==200||list.receipts?.length!==0)throw 1;
 stage="real-title-negative";
 const other=new URLSearchParams(q);other.set("storeId",uuid());const foreign=await read(route+"?"+other);
 const staleMember=await c.request.get(route+"?"+q,{headers:{...seedHeaders,"X-Expected-Member-ID":uuid()}});
 console.log("actual BFF wrong store="+foreign.status()+", wrong member="+staleMember.status());
 if(foreign.status()!==404||staleMember.status()!==404)throw 1;
 stage="original-source-seed";
 const cc=web+"/api/workbench/collections";
 const collect=await c.request.post(cc+"/commands",{headers:{...seedHeaders,Origin:web,"Idempotency-Key":uuid()},data:{action:"create_product",product:{title:"Isolated QA synthetic saved product",description:"600 mL stainless steel tumbler",images:[]}}});
 const item=await collect.json();console.log("real PG collection seed="+collect.status()+" / "+(item.code??"OK"));
 if(collect.status()!==200||!item.itemId)throw 1;
 const sourceResponse=await read(cc+"/items/"+item.itemId+"/content-agent/source"), source=await sourceResponse.json();
 console.log("actual authorized original product binding="+sourceResponse.status()+" / "+(source.code??"OK"));
 if(sourceResponse.status()!==200||source.itemId!==item.itemId||!source.catalogVersion||!source.publicationId)throw 1;
 stage="real-prepare-title-plan";
 const prepared=await c.request.post(bff+"/"+original+"/messages",{headers:{...seedHeaders,Origin:web,"Idempotency-Key":uuid()},data:{
 content:"Prepare the selected saved product content for review.", prepareProductContent:true,
 taskSelection:{subject:{kind:"own_product",id:item.itemId,catalogVersion:source.catalogVersion,publicationId:source.publicationId},capability:"product.content.localize",parameters:{title:true,targetLanguage:"en-US"}},
 storeChoice:{kind:"store",storeId:store,scopeConfirmation:optStore.options[0].confirmation,connectionVersion:1}
 }});
 const plan=await prepared.json();
 console.log("actual prepare proposal="+prepared.status()+" / "+(plan.code??"OK")+" authorized="+(plan.proposal?.executionAuthorized??false)+" reason="+(plan.proposal?.modeUnavailableReason??"none"));
 if(prepared.status()!==200||!plan.proposal?.executionAuthorized||!plan.proposalId)throw 1;
 stage="real-confirm-title";
 const confirmed=await c.request.post(bff+"/"+original+"/proposals/"+plan.proposalId+"/confirm",{headers:{...seedHeaders,Origin:web,"Idempotency-Key":uuid()}});
 const conf=await confirmed.json(), task=conf.task?.id??conf.task?.ID;
 console.log("actual confirmed="+confirmed.status()+" / "+(conf.code??"OK")+" projection reason="+(conf.task?.reason??"none"));
 if(confirmed.status()!==200||!task)throw 1;
 stage="cross-conversation-read";
 const cross=await read(route+"/"+task+"?"+q), crossBody=await cross.json();
 console.log("real same task different anchor="+cross.status()+" / "+(crossBody.code??"OK")+" original-match="+(crossBody.receipt?.taskId===task));
 if(cross.status()!==200||crossBody.receipt?.taskId!==task)throw 1;
 console.log("original status="+crossBody.receipt.status); if(crossBody.receipt.status!=="unknown")throw 1; const diagnostic=await read(web+"/api/workbench/tasks/"+task); const diag=await diagnostic.json(); console.log("ordinary task projection HTTP="+diagnostic.status()+" reason="+(diag.task?.reason??diag.reason??diag.code??"none"));
 stage="refresh-GET-only";
 await p.reload();
 const refreshed=await p.evaluate(async({path,headers})=>{const r=await fetch(path,{headers,cache:"no-store"});return {status:r.status,body:await r.json()}},{path:route+"/"+task+"?"+q,headers:seedHeaders});
 if(refreshed.status!==200||refreshed.body.receipt?.taskId!==task||refreshed.body.receipt?.status!==crossBody.receipt.status)throw 1;
 const absent=await c.request.get(route+"/"+task+"?"+q,{headers:{...seedHeaders,"X-Expected-User-ID":uuid()}});
 console.log("refresh same exact task status=GET 200; wrong actor expected identity="+absent.status());
 if(absent.status()!==409)throw 1;
 stage="second-signed-actor"; issuedActor=otherActor;
 const alternate=await browser.newContext({serviceWorkers:"block"});
 await alternate.route("**/*",r=>[web,issuer].includes(new URL(r.request().url()).origin)?r.continue():r.abort());
 const otherPage=await alternate.newPage();
 await otherPage.goto(web+"/login?returnTo="+encodeURIComponent(target),{timeout:45000});
 await otherPage.waitForURL(u=>u.origin===web&&u.pathname===target,{timeout:45000});
 const otherSession=await (await alternate.request.get(web+"/api/auth/session")).json();
 if(otherSession.identity?.userId!==otherActor||otherSession.error)throw 1;
 const otherOrg=await alternate.request.put(web+"/api/workbench/context/effective-organization",{headers:{Origin:web},data:{organizationId:org}});
 if(![403,404,409].includes(otherOrg.status()))throw 1;
 const otherReceipt=await alternate.request.get(route+"/"+task+"?"+q,{headers:{...seedHeaders,"X-Expected-User-ID":otherActor}});
 if(![401,403,404,409].includes(otherReceipt.status()))throw 1;
 console.log("other signed actor selection="+otherOrg.status()+" receipt="+otherReceipt.status());
 await alternate.close();
 stage="revoked-original";
issued.delete(JSON.parse(Buffer.from(issuedToken.split(".")[1],"base64url")).jti);
 const revoked=await read(route+"/"+task+"?"+q);
 console.log("issuer revocation blocks original receipt="+revoked.status());
 if(revoked.status()!==401&&revoked.status()!==403&&revoked.status()!==404)throw 1;
}catch{console.log('HOLD '+stage+' token exchanged='+grantInfo.token+' issuer verified='+grantInfo.valid);process.exitCode=1}
finally{
 await browser?.close();
 next?.kill();
 if (stop && go) {
  await writeFile(stop,"stop");
  for (let n=0;n<40 && go.exitCode===null;n++) await sleep(250);
  if (go.exitCode!==0) process.exitCode=1;
  const evidence=await readFile(ready+".read-check","utf8").catch(()=> "");
  if (!/controlled synthetic confirm model attempts=1; post-confirm receipt GETs=[3-9][0-9]*; unchanged PG\/ledger\/transport=true/.test(evidence)) process.exitCode=1;
  if (evidence) console.log(evidence.trim());
  go.kill();
 }
 for(const s of sockets)s.destroy();
 server?.close();
}