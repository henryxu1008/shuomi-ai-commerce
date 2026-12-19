import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {render,screen,cleanup,fireEvent,waitFor,act} from "@testing-library/react";
import {sendProductNotes,summaryFields,missingFields} from "./chat-product-notes";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import {ChatOwnProductIntake} from "./chat-own-product-intake";
import {newVariantRow} from "../collections/own-product-model";
import {mergeProposal} from "../collections/chat-proposal-model";
import type {DraftCopy,DraftView,Proposal} from "@/lib/contracts/own-proposal";

const f=vi.hoisted(()=>({api:vi.fn(),upload:vi.fn(),stores:vi.fn()}));
vi.mock("@/lib/api/ai-workbench",async orig=>({...await orig<object>(),requestAIWorkbench:f.api}));
vi.mock("@/lib/api/product-collection",async orig=>({...await orig<object>(),uploadSourceImage:f.upload}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({registerOrganizationSwitchGuard:()=>()=>{}})}));
const scope={userId:"a",organizationId:"o"},member="m",conversation=crypto.randomUUID();
const url="https://media.example.org/test.png",notes="豹纹拖鞋 USD 9.90，库存 0";
vi.mock("@/lib/api/workbench-stores",async orig=>({...await orig<object>(),listWorkbenchStores:f.stores}));
const shop={id:crypto.randomUUID(),version:1,platform:"shopify",connectionStatus:"connected",name:"Store"};
const confirmation={storeId:shop.id,storeVersion:1,messageId:"",revision:2,draft:{shopDomain:"shop.myshopify.com",title:"Plush slippers",currency:"USD",variants:[{sku:"A1",price:"9.90"}],images:[{url}]}};
const east={id:"gid://shopify/Location/1",name:"East",hash:"1".repeat(64)};
const west={id:"gid://shopify/Location/2",name:"West",hash:"2".repeat(64)};
function previewWithZero({body}:{body:{product:{command:{product:{variants:{sourceId:string;sku:string}[]}}}}}){
 const {sourceId,sku}=body.product.command.product.variants[0];
 return {...confirmation,messageId:message,inventory:{state:"ready",locations:[east,west]},
  draft:{...confirmation.draft,variants:[{sku,price:"9.90"}],initialInventoryHash:"3".repeat(64),
   initialInventory:{version:1,location:{id:west.id,name:west.name},rows:[{sku,sourceId,quantity:0}]}}};
}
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
beforeEach(()=>{localStorage.clear();sessionStorage.clear();vi.clearAllMocks();f.stores.mockResolvedValue({items:[shop],pagination:{total:1,page:1,pageSize:100}})});
afterEach(cleanup);
it("revises one untouched proposal from one chat reply, keeping the original and zero stock",async()=>{
 const first={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 const answer="价格改成 19.99 美元，库存 0，第一张图作主图";
 const updated={...result,variants:[{...result.variants![0],priceSuggestion:{amount:19.99,currency:"USD",evidence:answer}}]};
 const next={...copy,input:{...copy.input,answers:answer}};
 f.api.mockResolvedValueOnce(view(first))
  .mockImplementationOnce(async({key})=>view({revision:3,copy:next,lastAction:key,available:true,canAnalyze:true}))
  .mockImplementationOnce(async({key})=>view({...first,revision:4,request:crypto.randomUUID(),lastAction:key,proposal:{...proposal,result:updated},copy:next}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"补充或修改商品"}));
 fireEvent.change(screen.getByRole("textbox",{name:"补充商品资料"}),{target:{value:answer}});
 fireEvent.click(screen.getByRole("button",{name:"发送商品补充"}));
 expect(await screen.findByText("USD 19.99")).toBeVisible();
 expect(screen.getByText("0")).toBeVisible();
 expect(screen.getByText(answer)).toBeVisible();
 expect(f.api.mock.calls.map(([v])=>v.body?.kind)).toEqual([undefined,"edit","claim"]);
 expect(f.api.mock.calls[1][0].body).toMatchObject({expected:2,input:next.input,form:copy.form});
 expect(f.api.mock.calls[2][0].body).toMatchObject({expected:3});
});
it("never claims changed material on a mismatched reply receipt",async()=>{
 const first={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(first))
  .mockImplementationOnce(async({key})=>view({revision:3,copy,lastAction:key,available:true,canAnalyze:true}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"补充或修改商品"}));
 fireEvent.change(screen.getByRole("textbox",{name:"补充商品资料"}),{target:{value:"改为 USD 20"}});
 fireEvent.click(screen.getByRole("button",{name:"发送商品补充"}));
 await screen.findByText(/还没有确认本次操作的结果/);
 expect(f.api.mock.calls.map(([v])=>v.body?.kind)).toEqual([undefined,"edit"]);
});
it("keeps a complete proposal local even with a suggested shop, saves once and does not hand off",async()=>{
 const onListing=vi.fn(),itemId=crypto.randomUUID();
 const clean={...copy,input:{...copy.input,notes:notes+"，先不刊登"}};
 const draft={revision:2,copy:clean,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft))
  .mockImplementationOnce(async({key,body})=>view({...draft,revision:3,copy:{...clean,form:body.form},adopted:body.select.fields,lastAction:key}))
  .mockImplementationOnce(async({key,body})=>view({...draft,revision:4,copy:{...clean,form:body.form},lastAction:key}))
  .mockResolvedValueOnce({state:"saved",messageId:message,itemId,title:"Plush slippers"});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} suggestedStoreId={shop.id} canSubmit canSave/>);
 expect(await screen.findByText("Plush slippers")).toBeVisible();
 expect(f.stores).not.toHaveBeenCalled();
 expect(screen.queryByRole("region",{name:"Shopify 草稿预览"})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"确认并保存到我的数据"}));
 await screen.findByText(/已保存「Plush slippers」/);
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-read","adopt","edit","own-intake-save"]);
 expect(f.stores).not.toHaveBeenCalled();
 expect(onListing).not.toHaveBeenCalled();
 expect(screen.getByRole("button",{name:"继续刊登到 Shopify"})).toBeEnabled();
});
it("forgets explicit preview when closed, permission is revoked or the complete card is reopened",async()=>{
 const onListing=vi.fn(),draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 const card=(allow:boolean)=><ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit={allow} canSave/>;
 let finish!:(v:unknown)=>void;
 f.api.mockResolvedValueOnce(view(draft)).mockImplementationOnce(()=>new Promise(res=>{finish=res}))
 .mockImplementationOnce(async input=>previewWithZero(input)).mockResolvedValueOnce(view(draft));
 const mount=render(card(true));
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 await waitFor(()=>expect(f.api).toHaveBeenCalledTimes(2));
 fireEvent.click(screen.getByRole("button",{name:"取消刊登预览"}));
 expect(f.api.mock.calls[1][0].signal.aborted).toBe(true);
 await act(async()=>finish(previewWithZero(f.api.mock.calls[1][0])));
 expect(screen.queryByRole("region",{name:"Shopify 草稿预览"})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"准备刊登"}));
 await screen.findByRole("button",{name:"确认创建 Shopify 草稿"});
 mount.rerender(card(false));
 expect(screen.queryByRole("button",{name:"准备刊登"})).toBeNull();
 mount.rerender(card(true));
 expect(screen.getByRole("button",{name:"准备刊登"})).toBeEnabled();
 mount.unmount();
 render(card(true));
 await screen.findByRole("button",{name:"准备刊登"});
 expect(f.stores).toHaveBeenCalledTimes(2);
 expect(f.api.mock.calls.map(([v])=>v.route)).toEqual(["own-intake-read","own-intake-shopify-preview","own-intake-shopify-preview","own-intake-read"]);
 expect(onListing).not.toHaveBeenCalled();
});
it("asks for a shop when more than one is connected and rejects a stale store preview",async()=>{
 const onListing=vi.fn(),draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 const other={...shop,name:"Shop B",id:crypto.randomUUID()};
 f.stores.mockResolvedValueOnce({items:[shop],pagination:{total:2,pageSize:1,page:1}})
  .mockResolvedValueOnce({items:[other],pagination:{total:2,pageSize:1,page:2}});
 f.api.mockResolvedValueOnce(view(draft)).mockResolvedValueOnce({...confirmation,storeId:other.id,messageId:message,storeVersion:2});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 const select=await screen.findByRole("combobox",{name:"目标店铺"});
 expect(f.api).toHaveBeenCalledTimes(1);
 fireEvent.change(select,{target:{value:other.id}});
 await screen.findByText(/暂时无法预览/);
 expect(f.api.mock.calls[1][0].body.storeId).toBe(other.id);
 expect(screen.queryByRole("button",{name:"确认创建 Shopify 草稿"})).toBeNull();
 expect(onListing).not.toHaveBeenCalled();
});
it("does not silently drop inventory when the shop cannot provide locations",async()=>{
 const onListing=vi.fn(),draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockResolvedValueOnce({...confirmation,messageId:message,inventory:{state:"unavailable"}});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 await screen.findByText(/暂时无法读取库存地点/);
 const create=()=>screen.queryByRole("button",{name:"确认创建 Shopify 草稿"});
 expect(create()).toBeNull();
 const without=screen.getByRole("checkbox",{name:/本次只保存商品资料中的库存/});
 fireEvent.click(without);
 expect(create()).toBeEnabled();
 fireEvent.click(without);
 expect(create()).toBeNull();
 expect(f.api).toHaveBeenCalledTimes(2);
 expect(onListing).not.toHaveBeenCalled();
});
it("asks for a location inline, keeps zero and re-previews without adopting",async()=>{
 const onListing=vi.fn(),draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockResolvedValueOnce({...confirmation,messageId:message,inventory:{state:"choose",locations:[east,west]}})
  .mockImplementationOnce(async input=>previewWithZero(input));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 const select=await screen.findByRole("combobox",{name:"库存地点"});
 expect(screen.queryByRole("button",{name:"确认创建 Shopify 草稿"})).toBeNull();
 fireEvent.change(select,{target:{value:west.hash}});
 expect(await screen.findByRole("button",{name:"确认创建 Shopify 草稿"})).toBeEnabled();
 expect(screen.getByRole("region",{name:"首次库存"})).toHaveTextContent("0 件");
 expect(f.api.mock.calls[2][0].body.locationHash).toBe(west.hash);
 expect(f.api.mock.calls.map(([v])=>v.route)).toEqual(["own-intake-read","own-intake-shopify-preview","own-intake-shopify-preview"]);
 expect(onListing).not.toHaveBeenCalled();
});
it("does not continue from a changed product even when adoption returns its own action key",async()=>{
 const onListing=vi.fn(),draft={revision:2,copy,request:crypto.randomUUID(),proposal,available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockImplementationOnce(async input=>previewWithZero(input)).mockImplementationOnce(async({key,body})=>
  view({...draft,revision:3,copy:{...copy,form:{...body.form,title:"A different product"}},adopted:body.select.fields,lastAction:key}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认创建 Shopify 草稿"}));
 await screen.findByText(/还没有确认本次操作的结果/);
 expect(onListing).not.toHaveBeenCalled();
 expect(f.api.mock.calls.map(([v])=>v.body?.kind)).toEqual([undefined,undefined,"adopt"]);
});
it("adopts and saves only the reviewed data before continuing on its own saved item",async()=>{
 const itemId=crypto.randomUUID(),onListing=vi.fn();
 const suggestion={...result,questions:[],variants:result.variants!.map(v=>({...v,sku:undefined}))};
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal:{...proposal,result:suggestion},available:true};
 f.api.mockResolvedValueOnce(view(draft)).mockImplementationOnce(async input=>previewWithZero(input))
  .mockImplementationOnce(async({key,body})=>view({...draft,revision:3,copy:{...copy,form:body.form},adopted:body.select.fields,lastAction:key}))
  .mockImplementationOnce(async({key,body})=>view({...draft,revision:4,copy:{...copy,form:body.form},lastAction:key}))
  .mockResolvedValueOnce({state:"saved",messageId:message,itemId,title:"Plush slippers"});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSubmit canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备刊登"}));
 const create=await screen.findByRole("button",{name:"确认创建 Shopify 草稿"});
 expect(f.api.mock.calls.map(([v])=>v.route)).toEqual(["own-intake-read","own-intake-shopify-preview"]);
 expect(f.api.mock.calls[1][0].body).toMatchObject({storeId:shop.id,expected:2});
 expect(onListing).not.toHaveBeenCalled();
 fireEvent.click(create);
 await waitFor(()=>expect(onListing).toHaveBeenCalledOnce());
 expect(onListing.mock.calls[0][0]).toMatchObject({id:itemId,storeId:shop.id,reviewed:{confirmation:previewWithZero(f.api.mock.calls[1][0])}});
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-read","own-intake-shopify-preview","adopt","edit","own-intake-save"]);
 expect(f.api.mock.calls[4][0].body).toMatchObject({draftRevision:4,command:{product:{variants:[{sku:expect.stringMatching(/^SM-/),price:9.9,stock:0}]}}});
});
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
it("organizes a product photo on explicit send without requiring an invented description",async()=>{
 mock();
 await sendProductNotes({...args,files:[file],notes:""});
 expect(f.api.mock.calls.map(([v])=>v.body?.kind??v.route)).toEqual(["own-intake-open","own-intake-read","edit","claim"]);
 expect(f.api.mock.calls[2][0].body.input.notes).toBe("");
});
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
 await waitFor(()=>expect(screen.getByRole("button",{name:"选择部分内容"})).toBeEnabled());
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
 expect(screen.queryByRole("textbox")).toBeNull();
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
 expect(await screen.findByRole("region",{name:"商品资料摘要"})).toBeVisible();
 expect(screen.queryByText("full editor")).toBeNull();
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

it("asks one missing fact at a time, preserves zero and allows a single focused correction without reopening the editor",async()=>{
 const form=mergeProposal(copy,result,summaryFields(result));
 form.rows[0].currency="";form.rows[0].price="";
 f.api.mockResolvedValue(view({revision:4,copy:{...copy,form},proposal,request:message}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByRole("button",{name:"修改商品名称"})).toHaveTextContent("Plush slippers");
 expect(screen.queryByText("full editor")).toBeNull();
 for(const [label,value] of [["售价","9.90"],["币种","usd"]]){
  expect(screen.getAllByRole("textbox")).toHaveLength(1);
  const field=screen.getByRole("textbox",{name:new RegExp(label)});
  fireEvent.change(field,{target:{value}});
  fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 }
 expect(screen.getByRole("button",{name:/修改.*售价/})).toHaveTextContent("9.90");
 expect(screen.getByText("0")).toBeVisible();
 expect(screen.getByRole("button",{name:"保存到我的数据"})).toBeEnabled();
 fireEvent.click(screen.getByRole("button",{name:"修改商品名称"}));
 expect(screen.getAllByRole("textbox")).toHaveLength(1);
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"New title"}});
 fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 expect(screen.getByText("New title")).toBeVisible();
 expect(screen.queryByRole("textbox")).toBeNull();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});
it("uses the exact previous edit after interrupted preparation and does not merge new suggestions on reopen",async()=>{
 const form=mergeProposal(copy,result,summaryFields(result));
 form.title="My corrected title";form.rows[0].price="8.80";
 f.api.mockResolvedValue(view({revision:4,copy:{...copy,form},proposal,request:message}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByText("My corrected title")).toBeVisible();
 expect(screen.getByRole("button",{name:/修改.*售价/})).toHaveTextContent("8.80");
 expect(screen.getByRole("button",{name:"保存到我的数据"})).toBeEnabled();
 expect(screen.queryByRole("textbox")).toBeNull();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});

it("retains confirmed values after a delayed definite save rejection",async()=>{
 const form=mergeProposal(copy,result,summaryFields(result));
 const draft={revision:3,copy:{...copy,form},request:message,proposal,adopted:summaryFields(result)};
 let reject!:(reason:unknown)=>void;
 f.api.mockResolvedValueOnce(view(draft)).mockImplementationOnce(async({key,body})=>
  view({...draft,revision:4,lastAction:key,adopted:undefined,copy:{...copy,form:body.form}}))
  .mockImplementationOnce(()=>new Promise((_,no)=>{reject=no}));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"修改商品名称"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"Edited title"}});
 fireEvent.click(screen.getByRole("button",{name:"提交回答"}));
 fireEvent.click(screen.getByRole("button",{name:"保存到我的数据"}));
 await screen.findByText("商品保存结果待核实。");
 await act(async()=>reject(new AIWorkbenchError("INVALID_REQUEST",undefined,undefined,false)));
 expect(await screen.findByRole("button",{name:"修改商品名称"})).toHaveTextContent("Edited title");
 expect(screen.getByRole("button",{name:/修改.*商品编码/})).toHaveTextContent("A1");
 expect(screen.getByRole("img",{name:"商品图片 1"})).toBeVisible();
 expect(screen.getByRole("button",{name:"保存到我的数据"})).toBeEnabled();
 expect(f.api.mock.calls.map(([r])=>r.method)).toEqual(["GET","POST","POST"]);
});
it("recovers another window's exact saved receipt through the same read without writing",async()=>{
 const itemId=crypto.randomUUID();
 f.api.mockResolvedValueOnce(view({revision:2,copy,request:message})).mockResolvedValueOnce({state:"saved",itemId,messageId:message});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"查看最新进度"}));
 expect(await screen.findByRole("link",{name:"查看自有商品"})).toHaveAttribute("href","/workbench/data/mine/own/"+itemId);
 expect(f.api.mock.calls.map(([r])=>r.method)).toEqual(["GET","GET"]);
});
it("commits the displayed order of variant images without changing the order of original evidence",async()=>{
 const other={...photo,hash:"b".repeat(64),url:"https://media.example.org/other.png"};
 const form=mergeProposal(copy,result,summaryFields(result));
 form.images=[url,other.url];form.commonImages=[];form.rows[0].images=[url,other.url];
 const draft={revision:4,copy:{...copy,form,input:{...copy.input,photos:[photo,other]}}};
 f.api.mockResolvedValueOnce(view(draft)).mockImplementationOnce(async({key,body})=>view({...draft,revision:5,lastAction:key,copy:{...draft.copy,form:body.form}}))
  .mockResolvedValueOnce({state:"saved",itemId:crypto.randomUUID(),messageId:message});
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByText("调整图片"));
 fireEvent.click(screen.getByRole("button",{name:"前移图片 2"}));
 fireEvent.click(screen.getByRole("button",{name:"保存到我的数据"}));
 await waitFor(()=>expect(f.api).toHaveBeenCalledTimes(3));
 expect(f.api.mock.calls[1][0].body.input.photos).toEqual([photo,other]);
 expect(f.api.mock.calls[2][0].body.command.product.variants[0].images).toEqual([other.url,url]);
});

it("fills only absent codes and prices, preserving supplied codes, amounts and zero",async()=>{
 const form=mergeProposal(copy,result,summaryFields(result));
 form.rows[0].sku="SM-"+message.slice(0,8).toUpperCase()+"-2";
 form.rows.push(newVariantRow({Size:"38-39"}),newVariantRow({Size:"40-41"}));
 form.rows[1].currency="USD";form.rows[2].currency="USD";
 const draft={revision:4,copy:{...copy,form}};
 f.api.mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 fireEvent.click(await screen.findByRole("button",{name:"生成新编码"}));
 expect(screen.getByRole("button",{name:"修改36-37商品编码"})).toHaveTextContent(form.rows[0].sku);
 expect(screen.getByRole("button",{name:"修改38-39商品编码"})).not.toHaveTextContent(form.rows[0].sku);
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"7.80"}});
 fireEvent.click(screen.getByRole("button",{name:/用于缺少售价/}));
 expect(screen.getByRole("button",{name:"修改36-37售价"})).toHaveTextContent("9.90");
 expect(screen.getByRole("button",{name:"修改36-37库存"})).toHaveTextContent("0");
 expect(screen.getByRole("button",{name:"修改40-41售价"})).toHaveTextContent("7.80");
 expect(screen.getByRole("button",{name:"保存到我的数据"})).toBeEnabled();
 expect(f.api).toHaveBeenCalledTimes(1);
});

it("explains a scene and separate real-photo gaps with no extra write",async()=>{
 const scene={value:"展示居家环境",id:photo.hash};
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal:{...proposal,result:{...result,scene,gaps:[{value:"鞋底纹路需实拍",sources:[photo.hash]}]}},available:true};
 f.api.mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByText(/展示居家环境/)).toBeVisible();
 expect(screen.getByText(/鞋底纹路需实拍/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/确认生成/})).toBeNull();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});

it.each(["covered","unnecessary","unsure","photograph"] as const)("shows a separate scene assessment (%s) without offering generation",async decision=>{
 const sceneReview={value:"核实场景展示的依据",id:photo.hash,decision};
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal:{...proposal,result:{...result,sceneReview}},available:true};
 f.api.mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 expect(await screen.findByText(/核实场景展示的依据/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/生成场景|准备补图/})).toBeNull();
 expect(screen.queryByRole("complementary",{name:/补图建议/})).toBeNull();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});

it("uses one gallery plan before saving and keeps real-photo and uncertain items visible",async()=>{
 const covered={decision:"covered" as const,value:"展示全貌",id:photo.hash};
 const gallery:Proposal["gallery"]={
  product_identity:covered,product_overview:covered,
  structure:{...covered,decision:"photograph",value:"需核对鞋底纹路"},
  key_benefits:{...covered,decision:"unsure",value:"未能确认鞋口细节"},
  detail_closeup:{...covered,decision:"recommend",value:"突出毛绒质感"},
 };
 const gaps=[{value:"另拍一张全貌",sources:[photo.hash]}];
 const draft={revision:2,copy,request:crypto.randomUUID(),proposal:{...proposal,result:{...result,sceneReview:covered,gallery,gaps}},available:true};
 f.api.mockResolvedValueOnce(view(draft));
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 const plan=(await screen.findByText("突出毛绒质感")).closest("aside")!;
 expect(screen.queryByRole("complementary",{name:/补图建议/})).toBeNull();
 expect(plan).not.toHaveTextContent(gaps[0].value);
 for(const item of [gallery.structure,gallery.key_benefits]){
  expect(screen.getAllByText(new RegExp(item.value)).some(el=>plan.contains(el)&&!el.closest("details"))).toBe(true);
 }
 expect(screen.getByRole("button",{name:/补充原始资料或图片/})).toBeEnabled();
 const more=screen.queryByText("更多编辑选项");
 if(more)fireEvent.click(more);
 fireEvent.click(screen.getByRole("button",{name:"选择部分内容"}));
 expect(screen.getByRole("button",{name:"采用所选建议"})).toBeVisible();
 expect(screen.queryByText(gaps[0].value)).toBeNull();
 expect(screen.getByText(result.questions![0].value)).toBeVisible();
 expect(f.api.mock.calls.map(([v])=>v.method)).toEqual(["GET"]);
});
