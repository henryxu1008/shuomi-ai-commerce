import {installCreationLocks} from "../resources/creation-lock.fixture";
import {afterEach, beforeAll, beforeEach, expect, it, vi} from "vitest";
import {cleanup, fireEvent, render, screen, waitFor, within} from "@testing-library/react";
import {skillRequest,SkillError} from "@/lib/api/skill";
import type {SkillProjection} from "@/lib/contracts/skill";
import {SkillLibraryPage} from "./skill-library-page";
import {SkillManagerTrigger} from "./skill-manager";

const context = vi.hoisted(() => ({
  user: {id: "alice"},
  effectiveOrganization: null as {id: string; name: string} | null,
  permissions: [] as string[], selectionRequired: true, isLoading: false, isSwitching: false,
  error: null as {code: string} | null, blockingError: null as {code: string} | null,
  retry: vi.fn(),
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({useWorkbenchContext: () => context}));
vi.mock("@/lib/api/skill", async importOriginal => ({...await importOriginal<typeof import("@/lib/api/skill")>(), skillRequest: vi.fn()}));
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {this.setAttribute("open", "")};
  HTMLDialogElement.prototype.close = function () {this.removeAttribute("open")};
});

beforeEach(() => {
  installCreationLocks();
  Object.assign(context, {user: {id: "alice"}, effectiveOrganization: null, permissions: [], selectionRequired: true, isLoading: false, isSwitching: false, error: null, blockingError: null});
  vi.mocked(skillRequest).mockImplementation(async (_scope, path) => path.endsWith("/info")
    ? {available: true, canInstallOfficial: false, canCreate: !path.startsWith("official"), reason: ""}
    : path.endsWith("/admission") ? {policy: {allowPersonal: false, revision: "0"}, canConfigure: false}
    : {items: [], nextCursor: ""});
});
afterEach(() => {cleanup(); vi.clearAllMocks(); localStorage.clear(); Reflect.deleteProperty(navigator,"locks")});

it("omits the official template subtitle", () => {
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);
  expect(screen.getByRole("heading", {name: "官方模板", level: 1})).toBeVisible();
  expect(screen.queryByText("查找平台提供的技能模板。")).not.toBeInTheDocument();
});
it("shows the management entry in the official template page header for a maintainer", async () => {
  vi.mocked(skillRequest).mockImplementation(async (_scope,path)=>path.endsWith("/info")?{available:true,canInstallOfficial:true,canCreate:true,reason:""}:{items:[],nextCursor:""});
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);
  const entry = await screen.findByRole("link", {name: "管理官方模板"});
  expect(within(screen.getByRole("group", {name: "页面操作"})).getByRole("link", {name: "管理官方模板"})).toBe(entry);
  expect(entry).toHaveAttribute("href", "/workbench/agents/skills/official/manage");
  expect(screen.queryByRole("button", {name: "新建或导入官方技能"})).not.toBeInTheDocument();
});

it("keeps the existing maintenance workflow on a page with a link back to official templates", async () => {
  vi.mocked(skillRequest).mockImplementation(async (_scope,path)=>path.endsWith("/info")?{available:true,canInstallOfficial:true,canCreate:true,reason:""}:{items:[],nextCursor:""});
  render(<SkillLibraryPage expectedUserId="alice" category="official" maintenance/>);
  expect(screen.getByRole("heading",{name:"管理官方模板",level:1})).toBeVisible();
  expect(screen.getByRole("link",{name:"返回官方模板"})).toHaveAttribute("href", "/workbench/agents/skills/official");
  expect(await screen.findByRole("button",{name:"新建或导入官方技能"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:"安装官方模板"})).not.toBeInTheDocument();
  expect(screen.queryByRole("navigation",{name:"技能库分类"})).toBeNull();
  expect(vi.mocked(skillRequest).mock.calls.every(([,path])=>path!=="official/install")).toBe(true);
});

it("denies direct access to management without the maintainer capability", async () => {
  render(<SkillLibraryPage expectedUserId="alice" category="official" maintenance/>);
  expect(await screen.findByText("当前身份无权管理官方模板。")).toBeVisible();
  expect(screen.queryByRole("button", {name: "新建或导入官方技能"})).not.toBeInTheDocument();
});

it("manages personal skills without an organization or a modal", async () => {
  render(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  expect(await screen.findByRole("button", {name: "新建技能"})).toBeEnabled();
  expect(screen.getByRole("heading", {level: 1, name: "我的技能"})).toBeInTheDocument();
  expect(screen.getByRole("link", {name: "我的技能"})).toHaveAttribute("aria-current", "page");
  expect(within(screen.getByRole("navigation", {name: "面包屑"})).getByRole("link", {name: "AI工作台"})).toHaveAttribute("href", "/workbench/ai");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(vi.mocked(skillRequest).mock.calls.every(([scope, path]) => scope.userId === "alice" && !scope.organizationId && path.startsWith("personal"))).toBe(true);
});

it("reads official templates without an organization and shows an honest empty state", async () => {
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);
  expect(await screen.findByText("当前暂无可读取的官方模板")).toBeInTheDocument();
  expect(screen.getByText("暂无可用的官方模板。")).toBeInTheDocument();
  expect(screen.queryByRole("link", {name: "管理官方模板"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "新建技能"})).not.toBeInTheDocument();
  expect(vi.mocked(skillRequest).mock.calls.every(([, path]) => path.startsWith("official"))).toBe(true);
});

it("keeps the team category closed without a current organization", () => {
  render(<SkillLibraryPage expectedUserId="alice" category="team"/>);
  expect(screen.getByRole("heading", {name: "请先选择企业"})).toBeInTheDocument();
  expect(skillRequest).not.toHaveBeenCalled();
});

it.each([['official', '官方模板', '模板目录'], ['mine', '我的技能', '个人技能列表'], ['team', '团队技能', '团队技能列表']] as const)("identifies %s and keeps its toolbar subject to service permissions", async (category, title, directory) => {
  Object.assign(context, {effectiveOrganization: {id: 'org-a', name: '企业 A'}, selectionRequired: false});
  vi.mocked(skillRequest).mockImplementation(async (_scope, path) => path.endsWith('/info')
    ? {available: true, canInstallOfficial: false, canCreate: false, reason: ''}
    : path.endsWith('/admission') ? {policy: {allowPersonal: true, revision: '7'}, canConfigure: false}
    : {items: [], nextCursor: ''});
  render(<SkillLibraryPage expectedUserId="alice" category={category}/>);
  await waitFor(() => expect(screen.getByRole('button', {name: '刷新列表'})).toBeEnabled());
  expect(screen.getByRole('heading', {level: 1, name: title})).toBeInTheDocument();
  expect(screen.getByRole('heading', {level: 2, name: directory})).toBeInTheDocument();
  expect(screen.getByRole('link', {name: title})).toHaveAttribute('aria-current', 'page');
  const breadcrumbs = screen.getByRole("navigation", {name: "面包屑"});
  expect(within(breadcrumbs).getByRole("link", {name: "技能库"})).toHaveAttribute("href", "/workbench/agents/skills");
  expect(screen.queryByRole('button', {name: '新建技能'})).not.toBeInTheDocument();
  if (category === 'team') {
    expect(screen.getByText(/当前企业：企业 A/)).toBeInTheDocument();
    expect(screen.getByRole('button', {name: '待审批的个人提交'})).toBeDisabled();
    expect(screen.queryByRole('button', {name: '关闭个人技能准入'})).not.toBeInTheDocument();
    expect(screen.getByText('仅显示当前权限可读取的技能。')).toBeInTheDocument();
  }
  expect(vi.mocked(skillRequest).mock.calls.every(([, , , init]) => !init?.method || init.method === 'GET')).toBe(true);
});

it("uses current team permissions and removes the old request subtree during a switch", async () => {
  Object.assign(context, {effectiveOrganization: {id: "org-a", name: "企业 A"}, selectionRequired: false});
  const view = render(<SkillLibraryPage expectedUserId="alice" category="team"/>);
  expect(await screen.findByRole("button", {name: "待审批的个人提交"})).toBeDisabled();
  const oldSignals = vi.mocked(skillRequest).mock.calls.map(([, , , init]) => init?.signal).filter(Boolean);
  context.isSwitching = true;
  view.rerender(<SkillLibraryPage expectedUserId="alice" category="team"/>);
  expect(screen.queryByRole("button", {name: "新建技能"})).not.toBeInTheDocument();
  expect(oldSignals.every(signal => signal?.aborted)).toBe(true);
  Object.assign(context, {isSwitching: false, effectiveOrganization: {id: "org-b", name: "企业 B"}});
  view.rerender(<SkillLibraryPage expectedUserId="alice" category="team"/>);
  await waitFor(() => expect(vi.mocked(skillRequest).mock.calls.some(([scope, path]) => scope.organizationId === "org-b" && path === "organization/info")).toBe(true));
});

it("clears management when the logged-in identity differs from the server identity", async () => {
  const view = render(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  await screen.findByRole("button", {name: "新建技能"});
  context.user = {id: "bob"};
  view.rerender(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  expect(screen.getByRole("heading", {name: "登录身份已变化"})).toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "新建技能"})).not.toBeInTheDocument();
});

it("keeps personal management available when only the organization context fails", async () => {
  context.error = {code: "ORGANIZATION_ACCESS_REVOKED"};
  render(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  expect(await screen.findByRole("button", {name: "新建技能"})).toBeEnabled();
  expect(vi.mocked(skillRequest).mock.calls.every(([scope]) => !scope.organizationId)).toBe(true);
});

it("shows a service failure instead of an empty successful catalog", async () => {
  vi.mocked(skillRequest).mockRejectedValue(new Error("offline"));
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);
  expect(await screen.findByRole("alert")).toHaveTextContent("技能服务尚未配置或暂不可用");
  expect(screen.queryByText(/当前范围没有可读取的技能/)).not.toBeInTheDocument();
});

it("stops personal reads when authentication is lost", async () => {
  const view = render(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  await screen.findByRole("button", {name: "新建技能"});
  context.error = {code: "AUTHENTICATION_REQUIRED"};
  view.rerender(<SkillLibraryPage expectedUserId="alice" category="mine"/>);
  expect(screen.getByRole("heading", {name: "登录已失效"})).toBeInTheDocument();
  expect(screen.getByRole("link", {name: "重新登录"})).toHaveAttribute("href", "/login?returnTo=%2Fworkbench%2Fagents%2Fskills%2Fmine");
  expect(screen.queryByRole("button", {name: "新建技能"})).not.toBeInTheDocument();
});

it.each([["复制到本人", "personal/copy"], ["复制到当前企业", "organization/copy"]])("copies an official exact version through the existing %s action", async (label, path) => {
  Object.assign(context, {effectiveOrganization: {id: "org-a", name: "企业 A"}, selectionRequired: false});
  const item: SkillProjection = {
    version: {skill: {id: "11111111-1111-4111-8111-111111111111", owner: {kind: "PLATFORM", id: "official"}, creator: "maintainer", headVersion: 2, revision: 4, createdAt: "2026-10-17T00:00:00Z", updatedAt: "2026-10-17T00:00:00Z"}, version: 2,
      package: {name: "official-method", description: "Official method", digest: "a".repeat(64), files: []}, state: "ENABLED", visibility: "SHARED", allowCopy: true, allowExport: true, createdAt: "2026-10-17T00:00:00Z"},
    canEdit: false, canPublish: false, canUse: true, canCopy: true, canExport: true,
  };
  vi.mocked(skillRequest).mockImplementation(async (_scope, requestPath) => requestPath.endsWith("/info") ? {available: true, canInstallOfficial: false, canCreate: requestPath === "organization/info", reason: ""}
    : requestPath.endsWith("/versions/2") ? item : requestPath.endsWith("/versions") ? {items: [item.version]}
    : requestPath.endsWith("/copy") ? {} : {items: [item], nextCursor: ""});
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);
  fireEvent.click(await screen.findByText("official-method"));
  fireEvent.click(await screen.findByRole("button", {name: label}));
  await waitFor(() => expect(vi.mocked(skillRequest).mock.calls.some(([, requestPath]) => requestPath === path)).toBe(true));
  const call = vi.mocked(skillRequest).mock.calls.find(([, requestPath]) => requestPath === path)!;
  expect(call[0]).toEqual({userId: "alice", organizationId: "org-a"});
  expect(call[3]?.method).toBe("POST");
  expect(call[3]?.headers).toHaveProperty("Idempotency-Key", expect.any(String));
  expect(JSON.parse(String(call[3]?.body))).toEqual({source: {kind: "skill-version-v1", id: item.version.skill.id, ownerKind: "PLATFORM", ownerId: "official", version: 2, digest: "a".repeat(64), policyVersion: "skill-method-v1"}, allowCopy: false, allowExport: false});
});

it("keeps an unknown copy recoverable after closing the detail dialog", async () => {
  Object.assign(context, {effectiveOrganization: {id:"org-a",name:"企业 A"},selectionRequired:false});
  const item: SkillProjection = {version:{skill:{id:"11111111-1111-4111-8111-111111111111",owner:{kind:"PLATFORM",id:"official"},creator:"maintainer",headVersion:1,revision:1,createdAt:"2026-10-17T00:00:00Z",updatedAt:"2026-10-17T00:00:00Z"},version:1,package:{name:"retry-skill",description:"Official method",digest:"a".repeat(64),files:[]},state:"ENABLED",visibility:"SHARED",allowCopy:true,allowExport:true,createdAt:"2026-10-17T00:00:00Z"},canEdit:false,canPublish:false,canUse:true,canCopy:true,canExport:true};
  vi.mocked(skillRequest).mockImplementation(async (_scope,path)=>path.endsWith("/info")?{available:true,canInstallOfficial:false,canCreate:true,reason:""}:path.endsWith("/versions/1")?item:path.endsWith("/versions")?{items:[item.version]}:path.endsWith("/copy")?Promise.reject(new SkillError("OUTCOME_UNKNOWN",true)):{items:[item],nextCursor:""});
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);fireEvent.click(await screen.findByText("retry-skill"));
  const dialog=await screen.findByRole("dialog",{name:"retry-skill"});fireEvent.click(within(dialog).getByRole("button",{name:"复制到本人"}));
  await within(dialog).findByRole("button",{name:"核实原操作"});fireEvent(dialog,new Event("cancel",{cancelable:true}));
  const retry=screen.getByRole("button",{name:"核实原操作"});expect(retry).toHaveFocus();fireEvent.click(retry);
  await waitFor(()=>expect(vi.mocked(skillRequest).mock.calls.filter(([,path])=>path==="personal/copy")).toHaveLength(2));
  const writes=vi.mocked(skillRequest).mock.calls.filter(([,path])=>path==="personal/copy");expect(writes[0][3]?.headers).toEqual(writes[1][3]?.headers);
});
it.each(["SKILL_FORBIDDEN","SKILL_NOT_FOUND","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"])("removes prior skill details when version access fails with %s", async code => {
  Object.assign(context, {effectiveOrganization:{id:"org-a",name:"企业 A"},selectionRequired:false});
  const item: SkillProjection = {version:{skill:{id:"11111111-1111-4111-8111-111111111111",owner:{kind:"PLATFORM",id:"official"},creator:"maintainer",headVersion:2,revision:1,createdAt:"2026-10-17T00:00:00Z",updatedAt:"2026-10-17T00:00:00Z"},version:1,package:{name:"permission-skill",description:"Private skill text",digest:"a".repeat(64),files:[]},state:"ENABLED",visibility:"SHARED",allowCopy:true,allowExport:true,createdAt:"2026-10-17T00:00:00Z"},canEdit:false,canPublish:false,canUse:true,canCopy:true,canExport:true};
  vi.mocked(skillRequest).mockImplementation(async (_scope,path)=>path.endsWith("/info")?{available:true,canInstallOfficial:false,canCreate:true,reason:""}:path.endsWith("/versions/2")?Promise.reject(new SkillError(code)):path.endsWith("/versions/1")?item:path.endsWith("/versions")?{items:[item.version,{...item.version,version:2}]}:{items:[item],nextCursor:""});
  render(<SkillLibraryPage expectedUserId="alice" category="official"/>);fireEvent.click(await screen.findByText("permission-skill"));
  const dialog=await screen.findByRole("dialog",{name:"permission-skill"});fireEvent.change(within(dialog).getByLabelText("已保存版本"),{target:{value:"2"}});
  const alert = await screen.findByRole("alert");await waitFor(() => expect(alert).toHaveFocus());expect(screen.queryByRole("dialog",{name:"permission-skill"})).not.toBeInTheDocument();expect(screen.queryByText("Private skill text")).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"复制到本人"})).not.toBeInTheDocument();
});

it.each([[false, "page"], ["unavailable", "page"], [false, "dialog"], ["unavailable", "dialog"]])("hides organization copy when organization/info canCreate is %s in %s", async (allowed, presentation) => {
  Object.assign(context, {effectiveOrganization: {id: "org-a", name: "企业 A"}, selectionRequired: false, permissions: ["workbench.agent.read"]});
  const item = {
    version: {skill: {id: "11111111-1111-4111-8111-111111111111", owner: {kind: "PLATFORM", id: "official"}, creator: "maintainer", headVersion: 1, revision: 1, createdAt: "2026-10-17T00:00:00Z", updatedAt: "2026-10-17T00:00:00Z"}, version: 1,
      package: {name: "readable-official", description: "Official method", digest: "a".repeat(64), files: []}, state: "ENABLED", visibility: "SHARED", allowCopy: true, allowExport: true, createdAt: "2026-10-17T00:00:00Z"},
    canEdit: false, canPublish: false, canUse: true, canCopy: true, canExport: true,
  };
  vi.mocked(skillRequest).mockImplementation(async (_scope, path) => {
    if (path === "organization/info" && allowed === "unavailable") throw new Error("organization unavailable");
    return path.endsWith("/info") ? {available: true, canInstallOfficial: false, canCreate: false, reason: ""}
      : path === "organization/admission" ? {policy: {allowPersonal: false, revision: "0"}, canConfigure: false}
      : path.startsWith("organization") ? {items: [], nextCursor: ""}
      : path.endsWith("/versions/1") ? item : path.endsWith("/versions") ? {items: [item.version]}
      : {items: [item], nextCursor: ""};
  });
  render(presentation === "page" ? <SkillLibraryPage expectedUserId="alice" category="official"/> : <SkillManagerTrigger scope={{userId: "alice", organizationId: "org-a"}} space="organization"/>);
  if (presentation === "dialog") {
    fireEvent.click(screen.getByRole("button", {name: "团队技能"}));
    fireEvent.click(await screen.findByRole("button", {name: "官方模板"}));
  }
  fireEvent.click(await screen.findByText("readable-official"));
  if (presentation === "page") expect(await screen.findByRole("button", {name: "复制到本人"})).toBeEnabled();
  else await screen.findByRole("dialog", {name: "readable-official"});
  expect(screen.queryByRole("button", {name: "复制到当前企业"})).not.toBeInTheDocument();
});
