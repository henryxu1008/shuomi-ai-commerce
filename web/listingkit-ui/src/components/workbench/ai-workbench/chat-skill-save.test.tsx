import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {cleanup, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {afterEach, expect, it, vi} from "vitest";
import {AIWorkbenchError, requestAIWorkbench} from "@/lib/api/ai-workbench";
import type {AISkillAuthoringJob} from "@/lib/contracts/ai-workbench";
import {ChatSkillAuthoring, GeneralSkillAuthoring} from "./chat-skill-authoring";

vi.mock("@/lib/api/ai-workbench", async original => ({...await original<object>(), requestAIWorkbench: vi.fn()}));
const request = vi.mocked(requestAIWorkbench);
const scope = {userId:"user", organizationId:"org"};
const key = "11111111-1111-4111-8111-111111111111";
const revision = "22222222-2222-4222-8222-222222222222";
const ref = {id:"33333333-3333-4333-8333-333333333333", version:1, digest:"a".repeat(64)};
const draft = {name:"work", displayName:"生成时的名称", description:"整理", instructions:"原规则"};
const job: AISkillAuthoringJob = {key, generationKey:key, revision:key, state:"COMPLETE", purpose:"chat-text",
  requirement:"生成", billing:"committed", savePending:false, savedSkillId:null, draft};
const saved = {...job, savedSkillId:ref.id, savedSkill:ref};
const advanced = {...job, revision, generationKey:revision, draft:{...draft, instructions:"另一页的新规则"}};
const submitted = {...draft, displayName:"修改后的名称", instructions:"人工录入的重要规则"};
const time = "2026-10-11T00:00:00Z";
const version = {
  skill:{id:ref.id, owner:{kind:"USER",id:scope.userId}, creator:scope.userId, headVersion:2, revision:2, createdAt:time, updatedAt:time},
  version:ref.version, state:"ENABLED", visibility:"PRIVATE", allowCopy:false, allowExport:false, createdAt:time,
  package:{name:draft.name, description:draft.description, target:"chat-text", displayName:"准确版本的名称", digest:ref.digest, files:null},
};

afterEach(() => {cleanup(); request.mockReset(); vi.unstubAllGlobals();});

async function openEditor(options:{history?:boolean; recovery?:AISkillAuthoringJob[]} = {}) {
  const select = vi.fn();
  request.mockImplementation(async args => {
    if (args.route === "skill-authoring-list") return {drafts:[options.history ? saved : job], next:""};
    if (args.route === "skill-authoring-catalog") return {ready:false, skill:null};
    if (args.route === "skill-authoring-validate") return {valid:true};
    if (args.route === "skill-authoring-save-package") {
      if (options.recovery) throw new AIWorkbenchError("IDEMPOTENCY_CONFLICT");
      return saved;
    }
    if (args.route === "skill-authoring-save-recover") return options.recovery!.shift()!;
    throw new Error(args.route);
  });
  render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <GeneralSkillAuthoring scope={scope} conversation={key} memberId="member" authorizationKey="actor"
      onClose={vi.fn()} expectedVersion={null} expectedDigest={null} initialRequirement="" onUseTextSkill={select}/>
  </QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", {name:draft.displayName}));
  if (!options.history) {
    fireEvent.change(screen.getByLabelText("技能名称"), {target:{value:submitted.displayName}});
    fireEvent.change(screen.getByLabelText("正文"), {target:{value:submitted.instructions}});
    const submit = screen.getByRole("button", {name:"保存并在 Chat 启用"});
    await waitFor(() => expect(submit).toBeEnabled());
    fireEvent.click(submit);
    expect(request).toHaveBeenCalledWith(expect.objectContaining({
      route:"skill-authoring-save-package", key:expect.any(String), body:{revision:key, draft:submitted},
    }));
  }
  return select;
}

async function recover() {
  fireEvent.click(await screen.findByRole("button", {name:"核实原保存"}));
  expect(request).toHaveBeenCalledWith(expect.objectContaining({route:"skill-authoring-save-recover",
    path:`chat/conversations/${key}/skill-authoring/${key}/recover-save`}));
}

it.each(["history","turn","turn-refresh","pending"] as const)("keeps manual title edits when an existing save is found through %s", async entry => {
  const title: AISkillAuthoringJob = {...job, purpose:undefined};
  const stored = {...title, savedSkillId:ref.id};
  const history = entry === "history" || entry === "pending";
  let checks = 0;
  request.mockImplementation(async args => {
    if (args.route === "skill-authoring-list") return {drafts:[title], next:""};
    if (args.route === "skill-authoring-save-package") throw new AIWorkbenchError("IDEMPOTENCY_CONFLICT");
    if (args.route === "skill-authoring-save-recover") {
      if (++checks === 1 && entry === "pending") return {...title,savePending:true};
      return stored;
    }
    return {valid:true};
  });
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}});
  const tree = (current?:AISkillAuthoringJob) => <QueryClientProvider client={client}>
    <ChatSkillAuthoring scope={scope} conversation={key} initialJob={current} authorizationKey="actor"/>
  </QueryClientProvider>;
  const page = render(tree(history ? undefined : title));
  if (history) fireEvent.click(await screen.findByRole("button", {name:draft.displayName}));
  fireEvent.change(screen.getByLabelText("正文"), {target:{value:submitted.instructions}});
  if (entry === "turn-refresh") {
    page.rerender(tree(stored));
  } else {
    const submit = screen.getByRole("button", {name:"保存到我的技能"});
    await waitFor(() => expect(submit).toBeEnabled());
    fireEvent.click(submit);
    await recover();
    if (entry === "pending") {
      await screen.findByLabelText("未应用的编辑");
      await recover();
    }
  }
  await screen.findByText(/已保存到我的技能/);
  expect(screen.getByLabelText<HTMLTextAreaElement>("未应用的编辑").value).toContain(submitted.instructions);
  expect(screen.queryByRole("button",{name:"保存到我的技能"})).toBeNull();
  expect(screen.queryByRole("button",{name:"在 Chat 中使用"})).toBeNull();
  fireEvent.click(screen.getByRole("button", {name:"已取回编辑，清除这份副本"}));
  expect(screen.queryByLabelText("未应用的编辑")).toBeNull();
  expect(screen.getByText(/已保存到我的技能/)).toBeVisible();
  expect(request.mock.calls.filter(([args]) => args.route === "skill-authoring-save-package")).toHaveLength(entry === "turn-refresh" ? 0 : 1);
});

it("keeps editing the same revision when the original save was never accepted", async () => {
  await openEditor({recovery:[job]});
  await recover();
  expect(await screen.findByLabelText("正文")).toHaveValue(submitted.instructions);
  expect(screen.getByLabelText("技能名称")).toHaveValue(submitted.displayName);
  expect(screen.queryByLabelText("未应用的编辑")).toBeNull();
  expect(request.mock.calls.filter(([args]) => args.route === "skill-authoring-save-package")).toHaveLength(1);
});

it.each(["advanced", "saved", "pending"] as const)("preserves the user's edits after recovering a save that is %s elsewhere", async status => {
  const recovery = status === "pending" ? [{...job,savePending:true}, saved] : [status === "saved" ? saved : advanced];
  await openEditor({recovery});
  await recover();
  const copy = await screen.findByLabelText<HTMLTextAreaElement>("未应用的编辑");
  expect(copy.value).toContain(submitted.displayName);
  expect(copy.value).toContain(submitted.instructions);
  expect(copy).toHaveAttribute("readonly");
  if (status === "pending") {
    await recover();
    await screen.findByText(/已保存到我的技能/);
    expect(screen.getByLabelText<HTMLTextAreaElement>("未应用的编辑").value).toContain(submitted.instructions);
  }
  expect(screen.queryByRole("button", {name:"保存并在 Chat 启用"})).toBeNull();
  fireEvent.click(screen.getByRole("button", {name:"已取回编辑，清除这份副本"}));
  if (status === "advanced") expect(screen.getByLabelText("正文")).toHaveValue(advanced.draft.instructions);
  else await waitFor(() => expect(screen.getByRole("button", {name:"在 Chat 中使用"})).toBeEnabled());
  expect(request.mock.calls.filter(([args]) => args.route === "skill-authoring-save-package")).toHaveLength(1);
  expect(request.mock.calls.some(([args]) => args.route === "skill-authoring-start")).toBe(false);
});

it("selects the confirmed edited name and exact saved reference after a direct save", async () => {
  const select = await openEditor();
  fireEvent.click(await screen.findByRole("button", {name:"在 Chat 中使用"}));
  await waitFor(() => expect(select).toHaveBeenCalledWith({...ref, name:submitted.displayName}));
});

it.each(["history","recovery","unavailable","different-owner","different-version","different-digest"])(
  "uses only the exact personal version for the %s selection label", async scenario => {
    const current = structuredClone(version);
    if (scenario === "different-owner") current.skill.owner.id = "another";
    if (scenario === "different-version") current.version++;
    if (scenario === "different-digest") current.package.digest = "b".repeat(64);
    const read = vi.fn(async () => scenario === "unavailable" ? Response.json({code:"SKILL_FORBIDDEN"},{status:403}) :
      Response.json({version:current,canEdit:true,canUse:true,canPublish:false,canCopy:false,canExport:false}));
    vi.stubGlobal("fetch",read);
    const select = await openEditor(scenario === "recovery" ? {recovery:[saved]} : {history:true});
    if (scenario === "recovery") {
      await recover();
      fireEvent.click(await screen.findByRole("button", {name:"已取回编辑，清除这份副本"}));
    }
    const use = await screen.findByRole("button", {name:"在 Chat 中使用"});
    await waitFor(() => expect(use).toBeEnabled());
    fireEvent.click(use);
    const name = ["history","recovery"].includes(scenario) ? version.package.displayName : "个人文字技能";
    await waitFor(() => expect(select).toHaveBeenCalledWith({...ref, name}));
    expect(read).toHaveBeenCalledWith(`/api/workbench/skills/personal/${ref.id}/versions/1`,expect.anything());
    expect(read).toHaveBeenCalledTimes(1);
  });
