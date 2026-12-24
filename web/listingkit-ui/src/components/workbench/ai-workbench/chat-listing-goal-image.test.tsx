import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatListingGoalImageEditor} from "./chat-listing-goal-image-editor";

vi.mock("../acquisition/use-original-display",()=>({useOriginalDisplay:(url:string)=>({imageURL:url,failed:false})}));
vi.mock("next/image",()=>({default:({src,alt,onLoad,onError}:{src:string;alt:string;onLoad?:()=>void;onError?:()=>void})=>
  // A browser load (or failure) is explicitly dispatched by each case.
  <img src={src} alt={alt} onLoad={onLoad} onError={onError}/>}));

const id="550e8400-e29b-41d4-a716-446655440000",hash="a".repeat(64);
const review={runId:id,planRevision:1,resultDigest:hash,assetId:"asset",slotId:"slot",attempt:1,
  expectedHead:{action_id:"",payload_hash:""},actionId:id,selectionDigest:hash,itemVersion:2,url:"https://images.invalid/one.png"};
const quote={runId:id,planRevision:1,planDigest:hash,quoteDigest:hash,images:1,unit:"ai-micropoint-v1",maxPoints:1000000,providerLabel:"测试编辑"};
function card(){
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 return render(<QueryClientProvider client={client}><ChatListingGoalImageEditor scope={{userId:"user",organizationId:"org"}} access="member"
  conversation={id} message={id} item={id} version={2} canWrite onAdopted={vi.fn()}/></QueryClientProvider>);
}
afterEach(()=>{cleanup();vi.unstubAllGlobals();});
it("enables adoption only while the currently displayed candidate is actually visible",async()=>{
 const calls=vi.fn(async(_:string,init:RequestInit)=>{expect(init.method).toBe("GET");return Response.json({state:"review",itemVersion:2,review})});
 vi.stubGlobal("fetch",calls);card();
 const button=await screen.findByRole("button",{name:"采用为商品主图"});
 expect(button).toBeDisabled();const photo=screen.getByAltText("待审核的商品主图");
 fireEvent.load(photo);await waitFor(()=>expect(button).toBeEnabled());
 fireEvent.error(photo);await waitFor(()=>expect(button).toBeDisabled());
 expect(screen.getByText(/无法预览图片/)).toBeVisible();expect(calls).toHaveBeenCalledTimes(1);
});
it("never applies a previously displayed quote to a changed amount or a changed product",async()=>{
 let reads=0;vi.stubGlobal("fetch",async(_:string,init:RequestInit)=>{
   expect(init.method).toBe("GET");reads++;return Response.json({state:"quote",itemVersion:reads<3?2:3,quote:{...quote,maxPoints:reads===1?1000000:2000000}});
 });card();
 const confirm=await screen.findByRole("button",{name:"处理主图"});
 expect(screen.getByText(/测试编辑 · 编辑 1 张主图/)).toBeVisible();
 expect(screen.queryByText(/最多扣|按实际用量结算|确认费用/)).toBeNull();expect(reads).toBe(1);
 fireEvent.click(confirm);await screen.findByText(/原记录已变化，请按当前状态核对/);expect(reads).toBe(2);
 expect(screen.queryByText(/最多扣|按实际用量结算|确认费用/)).toBeNull();
 fireEvent.click(confirm);await screen.findByText(/商品版本已变化/);expect(reads).toBe(3);
 expect(screen.queryByRole("button",{name:"处理主图"})).toBeNull();
});
