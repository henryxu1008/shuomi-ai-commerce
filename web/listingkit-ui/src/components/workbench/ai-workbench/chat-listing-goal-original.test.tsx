import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatListingGoalImage} from "./chat-listing-goal-image";

vi.mock("../acquisition/use-original-display",()=>({useOriginalDisplay:(url:string)=>({imageURL:url,failed:false})}));
vi.mock("next/image",()=>({default:({src,alt,onLoad,onError}:{src:string;alt:string;onLoad?:()=>void;onError?:()=>void})=>
  // eslint-disable-next-line @next/next/no-img-element -- Exercise native preview load and error events in this mock.
  <img src={src} alt={alt} onLoad={onLoad} onError={onError}/>}));
const root="550e8400-e29b-41d4-a716-446655440001",item="550e8400-e29b-41d4-a716-446655440002",h="a".repeat(64);
const photo={id:"front",label:"商品原图 1",url:"https://images.invalid/front.png",selectionDigest:h};
const choices=(digest=h)=>({state:"originals",itemVersion:1,originals:[{...photo,selectionDigest:digest}]});
const select=async()=>{fireEvent.change(await screen.findByLabelText("选择原图"),{target:{value:"front"}});return screen.getByRole("img",{name:"原图：商品原图 1"})};
function card(adopted=vi.fn()){
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const view=(canWrite:boolean)=><QueryClientProvider client={client}><ChatListingGoalImage scope={{userId:"me",organizationId:"org"}} access="scope" conversation={root} message={root} item={item} version={1} canWrite={canWrite} onAdopted={adopted}/></QueryClientProvider>;
 const result=render(view(true));return {adopted,readonly:()=>result.rerender(view(false)),unmount:result.unmount};
}
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals();});
it("adopts only the visible selection from the original message without an edit status or price",async()=>{
 let posted:string|undefined;
 const calls=vi.fn(async(url:string,init:RequestInit)=>{
   if(url.endsWith("/originals")&&init.method==="GET")return Response.json(posted?{state:"approved",itemVersion:1,requestKey:posted}:choices());
   expect(url).toMatch(/\/image\/adopt-original$/);expect(init.method).toBe("POST");expect(posted).toBeUndefined();
   posted=new Headers(init.headers).get("Idempotency-Key")!;expect(posted).toMatch(/^[a-f0-9-]{36}$/);
   expect(JSON.parse(String(init.body))).toEqual({itemVersion:1,originalId:"front",expectedSelectionDigest:h});
   return Response.json({state:"approved",itemVersion:1,requestKey:posted});
 });
 vi.stubGlobal("fetch",calls);const ui=card(),img=await select(),btn=screen.getByRole("button",{name:"用这张原图作主图",exact:true});
 expect(btn).toBeDisabled();fireEvent.load(img);await waitFor(()=>expect(btn).toBeEnabled());fireEvent.click(btn);
 await waitFor(()=>expect(ui.adopted).toHaveBeenCalledTimes(1));expect(calls).toHaveBeenCalledTimes(4);
});
it("does not translate stale preview consent into adopting a new inventory head",async()=>{
 let reads=0;const calls=vi.fn(async(url:string,init:RequestInit)=>{expect(url).toMatch(/\/originals$/);expect(init.method).toBe("GET");return Response.json(choices(++reads===1?h:"b".repeat(64)))});
 vi.stubGlobal("fetch",calls);const ui=card(),img=await select();fireEvent.load(img);
 const btn=screen.getByRole("button",{name:"用这张原图作主图",exact:true});fireEvent.click(btn);await screen.findByText(/商品图片已变化/);
 expect(btn).toBeDisabled();expect(ui.adopted).not.toHaveBeenCalled();expect(reads).toBe(2);
});
it("after a lost response only reads the original receipt, even when the card is reopened",async()=>{
 let writes=0;const calls=vi.fn(async(_:string,init:RequestInit)=>{
   if(init.method==="POST"){writes++;throw Error("lost");}return Response.json(choices());
 });
 vi.stubGlobal("fetch",calls);const original=card(),img=await select();fireEvent.load(img);
 fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));await screen.findByText(/尚未确认这次采用的结果/);original.unmount();card();
 await screen.findByText(/不会重复提交/);expect(screen.queryByRole("button",{name:"用这张原图作主图",exact:true})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"核对主图原记录"}));await screen.findByText(/不会重复提交/);expect(writes).toBe(1);
});
it("permission withdrawal while rechecking the preview cannot submit",async()=>{
 let finish:((response:Response)=>void)|undefined;
 const calls=vi.fn(async(_:string,init:RequestInit)=>{expect(init.method).toBe("GET");
   if(finish===undefined){finish=()=>{};return Response.json(choices());}
   return new Promise<Response>(res=>finish=res);
 });
 vi.stubGlobal("fetch",calls);const ui=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 await waitFor(()=>expect(calls).toHaveBeenCalledTimes(2));ui.readonly();finish?.(Response.json(choices()));
 await waitFor(()=>expect(screen.getByRole("button",{name:"用这张原图作主图",exact:true})).toBeDisabled());expect(ui.adopted).not.toHaveBeenCalled();expect(calls).toHaveBeenCalledTimes(2);
});
it("rejects another product or version in a private preview before displaying any image",async()=>{
 for(const [owner,v] of [[root,1],[item,2]]){
   vi.stubGlobal("fetch",async()=>Response.json({...choices(),originals:[{...photo,
     url:`/api/workbench/collections/items/${owner}/images/originals/front?effectiveCatalogVersion=${v}` }]}));
   const ui=card();await screen.findByText(/暂时无法读取原图/);expect(screen.queryByRole("img")).toBeNull();ui.unmount();
 }
});
it("lets a read-only member preview an authorized original but never adopt or edit",async()=>{
 const calls=vi.fn(async(_:string,init:RequestInit)=>{expect(init.method).toBe("GET");return Response.json(choices())});
 vi.stubGlobal("fetch",calls);const ui=card();ui.readonly();
 const picker=await screen.findByLabelText("选择原图");expect(picker).toBeEnabled();
 fireEvent.load(await select());expect(screen.getByRole("button",{name:"用这张原图作主图",exact:true})).toBeDisabled();
 expect(screen.getByRole("button",{name:"需要修图"})).toBeDisabled();expect(calls).toHaveBeenCalledTimes(1);
});

it.each([false,true])("verified pre-claim refusal only releases a fresh manual choice after scoped readback (read interrupted: %s)",async(interruptRead)=>{
 const next="b".repeat(64),keys:string[]=[];let changed=false,offline=false,approved=false;
 const calls=vi.fn(async(_:string,init:RequestInit)=>{
   if(init.method==="GET"){
     if(offline)return Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503});
     return Response.json(approved?{state:"approved",itemVersion:1,requestKey:keys[1]}:choices(changed?next:h));
   }
   const key=new Headers(init.headers).get("Idempotency-Key")!,body=JSON.parse(String(init.body));keys.push(key);
   if(keys.length===1){
     expect(body.expectedSelectionDigest).toBe(h);changed=true;offline=interruptRead;
     return Response.json({code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:key},{status:409});
   }
   expect(key).not.toBe(keys[0]);expect(body.expectedSelectionDigest).toBe(next);approved=true;
   return Response.json({state:"approved",itemVersion:1,requestKey:key});
 });
 vi.stubGlobal("fetch",calls);let ui=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 if(interruptRead){
   await screen.findByText(/暂时无法读取原图/);ui.unmount();ui=card();
   await screen.findByText(/暂时无法读取原图/);expect(screen.queryByRole("button",{name:"用这张原图作主图",exact:true})).toBeNull();
   offline=false;fireEvent.click(screen.getByRole("button",{name:"核对主图原记录"}));
 }
 await screen.findByText(/上次采用未受理/);expect(keys).toHaveLength(1);
 const choose=screen.getByLabelText("选择原图"),adopt=screen.getByRole("button",{name:"用这张原图作主图",exact:true});
 expect(choose).toHaveValue("");expect(adopt).toBeDisabled();
 const image=await select();expect(adopt).toBeDisabled();fireEvent.load(image);fireEvent.click(adopt);
 await waitFor(()=>expect(ui.adopted).toHaveBeenCalledOnce());expect(keys).toHaveLength(2);
});
it.each(["mismatched","missing","naked409","wrongStatus","extra"])("does not unlock a fresh choice from %s when GET shows only originals",async(kind)=>{
 let writes=0;
 vi.stubGlobal("fetch",async(_:string,init:RequestInit)=>{
   if(init.method==="GET")return Response.json(choices());
   writes++;const key=new Headers(init.headers).get("Idempotency-Key");
   return Response.json(kind==="naked409"?{code:"IDEMPOTENCY_CONFLICT"}:{code:"ORIGINAL_SELECTION_STALE",requestKey:kind==="mismatched"?root:key,
     ...(kind==="missing"?{}:{commandAccepted:false}),...(kind==="extra"?{unexpected:true}:{})},{status:kind==="wrongStatus"?400:409});
 });
 const ui=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 await screen.findByText(/尚未确认这次采用的结果/);ui.unmount();card();
 await screen.findByText(/不会重复提交/);expect(screen.queryByRole("button",{name:"用这张原图作主图",exact:true})).toBeNull();expect(writes).toBe(1);
});

it("keeps a subsequently observed claim in read-only recovery even if a later read lists originals",async()=>{
 let key="",claimed=true,writes=0;
 vi.stubGlobal("fetch",async(_:string,init:RequestInit)=>{
   if(init.method==="GET")return Response.json(key&&claimed?{state:"unknown",itemVersion:1,requestKey:key}:choices());
   key=new Headers(init.headers).get("Idempotency-Key")!;writes++;
   return Response.json({code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:key},{status:409});
 });
 const ui=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 await screen.findByText(/只核对原记录/);ui.unmount();claimed=false;card();
 await screen.findByText(/不会重复提交/);expect(screen.queryByLabelText("选择原图")).toBeNull();expect(writes).toBe(1);
});

it("keeps the matching refusal across reload at 40 and allows a new explicit choice only when capacity returns to 39",async()=>{
 let count=39,approved=false;const keys:string[]=[];
 const next="c".repeat(64),reason="已有 40 张已采用的图片，没有主图空位。";
 vi.stubGlobal("fetch",async(_:string,init:RequestInit)=>{
   if(init.method==="GET")return Response.json(approved?{state:"approved",itemVersion:1,requestKey:keys[1]}:
     count===40?{state:"blocked",itemVersion:1,reason}:choices(keys.length?next:h));
   const key=new Headers(init.headers).get("Idempotency-Key")!;keys.push(key);
   expect(count).toBe(39);expect(JSON.parse(String(init.body)).expectedSelectionDigest).toBe(keys.length===1?h:next);
   if(keys.length===1){count=40;return Response.json({code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:key},{status:409});}
   expect(key).not.toBe(keys[0]);approved=true;return Response.json({state:"approved",itemVersion:1,requestKey:key});
 });
 const first=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 await screen.findByText(reason);expect(first.adopted).not.toHaveBeenCalled();first.unmount();
 const second=card();await screen.findByText(reason);const check=screen.getByRole("button",{name:"核对主图原记录"});
 fireEvent.click(check);await screen.findByText(reason);expect(screen.queryByLabelText("选择原图")).toBeNull();
 expect(screen.queryByRole("button",{name:"用这张原图作主图",exact:true})).toBeNull();
 const marker=sessionStorage.key(0)!;expect(sessionStorage.getItem(marker)).toBe("rejected:"+keys[0]);expect(keys).toHaveLength(1);
 count=39;fireEvent.click(check);await screen.findByText(/上次采用未受理/);
 expect(sessionStorage.getItem(marker)).toBeNull();expect(screen.getByLabelText("选择原图")).toHaveValue("");expect(keys).toHaveLength(1);
 const adopt=screen.getByRole("button",{name:"用这张原图作主图",exact:true}),image=await select();expect(adopt).toBeDisabled();
 fireEvent.load(image);await waitFor(()=>expect(adopt).toBeEnabled());fireEvent.click(adopt);
 await waitFor(()=>expect(second.adopted).toHaveBeenCalledOnce());expect(keys).toHaveLength(2);
});

it("continues with a main image approved elsewhere without claiming that receipt or offering another POST",async()=>{
 const keys:string[]=[];
 vi.stubGlobal("fetch",async(_:string,init:RequestInit)=>{
   if(init.method==="GET")return Response.json(keys.length?{state:"approved",itemVersion:1}:choices());
   const key=new Headers(init.headers).get("Idempotency-Key")!;keys.push(key);
   return Response.json({code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:key},{status:409});
 });
 const ui=card();fireEvent.load(await select());fireEvent.click(screen.getByRole("button",{name:"用这张原图作主图",exact:true}));
 await waitFor(()=>expect(ui.adopted).toHaveBeenCalledOnce());
 await screen.findByText("当前商品已有核准主图，可以继续原草稿。");
 expect(screen.queryByRole("button",{name:"用这张原图作主图",exact:true})).toBeNull();expect(keys).toHaveLength(1);
});
