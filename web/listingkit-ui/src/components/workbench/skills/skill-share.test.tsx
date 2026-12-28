import {afterEach,beforeAll,beforeEach,expect,it,vi} from "vitest";
import {webcrypto} from "node:crypto";
import {act,cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import {SkillManager,SkillManagerTrigger} from "./skill-manager";
beforeAll(()=>{HTMLDialogElement.prototype.showModal=function(){this.setAttribute("open","")};HTMLDialogElement.prototype.close=function(){this.removeAttribute("open")}});
beforeEach(()=>{vi.stubGlobal("crypto",webcrypto)});
afterEach(()=>{cleanup();vi.clearAllMocks();vi.unstubAllGlobals();sessionStorage.clear()});
const id="11111111-1111-4111-8111-111111111111", sid="22222222-2222-4222-8222-222222222222", at="2026-10-09T00:00:00Z";
const v={skill:{id,owner:{kind:"USER",id:"user"},creator:"user",headVersion:2,revision:3,createdAt:at,updatedAt:at},version:2,state:"ENABLED",visibility:"PRIVATE",allowCopy:true,allowExport:false,createdAt:at,package:{name:"review-source",displayName:"原客户商品方法",description:"原方法说明",target:"product-title",digest:"b".repeat(64),files:[{path:"SKILL.md",text:"只能在授权期间读取的测试原文"}]}};
const share={id:sid,source:{kind:"skill-version-v1",ownerId:"user",ownerKind:"USER",version:2,id,digest:v.package.digest,policyVersion:"skill-method-v1"},submittedBy:"user",organizationId:"org-a",consent:true,state:"SUBMITTED",createdAt:at,updatedAt:at};
const info={available:true,canCreate:true,canInstallOfficial:false,reason:""};

const otherSid="44444444-4444-4444-8444-444444444444";
const other={...share,id:otherSid,source:{...share.source,id:"33333333-3333-4333-8333-333333333333",ownerId:"other-user",digest:"a".repeat(64)},submittedBy:"other-user"};
const otherVersion={...v,skill:{...v.skill,id:other.source.id,owner:{kind:"USER",id:other.submittedBy}},package:{...v.package,digest:other.source.digest,displayName:"另一份方法",files:[{path:"SKILL.md",text:"另一份正文"}]}};
const team=(open=true)=><SkillManager scope={{userId:"admin",organizationId:"org-a"}} canConfigure home="organization" presentation="page" open={open}/>;
const list=async()=>{
 const button=await screen.findByRole("button",{name:"待审批的个人提交"});
 await waitFor(()=>expect(button).toBeEnabled());
 fireEvent.click(button);
 return screen.findAllByRole("button",{name:"读取提交版本"});
};
const approve="批准并生成组织私有副本";
function noDecision(){
 expect(screen.queryByText("技能内容")).toBeNull();
 expect(screen.queryByText(v.package.files[0].text)).toBeNull();
 expect(screen.queryByRole("button",{name:approve})).toBeNull();
 expect(screen.queryByRole("button",{name:"拒绝申请"})).toBeNull();
}
function serve(read:(url:string)=>Promise<Response>|Response,unknown=false){
 const writes:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(init.method==="POST"){writes.push(url);if(unknown)return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});return Response.json({code:"SKILL_FORBIDDEN"},{status:403})}
  if(url.endsWith("/info"))return Response.json(info);
  if(url.endsWith("/admission"))return Response.json({policy:{allowPersonal:false,revision:"0"},canConfigure:true});
  if(url.includes("/shares"))return read(url);
  return Response.json({items:[],nextCursor:""});
 }));
 return writes;
}
const pending=()=>Response.json({items:[share,other]});
it("revokes a previous decision as soon as the next read starts, including a denied read",async()=>{
 let deny!:(r:Response)=>void;
 const writes=serve(url=>url.endsWith(sid)?Response.json(v):url.endsWith(otherSid)?new Promise(r=>{deny=r}):pending());
 render(team());
 const [a,b]=await list();
 fireEvent.click(a);
 await screen.findByRole("button",{name:approve});
 fireEvent.click(b);
 noDecision();
 deny(Response.json({code:"SKILL_FORBIDDEN"},{status:403}));
 await screen.findByRole("alert");
 noDecision();
 expect(writes).toEqual([]);
});
it.each(["withdrawn","failed"])("clears the original and decisions on %s list refresh",async(outcome)=>{
 let first=true;
 serve(url=>url.endsWith(sid)?Response.json(v):first?pending():outcome==="failed"?Response.json({code:"SKILL_FORBIDDEN"},{status:403}):Response.json({items:[{...share,state:"WITHDRAWN"}]}));
 render(team());
 fireEvent.click((await list())[0]);
 await screen.findByRole("button",{name:approve});
 first=false;
 fireEvent.click(screen.getByRole("button",{name:"待审批的个人提交"}));
 noDecision();
 if(outcome==="failed")await screen.findByRole("alert");
 else await waitFor(()=>expect(screen.queryByRole("status")).toBeNull());
 noDecision();
 expect(screen.queryAllByRole("button",{name:"读取提交版本"})).toHaveLength(0);
});
it.each([otherVersion,{...v,version:1},{...v,package:{...v.package,digest:"c".repeat(64)}},{...v,state:"REVOKED"}])("refuses an unrelated or revoked source %#",async(version)=>{
 serve(url=>url.endsWith(sid)?Response.json(version):pending());
 render(team());
 fireEvent.click((await list())[0]);
 await screen.findByRole("alert");
 noDecision();
});
it("ignores a late response after reopening and only sends the decision for the visible request",async()=>{
 let resolve!:(r:Response)=>void;
 const writes=serve(url=>url.endsWith(sid)?new Promise(r=>{resolve=r}):url.endsWith(otherSid)?Response.json(otherVersion):pending());
 const view=render(team());
 fireEvent.click((await list())[0]);
 view.rerender(team(false));
 await act(async()=>{view.rerender(team())});
 fireEvent.click((await list())[1]);
 await screen.findByRole("button",{name:approve});
 await act(async()=>resolve(Response.json(v)));
 const decision=screen.getByRole("button",{name:approve});
 const card=decision.closest("section")!;
 expect(within(card).getByText("另一份正文")).toBeInTheDocument();
 expect(card).toHaveTextContent(other.submittedBy);
 expect(card).toHaveTextContent(otherSid);
 fireEvent.click(decision);
 await screen.findByRole("alert");
 noDecision();
 expect(writes).toEqual(["/api/workbench/skills/organization/shares/"+otherSid+"/approve"]);
});
it("drops the reviewed contents when leaving the tab and requires a new read",async()=>{
 serve(url=>url.endsWith(sid)?Response.json(v):pending());
 render(team());
 fireEvent.click((await list())[0]);
 await screen.findByRole("button",{name:approve});
 fireEvent(window,new Event("pagehide"));
 noDecision();
});
it("does not offer approval when the current context cannot configure skills",async()=>{
 serve(pending);
 render(<SkillManager scope={{userId:"admin",organizationId:"org-a"}} home="organization" presentation="page" canConfigure={false}/>);
 await waitFor(()=>expect(screen.getByRole("button",{name:"刷新列表"})).toBeEnabled());
 expect(screen.getByRole("button",{name:"待审批的个人提交"})).toBeDisabled();
});
it("personal sharing preserves consent and the same key after dismissal, lost response and a denied retry",async()=>{
 const writes:{url:string;key:string|null;body:unknown}[]=[];
 const item={version:v,canUse:true,canCopy:true,canExport:false,canEdit:true,canPublish:true};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(url.endsWith("/info"))return Response.json(info);
  if(url.endsWith("/versions"))return Response.json({items:[v]});
  if(url.endsWith("/versions/2"))return Response.json(item);
  if(init.method==="POST"){writes.push({url,key:new Headers(init.headers).get("Idempotency-Key"),body:JSON.parse(String(init.body))});if(writes.length===2)return Response.json({code:"SKILL_FORBIDDEN"},{status:403});return Response.json({code:"OUTCOME_UNKNOWN"},{status:503})}
  return Response.json({items:[item],nextCursor:""})
 }));
 render(<SkillManager scope={{userId:"user",organizationId:"org-a"}} home="personal" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:/原客户商品方法/}));
 const dialog=await screen.findByRole("dialog");
 fireEvent.click(within(dialog).getByRole("checkbox"));
 fireEvent.click(within(dialog).getByRole("button",{name:"提交指定版本给当前企业"}));
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent(dialog,new Event("cancel",{cancelable:true}));
 expect(screen.queryByRole("dialog")).toBeNull();
 const retry=screen.getByRole("button",{name:"核实原操作"});
 for(const label of ["原客户商品方法","org-a","同意","独立副本","v2",id])expect(retry.parentElement).toHaveTextContent(label);
 expect(retry.parentElement).not.toHaveTextContent(v.package.files[0].text);
 expect(sessionStorage.length).toBe(0);
 fireEvent.click(retry);await waitFor(()=>expect(writes.length).toBe(2));
 expect(writes[1]).toEqual(writes[0]);
 expect(writes[1].body).toMatchObject({consent:true,skillId:id,version:2});
 await screen.findByText("当前身份无权操作该技能。");
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"重新读取技能权限"}));
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(writes).toEqual([writes[0],writes[0],writes[0]]));
});

it("can verify the original decision without retaining private contents",async()=>{
 const writes=serve(url=>url.endsWith(sid)?Response.json(v):pending(),true);
 render(team());
 fireEvent.click((await list())[0]);
 fireEvent.click(await screen.findByRole("button",{name:approve}));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 noDecision();
 for(const label of [sid,"user","org-a","批准","v2"])expect(retry.parentElement).toHaveTextContent(label);
 fireEvent.click(retry);
 await waitFor(()=>expect(writes).toHaveLength(2));
 expect(writes[1]).toBe(writes[0]);
});

it.each(["receipt","no-receipt","permission-invalid","first-invalid","wrong-owner","destination-denied"] as const)("rechecks a revoked personal source's original sharing request without granting new copy rights: %s",async outcome=>{
 const writes:{path:string;key:string|null;body:unknown;user:string|null;organization:string|null}[]=[];
 const reads:string[]=[];
 const owner={userId:"user",organizationId:"org-a"};
 let committed:typeof writes[number]|undefined,revoked=false;
 const projection=()=>({version:{...v,allowExport:true,state:revoked?"REVOKED":"ENABLED"},canUse:!revoked,canCopy:!revoked,canExport:true,canEdit:true,canPublish:true});
 vi.stubGlobal("fetch",vi.fn(async(path:string,init:RequestInit)=>{
  const headers=new Headers(init.headers);
  if(init.method==="POST"){
   const command={path,key:headers.get("Idempotency-Key"),body:JSON.parse(String(init.body)),user:headers.get("X-Expected-User-ID"),organization:headers.get("X-Expected-Organization-ID")};
   writes.push(command);
   if(writes.length===1){
    if(outcome==="first-invalid")return Response.json({code:"SKILL_INVALID"},{status:400});
    if(outcome==="receipt"||outcome==="permission-invalid")committed=command;
    return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
   }
   if(outcome==="permission-invalid"&&writes.length===2)return Response.json({code:"SKILL_INVALID"},{status:400});
   if(committed&&JSON.stringify(command)===JSON.stringify(committed))return Response.json(share);
   return Response.json({code:"SKILL_FORBIDDEN"},{status:403});
  }
  if(path.endsWith("/info")){
   reads.push(path);
   if(revoked&&outcome==="destination-denied"&&path.endsWith("/organization/info"))return Response.json({code:"ORGANIZATION_ACCESS_REVOKED"},{status:403});
   return Response.json(info);
  }
  if(path.endsWith("/versions/2")){
   reads.push(path);
   const item=projection();
   if(revoked&&outcome==="wrong-owner")return Response.json({...item,version:{...item.version,skill:{...item.version.skill,owner:{kind:"USER",id:"other"}}}});
   return Response.json(item);
  }
  if(path.endsWith("/versions"))return Response.json({items:[projection().version]});
  return Response.json({items:[projection()],nextCursor:""});
 }));
 render(<SkillManagerTrigger scope={owner} space="personal"/>);
 fireEvent.click(screen.getByRole("button",{name:"我的技能"}));
 fireEvent.click(await screen.findByRole("button",{name:/原客户商品方法/}));
 const sourceDialog=await screen.findByRole("dialog",{name:"原客户商品方法"});
 fireEvent.click(within(sourceDialog).getByRole("checkbox"));
 fireEvent.click(within(sourceDialog).getByRole("button",{name:"提交指定版本给当前企业"}));
 if(outcome==="first-invalid"){
  await screen.findByRole("alert");
  expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
  expect(within(sourceDialog).getByRole("button",{name:"提交指定版本给当前企业"})).toBeEnabled();
  expect(writes).toHaveLength(1);
  return;
 }
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent(sourceDialog,new Event("cancel",{cancelable:true}));
 fireEvent.click(screen.getByRole("button",{name:"关闭"}));
 revoked=true;
 fireEvent.click(screen.getByRole("button",{name:"我的技能"}));
 if(outcome==="wrong-owner"||outcome==="destination-denied"){
  const refresh=await screen.findByRole("button",{name:"重新读取技能权限"});
  expect(refresh.parentElement).not.toHaveTextContent("原客户商品方法");
  expect(document.body.textContent).not.toContain(v.package.files[0].text);
  expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
  expect(writes).toHaveLength(1);
  return;
 }
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 expect(retry.parentElement).toHaveTextContent("原客户商品方法");
 expect(retry.parentElement).not.toHaveTextContent(v.package.files[0].text);
 expect(screen.getByRole("button",{name:"新建技能"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"提交指定版本给当前企业"})).toBeNull();
 expect(reads.filter(path=>path.endsWith("/personal/"+id+"/versions/2"))).toHaveLength(2);
 expect(reads.filter(path=>path.endsWith("/organization/info"))).toHaveLength(1);
 fireEvent.click(retry);
 await waitFor(()=>expect(writes).toHaveLength(2));
 expect(writes[1]).toEqual(writes[0]);
 expect(writes[0]).toMatchObject({path:"/api/workbench/skills/organization/shares",key:expect.any(String),user:owner.userId,organization:owner.organizationId,body:{skillId:id,version:2,digest:v.package.digest,consent:true}});
 if(outcome==="receipt"){
  await screen.findByText(/操作已保存/);
  fireEvent.click(await screen.findByRole("button",{name:/原客户商品方法/}));
  await screen.findByRole("dialog",{name:"原客户商品方法"});
  expect(screen.queryByRole("button",{name:"提交指定版本给当前企业"})).toBeNull();
  expect(writes).toHaveLength(2);
 }else{
  await screen.findByRole("alert");
  expect(screen.queryByText(/操作已保存/)).toBeNull();
  expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
  expect(screen.getByRole("button",{name:"重新读取技能权限"})).toBeEnabled();
  if(outcome==="permission-invalid"){
   fireEvent.click(screen.getByRole("button",{name:"重新读取技能权限"}));
   fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
   await screen.findByText(/操作已保存/);
   expect(writes).toEqual(Array(3).fill(writes[0]));
  }
 }
});
