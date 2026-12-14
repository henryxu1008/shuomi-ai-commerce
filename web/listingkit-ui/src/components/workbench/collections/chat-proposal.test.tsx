import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {OwnProductForm} from "./own-product-entry-page";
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
const base:DraftView={revision:1,copy:{
 input:{notes:"",style:"",answers:"",goal:"",photos:[photo]},references:{},
 form:{title:"已有标题",brand:"",description:"",attributes:[],mode:"single",specs:[],single:newVariantRow(),rows:[],images:[photo.url],commonImages:[photo.url],removed:[],generated:"",bulk:{prefix:"",currency:"",price:"",stock:""}}
}};
const opts={message:"m",member:"member",path:"chat/conversations/c/own-product-intakes/m",draft:base};
const chat={proposal:opts,busy:false,mediaKey:"demo",save:vi.fn()};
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
 render(<OwnProductForm scope={scope} inChat={chat}/>);
 fireEvent.click(screen.getByRole("button",{name:"整理商品资料"}));
 await screen.findByText("请核对品牌标识");
 expect(screen.getByLabelText("商品名称")).toHaveValue("已有标题");
 fireEvent.click(screen.getByLabelText("采用商品名称"));
 expect(screen.getByRole("button",{name:"采用所选建议"})).toBeEnabled();
 fireEvent.click(screen.getByRole("button",{name:"采用所选建议"}));
 await waitFor(()=>expect(screen.getByLabelText("商品名称")).toHaveValue("新的建议"));
 expect(send.mock.calls.filter(([v])=>v.body.kind==="claim")).toHaveLength(1);
 expect(chat.save).not.toHaveBeenCalled();
});
it("retains a missing-view question and the current selection while checking progress",async()=>{
 const source={sources:[photo.hash]};
 const draft:DraftView={...base,request:crypto.randomUUID(),proposal:{digest:"f".repeat(64),run:"r",invocation:"i",result:{
  photos:[{id:photo.hash,use:"common",reason:"Existing front view"}],
  gaps:[{value:"The inner lining is not visible.",...source}],
  questions:[{value:"Can you add an interior photo?",...source}],
 }}};
 send.mockResolvedValue({state:"editing",messageId:"m",draft});
 render(<OwnProductForm scope={scope} inChat={{...chat,proposal:{...opts,draft}}}/>);
 expect(screen.getByText("Can you add an interior photo?")).toBeVisible();
 expect(screen.getByText("The inner lining is not visible.")).toBeVisible();
 fireEvent.change(screen.getByLabelText("选择资料截图"),{target:{files:[new File(["local"],"notes.png",{type:"image/png"})]}});
 fireEvent.click(screen.getByRole("button",{name:"查看最新进度"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看最新进度"})).toBeEnabled());
 expect(screen.getByLabelText("采用建议的图片顺序和分配")).toBeDisabled();
 expect(send.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});

it.each([true,false])("recovers only the original pending screenshot action when the response is lost (same window %s)",async same=>{
 let key="",attempts=0;
 const latest=()=>({...base,revision:2,lastAction:key,referencesPending:attempts===1,copy:{...base.copy!,references:{key,images:[{sha256:"b".repeat(64),mime:"image/png",bytes:5,w:16,h:16}]}}});
 send.mockImplementation(async v=>{
  if(v.method==="POST"&&++attempts===1){
   key=same?v.key:crypto.randomUUID();
   throw new Error();
  }
  return {state:"editing",messageId:"m",draft:latest()};
 });
 render(<OwnProductForm scope={scope} inChat={chat}/>);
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
 expect(send.mock.calls[2][0]).toMatchObject({key,body:send.mock.calls[0][0].body});
});
it("restores a cleared field in the same tab, never auto-sends or crosses member scope",async()=>{
 const draft={...base,request:crypto.randomUUID()};
 const renderCard=(key:string)=>render(<OwnProductForm scope={scope} inChat={{...chat,mediaKey:key,proposal:{...opts,draft}}}/>);
 const a=renderCard("one");
 expect(screen.getByLabelText("商品名称")).toHaveValue("已有标题");
 fireEvent.change(screen.getByLabelText("商品名称"),{target:{value:""}});
 a.unmount();
 const b=renderCard("one");expect(screen.getByLabelText("商品名称")).toHaveValue("");b.unmount();
 renderCard("two");expect(screen.getByLabelText("商品名称")).toHaveValue("已有标题");
 expect(send).not.toHaveBeenCalled();
});
