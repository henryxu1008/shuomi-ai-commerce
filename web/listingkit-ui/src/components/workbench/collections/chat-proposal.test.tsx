import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatProductSummary} from "../ai-workbench/chat-product-summary";
import {emptyProduct} from "../ai-workbench/chat-product-notes";
import {newVariantRow} from "./own-product-model";
import type {DraftView} from "@/lib/contracts/own-proposal";

const send=vi.hoisted(()=>vi.fn());
vi.mock("@/lib/api/ai-workbench",async original=>({...await original<object>(),requestAIWorkbench:send}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({permissions:["workbench.collection.manage"],collectionIntentReady:true,supplyIntentReady:true,registerOrganizationSwitchGuard:()=>()=>{}})}));
vi.mock("next/navigation",()=>({useRouter:()=>({})}));
vi.mock("./source-image-uploader",()=>({SourceImageUploader:()=>null}));
afterEach(()=>{cleanup();sessionStorage.clear();send.mockReset()});
const scope={userId:"u",organizationId:"o"};
const photo={url:"https://example.org/p",hash:"a".repeat(64),bytes:50};
const base:DraftView={available:true,canAnalyze:true,revision:1,copy:{
 input:{notes:"",style:"",answers:"",goal:"",photos:[photo]},references:{},
 form:{title:"已有标题",brand:"",description:"",attributes:[],mode:"single",specs:[],single:newVariantRow(),rows:[],images:[photo.url],commonImages:[photo.url],removed:[],generated:"",bulk:{prefix:"",currency:"",price:"",stock:""}}
}};
const opts={message:"m",member:"member",path:"chat/conversations/c/own-product-intakes/m",draft:base};
const chat={skipPics:false,setSkipPics:vi.fn(),proposal:opts,busy:false,mediaKey:"demo",save:vi.fn()};
it("stops after synchronization when the new revision is not ready for analysis",async()=>{
 send.mockImplementation(async({body,key})=>({state:"editing",messageId:"m",draft:{...base,lastAction:key,revision:2,available:true,canAnalyze:false,copy:{...base.copy!,input:body.input,form:body.form}}}));
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft:{...base,canAnalyze:true}}}}/>);
 if(!screen.queryByLabelText("商品资料"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("商品资料"),{target:{value:"updated"}});
 fireEvent.click(screen.getByRole("button",{name:"整理商品资料"}));
 await screen.findByText(/资料已保留，暂时无法智能整理/);
 expect(send.mock.calls.map(([r])=>r.body.kind)).toEqual(["edit"]);
});
it("restarts from the original materials on a single click and never resends an uncertain request",async()=>{
 const previous=crypto.randomUUID();
 const draft:DraftView={...base,available:true,canAnalyze:false,canReanalyze:true,request:previous,outcome:"invalid"};
 send.mockRejectedValueOnce(new Error("lost response"));
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 expect(send).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"重新整理这份资料"}));
 await waitFor(()=>expect(send).toHaveBeenCalledTimes(1));
 expect(send.mock.calls[0][0].body).toEqual({kind:"claim",protocol:"own-product-intake-proposal-v2",previous,expected:1});
 await screen.findByText(/还没有确认本次操作/);
 expect(screen.queryByRole("button",{name:"重新整理这份资料"})).not.toBeInTheDocument();
 expect(chat.save).not.toHaveBeenCalled();
});
it("binds a single paid manual retry to the prior request and reads the result after disconnect",async()=>{
 const previous=crypto.randomUUID();
 const draft:DraftView={...base,available:true,canAnalyze:false,canRetryOnce:true,request:previous,outcome:"invalid"};
 send.mockRejectedValueOnce(new Error("response lost"));
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
 expect(send).not.toHaveBeenCalled();
 expect(screen.getByText("原图和资料会再次发送给 OpenAI。已填内容会保留。")).toBeVisible();
 expect(screen.queryByText(/费用由企业承担/)).toBeNull();
 if(!screen.queryByLabelText("商品资料"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("商品资料"),{target:{value:"new"}});
 expect(screen.queryByRole("button",{name:"重新分析一次"})).not.toBeInTheDocument();
 if(!screen.queryByLabelText("商品资料"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("商品资料"),{target:{value:""}});
 expect(send).not.toHaveBeenCalled();
 const submit=screen.getByRole("button",{name:"重新分析一次"});
 fireEvent.click(submit);fireEvent.click(submit);
 await screen.findByText(/还没有确认本次操作/);
 expect(send).toHaveBeenCalledTimes(1);
 const {key,body}=send.mock.calls[0][0];
 expect(body).toEqual({kind:"claim",protocol:"own-product-intake-proposal-v2",previous,expected:1,retryOnce:true});
 expect(key).not.toBe(previous);
 send.mockResolvedValueOnce({state:"editing",messageId:"m",draft:{...base,revision:2,lastAction:key,request:key,retried:true,outcome:"invalid"}});
 click("查看最新进度");
 await screen.findByText(/补充或修改资料后/);
 expect(send.mock.calls.map(([req])=>req.method)).toEqual(["POST","GET"]);
 expect(screen.queryByRole("button",{name:"重新分析一次"})).not.toBeInTheDocument();
 expect(chat.save).not.toHaveBeenCalled();
});
it("checks a competing retry winner by GET instead of accepting it as this tab's response",async()=>{
 const previous=crypto.randomUUID(),winner=crypto.randomUUID();
 const draft:DraftView={...base,available:true,canAnalyze:false,canRetryOnce:true,request:previous,outcome:"invalid"};
 send.mockResolvedValue({state:"editing",messageId:"m",draft:{...base,revision:2,lastAction:winner,request:winner,retried:true}});
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 fireEvent.click(screen.getByRole("button",{name:"重新分析一次"}));
 await screen.findByText(/还没有确认本次操作/);
 expect(send.mock.calls[0][0].key).not.toBe(winner);
 fireEvent.click(screen.getByRole("button",{name:"查看最新进度"}));
 await screen.findByText(/结果待核实/);
 expect(screen.queryByRole("button",{name:"重新分析一次"})).not.toBeInTheDocument();
 expect(send.mock.calls.map(([req])=>req.method)).toEqual(["POST","GET"]);
});
it.each([true,false])("accepts a follow-up before adoption using the newest revision (photo-only preview %s)",async preview=>{
 const draft:DraftView={...base,copy:preview?{...base.copy!,form:emptyProduct([photo.url])}:base.copy,canAnalyze:false,request:crypto.randomUUID(),proposal:{
  digest:"a".repeat(64),invocation:"i",run:"r",result:{title:{value:"可采用标题",sources:[photo.hash]},photos:[{id:photo.hash,use:"common",reason:"原图可以复用"}]}
 }};
 let updated=base;
 send.mockImplementation(async({body,key})=>{
  if(body.kind==="edit")updated={...base,revision:2,lastAction:key,copy:{...base.copy!,input:body.input,form:body.form}};
  else updated={...updated,revision:3,request:key,lastAction:key,canAnalyze:false};
  return {state:"editing",messageId:"m",draft:updated};
 });
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 if(preview)expect(screen.getByRole("button",{name:"确认采用"})).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"补充原始资料或图片"}));
 fireEvent.change(screen.getByLabelText("商品资料"),{target:{value:"新增资料"}});
 expect(screen.queryByRole("button",{name:"确认采用"})).not.toBeInTheDocument();
 const submit=screen.getByRole("button",{name:"按新资料整理"});
 expect(submit).toBeEnabled();
 fireEvent.click(submit);
 await waitFor(()=>expect(send).toHaveBeenCalledTimes(2));
 expect(send.mock.calls.map(([v])=>[v.body.kind,v.body.expected])).toEqual([["edit",1],["claim",2]]);
 if(preview)expect(send.mock.calls[0][0].body.form.title).toBe("");
});
it.each([true,false])("keeps local field edits on retry and rechecks the failed request after sync (still eligible %s)",async eligible=>{
 const previous=crypto.randomUUID();
 const draft:DraftView={...base,canAnalyze:false,canRetryOnce:true,request:previous,outcome:"invalid"};
 send.mockImplementation(async({body,key})=>({state:"editing",messageId:"m",draft:body.kind==="edit"?
  {...draft,revision:2,lastAction:key,canRetryOnce:eligible,copy:{...draft.copy!,form:body.form}}:
  {...draft,revision:3,lastAction:key,request:key,retried:true,canRetryOnce:false}}));
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 fireEvent.click(screen.getByRole("button",{name:"修改商品名称"}));
 fireEvent.change(screen.getByLabelText("商品名称"),{target:{value:"新标题"}});
 fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 fireEvent.click(screen.getByRole("button",{name:"重新分析一次"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看最新进度"})).toBeEnabled());
 expect(send.mock.calls.map(([v])=>v.body.kind)).toEqual(eligible?["edit","claim"]:["edit"]);
 expect(send.mock.calls[0][0].body.form.title).toBe("新标题");
 if(eligible)expect(send.mock.calls[1][0].body).toMatchObject({expected:2,previous,retryOnce:true});
});
it("keeps drafts and previously returned suggestions usable while new analysis is unavailable",()=>{
 const draft:DraftView={...base,canAnalyze:false,available:false,request:crypto.randomUUID(),proposal:{
  digest:"a".repeat(64),invocation:"i",run:"r",result:{title:{value:"可采用标题",sources:[photo.hash]},photos:[{id:photo.hash,use:"common",reason:"原图可以复用"}]}
 }};
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 expect(screen.getByLabelText("采用商品名称")).toBeEnabled();
 expect(screen.getByRole("button",{name:"保存到我的数据"})).toBeEnabled();
 if(!screen.queryByLabelText("商品资料"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("商品资料"),{target:{value:"新增资料"}});
 expect(screen.getByRole("button",{name:"按新资料整理"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"同步草稿"})).toBeEnabled();
 expect(send).not.toHaveBeenCalled();
});
it("takes only explicit choices into the existing form without creating products or repeating analysis",async()=>{
 let draft=base;
 send.mockImplementation(async({body,key})=>{
  draft={...draft,lastAction:key,revision:draft.revision+1,copy:body.form?{...draft.copy!,form:body.form,input:body.input}:draft.copy};
  if(body.kind==="claim")draft={...draft,request:key,proposal:{digest:"f".repeat(64),run:"r",invocation:"i",result:{
   title:{value:"新的建议",sources:[photo.hash]},photos:[{id:photo.hash,use:"common",reason:"保留原图"}],
   questions:[{value:"请核对品牌标识",sources:[photo.hash]}]
  }}};
  return {state:"editing",messageId:"m",draft};
 });
 render(<ChatProductSummary message="m" scope={scope} {...chat}/>);
 expect(screen.getByText("整理时，图片和文字会发给 OpenAI。")).toBeVisible();
 expect(screen.queryByText(/费用由企业承担/)).toBeNull();expect(send).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"整理商品资料"}));
 fireEvent.click(await screen.findByText("核对原建议"));
 await screen.findByText("请核对品牌标识");
 expect(screen.getByText("已有标题")).toBeVisible();
 fireEvent.click(screen.getByLabelText("采用商品名称"));
 expect(screen.getByRole("button",{name:"采用所选建议"})).toBeEnabled();
 fireEvent.click(screen.getByRole("button",{name:"采用所选建议"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"修改商品名称"})).toHaveTextContent("新的建议"));
 expect(send.mock.calls.filter(([v])=>v.body.kind==="claim")).toHaveLength(1);
 expect(chat.save).not.toHaveBeenCalled();
});
it("puts the current price and explicit zero beside conflicting SKU suggestions",()=>{
 const draft:DraftView={...base,copy:{...base.copy!,form:{...base.copy!.form,single:{...base.copy!.form.single,stock:"0",currency:"USD",price:"9.90",sku:"ORIGINAL-1"}}},request:crypto.randomUUID(),proposal:{digest:"f".repeat(64),run:"r",invocation:"i",result:{
  photos:[{id:photo.hash,use:"common",reason:"Front view"}],
  variants:[{attributes:{},sku:"NEW-1",sources:[photo.hash],stockSuggestion:{quantity:8,evidence:"8"},priceSuggestion:{amount:20,currency:"USD",evidence:"USD 20"}}]
 }}};
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 fireEvent.click(screen.getByText("核对原建议"));
 expect(screen.getByText(/ORIGINAL-1.*USD 9\.90.*0/)).toBeVisible();
 expect(send).not.toHaveBeenCalled();
});
it("retains a missing-view question and the current selection while checking progress",async()=>{
 const source={sources:[photo.hash]};
 const draft:DraftView={...base,request:crypto.randomUUID(),proposal:{digest:"f".repeat(64),run:"r",invocation:"i",result:{
  photos:[{id:photo.hash,use:"common",reason:"Existing front view"}],
  gaps:[{value:"The inner lining is not visible.",...source}],
  questions:[{value:"Can you add an interior photo?",...source}],
 }}};
 send.mockResolvedValue({state:"editing",messageId:"m",draft});
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft}}}/>);
 fireEvent.click(screen.getByText("核对原建议"));
 expect(screen.getByText("Can you add an interior photo?")).toBeVisible();
 expect(screen.getByText("The inner lining is not visible.")).toBeVisible();
 if(!screen.queryByLabelText("选择资料截图"))fireEvent.click(screen.getByRole("button",{name:"我来补图"}));
 fireEvent.change(screen.getByLabelText("选择资料截图"),{target:{files:[new File(["local"],"notes.png",{type:"image/png"})]}});
 fireEvent.click(screen.getByRole("button",{name:"查看最新进度"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看最新进度"})).toBeEnabled());
 expect(screen.getByLabelText("采用建议的图片顺序和分配")).toBeDisabled();
 expect(send.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});

it.each([true,false])("recovers only the original pending screenshot action when the response is lost (same window %s)",async same=>{
 let key="",attempts=0,original=base.copy!;
 const latest=()=>({...base,revision:2,lastAction:key,referencesPending:attempts===1,copy:{...original,references:{key,images:[{sha256:"b".repeat(64),mime:"image/png",bytes:5,w:16,h:16}]}}});
 send.mockImplementation(async v=>{
  if(v.method==="POST"&&++attempts===1){
   key=same?v.key:crypto.randomUUID();
   original=JSON.parse(JSON.stringify({...base.copy,input:v.body.input,form:v.body.form}));
   throw new Error();
  }
  return {state:"editing",messageId:"m",draft:latest()};
 });
 render(<ChatProductSummary message="m" scope={scope} {...chat}/>);
 if(!screen.queryByLabelText("选择资料截图"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("选择资料截图"),{target:{files:[new File(["local"],"notes.png",{type:"image/png"})]}});
 const sync=()=>screen.getByRole("button",{name:"同步草稿"});
 fireEvent.click(sync());
 await screen.findByText(/还没有确认本次操作/);
 fireEvent.click(screen.getByRole("button",{name:"查看最新进度"}));
 await waitFor(()=>expect(send.mock.calls.map(([v])=>v.method)).toEqual(["POST","GET"]));
 if(!same){
  expect(await screen.findByText("另一窗口已更新")).toBeVisible();
  expect(sync()).toBeDisabled();return;
 }
 await waitFor(()=>expect(sync()).toBeEnabled());
 fireEvent.click(sync());
 await waitFor(()=>expect(send).toHaveBeenCalledTimes(3));
 expect(send.mock.calls[2][0].key).toBe(key);
 expect(JSON.stringify(send.mock.calls[2][0].body)).toBe(JSON.stringify(send.mock.calls[0][0].body));
});
it("finishes an interrupted screenshot under its original key before syncing later edits",async()=>{
 const key=crypto.randomUUID();
 const pending:DraftView={...base,revision:2,lastAction:key,referencesPending:true,copy:{...base.copy!,references:{key,images:[{sha256:"b".repeat(64),mime:"image/png",bytes:5,w:16,h:16}]}}};
 send.mockImplementation(async v=>({state:"editing",messageId:"m",draft:{...pending,revision:v.body.expected+1,lastAction:v.key,referencesPending:false,copy:{...pending.copy!,form:v.body.form}}}));
 render(<ChatProductSummary message="m" scope={scope} {...{...chat,proposal:{...opts,draft:pending}}}/>);
 if(!screen.queryByLabelText("选择资料截图"))fireEvent.click(screen.getByText("补充原始资料或图片"));
 fireEvent.change(screen.getByLabelText("选择资料截图"),{target:{files:[new File(["local"],"notes.png",{type:"image/png"})]}});
 fireEvent.click(screen.getByRole("button",{name:"修改商品名称"}));
 fireEvent.change(screen.getByLabelText("商品名称"),{target:{value:"补充标题"}});
 fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 fireEvent.click(screen.getByRole("button",{name:"同步草稿"}));
 await waitFor(()=>expect(send).toHaveBeenCalled());
 expect(send.mock.calls[0][0]).toMatchObject({key,body:{kind:"reference",expected:1,form:base.copy!.form}});
 await waitFor(()=>expect(send).toHaveBeenCalledTimes(2));
 expect(send.mock.calls[1][0]).toMatchObject({body:{kind:"edit",expected:2,form:{title:"补充标题"}}});
 expect(send.mock.calls[1][0].body.files).toBeUndefined();
 expect(screen.getByText("补充标题")).toBeVisible();
});
it("restores an edited field in the same tab, never auto-sends or crosses member scope",async()=>{
 const draft={...base};
 const renderCard=(key:string)=>render(<ChatProductSummary message="m" scope={scope} {...{...chat,mediaKey:key,proposal:{...opts,draft}}}/>);
 const a=renderCard("one");
 fireEvent.click(screen.getByRole("button",{name:"修改商品名称"}));
 fireEvent.change(screen.getByLabelText("商品名称"),{target:{value:"新名字"}});
 fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 a.unmount();
 const b=renderCard("one");expect(screen.getByText("新名字")).toBeVisible();b.unmount();
 renderCard("two");expect(screen.getByText("已有标题")).toBeVisible();
 expect(send).not.toHaveBeenCalled();
});
