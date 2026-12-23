import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatListingGoal} from "./chat-listing-goal";
import capture from "../../../../e2e/fixtures/listing-selection-advice.json";

const {row,advice}=capture;
const product=advice.recommendation.itemId,shop="15111111-1111-4111-8111-111111111111",batch="25111111-1111-4111-8111-111111111111";
const shopRow={id:shop,name:"My store",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:row.startedAt,updatedAt:row.startedAt};
const origin={org:"org-a",user:"user-a",member:"member-a",conversation:row.operationId,message:row.requestKey};
function setup(){
 let selected=false;const writes:unknown[]=[];let reads=0,recent=0;
 const handle={goalStatus:200,shopStatus:200,detail:()=>Promise.resolve(Response.json(advice))};
 vi.stubGlobal("fetch",async(path:string,init:RequestInit={})=>{
   const u=new URL(path,"http://test.invalid");if(init.method==="POST"){writes.push(JSON.parse(String(init.body)));selected=true;}
   if(path.includes("recent-runs")){recent++;return Response.json({items:[row],nextCursor:""});}
   if(path.endsWith("/listing-advice")){reads++;return handle.detail();}
   if(path.includes("/selection")&&handle.goalStatus!==200)return Response.json({code:"FORBIDDEN"},{status:handle.goalStatus});
   if(u.pathname.endsWith("/stores")&&handle.shopStatus!==200)return Response.json({code:"FORBIDDEN"},{status:handle.shopStatus});
   if(path.includes("/selection"))return Response.json(selected?{selected:true,itemId:product,storeId:shop,itemVersion:1,childMessageIds:[],mainImageApproved:true,mainImageState:"approved"}:{selected:false});
   if(u.pathname.endsWith("/stores"))return Response.json({items:[shopRow],pagination:{page:1,pageSize:100,total:1}});
   if(u.pathname.endsWith("/batches"))return Response.json({items:[{id:batch,name:"普通批次",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:row.startedAt}],total:1});
   if(u.pathname.endsWith("/items"))return Response.json({items:[{id:product,batchId:batch,revision:1,createdAt:row.startedAt,title:"手动商品",source:{productKey:"SKU",publicationId:"pub",version:"1",kind:"own"}}],total:1});
   return Response.json({code:"NOT_FOUND"},{status:404});
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const view=(owner=origin,canChoose=true,archived=false)=><QueryClientProvider client={client}><ChatListingGoal scope={{userId:owner.user,organizationId:owner.org}} access={owner.member}
   conversation={owner.conversation} message={owner.message} archived={archived} selectedInHistory={false} available={{title:true,description:true,sellingPoints:true}} canChoose={canChoose} canFill canBind visibleMessages={new Map()} onChoose={vi.fn()} onBound={vi.fn()} onReadHistory={vi.fn()}/></QueryClientProvider>;
 const ui=render(view());
 const click=async(label:string|RegExp)=>fireEvent.click(await screen.findByRole("button",{name:label}));
 const begin=()=>click("选择商品和店铺"),open=()=>click("从已有选品建议选择"),inspect=()=>click(/待人工判断/),pick=()=>click("预选这件商品"),store=async()=>fireEvent.change(await screen.findByLabelText("目标店铺"),{target:{value:shop}});
 return {invalidate:(shop:boolean)=>client.invalidateQueries({queryKey:[shop?"goal-shopify-stores":"listing-goal"]}),archive:(archived:boolean)=>ui.rerender(view(origin,true,archived)),allow:(allowed:boolean)=>ui.rerender(view(origin,allowed)),owner:(o:typeof origin)=>ui.rerender(view(o)),handle,writes,reads:()=>reads,recent:()=>recent,begin,open,inspect,pick,store,click};
}
afterEach(()=>{cleanup();vi.unstubAllGlobals();});
it("leaves the existing manual choice independent of selection advice",async()=>{
 const s=setup();await s.begin();await screen.findByRole("option",{name:/普通批次/});fireEvent.change(await screen.findByLabelText("我的数据批次"),{target:{value:batch}});
 await s.click("手动商品");await s.store();await s.click("用这件商品和店铺开始");await waitFor(()=>expect(s.writes).toEqual([{itemId:product,storeId:shop}]));
 expect([s.reads(),s.recent()]).toEqual([0,0]);
});
it.each(["runId","revision","contextId","requestKey","changed candidate","changed evidence","historical","unavailable","denied"])("refuses a preselect when fresh projection changes: %s",async change=>{
 const s=setup();await s.begin();await s.open();await s.inspect();await screen.findByText(advice.recommendation.advice);
 s.handle.detail=()=>Promise.resolve(change==="unavailable"||change==="denied"?Response.json({code:"FORBIDDEN"},{status:change==="denied"?403:503}):
    Response.json(change==="changed evidence"?{...advice,recommendation:{...advice.recommendation,evidence:[{path:"title",value:"另一个值"}]}}:change==="changed candidate"?{...advice,recommendation:{...advice.recommendation,itemId:shop}}:
     change==="historical"?{...advice,status:"historical"}:{...advice,[change]:change==="revision"?"42":shop}));
 await s.pick();await screen.findByRole("alert");expect(screen.queryByText(advice.recommendation.title)).toBeNull();expect(screen.queryByText(/^已选商品/)).toBeNull();
 expect(screen.getByRole("button",{name:"用这件商品和店铺开始"})).toBeDisabled();expect(s.writes).toEqual([]);
});
it.each(["org","member","user","conversation","message"] as const)("drops a pending preselection and all previous data across %s changes",async field=>{
 const s=setup();await s.begin();await s.open();await s.inspect();await screen.findByText(advice.recommendation.advice);
 let resolve!:(v:Response)=>void;s.handle.detail=()=>new Promise<Response>(r=>{resolve=r;});await s.pick();await waitFor(()=>expect(s.reads()).toBe(2));
 s.owner({...origin,[field]:shop});await act(async()=>resolve(Response.json(advice)));await screen.findByRole("button",{name:"选择商品和店铺"});await s.begin();
 expect(screen.queryByText(advice.recommendation.advice)).toBeNull();expect(screen.queryByText(/^已选商品/)).toBeNull();
 expect(s.recent()).toBe(1);expect(s.writes).toEqual([]);
});
it("rechecks on confirmation; a revoked read clears the selection without blocking a later manual choice",async()=>{
 const s=setup();await s.begin();await s.open();await s.inspect();await s.pick();await screen.findByText("已选商品："+advice.recommendation.title);
 expect(s.writes).toEqual([]);expect(screen.getByLabelText("目标店铺")).toHaveValue("");await s.store();
 s.handle.detail=()=>Promise.resolve(Response.json({code:"FORBIDDEN"},{status:403}));await s.click("用这件商品和店铺开始");await screen.findByText(/这份建议已变化或无法核实/);
 expect(s.writes).toEqual([]);expect(screen.queryByText(/^已选商品/)).toBeNull();expect(screen.getByLabelText("目标店铺")).toHaveValue("");
 fireEvent.change(screen.getByLabelText("我的数据批次"),{target:{value:batch}});await s.click("手动商品");await s.store();await s.click("用这件商品和店铺开始");
 await waitFor(()=>expect(s.writes).toEqual([{itemId:product,storeId:shop}]));expect(s.reads()).toBe(3);
});

it.each(["preselected","confirming","archived while confirming"])("does not restore a suggested product if choosing rights disappear then return (%s)",async state=>{
 const s=setup();await s.begin();await s.open();await s.inspect();await s.pick();await screen.findByText("已选商品："+advice.recommendation.title);await s.store();
 let settle:(v:Response)=>void=()=>{};
 if(state!=="preselected"){s.handle.detail=()=>new Promise<Response>(r=>{settle=r;});await s.click("用这件商品和店铺开始");await waitFor(()=>expect(s.reads()).toBe(3));}
 if(state==="archived while confirming"){s.archive(true);s.archive(false);}else{s.allow(false);s.allow(true);}await act(async()=>settle(Response.json(advice)));
 expect(screen.queryByText(/^已选商品/)).toBeNull();expect(screen.getByLabelText("目标店铺")).toHaveValue("");
 expect(screen.getByRole("button",{name:"用这件商品和店铺开始"})).toBeDisabled();expect(s.writes).toEqual([]);
});

it.each(["goal","shop"])("cancels a pending confirm if the %s authority is revoked",async owner=>{
 const s=setup();await s.begin();await s.open();await s.inspect();await s.pick();await screen.findByText("已选商品："+advice.recommendation.title);await s.store();
 let resolve!:(v:Response)=>void;s.handle.detail=()=>new Promise<Response>(r=>{resolve=r;});await s.click("用这件商品和店铺开始");await waitFor(()=>expect(s.reads()).toBe(3));
 if(owner==="shop")s.handle.shopStatus=403;else s.handle.goalStatus=403;await act(async()=>{await s.invalidate(owner==="shop");});await act(async()=>resolve(Response.json(advice)));
 expect(s.writes).toEqual([]);
});
