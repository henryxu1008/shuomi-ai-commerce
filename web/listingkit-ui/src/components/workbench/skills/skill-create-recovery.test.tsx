import { installCreationLocks } from "../resources/creation-lock.fixture";
import { webcrypto } from "node:crypto";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SkillManager, SkillManagerTrigger } from "./skill-manager";

const scope = { userId: "member", organizationId: "org-a" };
const id = "11111111-1111-4111-8111-111111111111";
const time = "2026-10-12T00:00:00Z";
const body = "保留这段个人技能内容，仅用于测试";
const button = (name: string | RegExp) => screen.getByRole("button", { name });
beforeEach(() => {
  installCreationLocks();
  vi.stubGlobal("crypto", webcrypto);
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value() { this.open = true } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value() { this.open = false } });
});
afterEach(() => {
  cleanup();
  Reflect.deleteProperty(navigator, 'locks');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  sessionStorage.clear();
  localStorage.clear();
});
function service(...errors: [number, string][]) {
  const writes: { path: string; key: string | null; body: BodyInit | null | undefined; user:string|null; organization:string|null }[] = [];
  const source = { version: 1, digest: "a".repeat(64), teamCanCreate: true, unreadable:false, sourceForbidden:false, rejectOrganization:false, rejectIdentity:false, wrongOwner:false };
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === "POST") {
      const headers = new Headers(init.headers);
      writes.push({ path, key: headers.get("Idempotency-Key"), body: init.body,user:headers.get("X-Expected-User-ID"),organization:headers.get("X-Expected-Organization-ID") });
      const next = errors.shift();
      if (next) return Response.json({ code: next[1] }, { status: next[0] });
      return Response.json({ skillId: id, version: 1, revision: 1, operation: path.endsWith("/copy") ? "copy" : "create", at: time });
    }
    if(source.rejectIdentity)return Response.json({code:"IDENTITY_CONTEXT_CHANGED"},{status:409});
    if(source.rejectOrganization&&path.endsWith("/organization/info"))return Response.json({code:"ORGANIZATION_CONTEXT_CHANGED"},{status:409});
    if(source.unreadable&&path.includes("/official/")&&path.includes("/versions/"))return source.sourceForbidden?Response.json({code:"SKILL_FORBIDDEN"},{status:403}):Response.json({code:"SKILL_NOT_FOUND"},{status:404});
    const version = {
      skill: { id, creator: "author", owner: { kind: "PLATFORM", id: source.wrongOwner?"other":"official" }, revision: 1,
        headVersion: source.version, createdAt: time, updatedAt: time },
      version: source.version, state: "ENABLED", visibility: "SHARED", allowCopy: true, allowExport: true, createdAt: time,
      package: { name: "product-title-organize", description: "标题整理", target: "product-title", digest: source.digest, files: null },
    };
    const projection = { version, canUse: true, canCopy: true, canExport: true, canEdit: false, canPublish: false };
    return Response.json(path.endsWith("/info") ? { available: true, canCreate: !path.includes("organization") || source.teamCanCreate, canInstallOfficial: false, reason: "" } :
      path.endsWith("/admission") ? {policy:{allowPersonal:false,revision:"0"},canConfigure:true}:
      path.endsWith("/versions") ? { items: [version] } : path.includes("/versions/") ? projection :
      { items: path.includes("official")&&!source.unreadable ? [projection] : [], nextCursor: "" });
  }));
  return { writes, source };
}
async function submit(action: "create" | "team-copy" | "copy", actor = scope, content = body) {
  const page = render(<SkillManager scope={actor} home="personal" initialSpace={action === "create" ? "personal" : "official"} presentation="page"/>);
  if (action === "create") {
    fireEvent.click(await screen.findByRole("button", { name: "新建技能" }));
    fireEvent.change(screen.getByLabelText("方法内容"), { target: { value: content } });
    fireEvent.click(button("保存技能版本"));
  } else {
    fireEvent.click(await screen.findByRole("button", { name: /标题整理/ }));
    fireEvent.click(await screen.findByRole("button", { name: action === "copy" ? "复制到本人" : "复制到当前企业" }));
  }
  return page;
}
it.each(["create", "copy", "team-copy"] as const)("retains the original %s through a denied recheck and navigation without saving text", async action => {
  const { writes } = service([503,"OUTCOME_UNKNOWN"],[403,"SKILL_FORBIDDEN"],[503,"SKILL_UNAVAILABLE"]);
  const first = await submit(action);
  const retry = await screen.findByRole("button", { name: "核实原操作" });
  if (action !== "create") {
    expect(retry.parentElement).toHaveTextContent("复制");
    expect(retry.parentElement).toHaveTextContent(action === "copy" ? "本人" : scope.organizationId);
    expect(retry.parentElement).toHaveTextContent("v1");
    expect(retry.parentElement).toHaveTextContent(id);
  }
  fireEvent.click(retry);
  await screen.findByText(/当前身份无权操作/);
  expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
  fireEvent.click(button("重新读取技能权限"));
  expect(await screen.findByRole("button",{name:"核实原操作"})).toBeEnabled();
  first.unmount();
  sessionStorage.clear(); // An independently opened tab has no opener's session.
  const second = await submit(action);
  await screen.findByRole("button", { name: "核实原操作" });
  second.unmount();
  expect(writes).toHaveLength(3);
  expect(sessionStorage.length).toBe(0);
  expect(localStorage.length).toBeGreaterThan(0);
  const retained = JSON.stringify(localStorage);
  for (const sensitive of [body, "product-title-organize", "SKILL.md", id]) expect(retained).not.toContain(sensitive);
  sessionStorage.clear();
  const last = await submit(action);
  await screen.findByText(/操作已保存/);
  expect(writes).toEqual(Array(4).fill(writes[0]));
  expect(localStorage.length).toBe(0);
  last.unmount();
  await submit(action);
  await screen.findByText(/操作已保存/);
  expect(writes[4].key).not.toBe(writes[0].key);
});
it.each(["create", "team-copy"] as const)("preserves a matching %s marker through intervening independent inputs and owners", async action => {
  const { writes, source } = service([503,"OUTCOME_UNKNOWN"]);
  const first = await submit(action);
  await screen.findByRole("button", { name: "核实原操作" });
  first.unmount();
  sessionStorage.clear();
  const reopened = render(<SkillManager scope={scope} home="personal" presentation="page"/>);
  await screen.findByRole("button", { name: "新建技能" });
  expect(writes).toHaveLength(1);
  reopened.unmount();
  const other = await submit(action, action === "create" ? { ...scope, userId: "other" } : { ...scope, organizationId: "org-b" });
  await screen.findByText(/操作已保存/);
  other.unmount();
  source.version = 2;
  const changed = await submit(action, scope, "更改后的输入");
  await screen.findByText(/操作已保存/);
  changed.unmount();
  source.version = 1;
  await submit(action);
  await screen.findByText(/操作已保存/);
  expect(new Set(writes.slice(0,3).map(w => w.key)).size).toBe(3);
  expect(writes[3]).toEqual(writes[0]);
});
it("retains the exact key when a recheck requires login, and isolates a change to copy permission", async () => {
  const { writes } = service([503, "OUTCOME_UNKNOWN"], [401, "AUTHENTICATION_REQUIRED"]);
  const first = await submit("create");
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  await screen.findByText(/重新登录/);
  expect(screen.queryByRole("button", { name: "核实原操作" })).toBeNull();
  fireEvent.click(button("重新读取技能权限"));
  expect(await screen.findByRole("button", { name: "核实原操作" })).toBeEnabled();
  expect(writes).toHaveLength(2);
  first.unmount();
  const different = render(<SkillManager scope={scope} home="personal" presentation="page"/>);
  await screen.findByText(/有新建或复制操作待核实/);
  fireEvent.click(await screen.findByRole("button", { name: "新建技能" }));
  fireEvent.change(screen.getByLabelText("方法内容"), { target: { value: body } });
  fireEvent.click(screen.getByLabelText("允许复制"));
  fireEvent.click(button("保存技能版本"));
  await screen.findByText(/操作已保存/);
  expect(writes[2].key).not.toBe(writes[0].key);
  different.unmount();
  await submit("create");
  await screen.findByText(/操作已保存/);
  expect(writes[3]).toEqual(writes[0]);
});

it("does not dispatch a copy without cross-tab exclusion", async () => {
  const { writes } = service();
  Reflect.deleteProperty(navigator, "locks");
  await submit("copy");
  await screen.findByText(/无法.*保存.*请求编号/);
  expect(writes).toHaveLength(0);
});

it("does not write when the browser cannot retain a creation key", async () => {
  const { writes } = service();
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw Error("storage unavailable") });
  await submit("create");
  await screen.findByText(/无法.*保存.*请求编号/);
  await waitFor(() => expect(button("保存技能版本")).toBeEnabled());
  expect(writes).toHaveLength(0);
});

it("rechecks the original team copy after positive read access but loss of team creation permission", async ()=>{
  const {writes,source}=service([503,"OUTCOME_UNKNOWN"]);
  render(<SkillManagerTrigger scope={scope} space="organization" canConfigure/>);
  fireEvent.click(button("团队技能"));
  // The official source remains readable and the organization remains readable.
  await waitFor(()=>expect(button("官方模板")).toBeEnabled());
  fireEvent.click(button("官方模板"));
  fireEvent.click(await screen.findByRole("button",{name:/标题整理/}));
  fireEvent.click(await screen.findByRole("button",{name:"复制到当前企业"}));
  await screen.findByRole("button",{name:"核实原操作"});
  // Close the detail dialog before closing the manager.
  fireEvent(screen.getByRole("dialog",{name:"product-title-organize"}),new Event("cancel",{cancelable:true}));
  fireEvent.click(button("关闭"));
  source.teamCanCreate=false;
  fireEvent.click(button("团队技能"));
  const retry=await screen.findByRole("button",{name:"核实原操作"});
  expect(screen.queryByRole("button",{name:"复制到当前企业"})).toBeNull();
  fireEvent.click(retry);
  await screen.findByText(/操作已保存/);
  expect(writes).toEqual([writes[0],writes[0]]);
  expect(localStorage.length).toBe(0);
  fireEvent.click(await screen.findByRole("button",{name:/标题整理/}));
  await screen.findByRole("dialog",{name:"product-title-organize"});
  expect(screen.queryByRole("button",{name:"复制到当前企业"})).toBeNull();
  expect(writes).toHaveLength(2);
});

const hiddenRetry="核对或继续原复制请求";
it.each(["personal","organization","no-receipt","source-forbidden","unauthorized-organization","identity-changed","wrong-owner","organization-changed-after-read","marker-missing"] as const)(
  "recovers only the original scoped official copy after its source becomes unreadable: %s", async outcome=>{
  const {writes,source}=service([503,"OUTCOME_UNKNOWN"],...(outcome==="no-receipt"?[[403,"SKILL_FORBIDDEN"]] as [number,string][]:[]));
  const home=outcome==="organization"?"organization":"personal";
  const manager=render(<SkillManagerTrigger scope={scope} space={home} canConfigure={home==="organization"}/>);
  const trigger=home==="organization"?"团队技能":"我的技能";
  fireEvent.click(button(trigger));
  await waitFor(()=>expect(button("官方模板")).toBeEnabled());
  fireEvent.click(button("官方模板"));
  fireEvent.click(await screen.findByRole("button",{name:/标题整理/}));
  fireEvent.click(await screen.findByRole("button",{name:home==="organization"?"复制到当前企业":"复制到本人"}));
  await screen.findByRole("button",{name:"核实原操作"});
  fireEvent(screen.getByRole("dialog",{name:"product-title-organize"}),new Event("cancel",{cancelable:true}));
  fireEvent.click(button("关闭"));
  source.unreadable=outcome!=="wrong-owner";
  if(outcome==="wrong-owner")source.wrongOwner=true;
  if(outcome==="source-forbidden")source.sourceForbidden=true;
  if(outcome==="unauthorized-organization")source.rejectOrganization=true;
  if(outcome==="identity-changed")source.rejectIdentity=true;
  fireEvent.click(button(trigger));
  if(outcome==="unauthorized-organization"||outcome==="identity-changed"||outcome==="wrong-owner"||outcome==="source-forbidden"){
    const refresh=await screen.findByRole("button",{name:"重新读取技能权限"});
    expect(refresh.parentElement).not.toHaveTextContent("product-title-organize");
    expect(screen.queryByRole("button",{name:hiddenRetry})).toBeNull();
    expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
    expect(writes).toHaveLength(1);
    return;
  }
  const retry=await screen.findByRole("button",{name:hiddenRetry});
  expect(retry.parentElement).toHaveTextContent("若此前未保存且权限恢复，本次可能生效");
  for(const secret of ["标题整理","product-title-organize",id,source.digest,"v1"])expect(document.body.textContent).not.toContain(secret);
  expect(screen.queryByRole("button",{name:/复制到本人|复制到当前企业|核实原操作/})).toBeNull();
  expect(button("官方模板")).toBeDisabled();
  expect(writes).toHaveLength(1);
  if(outcome==="organization-changed-after-read"){
    source.rejectOrganization=true;
    fireEvent.click(retry);
    await screen.findByRole("button",{name:"重新读取技能权限"});
    expect(screen.queryByRole("button",{name:hiddenRetry})).toBeNull();
    expect(writes).toHaveLength(1);
    return;
  }
  if(outcome==="marker-missing"){
    localStorage.clear();
    fireEvent.click(retry);
    await screen.findByText(/原创建记录已变化，尚未提交/);
    expect(writes).toHaveLength(1);
    expect(localStorage.length).toBe(0);
    return;
  }
  fireEvent.click(retry);
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
  expect(writes[0]).toMatchObject({path:"/api/workbench/skills/"+home+"/copy",key:expect.any(String),user:scope.userId,organization:home==="organization"?scope.organizationId:null});
  expect(JSON.parse(String(writes[0].body))).toMatchObject({source:{id,ownerId:"official",ownerKind:"PLATFORM",version:1,digest:source.digest},allowCopy:false,allowExport:false});
  if(outcome==="no-receipt"){
    await screen.findByRole("button",{name:"重新读取技能权限"});
    expect(localStorage.length).toBeGreaterThan(0);
    expect(screen.queryByText(/操作已保存/)).toBeNull();
    expect(screen.queryByRole("button",{name:hiddenRetry})).toBeNull();
    expect(writes).toHaveLength(2);
    return;
  }
  await screen.findByText(/操作已保存/);
  expect(localStorage.length).toBe(0);
  expect(screen.queryByRole("button",{name:/复制到本人|复制到当前企业/})).toBeNull();
  expect(writes).toHaveLength(2);
  manager.unmount();
});

it.each([{...scope,userId:"other-member"},{...scope,organizationId:"org-b"}])("does not offer a hidden copy recovery in a changed scope: %o",async other=>{
 const {writes,source}=service([503,"OUTCOME_UNKNOWN"]);
 const view=await submit("copy");
 await screen.findByRole("button",{name:"核实原操作"});
 source.unreadable=true;
 // Exercise even an unkeyed component; the actual library wrappers additionally remount for a context change.
 view.rerender(<SkillManager scope={other} home="personal" initialSpace="official" presentation="page"/>);
 await waitFor(()=>expect(screen.queryByRole("status")).toBeNull());
 expect(screen.queryByRole("button",{name:hiddenRetry})).toBeNull();
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(document.body.textContent).not.toContain(id);
 expect(writes).toHaveLength(1);
});
