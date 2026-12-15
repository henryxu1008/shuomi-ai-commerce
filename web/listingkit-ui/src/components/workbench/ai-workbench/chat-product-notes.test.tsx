import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {render,screen,cleanup,fireEvent} from "@testing-library/react";
import {sendProductNotes,summaryFields,missingFields} from "./chat-product-notes";
import {ChatOwnProductIntake} from "./chat-own-product-intake";
import {newVariantRow} from "../collections/own-product-model";
import {mergeProposal} from "../collections/chat-proposal-model";
import type {DraftCopy,DraftView,Proposal} from "@/lib/contracts/own-proposal";

const f=vi.hoisted(()=>({api:vi.fn(),upload:vi.fn()}));
vi.mock("@/lib/api/ai-workbench",async orig=>({...await orig<object>(),requestAIWorkbench:f.api}));
vi.mock("@/lib/api/product-collection",async orig=>({...await orig<object>(),uploadSourceImage:f.upload}));
vi.mock("../collections/own-product-entry-page",()=>({OwnProductForm:()=> <div>full editor</div>}));
const scope={userId:"a",organizationId:"o"},member="m",conversation=crypto.randomUUID();
const url="https://media.example.org/test.png",notes="豹纹拖鞋 USD 9.90，库存 0";
const args={scope,member,conversation,signal:new AbortController().signal};
const photo={hash:"a".repeat(64),url,bytes:1};
const copy:DraftCopy={references:{},input:{photos:[photo],notes,answers:"",goal:"",style:""},form:{
 title:"",brand:"",description:"",images:[url],commonImages:[url],single:newVariantRow(),mode:"single",attributes:[],rows:[],specs:[],generated:"",removed:[],bulk:{currency:"",price:"",stock:"",prefix:""}}};
const result:Proposal={title:{value:"Plush slippers",quote:"拖鞋"},photos:[{id:photo.hash,use:"common",reason:"完整正面"}],
 variants:[{attributes:{Size:"36-37"},sku:"A1",priceSuggestion:{amount:9.9,currency:"USD",evidence:notes},stockSuggestion:{quantity:0,evidence:notes}}],
 questions:[{value:"补充选填品牌？",quote:"拖鞋"}]};
const message=crypto.randomUUID(),proposal={digest:"b".repeat(64),run:"r",invocation:"i",result};
const view=(draft:DraftView)=>({state:"editing",messageId:message,draft});
const file=Object.assign(new File(["x"],"x.png",{type:"image/png"}),{arrayBuffer:async()=>new Uint8Array([120]).buffer});
beforeEach(()=>{localStorage.clear();sessionStorage.clear();vi.clearAllMocks()});
afterEach(cleanup);
it("offers only the just-opened manual card when analysis is unavailable, without sending any media",async()=>{
 let id="";
 f.api.mockImplementation(async ({key,route})=>{
  if(route==="own-intake-open")id=key;
  return {state:"editing",messageId:id};
 });
 const manual=vi.fn();
 await sendProductNotes({...args,files:[file],notes,onManual:manual});
 expect(manual).toHaveBeenCalledWith(id);
 expect(f.upload).not.toHaveBeenCalled();
 expect(f.api).toHaveBeenCalledTimes(2);
});
it("will not deliver files to a different, previously edited or unreadable card",async()=>{
 for(const state of ["foreign","edited","unavailable"]){
  let id="";
  f.api.mockImplementation(async ({key,route})=>{
   if(route==="own-intake-open")return {state:"editing",messageId:id=key};
   if(state==="edited")return {state:"editing",messageId:id,draft:{revision:1,available:false}};
   return state==="foreign"?{state:"editing",messageId:crypto.randomUUID()}:{state:"draft_unavailable",messageId:id};
  });
  const manual=vi.fn();
  await expect(sendProductNotes({...args,files:[file],notes,onManual:manual})).rejects.toThrow();
  expect(manual).not.toHaveBeenCalled();
 }
 expect(f.upload).not.toHaveBeenCalled();
});
function mock(change:Partial<DraftView>={},wrong=false){
 let id="",received=copy;
 f.upload.mockImplementation(async intent=>({...photo,hash:intent.hash}));
 f.api.mockImplementation(async ({key,route,body})=>{
  if(route==="own-intake-open"){id=key;return {state:"editing",messageId:id}}
  if(route==="own-intake-read")return {state:"editing",messageId:id,draft:{revision:0,available:true}};
  if(body.kind==="edit"||body.kind==="reference")received={input:body.input,form:body.form,references:{}};
  return {state:"editing",messageId:wrong?message:id,draft:{revision:body.expected+1,copy:received,lastAction:key,available:true,canAnalyze:true,...change}};
 });
}
const send=()=>sendProductNotes({...args,files:[file],notes});
it("sends the exact notes and media together, then claims once only on the new revision",async()=>{
 mock();await send();
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-open","own-intake-read","edit","claim"]);
 expect(f.api.mock.calls[2][0].body).toMatchObject({expected:0,input:{notes,photos:[{url}]},form:{images:[url]}});
 expect(f.api.mock.calls[3][0].body.expected).toBe(1);
});
it.each([{available:false},{canAnalyze:undefined},{canAnalyze:false},{photosPending:true},{referencesPending:true},{request:message},{lastAction:message},{copy},{revision:2}])("does not dispatch for blocked or changed receipts %o",async change=>{
 mock(change);await send().catch(()=>{});
 expect(f.api.mock.calls.some(([v])=>v.body?.kind==="claim")).toBe(false);
});
it("stops on wrong card, unavailable storage, excessive photos and a recovered key",async()=>{
 mock({},true);await send().catch(()=>{});expect(f.api).toHaveBeenCalledTimes(3);
 f.api.mockClear();
 await sendProductNotes({...args,files:Array(5).fill(file),notes}).catch(()=>{});expect(f.api).not.toHaveBeenCalled();
 const spy=vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw Error()});
 try{await send().catch(()=>{});expect(f.api).not.toHaveBeenCalled()}finally{spy.mockRestore()}
 const key="shuomi_chat_own_intake:"+JSON.stringify(["a","o",member,conversation,"open"]);
 localStorage.setItem(key,message);await send().catch(()=>{});
 expect(f.api.mock.calls.map(([v])=>v.route)).toEqual(["own-intake-read"]);
});
it("keeps zero, asks only for required fields, never for optional stock, brand or absent single variant",()=>{
 const v=mergeProposal(copy,result,summaryFields(result));
 expect(v.rows[0].stock).toBe("0");expect(missingFields(v)).toEqual([]);
 v.rows[0].stock="";v.rows[0].sku="";expect(missingFields(v).map(x=>x.name)).toEqual(["sku"]);
 expect(missingFields({...copy.form,title:"basic"})).toEqual([]);
});
it("only unlocks adjustment after reading the original unchanged revision, without a second adoption",async()=>{
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockRejectedValueOnce(Error()).mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"确认采用"}));
 fireEvent.click(await screen.findByRole("button",{name:"查看最新进度"}));
 expect(await screen.findByRole("button",{name:"调整资料"})).toBeEnabled();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET","POST","GET"]);
});
it("shows the summary on reload without any writes and adopts only on confirmation",async()=>{
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockImplementation(async({key,body})=>view({...draft,revision:3,copy:{...copy,form:body.form},adopted:body.select.fields,lastAction:key}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByText("Plush slippers")).toBeVisible();
 expect(screen.queryByText("full editor")).toBeNull();expect(screen.queryByRole("textbox")).toBeNull();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
 fireEvent.click(screen.getByRole("button",{name:"确认采用"}));
 expect(await screen.findByRole("button",{name:"保存到我的数据"})).toBeVisible();
 expect(f.api.mock.calls.map(([v])=>v.body?.kind)).toEqual([undefined,"adopt"]);
});
it("keeps private evidence out of public uploads, and will not accept swapped receipt hashes",async()=>{
 const screenshot=Object.assign(new File(["y"],"spec.png",{type:"image/png"}),{arrayBuffer:async()=>new Uint8Array([121]).buffer});
 mock();
 await sendProductNotes({...args,files:[file],references:[screenshot],notes}).catch(()=>{});
 expect(f.upload).toHaveBeenCalledTimes(1);
 expect(f.api.mock.calls[2][0].body).toMatchObject({kind:"reference",files:["eQ=="],input:{photos:[{url}]}});
 expect(f.api).toHaveBeenCalledTimes(3);
 f.upload.mockClear();f.api.mockClear();
 await sendProductNotes({...args,files:[file],references:[file],notes}).catch(()=>{});
 expect(f.upload).not.toHaveBeenCalled();
});
it("explicitly supplies missing codes and keeps the original proposal when saving without a second claim",async()=>{
 const suggestion={...result,variants:result.variants!.map(v=>({...v,sku:undefined}))};
 const form=mergeProposal(copy,suggestion,summaryFields(suggestion));
 const draft={revision:3,copy:{...copy,form},request:crypto.randomUUID(),proposal:{...proposal,result:suggestion},adopted:summaryFields(suggestion),available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockImplementation(async({route,key,body})=>route==="own-intake-save"?
  {state:"saved",messageId:message,itemId:crypto.randomUUID()}:
  view({...draft,revision:4,copy:{...copy,form:body.form},lastAction:key}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 const save=await screen.findByRole("button",{name:"保存到我的数据"});
 expect(save).toBeDisabled();
 expect(screen.getAllByRole("textbox")).toHaveLength(1);
 fireEvent.click(screen.getByRole("button",{name:/生成新编码/}));
 expect(save).toBeEnabled();fireEvent.click(save);
 expect(await screen.findByRole("link",{name:"查看自有商品"})).toBeVisible();
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-read","edit","own-intake-save"]);
 expect(f.api.mock.calls[2][0].body).toMatchObject({draftRevision:4,command:{product:{variants:[{currency:"USD",price:9.9,stock:0,sku:expect.stringMatching(/^SM-/)}]}}});
});
it("recovers a late proposal on the original revision and adopts its visible fields",async()=>{
 const draft={revision:2,copy,request:crypto.randomUUID(),available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockResolvedValueOnce(view({...draft,proposal}))
  .mockImplementation(async({key,body})=>view({...draft,revision:3,copy:{...copy,form:body.form},adopted:body.select.fields,lastAction:key,proposal}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"查看最新进度"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认采用"}));
 expect(f.api.mock.calls[2][0].body.form).toMatchObject({title:"Plush slippers",rows:[{stock:"0",sku:"A1"}]});
});
it.each(["stock","packaging","manual","private","image"])("leaves the old %s draft untouched",async kind=>{
 const saved=structuredClone(copy);
 if(kind==="stock")saved.form.single.stock="0";
 if(kind==="packaging")saved.form.single.packaging={mass:"1"};
 if(kind==="manual")saved.input.goal="English";
 if(kind==="image")saved.form.commonImages=[];
 const draft={revision:1,copy:saved,available:true,canAnalyze:true,referencesPending:kind==="private"};
 f.api.mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByText("full editor")).toBeVisible();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});
it("uses an exact private reference receipt before one claim",async()=>{
 const screenshot=Object.assign(new File(["y"],"spec.png",{type:"image/png"}),{arrayBuffer:async()=>new Uint8Array([121]).buffer});
 const sha256=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",await screenshot.arrayBuffer())),x=>x.toString(16).padStart(2,"0")).join("");
 mock();
 const original=f.api.getMockImplementation()!;
 f.api.mockImplementation(async req=>{
  const receipt=await original(req);
  if(req.body?.kind==="reference")receipt.draft.copy.references={key:req.key,images:[{sha256,bytes:1,mime:"image/png",w:1,h:1}]};
  return receipt;
 });
 await sendProductNotes({...args,files:[file],references:[screenshot],notes});
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-open","own-intake-read","reference","claim"]);
 expect(f.upload).toHaveBeenCalledTimes(1);
});
