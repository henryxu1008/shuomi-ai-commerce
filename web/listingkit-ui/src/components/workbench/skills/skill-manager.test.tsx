import {installCreationLocks} from "../resources/creation-lock.fixture";
import {afterEach,beforeAll,beforeEach,expect,it,vi} from "vitest";
import {webcrypto} from "node:crypto";
import {act,cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import {SkillManagerTrigger,SkillManager} from "./skill-manager";
import {skillRequest,SkillError} from "@/lib/api/skill";
import {parseSkillLaunch} from "@/lib/contracts/skill-launch";
vi.mock("@/lib/api/skill",async original=>({...await original<typeof import("@/lib/api/skill")>(),skillRequest:vi.fn(),skillError:()=>"技能服务不可用"}));
beforeAll(()=>{HTMLDialogElement.prototype.showModal=function(){this.setAttribute("open","")};HTMLDialogElement.prototype.close=function(){this.removeAttribute("open")}});
beforeEach(()=>{installCreationLocks();vi.stubGlobal("crypto",webcrypto)});
afterEach(()=>{cleanup();vi.clearAllMocks();vi.unstubAllGlobals();sessionStorage.clear();localStorage.clear();Reflect.deleteProperty(navigator,"locks")});
const originalId="11111111-1111-4111-8111-111111111111";
function lostSkillWrites(state="ENABLED",access?:{allowed:boolean;deniedOn?:number;sourceReads?:string[];editAllowed?:boolean}){
 const version={skill:{id:originalId,owner:access?{kind:"ORGANIZATION",id:"team-a"}:{kind:"USER",id:"member"},creator:access?"other-author":"member",headVersion:9,revision:12},version:7,state,
  package:{name:"original",displayName:"甲技能",description:"原说明",target:"product-title",digest:"a".repeat(64),files:[{path:"SKILL.md",text:"原正文"}]}};
 const item={version,canUse:true,canCopy:true,canExport:true,canEdit:true,canPublish:true};
 const writes:{path:string;key:string|null;revision:string|null;body:unknown}[]=[];
 vi.mocked(skillRequest).mockImplementation(async(_scope,path,_schema,init)=>{
  if(init?.method==="POST"||init?.method==="PUT"){
   const headers=new Headers(init.headers);
   writes.push({path,key:headers.get("Idempotency-Key"),revision:headers.get("If-Match"),body:JSON.parse(String(init.body))});
   if(writes.length===access?.deniedOn)throw new SkillError("SKILL_FORBIDDEN");
   throw new SkillError("OUTCOME_UNKNOWN",true);
  }
  if(access&&path.includes("/versions/")){access.sourceReads?.push(path);if(!access.allowed)throw new SkillError("SKILL_FORBIDDEN")}
  const projection={...item,canEdit:access?.editAllowed??true,canPublish:access?.editAllowed??true};
  return path.endsWith("/info")?{available:true,canCreate:true,reason:""}:
   path.endsWith("/admission")?{policy:{allowPersonal:false,revision:"17"},canConfigure:access?.allowed??true}:
   path.endsWith("/versions")?{items:[version]}:path.includes("/versions/")?projection:{items:access?.allowed===false?[]:[projection],nextCursor:""};
 });
 return writes;
}
const actor={userId:"member",organizationId:"team-a"};
const skillButton=(name:string|RegExp)=>screen.getByRole("button",{name});
async function expectOriginalRetry(writes:ReturnType<typeof lostSkillWrites>){
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(writes).toHaveLength(2));
 expect(writes[1]).toEqual(writes[0]);
 expect(writes[0].key).toBeTruthy();
}

it.each([
 ["ENABLED","撤销该版本","revoke","撤销"],["ENABLED","停用该版本","disable","停用"],
 ["DISABLED","启用该版本","enable","启用"],["DRAFT","发布该版本","publish","发布"],
])("identifies %s %s after closing the original detail and only resends that version",async(state,label,action,verb)=>{
 const writes=lostSkillWrites(state);
 render(<SkillManager scope={actor} home="personal" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:/甲技能/}));
 fireEvent.click(await screen.findByRole("button",{name:label}));
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent.click(within(screen.getByRole("dialog")).getByRole("button",{name:"关闭"}));
 const retry=skillButton("核实原操作");
 expect(retry.parentElement).toHaveTextContent(verb);
 expect(retry.parentElement).toHaveTextContent("甲技能");
 expect(retry.parentElement).toHaveTextContent("v7");
 expect(retry.parentElement).toHaveTextContent(originalId);
 expect(writes[0]).toMatchObject({path:"personal/"+originalId+"/versions/7/"+action,revision:'"12"',body:{}});
 await expectOriginalRetry(writes);
});

it("shows the original enterprise policy change and revision while recovering",async()=>{
 const writes=lostSkillWrites();
 render(<SkillManager scope={actor} home="organization" canConfigure presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:"允许个人技能"}));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 expect(retry.parentElement).toHaveTextContent("允许个人技能");
 expect(retry.parentElement).toHaveTextContent("team-a");
 expect(retry.parentElement).toHaveTextContent("17");
 await expectOriginalRetry(writes);
 expect(writes[0]).toMatchObject({path:"organization/admission",revision:'"17"',body:{allowPersonal:true}});
});

it.each(["admission","publish"] as const)("preserves the original %s after a denied recheck and waits for exact access to return",async kind=>{
 const access={allowed:true,deniedOn:2,sourceReads:[] as string[]},writes=lostSkillWrites("DRAFT",access);
 render(<SkillManager scope={actor} home="organization" canConfigure presentation="page"/>);
 if(kind==="publish")fireEvent.click(await screen.findByRole("button",{name:/甲技能/}));
 fireEvent.click(await screen.findByRole("button",{name:kind==="publish"?"发布该版本":"允许个人技能"}));
 const verify=await screen.findByRole("button",{name:"核实原操作"});
 access.allowed=false;
 fireEvent.click(verify);
 await screen.findByRole("button",{name:"重新读取技能权限"});
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 fireEvent.click(skillButton("重新读取技能权限"));
 await screen.findByRole("button",{name:"重新读取技能权限"});
 expect(writes).toHaveLength(2);
 expect(document.body.textContent).not.toContain("甲技能");
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 access.allowed=true;
 fireEvent.click(skillButton("重新读取技能权限"));
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(writes).toHaveLength(3));
 expect(writes[0].key).toBeTruthy();
 expect(writes[0].revision).toBe(kind==="publish"?'"12"':'"17"');
 expect(writes).toEqual(Array(3).fill(writes[0]));
});

it("does not show a pending private team version on reopen just because this user can still create skills",async()=>{
 const access={allowed:true,sourceReads:[] as string[]},writes=lostSkillWrites("DRAFT",access);
 render(<SkillManagerTrigger scope={actor} space="organization" canConfigure/>);
 fireEvent.click(skillButton("团队技能"));
 fireEvent.click(await screen.findByRole("button",{name:/甲技能/}));
 fireEvent.click(await screen.findByRole("button",{name:"保存为新版本"}));
 fireEvent.change(screen.getByLabelText("文件内容"),{target:{value:"PRIVATE_TEAM_NEW_VERSION"}});
 fireEvent.click(skillButton("保存技能版本"));
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent.click(skillButton("关闭"));
 access.allowed=false;
 fireEvent.click(skillButton("团队技能"));
 await screen.findByRole("button",{name:"重新读取技能权限"});
 expect(access.sourceReads).toEqual(Array(2).fill("organization/"+originalId+"/versions/7"));
 expect(document.body.textContent).not.toMatch(/PRIVATE_TEAM_NEW_VERSION|甲技能|原正文/);
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(writes).toHaveLength(1);
 access.allowed=true;
 fireEvent.click(skillButton("重新读取技能权限"));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 expect(retry.parentElement).toHaveTextContent("PRIVATE_TEAM_NEW_VERSION");
 await expectOriginalRetry(writes);
});

it.each(["save","lifecycle"] as const)("rechecks a readable team source after losing write rights, without showing unsaved version text: %s",async action=>{
 const access={allowed:true,editAllowed:true},writes=lostSkillWrites("ENABLED",access);
 render(<SkillManagerTrigger scope={actor} space="organization" canConfigure/>);
 fireEvent.click(skillButton("团队技能"));
 fireEvent.click(await screen.findByRole("button",{name:/甲技能/}));
 if(action==="save"){
  fireEvent.click(await screen.findByRole("button",{name:"保存为新版本"}));
  fireEvent.change(screen.getByLabelText("文件内容"),{target:{value:"UNSAVED_TEAM_VERSION"}});
  fireEvent.click(skillButton("保存技能版本"));
 }else fireEvent.click(await screen.findByRole("button",{name:"停用该版本"}));
 await screen.findByRole("button",{name:"核实原操作"});
 if(action==="lifecycle")fireEvent.click(within(screen.getByRole("dialog",{name:"甲技能"})).getByRole("button",{name:"关闭"}));
 fireEvent.click(skillButton("关闭"));
 access.editAllowed=false;
 fireEvent.click(skillButton("团队技能"));
 const verify=await screen.findByRole("button",{name:"核实原操作"});
 expect(verify.parentElement).toHaveTextContent("甲技能");
 expect(document.body.textContent).not.toContain("UNSAVED_TEAM_VERSION");
 expect(screen.queryByText("查看原提交内容和权限")).toBeNull();
 await expectOriginalRetry(writes);
});

it("does not retain an initially denied admission write as an unknown result",async()=>{
 const access={allowed:true,deniedOn:1},writes=lostSkillWrites("DRAFT",access);
 render(<SkillManager scope={actor} home="organization" canConfigure presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:"允许个人技能"}));
 await screen.findByRole("alert");
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(skillButton("允许个人技能")).toBeEnabled();
 expect(writes).toHaveLength(1);
});

it.each([false,true])("does not save A while importing B or change its frozen retry, reference=%s",async reference=>{
 const writes=lostSkillWrites();
 const held=Promise.withResolvers<string>();
 render(<SkillManager scope={actor} home="personal" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建技能"}));
 fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"ORIGINAL_A"}});
 const input=screen.getByLabelText(reference?"添加参考文本或模板":"导入 SKILL.md / 文本包");
 const submit=skillButton("保存技能版本");
 fireEvent.change(input,{target:{files:[{name:reference?"sample.md":"SKILL.md",size:8,text:()=>held.promise}]}});
 fireEvent.submit(submit.closest("form")!);
 await act(async()=>held.resolve("OTHER_B"));
 await waitFor(()=>expect(submit).toBeEnabled());
 expect(writes).toHaveLength(0);
 expect(screen.getByDisplayValue("OTHER_B")).toBeVisible();
 fireEvent.click(submit);
 await screen.findByRole("button",{name:"核实原操作"});
 expect(input).toBeDisabled();
 expect(screen.getByDisplayValue("OTHER_B")).toBeDisabled();
 expect(JSON.stringify(writes[0].body)).toContain("OTHER_B");
 expect(JSON.stringify(writes[0].body).includes("ORIGINAL_A")).toBe(reference);
 await expectOriginalRetry(writes);
});

it("keeps the exact source, editable package and rights for a pending new version after reopening",async()=>{
 const writes=lostSkillWrites();
 render(<SkillManagerTrigger scope={actor} space="personal"/>);
 fireEvent.click(skillButton("我的技能"));
 fireEvent.click(await screen.findByRole("button",{name:/甲技能/}));
 fireEvent.click(await screen.findByRole("button",{name:"保存为新版本"}));
 fireEvent.change(screen.getByLabelText("文件内容"),{target:{value:"NEW_VERSION_BODY"}});
 fireEvent.click(skillButton("保存技能版本"));
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent.click(skillButton("关闭"));fireEvent.click(skillButton("我的技能"));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 expect(retry.parentElement).toHaveTextContent(/新版本.*甲技能.*v7/);
 expect(retry.parentElement).toHaveTextContent("NEW_VERSION_BODY");
 expect(retry.parentElement).toHaveTextContent("不允许复制");
 await expectOriginalRetry(writes);
 expect(writes[0]).toMatchObject({path:"personal/"+originalId+"/versions",revision:'"12"',body:{files:[{path:"SKILL.md",text:"NEW_VERSION_BODY"}],allowCopy:false,allowExport:false}});
});

it("hides the pending save when the team cannot be read on reopen and allows the original after access returns",async()=>{
 const writes=lostSkillWrites();
 render(<SkillManagerTrigger scope={actor} space="organization" canConfigure/>);
 fireEvent.click(skillButton("团队技能"));
 fireEvent.click(await screen.findByRole("button",{name:"新建技能"}));
 fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"UNCONFIRMED_TEAM_INPUT"}});
 fireEvent.click(skillButton("保存技能版本"));
 await screen.findByRole("button",{name:"核实原操作"});
 fireEvent.click(skillButton("关闭"));
 vi.mocked(skillRequest).mockRejectedValueOnce(new SkillError("SKILL_FORBIDDEN"));
 await act(async()=>fireEvent.click(skillButton("团队技能")));
 await screen.findByRole("alert");
 expect(document.body.textContent).not.toContain("UNCONFIRMED_TEAM_INPUT");
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(writes).toHaveLength(1);
 fireEvent.click(skillButton("关闭"));fireEvent.click(skillButton("团队技能"));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 expect(retry.parentElement).toHaveTextContent("UNCONFIRMED_TEAM_INPUT");
 await expectOriginalRetry(writes);
});

it.each(["AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"])("suspends the original save after %s until the same team can be read again",async code=>{
 const writes=lostSkillWrites();
 render(<SkillManagerTrigger scope={actor} space="organization" canConfigure/>);
 fireEvent.click(skillButton("团队技能"));
 fireEvent.click(await screen.findByRole("button",{name:"新建技能"}));
 fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"TEAM_ONLY_CONTENT"}});
 fireEvent.click(skillButton("保存技能版本"));
 const retry=await screen.findByRole("button",{name:"核实原操作"});
 vi.mocked(skillRequest).mockRejectedValueOnce(new SkillError(code));
 fireEvent.click(retry);
 await screen.findByRole("alert");
 expect(document.body.textContent).not.toContain("TEAM_ONLY_CONTENT");
 expect(screen.queryByLabelText("方法内容")).toBeNull();
 expect(screen.queryByRole("button",{name:/甲技能|核实原操作/})).toBeNull();
 fireEvent.click(skillButton("重新读取技能权限"));
 const restored=await screen.findByRole("button",{name:"核实原操作"});
 expect(restored.parentElement).toHaveTextContent("TEAM_ONLY_CONTENT");
 expect(writes).toHaveLength(1);
 await expectOriginalRetry(writes);
});

it("discards a slow import across close and reopen, including during an unknown save",async()=>{
 const writes=lostSkillWrites();
 const held=Promise.withResolvers<string>();
 render(<SkillManagerTrigger scope={actor} space="personal"/>);
 fireEvent.click(skillButton("我的技能"));
 fireEvent.click(await screen.findByRole("button",{name:"新建技能"}));
 fireEvent.change(screen.getByLabelText("导入 SKILL.md / 文本包"),{target:{files:[{name:"SKILL.md",size:8,text:()=>held.promise}]}});
 fireEvent.click(skillButton("关闭"));fireEvent.click(skillButton("我的技能"));
 await waitFor(()=>expect(skillButton("新建技能")).toBeEnabled());
 fireEvent.click(skillButton("新建技能"));
 fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"NEW_SESSION"}});
 fireEvent.click(skillButton("保存技能版本"));
 await screen.findByRole("button",{name:"核实原操作"});
 await act(async()=>held.resolve("OLD_IMPORT"));
 expect(screen.queryByDisplayValue("OLD_IMPORT")).toBeNull();
 expect(screen.getByDisplayValue("NEW_SESSION")).toBeDisabled();
 await expectOriginalRetry(writes);
 expect(JSON.stringify(writes[0].body)).toContain("NEW_SESSION");
});

it("imports the saved Python entry and manifest together without executing them",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,reason:""}:path.endsWith("/validate")?{valid:true,name:"saved-title",description:"Format title",digest:"a".repeat(64),fileCount:3}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"actor"}} home="personal" initialSpace="personal" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建技能"}));
 const source=[{name:"SKILL.md",text:"---\nname: saved-title\ndescription: Format title\nmetadata:\n  listingkit-method-v1: product-title\n---\nFormat the saved candidate.\n"},{name:"execution.json",text:JSON.stringify({schemaVersion:"skill-script-v1",profile:"python-title-json-v1",entrypoint:"scripts/main.py",phase:"title-candidate-postprocess",inputContract:"title-candidate-v1",outputContract:"title-result-v1"})},{name:"main.py",text:"print('saved code')\n"}];
 fireEvent.change(screen.getByLabelText("导入 SKILL.md / 文本包"),{target:{files:source.map(f=>({name:f.name,size:f.text.length,text:async()=>f.text}))}});
 await screen.findByDisplayValue("scripts/main.py");
 fireEvent.click(screen.getByRole("button",{name:"检查格式"}));
 await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path])=>path==="personal/validate")).toBe(true));
 const request=vi.mocked(skillRequest).mock.calls.find(([,path])=>path==="personal/validate");
 expect(JSON.parse(String(request?.[3]?.body)).files.map((f:{path:string})=>f.path)).toEqual(["SKILL.md","execution.json","scripts/main.py"]);
 expect(vi.mocked(skillRequest).mock.calls.every(([,path])=>!path.includes("runs")&&!path.includes("execute"))).toBe(true);
});
it("lets a maintainer create, check and save an official draft without exposing creation in the library",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path==="official/validate"?{valid:true,name:"new-skill",description:"description",digest:"a".repeat(64),fileCount:1}:path==="official"?{id:"11111111-1111-4111-8111-111111111111",version:1,revision:1,operation:"create",at:"2026-11-14T00:00:00Z"}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));
 fireEvent.change(screen.getByLabelText("技能名称（小写标识）"),{target:{value:"new-skill"}});
 fireEvent.change(screen.getByLabelText("技能简介"),{target:{value:"description"}});
 fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"Write a useful method."}});
 fireEvent.click(screen.getByRole("button",{name:"检查格式"}));
 await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path])=>path==="official/validate")).toBe(true));
 fireEvent.click(await screen.findByRole("button",{name:"保存草稿"}));
 await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path,,init])=>path==="official"&&init?.method==="POST")).toBe(true));
 const request=vi.mocked(skillRequest).mock.calls.find(([,path,,init])=>path==="official"&&init?.method==="POST");
 expect(JSON.parse(String(request?.[3]?.body)).files[0].text).toContain('listingkit-method-v1: "product-title"');
});
it("uses the image skill contract and requires an image brief for checking",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path==="official/validate"?{valid:true,name:"image-skill",description:"description",digest:"a".repeat(64),fileCount:2}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));
 fireEvent.change(screen.getByLabelText("技能名称"),{target:{value:"图片技能"}});fireEvent.change(screen.getByLabelText("技能名称（小写标识）"),{target:{value:"image-skill"}});
 fireEvent.change(screen.getByLabelText("技能用途"),{target:{value:"product-image"}});
 fireEvent.click(screen.getByRole("button",{name:"检查格式"}));expect(await screen.findByRole("alert")).toHaveTextContent("请填写图片生成说明");
 expect(vi.mocked(skillRequest).mock.calls.some(([,path])=>path==="official/validate")).toBe(false);
 fireEvent.change(screen.getByLabelText("图片生成说明"),{target:{value:"Keep the original product appearance."}});fireEvent.click(screen.getByRole("button",{name:"检查格式"}));
 await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path])=>path==="official/validate")).toBe(true));
 const request=vi.mocked(skillRequest).mock.calls.find(([,path])=>path==="official/validate");const files=JSON.parse(String(request?.[3]?.body)).files;
 expect(files.find((f:{path:string})=>f.path==="SKILL.md").text).toContain('listingkit-method-v1: "product-image"');
 expect(files.find((f:{path:string})=>f.path==="SKILL.md").text).toContain('listingkit-display-name: "图片技能"');
 expect(files.find((f:{path:string})=>f.path==="references/visual-brief.md").text).toBe("Keep the original product appearance.");
 expect(screen.queryByLabelText("文件内容")).not.toBeInTheDocument();
});
it.each(["product-image","product-title"])("saves a draft without adding an empty image brief after selecting %s",async finalTarget=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path,_schema,init)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path==="official"&&init?.method==="POST"?{skillId:"11111111-1111-4111-8111-111111111111",version:1,revision:1,operation:"create",at:"2026-11-14T00:00:00Z"}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));fireEvent.change(screen.getByLabelText("技能名称（小写标识）"),{target:{value:"test-skill"}});
 fireEvent.change(screen.getByLabelText("技能简介"),{target:{value:"Description"}});fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"A valid method."}});
 fireEvent.change(screen.getByLabelText("技能用途"),{target:{value:"product-image"}});if(finalTarget==="product-title")fireEvent.change(screen.getByLabelText("技能用途"),{target:{value:finalTarget}});
 fireEvent.click(screen.getByRole("button",{name:"保存草稿"}));
 await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path,,init])=>path==="official"&&init?.method==="POST")).toBe(true));
 const request=vi.mocked(skillRequest).mock.calls.find(([,path,,init])=>path==="official"&&init?.method==="POST");
 expect(JSON.parse(String(request?.[3]?.body)).files.every((f:{text:string})=>f.text.trim().length>0)).toBe(true);
});
it("does not publish an image draft without its image brief",async()=>{
 const id="11111111-1111-4111-8111-111111111111";const version={skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:1,revision:1},version:1,state:"DRAFT",package:{name:"image-skill",description:"图片方法",target:"product-image",digest:"a".repeat(64),files:[{path:"SKILL.md",text:"content"}]}};
 const projection={version,canUse:false,canCopy:false,canExport:false,canEdit:true,canPublish:true};
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path.endsWith("/versions/1")?projection:path.endsWith("/versions")?{items:[version]}:{items:[projection],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:/image-skill/}));expect(await screen.findByText("请先补充图片生成说明，再发布或启用。")).toBeVisible();
 expect(screen.getByRole("button",{name:"发布该版本"})).toBeDisabled();
});
it.each(["image","title"])("preserves the imported image brief in %s mode",async mode=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path,_schema,init)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path==="official"&&init?.method==="POST"?{skillId:"11111111-1111-4111-8111-111111111111",version:1,revision:1,operation:"create",at:"2026-11-14T00:00:00Z"}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));
 fireEvent.change(screen.getByLabelText("技能名称（小写标识）"),{target:{value:"test-skill"}});fireEvent.change(screen.getByLabelText("技能简介"),{target:{value:"Description"}});fireEvent.change(screen.getByLabelText("方法内容"),{target:{value:"A valid method."}});
 if(mode==="image"){fireEvent.change(screen.getByLabelText("技能用途"),{target:{value:"product-image"}});fireEvent.change(screen.getByLabelText("图片生成说明"),{target:{value:"old brief"}})}
 const file=new File(["ignored"],"visual-brief.md",{type:"text/markdown"});Object.defineProperty(file,"text",{value:async()=>"imported brief"});fireEvent.change(screen.getByLabelText("添加参考文本或模板"),{target:{files:[file]}});
 if(mode==="image")expect(await screen.findByDisplayValue("imported brief")).toBeVisible();else{const field=await screen.findByLabelText("文件内容");fireEvent.change(field,{target:{value:"edited imported brief"}});fireEvent.change(screen.getByLabelText("技能用途"),{target:{value:"product-image"}});expect(screen.getByLabelText("图片生成说明")).toHaveValue("edited imported brief")}
 fireEvent.click(screen.getByRole("button",{name:"保存草稿"}));await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.some(([,path,,init])=>path==="official"&&init?.method==="POST")).toBe(true));
 const request=vi.mocked(skillRequest).mock.calls.find(([,path,,init])=>path==="official"&&init?.method==="POST");const files=JSON.parse(String(request?.[3]?.body)).files;
 expect(files.filter((f:{path:string})=>f.path==="references/visual-brief.md")).toEqual([{path:"references/visual-brief.md",text:mode==="image"?"imported brief":"edited imported brief"}]);
});
it("imports a skill into the draft editor without saving it",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));
 const file=new File(["ignored"],"SKILL.md",{type:"text/markdown"});Object.defineProperty(file,"text",{value:async()=>"---\nname: imported-skill\ndescription: Imported description\n---\nUseful method."});
 fireEvent.change(screen.getByLabelText("导入 SKILL.md / 文本包"),{target:{files:[file]}});
 expect(await screen.findByDisplayValue(/imported-skill/)).toBeVisible();
 expect(vi.mocked(skillRequest).mock.calls.some(([,path,,init])=>path==="official"&&init?.method==="POST")).toBe(false);
});
it("publishes and then enables an official draft through existing version actions",async()=>{
 const id="11111111-1111-4111-8111-111111111111";let state="DRAFT",revision=1;
 const version=()=>({skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:1,revision},version:1,state,package:{name:"new-skill",displayName:"新技能",description:"技能说明",target:"product-title",digest:"a".repeat(64)}});
 const projection=()=>({version:version(),canUse:state==="ENABLED",canCopy:false,canExport:false,canEdit:true,canPublish:true});
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>{if(path.endsWith("/info"))return {available:true,canCreate:true,canInstallOfficial:true,reason:""};if(path.endsWith("/publish")){state="READY";revision++;return {}}if(path.endsWith("/enable")){state="ENABLED";revision++;return {}}if(path.endsWith("/versions/1"))return projection();if(path.endsWith("/versions"))return {items:[version()]};return {items:[projection()],nextCursor:""}});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:/新技能/}));fireEvent.click(await screen.findByRole("button",{name:"发布该版本"}));
 await waitFor(()=>expect(state).toBe("READY"));const card=await screen.findByRole("button",{name:/新技能/});await waitFor(()=>expect(card).toBeEnabled());fireEvent.click(card);
 fireEvent.click(await screen.findByRole("button",{name:"启用该版本"}));await waitFor(()=>expect(state).toBe("ENABLED"));
 const actions=vi.mocked(skillRequest).mock.calls.filter(([,path])=>path.endsWith("/publish")||path.endsWith("/enable"));
 expect(actions.map(([,, ,init])=>new Headers(init?.headers).get("If-Match"))).toEqual(['"1"','"2"']);
});
it("retains official draft inputs when saving fails",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path,_schema,init)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path==="official"&&init?.method==="POST"?Promise.reject(new SkillError("SKILL_FORBIDDEN")):{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建或导入官方技能"}));
 fireEvent.change(screen.getByLabelText("技能名称（小写标识）"),{target:{value:"kept-skill"}});
 fireEvent.click(screen.getByRole("button",{name:"保存草稿"}));
 expect(await screen.findByRole("alert")).toBeVisible();expect(screen.getByLabelText("技能名称（小写标识）")).toHaveValue("kept-skill");
 fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});
it("requires the existing maintainer capability for the settings installation entry",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:false,canInstallOfficial:false,reason:""}:{items:[],nextCursor:""});
 render(<SkillManager scope={{userId:"reader"}} home="personal" initialSpace="official" presentation="page" maintenance/>);
 expect(await screen.findByText("当前身份无权管理官方模板。")).toBeVisible();
 expect(screen.queryByRole("button",{name:"安装官方模板"})).not.toBeInTheDocument();
 expect(vi.mocked(skillRequest).mock.calls.every(([,path])=>path!=="official/install")).toBe(true);
});
it.each(["official","personal","organization"] as const)("keeps %s cards concise while showing meaningful limits",async space=>{
 const version={skill:{id:"11111111-1111-4111-8111-111111111111",owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:7,state:"ENABLED",package:{name:"title-method",displayName:"标题整理",description:"整理标题",target:"product-title",digest:"a".repeat(64)}};
 const limited={...version,skill:{...version.skill,id:"22222222-2222-4222-8222-222222222222"},state:"DISABLED",package:{...version.package,name:"limited-method",displayName:"停用方法"}};
 const projection=(value:typeof version,canCopy:boolean)=>({version:value,canUse:true,canCopy,canExport:false,canEdit:false,canPublish:false});
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:false,canInstallOfficial:false,reason:""}:path.endsWith("/admission")?{policy:{allowPersonal:false,revision:"0"},canConfigure:false}:{items:[projection(version,true),projection(limited,false)],nextCursor:""});
 render(<SkillManager scope={{userId:"actor",organizationId:"org"}} home={space==="organization"?"organization":"personal"} initialSpace={space} presentation="page"/>);
 const card=await screen.findByRole("button",{name:/标题整理/});
 expect(within(card).getByText("商品标题")).toBeVisible();
 expect(card).not.toHaveTextContent(/v7|已启用|可复制/);
 const restricted=screen.getByRole("button",{name:/停用方法/});
 expect(restricted).toHaveTextContent("已停用");expect(restricted).toHaveTextContent("不可复制");
 fireEvent.click(screen.getByRole("button",{name:"商品标题"}));
 expect(within(screen.getByRole("button",{name:/标题整理/})).queryByText("商品标题")).toBeNull();
 expect(screen.getByRole("button",{name:/停用方法/})).toHaveTextContent("不可复制");
});
it("does not expose official installation in the skill library dialog",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:{items:[],nextCursor:""});
 render(<SkillManagerTrigger scope={{userId:"actor"}} space="personal"/>);
 fireEvent.click(screen.getByRole("button",{name:"我的技能"}));
 fireEvent.click(await screen.findByRole("button",{name:"官方模板"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"刷新列表"})).toBeEnabled());
 expect(screen.queryByRole("button",{name:"安装官方模板"})).not.toBeInTheDocument();
 expect(vi.mocked(skillRequest).mock.calls.every(([,path])=>path!=="official/install")).toBe(true);
});
it.each(["official","personal","organization"] as const)("filters and searches all loaded pages in %s",async space=>{
 const first={skill:{id:"11111111-1111-4111-8111-111111111111",owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:1,state:"ENABLED",package:{name:"title-method",displayName:"标题整理",description:"整理标题",target:"product-title",digest:"a".repeat(64)}};
 const second={...first,skill:{...first.skill,id:"22222222-2222-4222-8222-222222222222"},package:{...first.package,name:"image-method",displayName:"图片编排",target:"product-image"}};
 const projection=(version:typeof first)=>({version,canUse:true,canCopy:false,canExport:false,canEdit:false,canPublish:false});
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:false,canInstallOfficial:false,reason:""}:path.endsWith("/admission")?{policy:{allowPersonal:false,revision:"0"},canConfigure:false}:path.includes("cursor=")?{items:[projection(second)],nextCursor:""}:{items:[projection(first)],nextCursor:"next"});
 render(<SkillManager scope={{userId:"actor",organizationId:"org"}} home={space==="organization"?"organization":"personal"} initialSpace={space} presentation="page"/>);
 await screen.findByRole("button",{name:/图片编排/});fireEvent.click(screen.getByRole("button",{name:"商品图片"}));
 expect(screen.queryByRole("button",{name:/标题整理/})).not.toBeInTheDocument();expect(screen.getByRole("button",{name:/图片编排/})).toBeVisible();
 fireEvent.change(screen.getByRole("searchbox",{name:"搜索技能名称"}),{target:{value:"不存在"}});expect(screen.getByText("没有找到符合条件的技能")).toBeVisible();
 fireEvent.change(screen.getByRole("searchbox",{name:"搜索技能名称"}),{target:{value:"图片"}});expect(screen.getByRole("button",{name:/图片编排/})).toBeVisible();
});
it("makes the remaining pages explicit and adds them to search when requested",async()=>{
 const item=(n:number)=>({version:{skill:{id:`skill-${n}`,owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:1,state:"ENABLED",package:{name:`skill-${n}`,displayName:`技能 ${n}`,description:"方法",target:"product-title",digest:"a".repeat(64)}},canUse:true,canCopy:false,canExport:false,canEdit:false,canPublish:false});
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>{if(path.endsWith("/info"))return {available:true,canCreate:false,canInstallOfficial:false,reason:""};const q=new URLSearchParams(path.split("?")[1]);const n=Number(q.get("cursor")||"1");return {items:[item(n)],nextCursor:n<6?String(n+1):""}});
 render(<SkillManager scope={{userId:"actor"}} home="personal" initialSpace="official" presentation="page"/>);
 const more=await screen.findByRole("button",{name:"加载更多技能"});expect(screen.getByText("还有更多技能，加载后可一起筛选和搜索。")).toBeVisible();expect(screen.queryByRole("button",{name:"商品图片"})).not.toBeInTheDocument();
 fireEvent.change(screen.getByRole("searchbox",{name:"搜索技能名称"}),{target:{value:"技能 6"}});expect(screen.getByText("没有找到符合条件的技能")).toBeVisible();
 fireEvent.click(more);expect(await screen.findByRole("button",{name:/技能 6/})).toBeVisible();expect(screen.queryByRole("button",{name:"加载更多技能"})).not.toBeInTheDocument();
});
it("stops if a later batch returns an already visited cursor",async()=>{
 const item=(n:number)=>({version:{skill:{id:`skill-${n}`,owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:1,state:"ENABLED",package:{name:`skill-${n}`,description:"方法",target:"product-title",digest:"a".repeat(64)}},canUse:true,canCopy:false,canExport:false,canEdit:false,canPublish:false});
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>{if(path.endsWith("/info"))return {available:true,canCreate:false,canInstallOfficial:false,reason:""};const q=new URLSearchParams(path.split("?")[1]);const n=Number(q.get("cursor")||"1");return {items:[item(n)],nextCursor:n===6?"2":String(n+1)}});
 render(<SkillManager scope={{userId:"actor"}} home="personal" initialSpace="official" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:"加载更多技能"}));expect(await screen.findByRole("alert")).toBeVisible();expect(screen.queryByRole("button",{name:"加载更多技能"})).not.toBeInTheDocument();
});
it("opens an individual skill in a dialog and closes without copying it",async()=>{
 const id="11111111-1111-4111-8111-111111111111";
 const version={skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:1,state:"ENABLED",package:{name:"product-title-organize",displayName:"商品标题整理",description:"真实方法",target:"product-title",digest:"a".repeat(64)}};
 const projection={version,canUse:true,canCopy:true,canExport:false,canEdit:false,canPublish:false};
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:false,reason:""}:path.endsWith("/versions/1")?projection:path.endsWith("/versions")?{items:[version]}:{items:[projection],nextCursor:""});
 render(<SkillManager scope={{userId:"actor",organizationId:"org"}} home="personal" initialSpace="official" presentation="page"/>);
 const trigger=await screen.findByRole("button",{name:/商品标题整理/});await waitFor(()=>expect(trigger).toBeEnabled());trigger.focus();fireEvent.click(trigger);
 const dialog=await screen.findByRole("dialog",{name:"商品标题整理"});expect(within(dialog).getByRole("button",{name:"复制到本人"})).toBeEnabled();
 expect(vi.mocked(skillRequest).mock.calls.some(([,path])=>path.endsWith("/copy"))).toBe(false);
 fireEvent(dialog,new Event("cancel",{cancelable:true}));expect(screen.queryByRole("dialog",{name:"商品标题整理"})).not.toBeInTheDocument();expect(trigger).toHaveFocus();
});
it("keeps official maintenance actions out of the skill library",async()=>{
 const id="11111111-1111-4111-8111-111111111111";
 const version={skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:1},version:1,state:"ENABLED",package:{name:"product-title-organize",displayName:"商品标题整理",description:"真实方法",target:"product-title",digest:"a".repeat(64)}};
 const item={version,canUse:true,canCopy:true,canExport:true,canEdit:true,canPublish:true};
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,canInstallOfficial:true,reason:""}:path.endsWith("/versions/1")?item:path.endsWith("/versions")?{items:[version]}:{items:[item],nextCursor:""});
 render(<SkillManager scope={{userId:"maintainer",organizationId:"org"}} home="personal" initialSpace="official" presentation="page"/>);
 const trigger=await screen.findByRole("button",{name:/商品标题整理/});await waitFor(()=>expect(trigger).toBeEnabled());fireEvent.click(trigger);
 const dialog=await screen.findByRole("dialog",{name:"商品标题整理"});
 expect(within(dialog).getByRole("link",{name:"处理已有商品"})).toBeVisible();
 expect(within(dialog).getByRole("button",{name:"复制到本人"})).toBeVisible();
 for(const name of ["保存为新版本","导出准确版本","停用该版本","撤销该版本"])expect(within(dialog).queryByRole("button",{name})).toBeNull();
 expect(screen.queryByRole("button",{name:"安装官方模板"})).toBeNull();
 expect(screen.queryByRole("button",{name:"新建或导入官方技能"})).toBeNull();
});
it("closes the detail and focuses the error if another version cannot be read",async()=>{
 const id="11111111-1111-4111-8111-111111111111";
 const version={skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:2},version:1,state:"ENABLED",package:{name:"sample-skill",description:"真实方法",target:"product-title",digest:"a".repeat(64)}};
 const projection={version,canUse:true,canCopy:false,canExport:false,canEdit:false,canPublish:false};
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:false,canInstallOfficial:false,reason:""}:path.endsWith("/versions/2")?Promise.reject(new Error("offline")):path.endsWith("/versions/1")?projection:path.endsWith("/versions")?{items:[version,{...version,version:2}]}:{items:[projection],nextCursor:""});
 render(<SkillManager scope={{userId:"actor",organizationId:"org"}} home="personal" initialSpace="official" presentation="page"/>);
 fireEvent.click(await screen.findByRole("button",{name:/sample-skill/}));const dialog=await screen.findByRole("dialog",{name:"sample-skill"});
 fireEvent.change(within(dialog).getByLabelText("已保存版本"),{target:{value:"2"}});
 const alert = await screen.findByRole("alert");await waitFor(() => expect(alert).toHaveFocus());expect(screen.queryByRole("dialog",{name:"sample-skill"})).not.toBeInTheDocument();
});
it.each(["product-title-organize","product-title-localize","product-title-shorten","product-image-standard","product-image-scene","product-image-details"])("opens %s using the selected exact version rather than its head",async name=>{
 const image=name.startsWith("product-image"),id="11111111-1111-4111-8111-111111111111";
 const version={skill:{id,owner:{kind:"PLATFORM",id:"official"},headVersion:9},version:image?2:1,state:"ENABLED",package:{name,description:"真实方法",target:image?"product-image":"product-title",digest:"a".repeat(64)}};
 const projection={version,canUse:true,canCopy:false,canExport:false,canEdit:false,canPublish:false};
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:false,canInstallOfficial:false,reason:""}:path.endsWith(`/versions/${version.version}`)?projection:path.endsWith("/versions")?{items:[version]}:{items:[projection],nextCursor:""});
 render(<SkillManager scope={{userId:"actor",organizationId:"org"}} home="personal" initialSpace="official" presentation="page"/>);fireEvent.click(await screen.findByRole("button",{name:new RegExp(name)}));const link=await screen.findByRole("link",{name:"处理已有商品"});const parsed=parseSkillLaunch(new URL(link.getAttribute("href")!,"https://test").searchParams);expect(parsed).toEqual({userId:"actor",organizationId:"org",target:version.package.target,selection:{skillId:id,version:version.version,digest:version.package.digest}});
});
it("opens personal management without an effective organization and validates before saving",async()=>{
 vi.mocked(skillRequest).mockImplementation(async(_scope,path)=>path.endsWith("/info")?{available:true,canCreate:true,reason:""}:path.endsWith("/validate")?{valid:true,name:"product-title-normalization",description:"Normalize",digest:"a".repeat(64),fileCount:1}:{items:[],nextCursor:""});
 render(<SkillManagerTrigger scope={{userId:"alice"}} space="personal"/>);
 fireEvent.click(screen.getByRole("button",{name:"我的技能"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"新建技能"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"新建技能"}));
 fireEvent.click(screen.getByRole("button",{name:"检查格式"}));await screen.findByText(/格式检查通过/);
 expect(vi.mocked(skillRequest).mock.calls.some(([scope,path])=>scope.userId==="alice"&&!scope.organizationId&&path==="personal/validate")).toBe(true);
 expect(screen.queryByRole("button",{name:"生成建议"})).not.toBeInTheDocument();
});


