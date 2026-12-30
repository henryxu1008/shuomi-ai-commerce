import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {ImageTextCopy} from "./image-text-copy";
import {contentProposalFixture} from "@/test/product-content-review-fixture";
import {parseProductTitleProposal} from "@/lib/api/product-title-review";
import {ProductTitleReviewError} from "@/lib/api/product-title-review-client";

const f=vi.hoisted(()=>({read:vi.fn(),decide:vi.fn(),receipt:vi.fn(),panel:vi.fn(),context:{effectiveMemberId:"m1",roles:[] as string[],permissions:["local_agent.write","listingkit.admin.write"]}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>f.context}));
vi.mock("@/lib/api/product-title-review-client",async original=>({...await original<typeof import("@/lib/api/product-title-review-client")>(),fetchProductTitleProposal:f.read,decideProductTitleProposal:f.decide,readProductReviewReceipt:f.receipt}));
vi.mock("./product-agent-panel",()=>({ProductAgentPanel:(props:unknown)=>{f.panel(props);return <p>原文本确认与执行入口</p>}}));
function proposal(state="accepted",language="en",title="Fabric storage box"){
 const p=contentProposalFixture(),selection={targetLanguage:language,title:true,sellingPoints:true};
 const values=[{field:"title",value:title},{field:"selling_points",value:'["Holds everyday items"]'}];
 return parseProductTitleProposal({...p,state,revision:"2",content:{...p.content,selection,before:values,after:values},execution:{...p.execution,ContentSelection:selection}})!;
}
const p=proposal();
const base={scope:{userId:"owner",organizationId:"B",kind:"acquisition" as const,contextId:p.proposal_id},source:{ContextKind:"acquisition" as const,ProductID:p.input.product_key,OperationID:p.proposal_id,OriginalPublicationID:"publication",OriginalVersion:"1",EffectiveVersion:"1"},language:"en",templateKey:"template:1",taskIds:["detail"],disabled:false};
const storage=`image-text:owner:B:acquisition:${p.proposal_id}:1:template:1:en`;
beforeEach(()=>{Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async (_key:string,_opts:LockOptions,action:LockGrantedCallback<unknown>)=>action({} as Lock)}});vi.clearAllMocks();localStorage.clear();f.context.effectiveMemberId="m1";f.context.permissions=["local_agent.write","listingkit.admin.write"];f.read.mockReset().mockResolvedValue(p);f.decide.mockReset().mockResolvedValue({});f.receipt.mockReset().mockResolvedValue({proposal_id:p.proposal_id,found:false})});
afterEach(()=>{cleanup();vi.restoreAllMocks();localStorage.clear()});
// The proposal summary can render before draft recovery makes its controls usable.
function reviewControl(name:"接受提案"|"编辑内容"|"确认目标语言图片文案"){
 return waitFor(()=>{
  const control=screen.getByRole(name==="确认目标语言图片文案"?"checkbox":"button",{name});
  expect(control).toBeEnabled();
  return control;
 });
}
async function read(){fireEvent.change(screen.getByRole("combobox",{name:"图片文字方式"}),{target:{value:"reviewed"}});fireEvent.change(screen.getByLabelText("文案审核编号"),{target:{value:p.proposal_id}});fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));await screen.findByText("本次图片文案 · 最多两条")}
it("freezes only an exact accepted Review reference after explicit human confirmation, with no product Apply",async()=>{
 const changed=vi.fn();const view=render(<ImageTextCopy {...base} onChange={changed}/>);await read();
 expect(screen.getByText("目标语言：英语（en）")).toBeVisible();
 await reviewControl("编辑内容");
 expect(screen.queryByRole("button",{name:/^(应用|采用)到(标准)?商品$/})).toBeNull();
 expect(f.decide).not.toHaveBeenCalled();
 fireEvent.click(await reviewControl("确认目标语言图片文案"));
 expect(changed).toHaveBeenLastCalledWith({mode:"reviewed",review:{proposalId:p.proposal_id,revision:"2"},taskIds:["detail"]});
 view.rerender(<ImageTextCopy {...base} taskIds={["detail","main"]} onChange={changed}/>);
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).not.toBeChecked();
 expect(f.read).toHaveBeenCalledTimes(1);
});
it.each(["pending","wrong-language","too-long","automatic"])("blocks %s copy without truncation or source-language fallback",async kind=>{
 let value=proposal(kind==="pending"?"pending":"accepted",kind==="wrong-language"?"zh":"en",kind==="too-long"?"x".repeat(33):"Fabric storage box");
 if(kind==="automatic")value={...value,execution_mode:{...value.execution_mode!,mode:"auto_approve"}};
 f.read.mockResolvedValue(value);render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
 expect(f.panel).not.toHaveBeenCalled();expect(f.decide).not.toHaveBeenCalled();
});
it("confirms a text-task subset while keeping the main picture text-free",async()=>{
 const changed=vi.fn();render(<ImageTextCopy {...base} taskIds={["main","detail"]} taskLabels={{main:"标准主图",detail:"详情图"}} onChange={changed}/>);await read();
 fireEvent.click(screen.getByRole("checkbox",{name:"使用文字 标准主图"}));
 fireEvent.click(await reviewControl("确认目标语言图片文案"));
 expect(changed).toHaveBeenLastCalledWith({mode:"reviewed",review:{proposalId:p.proposal_id,revision:"2"},taskIds:["detail"]});
 fireEvent.click(screen.getByRole("checkbox",{name:"使用文字 详情图"}));
 expect(changed).toHaveBeenLastCalledWith(null);
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).not.toBeChecked();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
});
it("keeps ordinary member review permissions and allows explicit text-free images",async()=>{
 f.context.permissions=["local_agent.write"];f.read.mockResolvedValue(proposal("pending"));const changed=vi.fn();render(<ImageTextCopy {...base} onChange={changed}/>);await read();
 await reviewControl("编辑内容");
 expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
 expect(screen.queryByRole("button",{name:"拒绝提案"})).toBeNull();
 expect(screen.getByText(/须由已有审核权限的成员接受/)).toBeVisible();
 fireEvent.change(screen.getByRole("combobox",{name:"图片文字方式"}),{target:{value:"none"}});
 expect(changed).toHaveBeenLastCalledWith({mode:"none"});expect(f.decide).not.toHaveBeenCalled();
});
it("retains the original review command on UNKNOWN and permits only same-key explicit retry after a read",async()=>{
 f.read.mockResolvedValue(proposal("pending"));f.decide.mockRejectedValue(new ProductTitleReviewError(503,"UNKNOWN",{code:"UNKNOWN",message:"unknown",requestId:"",fieldErrors:[],outcome:"unknown"},"unknown"));
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 const accept=await reviewControl("接受提案");fireEvent.click(accept);
 await waitFor(()=>expect(f.decide).toHaveBeenCalledTimes(1));
 const raw=localStorage.getItem(storage+":review");expect(JSON.parse(raw!)).toMatchObject({memberId:"m1"});
 const verify=await screen.findByRole("button",{name:"核实原审核操作"});fireEvent.click(verify);
 const button=await retry();expect(f.decide).toHaveBeenCalledTimes(1);fireEvent.click(button);
 await waitFor(()=>expect(f.decide).toHaveBeenCalledTimes(2));
 expect(f.decide.mock.calls[1]).toEqual(f.decide.mock.calls[0]);expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(screen.getByRole("combobox",{name:"图片文字方式"})).toBeDisabled();
});

it("archives the exact rejected translation before allowing an explicit new confirmation",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 fireEvent.change(screen.getByRole("combobox",{name:"图片文字方式"}),{target:{value:"reviewed"}});
 const translate=await screen.findByRole("button",{name:"翻译商品文案"});
 await waitFor(()=>expect(translate).toBeEnabled());
 fireEvent.click(translate);
 await waitFor(()=>expect(f.panel).toHaveBeenCalled());
 const start={expectedModeRevision:"0",targetPlatform:"product",manualReviewOnly:true,contentSelection:{targetLanguage:"en",title:true,sellingPoints:true}};
 await act(async()=>f.panel.mock.lastCall![0].imageTranslation.persist(p.proposal_id,start));
 const raw=localStorage.getItem(storage+":request");expect(raw).toBeTruthy();
 await act(async()=>f.panel.mock.lastCall![0].imageTranslation.reset());
 expect(localStorage.getItem(storage+":request")).toBeNull();
 expect(localStorage.getItem(storage+":request-history:"+p.proposal_id)).toBe(raw);
 expect(f.decide).not.toHaveBeenCalled();
});

const other="33333333-3333-4333-8333-333333333333";
const command={memberId:"m1",key:"22222222-2222-4222-8222-222222222222",proposalId:p.proposal_id,body:{action:"accept",expected_revision:"2"}};
const verify=()=>screen.findByRole("button",{name:"核实原审核操作"});
const retry=()=>screen.findByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/});
function restore(body:unknown=command.body){
 const raw=JSON.stringify({...command,body});
 localStorage.setItem(storage+":proposal",other);
 localStorage.setItem(storage+":review",raw);
 f.read.mockImplementation(async ({proposalId})=>proposalId===other?{...proposal("pending","en","Navy plate"),proposal_id:other}:proposal("pending","en","Ivory plate"));
 const view=render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 return {raw,view};
}
it.each(["accept","reject","edit"])("recovers %s on A instead of the last proposal B and submits only after an explicit retry",async action=>{
 const body={action,expected_revision:"2",...(action==="edit"?{content:[{field:"title",value:"New plate"},{field:"selling_points",value:'["Holds everyday items"]'}]}:{})};
 restore(body);
 const verifyButton=await verify();
 expect(screen.getByLabelText("文案审核编号")).toHaveValue(p.proposal_id);
 expect(screen.getByLabelText("文案审核编号")).toBeDisabled();
 fireEvent.click(verifyButton);
 const button=await retry();
 expect(screen.getAllByText("Ivory plate").length).toBeGreaterThan(0);
 expect(screen.queryByText("Navy plate")).toBeNull();
 expect(screen.getByText(new RegExp("原操作.*"+({accept:"接受",reject:"拒绝",edit:"编辑"}[action])))).toBeVisible();
 expect(button).toHaveAccessibleName(({accept:"重试接受译文",reject:"重试拒绝译文",edit:"重试保存原编辑"}[action]));
 if(action==="edit")expect(screen.getAllByText("New plate")[0]).toBeVisible();
 expect(f.read.mock.calls.map(([r])=>r.proposalId)).toEqual([p.proposal_id]);
 expect(f.receipt).toHaveBeenCalledWith(expect.objectContaining({proposalId:p.proposal_id,idempotencyKey:command.key,input:body,userId:"owner",organizationId:"B"}));
 expect(f.receipt.mock.invocationCallOrder[0]).toBeLessThan(f.read.mock.invocationCallOrder[0]);
 expect(f.decide).not.toHaveBeenCalled();
 fireEvent.click(button);
 await waitFor(()=>expect(f.decide).toHaveBeenCalledTimes(1));
 expect(f.decide.mock.calls[0][0]).toMatchObject({proposalId:p.proposal_id,idempotencyKey:command.key,input:body});
});
it.each(["read-only","busy","stale-response","wrong-language","missing","other-member"])("never resubmits on %s while verifying an unresolved decision",async problem=>{
 const {raw,view}=restore();
 if(problem==="read-only")f.context.permissions=["local_agent.write"];
 if(problem==="busy")view.rerender(<ImageTextCopy {...base} disabled onChange={vi.fn()}/>);
 if(problem==="stale-response")f.read.mockResolvedValue({...proposal("pending"),proposal_id:other});
 if(problem==="wrong-language")f.read.mockResolvedValue(proposal("pending","ja"));
 if(problem==="missing")f.read.mockRejectedValue(new Error("lost"));
 if(problem==="other-member"){
  f.context.permissions=["local_agent.write"];
  localStorage.setItem(storage+":review",JSON.stringify({...command,body:{action:"edit",expected_revision:"2",content:[{field:"title",value:"New plate"},{field:"selling_points",value:'["Holds everyday items"]'}]}}));
  f.read.mockResolvedValue({...proposal("pending"),owner:"different"});
 }
 const button=await verify();expect(button).toBeEnabled();
 fireEvent.click(button);
 await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(1));
 await waitFor(()=>expect(button).toBeEnabled());
 expect(screen.queryByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/})).toBeNull();
 expect(f.decide).not.toHaveBeenCalled();
 if(problem!=="other-member")expect(localStorage.getItem(storage+":review")).toBe(raw);
});
it("archives a superseded original revision after a read and requires a fresh human choice",async()=>{
 const {raw}=restore();
 f.read.mockResolvedValue({...proposal("accepted"),revision:"3"});
 fireEvent.click(await verify());
 await waitFor(()=>expect(localStorage.getItem(storage+":review")).toBeNull());
 expect(localStorage.getItem(storage+":review-history:"+command.key)).toBe(raw);
 expect(screen.getByText(/修订已变化/)).toBeVisible();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).not.toBeChecked();
 expect(f.decide).not.toHaveBeenCalled();
});
it("does not submit if the proposal moves while waiting to retry",async()=>{
 restore();
 fireEvent.click(await verify());
 const button=await retry();
 f.read.mockResolvedValue({...proposal("pending","en","Navy plate"),revision:"3"});
 fireEvent.click(button);
 await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(2));
 expect(f.decide).not.toHaveBeenCalled();
});
it("rechecks permission inside the lock and keeps the exact intent",async()=>{
 const {raw,view}=restore();
 fireEvent.click(await verify());
 const button=await retry();
 let grant!:()=>void;
 vi.spyOn(navigator.locks,"request").mockImplementationOnce(async(_name,_opts,action)=>new Promise(resolve=>{grant=()=>resolve(action({} as Lock))}));
 fireEvent.click(button);
 await waitFor(()=>expect(grant).toBeTypeOf("function"));
 f.context.permissions=["local_agent.write"];
 view.rerender(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 await act(async()=>grant());
 expect(f.decide).not.toHaveBeenCalled();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
});
it("a second tab's unverified decision displaces the local proposal and invalidates image confirmation",async()=>{
 const changed=vi.fn();
 render(<ImageTextCopy {...base} onChange={changed}/>);
 await read();
 fireEvent.click(await reviewControl("确认目标语言图片文案"));
 expect(changed.mock.lastCall?.[0]).not.toBeNull();
 localStorage.setItem(storage+":review",JSON.stringify({...command,proposalId:other}));
 act(()=>{window.dispatchEvent(new StorageEvent("storage",{key:storage+":review"}))});
 await verify();
 expect(screen.getByLabelText("文案审核编号")).toHaveValue(other);
 expect(screen.queryByText("本次图片文案 · 最多两条")).toBeNull();
 expect(changed).toHaveBeenLastCalledWith(null);
 expect(f.decide).not.toHaveBeenCalled();
});
it("a late decision cannot clear a replacement pending in another tab",async()=>{
 f.read.mockResolvedValue(proposal("pending"));
 let complete!:(p:unknown)=>void;
 f.decide.mockImplementationOnce(()=>new Promise(resolve=>{complete=resolve}));
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 await read();fireEvent.click(await reviewControl("接受提案"));
 await waitFor(()=>expect(f.decide).toHaveBeenCalledTimes(1));
 const next=JSON.stringify({...command,proposalId:other});localStorage.setItem(storage+":review",next);
 await act(async()=>complete(proposal("accepted")));
 expect(localStorage.getItem(storage+":review")).toBe(next);
 expect(screen.queryByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/})).toBeNull();
});

it.each(["different-org","different-publication","revoked-agent","unavailable-lock"])("blocks retry when original context is %s",async reason=>{
 const {raw}=restore();
 const original=proposal("pending");
 const execution=original.execution!;
 if(reason==="different-org")f.read.mockResolvedValue({...original,execution:{...execution,scope:{...execution.scope,OrganizationID:"C"}}});
 if(reason==="different-publication")f.read.mockResolvedValue({...original,execution:{...execution,binding:{...execution.binding,PublicationID:"another"}}});
 if(reason==="revoked-agent")f.context.permissions=["listingkit.admin.write"];
 if(reason==="unavailable-lock")Object.defineProperty(navigator,"locks",{configurable:true,value:undefined});
 const button=await verify();
 fireEvent.click(button);
 await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(1));
 await waitFor(()=>expect(button).toBeEnabled());
 expect(screen.queryByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/})).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(f.decide).not.toHaveBeenCalled();
});
it("does not retry or show a stale read if the pending request changes in flight",async()=>{
 restore();
 let complete!:(p:unknown)=>void;
 f.read.mockImplementationOnce(()=>new Promise(resolve=>{complete=resolve}));
 fireEvent.click(await verify());
 await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(1));
 const next=JSON.stringify({...command,proposalId:other});
 localStorage.setItem(storage+":review",next);
 await act(async()=>complete(proposal("pending")));
 expect(screen.getByLabelText("文案审核编号")).toHaveValue(other);
 expect(screen.queryByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/})).toBeNull();
 expect(screen.queryByText("本次图片文案 · 最多两条")).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBe(next);
});
it("does not replace or clear a concurrent translation request",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 fireEvent.change(screen.getByRole("combobox",{name:"图片文字方式"}),{target:{value:"reviewed"}});
 const translate=await screen.findByRole("button",{name:"翻译商品文案"});
 await waitFor(()=>expect(translate).toBeEnabled());
 fireEvent.click(translate);
 await waitFor(()=>expect(f.panel).toHaveBeenCalled());
 const start={expectedModeRevision:"0",targetPlatform:"product",manualReviewOnly:true,contentSelection:{targetLanguage:"en",title:true,sellingPoints:true}};
 const get=()=>f.panel.mock.lastCall![0].imageTranslation;
 expect(get().storageKey).toBe(storage+":request");
 await act(async()=>get().persist(p.proposal_id,start));
 await act(async()=>get().persist(p.proposal_id,start));
 expect(()=>get().persist(p.proposal_id,{...start,expectedModeRevision:"3"})).toThrow();
 const next=JSON.stringify({key:other,start});
 localStorage.setItem(storage+":request",next);
 expect(()=>get().persist(p.proposal_id,start)).toThrow();
 expect(()=>get().reset()).toThrow();
 expect(localStorage.getItem(storage+":request")).toBe(next);
});
it("restores the current owner receipt after explicit retry and keeps human confirmation separate",async()=>{
 const {raw}=restore();
 fireEvent.click(await verify());
 const button=await retry();
 const accepted={...proposal("accepted","en","Ivory plate"),revision:"3"};
 f.decide.mockResolvedValue(accepted);
 f.read.mockResolvedValueOnce(proposal("pending","en","Ivory plate")).mockResolvedValue(accepted);
 fireEvent.click(button);
 const confirmation=await screen.findByRole("checkbox",{name:"确认目标语言图片文案"});
 await waitFor(()=>expect(confirmation).toBeEnabled());
 expect(confirmation).not.toBeChecked();
 expect(f.decide).toHaveBeenCalledTimes(1);
 expect(localStorage.getItem(storage+":review")).toBeNull();
 expect(localStorage.getItem(storage+":review-history:"+command.key)).toBe(raw);
});

it("does not redisplay old confirmation after another tab resolves the same pending record",async()=>{
 const changed=vi.fn();
 render(<ImageTextCopy {...base} onChange={changed}/>);
 await read();
 fireEvent.click(await reviewControl("确认目标语言图片文案"));
 localStorage.setItem(storage+":review",JSON.stringify({...command,body:{action:"reject",expected_revision:"2"}}));
 act(()=>{window.dispatchEvent(new StorageEvent("storage",{key:storage+":review"}))});
 await verify();
 localStorage.removeItem(storage+":review");
 act(()=>{window.dispatchEvent(new StorageEvent("storage",{key:storage+":review"}))});
 expect(screen.queryByRole("checkbox",{name:"确认目标语言图片文案"})).toBeNull();
 expect(changed).toHaveBeenLastCalledWith(null);
 expect(f.decide).not.toHaveBeenCalled();
});
it("does not show proposal content returned for a different enterprise",async()=>{
 const original=proposal("pending","en","Unrelated text");
 f.read.mockResolvedValue({...original,execution:{...original.execution!,scope:{...original.execution!.scope,OrganizationID:"C"}}});
 render(<ImageTextCopy {...base} initialMode="reviewed" onChange={vi.fn()}/>);
 fireEvent.change(screen.getByLabelText("文案审核编号"),{target:{value:p.proposal_id}});
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(1));
 await waitFor(()=>expect(screen.getByRole("button",{name:"读取审核译文"})).toBeEnabled());
 expect(screen.queryAllByText("Unrelated text")).toHaveLength(0);
 expect(f.decide).not.toHaveBeenCalled();
});

it("can still read the new revision when another tab holds the lock",async()=>{
 const {raw}=restore();
 f.read.mockResolvedValue({...proposal("accepted"),revision:"3"});
 vi.spyOn(navigator.locks,"request").mockImplementationOnce(async(_name,_opts,action)=>action(null));
 fireEvent.click(await verify());
 expect(await screen.findByText("本次图片文案 · 最多两条")).toBeVisible();
 expect(screen.queryByRole("button",{name:/^重试(接受译文|拒绝译文|保存原编辑)$/})).toBeNull();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(f.decide).not.toHaveBeenCalled();
});

it("shows a pending rejection as unresolved even if the visible version was accepted",async()=>{
 restore({action:"reject",expected_revision:"2"});
 f.read.mockResolvedValue(proposal("accepted"));
 fireEvent.click(await verify());
 const retryReject=await screen.findByRole("button",{name:"重试拒绝译文"});
 expect(retryReject).toBeEnabled();
 expect(screen.getByText("当前审核状态 · 已接受")).toBeVisible();
 expect(screen.getByText(/原决定仍待核实/)).toBeVisible();
 expect(screen.queryByText(/将用于本次/)).toBeNull();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
 expect(f.decide).not.toHaveBeenCalled();
});
it("shows an authoritative rejection and does not imply it can be used for images",async()=>{
 restore({action:"reject",expected_revision:"2"});
 f.read.mockResolvedValue({...proposal("rejected"),revision:"3"});
 fireEvent.click(await verify());
 await waitFor(()=>expect(localStorage.getItem(storage+":review")).toBeNull());
 expect(screen.getByText("当前审核状态 · 已拒绝")).toBeVisible();
 expect(screen.getByText(/这份译文已被拒绝/)).toBeVisible();
 expect(screen.queryByText(/将用于本次/)).toBeNull();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:/^重试/})).toBeNull();
 expect(f.decide).not.toHaveBeenCalled();
});
it("previews the pending edit, not the current original and offers only explicit saving of that edit",async()=>{
 restore({action:"edit",expected_revision:"2",content:[{field:"title",value:"New plate"},{field:"selling_points",value:'["New point"]'}]});
 fireEvent.click(await verify());
 const section=await screen.findByRole("region",{name:"待核实的图片文案"});
 expect(section).toHaveTextContent("New plate");
 expect(section).toHaveTextContent("New point");
 expect(section).not.toHaveTextContent("Ivory plate");
 expect(screen.getByText("当前审核状态 · 待审核")).toBeVisible();
 expect(screen.queryByText(/将用于本次/)).toBeNull();
 expect(screen.getByRole("button",{name:"重试保存原编辑"})).toBeEnabled();
 expect(f.decide).not.toHaveBeenCalled();
});
it("distinguishes review acceptance from choosing to use the copy",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 await read();
 expect(screen.queryByText(/将用于本次/)).toBeNull();
 fireEvent.click(await reviewControl("确认目标语言图片文案"));
 expect(screen.getByText(/将用于本次勾选的 1 项图片任务/)).toBeVisible();
});

it("restores the exact selling-point scope only after the original member rereads an authorized translation",async()=>{
 const changed=vi.fn();
 const first=render(<ImageTextCopy {...base} onChange={changed}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByLabelText("修改范围"),{target:{value:"point-1"}});
 fireEvent.change(screen.getByDisplayValue("Holds everyday items"),{target:{value:"Private selling point"}});
 first.unmount();
 f.context.effectiveMemberId="m2";
 const panel=()=><ImageTextCopy {...base} initialMode="reviewed" onChange={changed}/>;
 const page=render(panel());
 await screen.findByDisplayValue(p.proposal_id);
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 await screen.findByRole("button",{name:"编辑内容"});
 expect(screen.queryByDisplayValue("Private selling point")).toBeNull();
 f.context.effectiveMemberId="m1";
 page.rerender(panel());
 await screen.findByDisplayValue(p.proposal_id);
 expect(screen.queryByDisplayValue("Private selling point")).toBeNull();
 expect(f.read).toHaveBeenCalledTimes(2);
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 expect(await screen.findByDisplayValue("Private selling point")).toBeVisible();
 expect(screen.getByLabelText("修改范围")).toHaveValue("point-1");
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).not.toBeChecked();
 expect(f.decide).not.toHaveBeenCalled();
 expect(changed).not.toHaveBeenCalledWith(expect.objectContaining({mode:"reviewed"}));
});

it("blocks a new edit of the same revision in another template until the original image decision is verified",async()=>{
 const first=render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:"Unverified edit"}});
 f.decide.mockRejectedValueOnce(new ProductTitleReviewError(503,"UNKNOWN",{code:"UNKNOWN",message:"unknown",requestId:"",fieldErrors:[],outcome:"unknown"},"unknown"));
 fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
 await verify();
 const raw=localStorage.getItem(storage+":review");
 expect(raw).toBeTruthy();
 first.unmount();
 const second=render(<ImageTextCopy {...base} templateKey="template:2" onChange={vi.fn()}/>);await read();
 expect(await screen.findByText(/请先在图片译文核实原操作/)).toBeVisible();
 expect(screen.queryByDisplayValue("Unverified edit")).toBeNull();
 expect(screen.queryByRole("button",{name:"编辑内容"})).toBeNull();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).toBeDisabled();
 second.unmount();
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 fireEvent.click(await verify());
 expect(await retry()).toBeEnabled();
 expect(screen.queryByDisplayValue("Unverified edit")).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(f.decide).toHaveBeenCalledOnce();
 f.receipt.mockResolvedValueOnce({proposal_id:p.proposal_id,found:true});
 f.read.mockResolvedValueOnce({...p,revision:"3"});
 fireEvent.click(await verify());
 expect(await screen.findByRole("button",{name:"编辑内容"})).toBeEnabled();
 expect(screen.queryByDisplayValue("Unverified edit")).toBeNull();
 expect(Object.keys(localStorage).filter(k=>k.startsWith("listingkit.review-draft.v1:"))).toHaveLength(0);
 expect(localStorage.getItem(storage+":review")).toBeNull();
 expect(f.decide).toHaveBeenCalledOnce();
});

it("clears only the inaccessible translation when the reviewer switches proposal numbers",async()=>{
 f.read.mockImplementation(async ({proposalId})=>({...p,proposal_id:proposalId}));
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 async function edit(title:string){
  fireEvent.click(await reviewControl("编辑内容"));
  fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:title}});
 }
 function select(id:string){
  fireEvent.change(screen.getByLabelText("文案审核编号"),{target:{value:id}});
  fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 }
 await edit("Original edit");
 select(other);
 await edit("Lost access");
 f.read.mockRejectedValueOnce(new ProductTitleReviewError(404,"not_found",{error:"not_found"},"rejected"));
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 await screen.findByText(/审核记录暂不可读/);
 select(p.proposal_id);
 expect(await screen.findByDisplayValue("Original edit")).toBeVisible();
 select(other);
 expect(await screen.findByRole("button",{name:"编辑内容"})).toBeEnabled();
 expect(screen.queryByDisplayValue("Lost access")).toBeNull();
 expect(f.decide).not.toHaveBeenCalled();
});

it("retains an unsent translation edit during a temporary review outage",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:"My pending title"}});
 f.read.mockRejectedValueOnce(new ProductTitleReviewError(503,"unavailable",{error:"unavailable"},"rejected"));
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 await screen.findByText(/审核服务暂不可用/);
 expect(screen.queryByDisplayValue("My pending title")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 expect(await screen.findByDisplayValue("My pending title")).toBeVisible();
 expect(f.decide).not.toHaveBeenCalled();
});

it("keeps a rejected image translation edit private until the same review is readable again",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:"My rejected title"}});
 f.decide.mockRejectedValueOnce(new ProductTitleReviewError(409,"operation_conflict",{error:"operation_conflict"},"rejected"));
 fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
 await screen.findByText(/请重新读取审核译文/);
 expect(screen.queryByDisplayValue("My rejected title")).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 expect(await screen.findByDisplayValue("My rejected title")).toBeVisible();
 expect(f.decide).toHaveBeenCalledOnce();
});

it("does not send an image edit if the draft cannot record the pending operation",async()=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:"Keep my edit"}});
 const write=Storage.prototype.setItem;
 vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,key,value){
  if(key!==storage+":review")throw new Error("Storage full");
  write.call(this,key,value);
 });
 fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
 expect(await screen.findByText(/未提交/)).toBeVisible();
 expect(localStorage.getItem(storage+":review")).toBeNull();
 expect(f.decide).not.toHaveBeenCalled();
 expect(await screen.findByDisplayValue("Keep my edit")).toBeVisible();
});

it.each([401,409])("hides an image edit after an identity failure (%s) and recovers it on authorized reread",async status=>{
 render(<ImageTextCopy {...base} onChange={vi.fn()}/>);await read();
 fireEvent.click(await reviewControl("编辑内容"));
 fireEvent.change(screen.getByDisplayValue("Fabric storage box"),{target:{value:"Same member edit"}});
 const code=status===401?"AUTHENTICATION_REQUIRED":"IDENTITY_CONTEXT_CHANGED";
 f.read.mockRejectedValueOnce(new ProductTitleReviewError(status,code,{code,message:"changed",requestId:"",fieldErrors:[],outcome:"not_sent"},"not_sent"));
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 await screen.findByText(/审核记录暂不可读/);
 expect(screen.queryByDisplayValue("Same member edit")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"读取审核译文"}));
 expect(await screen.findByDisplayValue("Same member edit")).toBeVisible();
 expect(f.decide).not.toHaveBeenCalled();
});

it.each(["failed lookup","receipt but stale revision","receipt found late"])("protects the original decision on %s",async reason=>{
 const {raw}=restore();
 if(reason==="failed lookup")f.receipt.mockRejectedValueOnce(new ProductTitleReviewError(503,"unavailable",{error:"unavailable"},"unknown"));
 if(reason==="receipt but stale revision")f.receipt.mockResolvedValueOnce({proposal_id:p.proposal_id,found:true});
 fireEvent.click(await verify());
 if(reason==="receipt found late"){
   const button=await retry();
   f.receipt.mockResolvedValueOnce({proposal_id:p.proposal_id,found:true});
   fireEvent.click(button);
 }
 await waitFor(()=>expect(screen.getByRole("button",{name:"核实原审核操作"})).toBeEnabled());
 expect(f.receipt).toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:"重试接受译文"})).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(f.decide).not.toHaveBeenCalled();
 if(reason==="failed lookup")expect(f.read).not.toHaveBeenCalled();
});
it("closes a verified image text decision only on a fresh authorized revision",async()=>{
 const {raw}=restore();
 f.receipt.mockResolvedValueOnce({proposal_id:p.proposal_id,found:true});
 f.read.mockResolvedValue({...proposal("accepted"),revision:"3"});
 fireEvent.click(await verify());
 await waitFor(()=>expect(localStorage.getItem(storage+":review")).toBeNull());
 expect(localStorage.getItem(storage+":review-history:"+command.key)).toBe(raw);
 expect(screen.getByText(/已核实原审核操作/)).toBeVisible();
 expect(screen.getByRole("checkbox",{name:"确认目标语言图片文案"})).not.toBeChecked();
 expect(f.decide).not.toHaveBeenCalled();
});

it("does not reveal or replay a pending image decision for a replacement membership",async()=>{
 const {raw,view}=restore({action:"edit",expected_revision:"2",content:[{field:"title",value:"Member only"},{field:"selling_points",value:'["Holds everyday items"]'}]});
 fireEvent.click(await verify());
 await retry();
 f.context.effectiveMemberId="m2";
 view.rerender(<ImageTextCopy {...base} onChange={vi.fn()}/>);
 expect(screen.queryByText("Member only")).toBeNull();
 expect(screen.queryByText("核实原审核操作")).toBeNull();
 expect(screen.queryByText("重试保存原编辑")).toBeNull();
 expect(localStorage.getItem(storage+":review")).toBe(raw);
 expect(f.decide).not.toHaveBeenCalled();
});
