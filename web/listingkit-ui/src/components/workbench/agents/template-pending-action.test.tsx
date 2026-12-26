import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AgentPage } from "./agent-page";
import { installCreationLocks } from "../resources/creation-lock.fixture";

vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({
    user: {id:"actor"}, effectiveOrganization: {id:"org-a",name:"企业甲"}, effectiveMemberId:"member",
    roles:[], permissions:["workbench.agent.read","workbench.agent.configure"],
    registerOrganizationSwitchGuard:()=>()=>{},
  }),
}));

beforeEach(()=>{installCreationLocks();localStorage.clear();sessionStorage.clear();});
afterEach(()=>{cleanup();vi.unstubAllGlobals();localStorage.clear();sessionStorage.clear();Reflect.deleteProperty(navigator,"locks");});

const firstId="85cf7a89-4979-411a-a58f-90fd61b7415a", secondId="eb28bb60-9272-48d3-8afa-f537b90f0071";
function setup(image:boolean, clearing=false) {
  const agentId=image?"product.image.agent":"product.title.agent";
  const parameterSchema=image?"image-config-v1":"title-config-v1";
  const now="2026-10-17T01:20:00Z";
  const status={canConfigure:true,changed:false,denied:false,denyPage:false,receipt:undefined as unknown};
  const writes:{key:string|null;match:string|null;path:string;body:string;method:string}[]=[];
  function template(second=false,version="3") {
    return {agentId,templateId:second?secondId:firstId,name:second?"第二页模板乙":version==="2"?"历史模板甲":"首页模板甲",
      lifecycle:"ACTIVE",revision:"6",version,createdAt:now,schemaVersion:parameterSchema,targetPlatform:image?"product":"shein",
      ...(image?{image:{schema:"image-config-v1",mode:"standard",shareOriginals:true,background:"白色",language:"en",
        carousel:[{id:"main-identity",purpose:"product_identity"}],detail:[{id:"detail-closeup",purpose:"detail_closeup"}]}}:{})};
  }
  vi.stubGlobal("fetch",vi.fn(async (path:string,init?:RequestInit)=>{
    if(init?.method==="POST" || init?.method==="PUT") {
      const h=new Headers(init.headers);
      writes.push({key:h.get("Idempotency-Key"),match:h.get("If-Match"),path,body:String(init.body),method:init.method});
      if(status.receipt)return Response.json(status.receipt);
      return status.denied?Response.json({code:"FORBIDDEN"},{status:403}):Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
    }
    if(path.includes("/templates?")){
      const next=path.includes("cursor=next");
      if(next&&status.denyPage)return Response.json({code:"FORBIDDEN"},{status:403});
      return Response.json({items:[template(next)],nextCursor:next?"":"next"});
    }
    if(path.includes("/revisions/"))return Response.json(template(path.includes(secondId),path.split("/").at(-1)));
    if(path.includes("execution-modes"))return Response.json({code:"NOT_FOUND"},{status:404});
    const defaultTemplate=clearing?{templateId:status.changed?secondId:firstId,revision:"3"}:null;
    return Response.json({agent:{agentId,activation:"ENABLED",revision:status.changed?"12":"11",activationEpoch:"1",defaultTemplate,updatedAt:now},
      name:"测试智能体",description:"企业配置",definitionVersion:"v1.0.0",parameterSchema,canConfigure:status.canConfigure,
      canUse:false,canReadRuns:false,capabilities:[]});
  }));
  const page=()=>render(<AgentPage mode="mine" id={agentId}/>);
  const button=(name:string|RegExp)=>screen.getByRole("button",{name});
  const retry=image?"核实原操作":"重试同一次操作";
  const refresh=()=>fireEvent.click(button(image?"刷新配置":"刷新当前状态"));
  return {page,button,status,writes,retry,refresh};
}

it.each([false,true])("describes the exact archived template across pagination (image=%s)",async image=>{
  const {page,writes,retry,button}=setup(image);
  page();
  fireEvent.click(await screen.findByRole("button",{name:"归档"}));
  await screen.findByRole("button",{name:retry});
  fireEvent.click(button(image?"下一页":"下一页模板"));
  await screen.findByText(/第二页模板乙/);
  expect(button(retry)).toHaveAccessibleDescription(/归档.*首页模板甲.*v3.*不可恢复/);
  expect(button(retry)).toHaveAccessibleDescription(new RegExp(firstId));
  expect(button(retry)).toHaveAccessibleDescription(/模板修订号 6/);
  fireEvent.click(button(retry));
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
  expect(writes[1]).toMatchObject({path:expect.stringContaining(firstId+"/archive"),body:"{}",match:'"6"',method:"POST"});
});

it.each([false,true])("keeps the original default target and revision after moving pages (image=%s)",async image=>{
  const {page,writes,retry,button}=setup(image);
  const view=page();
  fireEvent.click(await screen.findByRole("button",{name:"设为默认 v3"}));
  await screen.findByRole("button",{name:retry});
  if(image){view.unmount();page();await screen.findByRole("button",{name:retry});}
  fireEvent.click(await screen.findByRole("button",{name:image?"下一页":"下一页模板"}));
  await screen.findByText(/第二页模板乙/);
  expect(button(retry)).toHaveAccessibleDescription(/设为默认.*首页模板甲.*v3/);
  expect(button(retry)).toHaveAccessibleDescription(new RegExp(firstId));
  expect(button(retry)).toHaveAccessibleDescription(/配置版本 11/);
  fireEvent.click(button(retry));
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
  expect(writes[1]).toMatchObject({path:expect.stringContaining("/default-template"),body:JSON.stringify({templateId:firstId,revision:"3"}),match:'"11"',method:"PUT"});
});

it.each([false,true])("never relabels a pending clear with the refreshed default (image=%s)",async image=>{
  const {page,writes,retry,button,status,refresh}=setup(image,true);
  const view=page();
  if(image)await screen.findByText("首页模板甲 · v3",{selector:"p"});
  else await waitFor(()=>expect(screen.getAllByText("首页模板甲 · v3")).toHaveLength(2));
  fireEvent.click(button(image?"清除默认模板":"清除默认"));
  await screen.findByRole("button",{name:retry});
  status.changed=true;
  if(image){view.unmount();page();}else refresh();
  await screen.findByText(/第二页模板乙/);
  expect(button(retry)).toHaveAccessibleDescription(/清除默认.*首页模板甲.*v3/);
  expect(button(retry)).not.toHaveAccessibleDescription(/第二页模板乙/);
  expect(button(retry)).toHaveAccessibleDescription(/配置版本 11/);
  fireEvent.click(button(retry));
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
  expect(writes[1]).toMatchObject({body:JSON.stringify({templateId:null,revision:null}),match:'"11"'});
});

it("binds the old-version choice instead of the current selector",async()=>{
  const {page,writes,button,retry}=setup(false);
  page();
  fireEvent.click(await screen.findByRole("button",{name:"查看版本"}));
  const selector=screen.getByLabelText("查看不可变版本");
  fireEvent.change(selector,{target:{value:"2"}});
  fireEvent.click(await screen.findByRole("button",{name:"设为默认 v2"}));
  await screen.findByRole("button",{name:retry});
  fireEvent.change(selector,{target:{value:"3"}});
  await waitFor(()=>expect(screen.getAllByRole("button",{name:"设为默认 v3"})).toHaveLength(2));
  expect(button(retry)).toHaveAccessibleDescription(/设为默认.*历史模板甲.*v2/);
  fireEvent.click(button(retry));
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
  expect(JSON.parse(writes[1].body)).toEqual({templateId:firstId,revision:"2"});
});

it.each([false,true])("blocks a retry on loss of current configuration permission and restores the same key (image=%s)",async image=>{
  const {page,writes,retry,status,refresh}=setup(image);
  page();
  fireEvent.click(await screen.findByRole("button",{name:"归档"}));
  await screen.findByRole("button",{name:retry});
  status.canConfigure=false;
  refresh();
  await screen.findByText(/首页模板甲/);
  expect(screen.queryByRole("button",{name:retry})).toBeNull();
  expect(document.body.textContent).not.toContain(firstId);
  expect(writes).toHaveLength(1);
  status.canConfigure=true;
  refresh();
  fireEvent.click(await screen.findByRole("button",{name:retry}));
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
});

it.each([false,true])("revokes recovery on a denied page read until current access is refreshed (image=%s)",async image=>{
  const {page,writes,retry,button,status,refresh}=setup(image);
  page();
  fireEvent.click(await screen.findByRole("button",{name:"归档"}));
  await screen.findByRole("button",{name:retry});
  status.denyPage=true;
  fireEvent.click(button(image?"下一页":"下一页模板"));
  await screen.findByText(/当前身份没有操作权限/);
  expect(screen.queryByRole("button",{name:retry})).toBeNull();
  expect(document.body.textContent).not.toContain(firstId);
  status.denyPage=false;
  fireEvent.click(button(image?"返回第一页":"回到模板首页"));
  await screen.findByText(/首页模板甲/);
  expect(screen.queryByRole("button",{name:retry})).toBeNull();
  expect(writes).toHaveLength(1);
  refresh();
  fireEvent.click(await screen.findByRole("button",{name:retry}));
  await waitFor(()=>expect(writes).toEqual([writes[0],writes[0]]));
});

it.each([false,true])("rests on a read-only configuration refresh after a denied retry (image=%s)",async image=>{
  const {page,writes,retry,button,status,refresh}=setup(image);
  page();
  fireEvent.click(await screen.findByRole("button",{name:"归档"}));
  const submit=await screen.findByRole("button",{name:retry});
  status.canConfigure=false;
  status.denied=true;
  fireEvent.click(submit);
  await screen.findByText(/当前身份没有操作权限/);
  expect(screen.queryByRole("button",{name:retry})).toBeNull();
  expect(document.body.textContent).not.toContain(firstId);
  expect(writes).toHaveLength(2);
  status.canConfigure=true;
  status.denied=false;
  refresh();
  await screen.findByRole("button",{name:retry});
  expect(writes).toHaveLength(2);
  fireEvent.click(button(retry));
  await waitFor(()=>expect(writes).toHaveLength(3));
  expect(writes).toEqual([writes[0],writes[0],writes[0]]);
});

it.each(["missing","different","unnamed","absent"])("retains a %s image target without retrying a different command",async problem=>{
  const {page,writes,retry}=setup(true);
  const view=page();
  fireEvent.click(await screen.findByRole("button",{name:"设为默认 v3"}));
  await screen.findByRole("button",{name:retry});
  view.unmount();
  const slot=localStorage.key(0)!;
  const command=JSON.parse(localStorage.getItem(slot)!);
  if(problem==="missing")delete command.target;
  else if(problem==="different")command.target.templateId=secondId;
  else if(problem==="absent")command.absent=true;
  else delete command.target.name;
  const record=JSON.stringify(command);
  localStorage.setItem(slot,record);
  page();
  await screen.findByText(/无法读取原操作记录/);
  expect(await screen.findByRole("button",{name:"设为默认 v3"})).toBeDisabled();
  expect(screen.queryByRole("button",{name:retry})).toBeNull();
  expect(localStorage.getItem(slot)).toBe(record);
  expect(writes).toHaveLength(1);
});

for(const image of [false,true]) {
  it.each(["archive","set","clear"])(`accepts only the original %s receipt after a change (image=${image})`,async action=>{
    const archive=action==="archive",clear=action==="clear";
    const {page,writes,button,retry,status,refresh}=setup(image,clear);
    page();
    const label=archive?"归档":!clear?"设为默认 v3":image?"清除默认模板":"清除默认";
    fireEvent.click(await screen.findByRole("button",{name:label}));
    await screen.findByRole("button",{name:retry});
    status.changed=true;
    refresh();
    await screen.findByRole("button",{name:retry});
    const original={
      commandId:"2f9c0528-e1fa-4a86-88ff-413738d30d48",agentId:image?"product.image.agent":"product.title.agent",
      operation:archive?"archive-template":"default",beforeRevision:archive?"6":"11",revision:archive?"7":"12",
      ...(clear?{}:{templateId:firstId,version:"3"}),noop:false,committedAt:"2026-10-17T01:20:01Z",
    };
    status.receipt={...original,...(archive?{beforeRevision:"5"}:clear?{templateId:secondId,version:"3"}:{version:"4"})};
    fireEvent.click(button(retry));
    await waitFor(()=>expect(writes).toHaveLength(2));
    await screen.findByText(/操作结果尚未确认/);
    expect(screen.queryByText(/操作已保存/)).toBeNull();
    status.receipt=original;
    fireEvent.click(button(retry));
    await screen.findByText(/操作已保存/);
    expect(writes).toEqual([writes[0],writes[0],writes[0]]);
    expect(screen.queryByRole("button",{name:retry})).toBeNull();
  });
}
