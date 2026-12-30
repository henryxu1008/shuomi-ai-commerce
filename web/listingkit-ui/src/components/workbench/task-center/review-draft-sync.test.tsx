import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {contentProposalFixture} from "@/test/product-content-review-fixture";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {ProductTitleReviewError} from "@/lib/api/product-title-review-client";
import {ProposalSession} from "./review-session";
import {ReviewDraftSyncProvider} from "./review-draft-sync";
import type {ReviewDraftInput, ReviewDraftView} from "@/lib/api/product-review-draft";

const mock = vi.hoisted(()=>({send:vi.fn(),read:vi.fn(),write:vi.fn(),member:"member-a",org:"org-a",user:"owner"}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
  user:{id:mock.user},effectiveOrganization:{id:mock.org},effectiveMemberId:mock.member,
  roles:["admin"],permissions:["listingkit.admin.write"],
})}));
vi.mock("@/lib/api/product-review-draft",()=>({requestReviewDraft:mock.send}));
vi.mock("@/lib/api/product-title-review-client",async original=>({...await original<object>(),
  fetchProductTitleProposal:mock.read,decideProductTitleProposal:mock.write,applyProductTitleProposal:mock.write}));
const proposal=titleProposalFixture();
const page=(open=true)=><QueryClientProvider client={new QueryClient()}><ReviewDraftSyncProvider>
  {open&&<ProposalSession proposalId={proposal.proposal_id} userId={mock.user} organizationId={mock.org} scope="test"
    roles={["admin"]} permissions={["listingkit.admin.write"]} onDenied={vi.fn()} onLocked={vi.fn()} onChanged={vi.fn()}/>}
</ReviewDraftSyncProvider></QueryClientProvider>;
const input=(value:string)=>fireEvent.change(screen.getByRole("textbox"),{target:{value}});
const begin=async(value:string)=>{fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));input(value)};
const connect=()=>act(()=>{window.dispatchEvent(new Event("online"))});
const writes=()=>mock.send.mock.calls.filter(([x])=>x.input.action!=="read");
const error=(status:number)=>new ProductTitleReviewError(status,status===409?"operation_conflict":"unavailable",
  {code:"unavailable",message:"",requestId:"",fieldErrors:[]},"unknown");
let server:ReviewDraftView;
let offline:boolean;
function exchange({input}: {input:ReviewDraftInput}){
  if(offline)throw error(503);
  if(input.action==="read")return server;
  if(input.draft_version!==server.draft_version)throw error(409);
  return server={draft_version:String(Number(server.draft_version)+1),mutation_id:input.mutation_id,
    ...(input.action==="save"?{values:input.values,scope:input.scope}:{})};
}
beforeEach(()=>{
  mock.org="org-a"; mock.member="member-a";mock.user="owner";
  server={draft_version:"0"};offline=false;
  vi.resetAllMocks();mock.read.mockResolvedValue(proposal);
  mock.send.mockImplementation(async arg=>exchange(arg));
});
afterEach(()=>{cleanup();localStorage.clear();expect(mock.write).not.toHaveBeenCalled()});

it("reopens the same private draft on a device with empty storage and clears it only by version",async()=>{
  const first=render(page());
  await begin("第一次输入");input("最终标题");
  await screen.findByText(/草稿已同步/);
  expect(writes()).toHaveLength(1);
  expect(writes()[0][0]).toMatchObject({userId:"owner",organizationId:"org-a",memberId:"member-a",
    proposalId:proposal.proposal_id,input:{action:"save",draft_version:"0",values:{title:"最终标题"}}});
  first.unmount();localStorage.clear();
  const second=render(page());
  expect(await screen.findByDisplayValue("最终标题")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));
  await waitFor(()=>expect(server.draft_version).toBe("2"));
  expect(server.values).toBeUndefined();
  second.unmount();localStorage.clear();render(page());
  await screen.findByRole("button",{name:"编辑标题"});
  expect(writes()).toHaveLength(2);
});

it("retains offline edits across close and drains only the authorized user's queue on reconnect",async()=>{
  const first=render(page());
  await begin("离线标题");offline=true;
  await screen.findByText(/等待同步/);
  first.unmount();mock.send.mockClear();
  mock.member="other";
  const other=render(page(false));offline=false;connect();
  await act(async()=>{await new Promise(r=>setTimeout(r,50))});
  expect(mock.send).not.toHaveBeenCalled();
  other.unmount();mock.member="member-a";
  render(page(false));connect();
  await waitFor(()=>expect(server.values).toEqual({title:"离线标题"}),{timeout:2500});
});

it("keeps an unseen remote version separate when an offline editor reconnects",async()=>{
  offline=true;
  render(page());
  await begin("离线的版本");
  server={draft_version:"3",mutation_id:crypto.randomUUID(),values:{title:"另一台电脑的新稿"}};
  offline=false;connect();
  expect(await screen.findByText(/另一台电脑的新稿/)).toBeVisible();
  expect(screen.getByText(/离线的版本/)).toBeVisible();
  expect(writes()).toHaveLength(0);
  fireEvent.click(screen.getByRole("button",{name:"使用服务器草稿"}));
  expect(await screen.findByDisplayValue("另一台电脑的新稿")).toBeVisible();
  expect(writes()).toHaveLength(0);
});

it("does not replay a lost acknowledgement or resurrect a draft another device cancelled",async()=>{
  render(page());
  await screen.findByRole("button",{name:"编辑标题"});
  mock.send.mockImplementationOnce(async arg=>{exchange(arg);throw error(503)});
  await begin("已送达");
  await waitFor(()=>expect(server.values?.title).toBe("已送达"));
  await screen.findByText(/等待同步/);
  connect();
  await screen.findByText(/草稿已同步/);
  expect(writes()).toHaveLength(1);
  server={draft_version:"2",mutation_id:crypto.randomUUID()};
  input("本页刚修改的文字");
  await screen.findByText(/另一台设备.*清除/,{},{timeout:2200});
  expect(server.values).toBeUndefined();
  expect(screen.getByText(/本页刚修改的文字/)).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"保留本机修改"}));
  await waitFor(()=>expect(server.values?.title).toBe("本页刚修改的文字"));
});

it("never fills a late response into a different membership or a changed proposal",async()=>{
  let release!:(view:ReviewDraftView)=>void;
  mock.send.mockImplementationOnce(()=>new Promise(resolve=>{release=resolve}));
  const first=render(page());
  await waitFor(()=>expect(mock.send).toHaveBeenCalled());
  mock.member="member-b";
  first.rerender(page());
  await screen.findByRole("button",{name:"编辑标题"});
  await act(async()=>release({draft_version:"4",values:{title:"原成员私有"}}));
  expect(screen.queryByDisplayValue("原成员私有")).toBeNull();
  expect(writes()).toHaveLength(0);
});

it("opens the server editor when a first cloud read was unavailable and the user has not typed",async()=>{
  offline=true;
  server={draft_version:"2",mutation_id:crypto.randomUUID(),values:{title:"其他浏览器修改"}};
  render(page());
  await screen.findByText(/等待同步/);
  offline=false;connect();
  expect(await screen.findByDisplayValue("其他浏览器修改")).toBeVisible();
  expect(writes()).toHaveLength(0);
});

it("serializes edits while a save is in flight and never fills an earlier acknowledgement",async()=>{
  render(page());
  await screen.findByRole("button",{name:"编辑标题"});
  let finish!:()=>void;
  mock.send.mockImplementationOnce(arg=>new Promise(resolve=>{finish=()=>resolve(exchange(arg))}));
  await begin("第一版");
  await waitFor(()=>expect(writes()).toHaveLength(1));
  input("第二版");input("第三版");
  await act(async()=>finish());
  expect(screen.getByRole("textbox")).toHaveValue("第三版");
  await screen.findByText(/草稿已同步/);
  expect(server.values).toEqual({title:"第三版"});
  expect(writes().map(([x])=>x.input.draft_version)).toEqual(["0","1"]);
});

it("syncs an offline cancellation without clearing another device's revision",async()=>{
  server={draft_version:"8",mutation_id:crypto.randomUUID(),values:{title:"原版本"}};
  const first=render(page());
  await screen.findByDisplayValue("原版本");
  offline=true;
  fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));
  await screen.findByText(/等待同步/);
  first.unmount();
  mock.send.mockClear(); // The offline clear was attempted, but never reached the server.
  server={draft_version:"9",mutation_id:crypto.randomUUID(),values:{title:"新版内容"}};
  offline=false;render(page());
  await screen.findByRole("button",{name:"使用服务器草稿"});
  expect(server.values?.title).toBe("新版内容");
  expect(writes()).toHaveLength(0);
});

it("restores the same multi-field scope including empty strings with no local copy",async()=>{
  mock.read.mockResolvedValue(contentProposalFixture());
  const first=render(page());
  fireEvent.click(await screen.findByRole("button",{name:"编辑内容"}));
  const [title,description]=screen.getAllByRole("textbox");
  fireEvent.change(title,{target:{value:"新标题"}});
  fireEvent.change(description,{target:{value:""}});
  await screen.findByText(/草稿已同步/);
  first.unmount();localStorage.clear();
  render(page());
  await screen.findByDisplayValue("新标题");
  expect(screen.getAllByRole("textbox")[1]).toHaveValue("");
  expect(server.scope).toBe("all");
});

it("does not publish a stale queued draft under a different user, company or membership",async()=>{
  const first=render(page());
  await begin("私人草稿");
  first.unmount();
  mock.send.mockClear();
  for(const name of ["user","org","member"] as const) {
    const before=mock[name];mock[name]="other";
    const other=render(page(false));connect();
    await act(async()=>{await Promise.resolve()});
    expect(mock.send).not.toHaveBeenCalled();
    other.unmount();mock[name]=before;
  }
  render(page(false));connect();
  await waitFor(()=>expect(server.values?.title).toBe("私人草稿"));
});

it("keeps the private draft and prevents untraceable submission when the browser cannot record the operation",async()=>{
  server={draft_version:"1",mutation_id:crypto.randomUUID(),values:{title:"已同步的修改"}};
  render(page());
  await screen.findByDisplayValue("已同步的修改");
  const quota=vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("quota")});
  try {
    fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
    expect(await screen.findByText(/未能记录本次操作/)).toBeVisible();
    expect(server.values?.title).toBe("已同步的修改");
  } finally {quota.mockRestore()}
});

it.each([true,false])("reconciles an offline record already retired by another open tab without resending (identical %s)",async same=>{
  render(page());
  await screen.findByRole("button",{name:"编辑标题"});
  offline=true;
  await begin("本窗口输入");
  await screen.findByText(/等待同步/);
  const [{input:prior}]=writes()[0];
  server={draft_version:"1",mutation_id:same?prior.mutation_id:crypto.randomUUID(),values:{title:same?"本窗口输入":"另一个窗口"}};
  localStorage.clear();
  offline=false;connect();
  if(same){
    expect(await screen.findByText(/草稿已同步/)).toBeVisible();
    expect(screen.getByRole("textbox")).toHaveValue("本窗口输入");
  }else{
    expect(await screen.findByRole("button",{name:"使用服务器草稿"})).toBeEnabled();
    expect(screen.getByText(/本窗口输入/)).toBeVisible();
    expect(screen.getByText(/另一个窗口/)).toBeVisible();
  }
  expect(writes()).toHaveLength(1);
});

it("never borrows an unrelated editor's in-flight change as a predecessor",async()=>{
  render(<QueryClientProvider client={new QueryClient()}><ReviewDraftSyncProvider>
    {["one","two"].map(scope=><ProposalSession proposalId={proposal.proposal_id} userId={mock.user} organizationId={mock.org}
      key={scope} scope={scope} roles={["admin"]} permissions={["listingkit.admin.write"]}
      onDenied={vi.fn()} onLocked={vi.fn()} onChanged={vi.fn()}/>)}
  </ReviewDraftSyncProvider></QueryClientProvider>);
  await waitFor(()=>expect(screen.getAllByRole("button",{name:"编辑标题"})).toHaveLength(2));
  screen.getAllByRole("button",{name:"编辑标题"}).forEach(button=>fireEvent.click(button));
  let finish!:()=>void;
  mock.send.mockImplementationOnce(arg=>new Promise(resolve=>{finish=()=>resolve(exchange(arg))}));
  const [a,b]=screen.getAllByRole("textbox");
  fireEvent.change(a,{target:{value:"第一个编辑区"}});
  await waitFor(()=>expect(writes()).toHaveLength(1));
  fireEvent.change(b,{target:{value:"第二个编辑区"}});
  await act(async()=>finish());
  await screen.findByRole("button",{name:"使用服务器草稿"});
  expect(server.values?.title).toBe("第一个编辑区");
  expect(writes()).toHaveLength(2);
});
