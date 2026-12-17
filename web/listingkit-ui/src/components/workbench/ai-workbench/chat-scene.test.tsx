import type {ImageSetTemplate} from "@/lib/contracts/image-set-configuration";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {render,screen,cleanup,fireEvent,waitFor} from "@testing-library/react";
import {ChatSceneCard} from "./chat-scene";
import {GalleryResults} from "./chat-gallery";
import type {ImageSetRun} from "@/lib/contracts/product-image-set";
import {genericImagePresets} from "@/lib/image-template-presets";
import {SupplyAPIError} from "@/lib/api/supply-error";

const f=vi.hoisted(()=>({item:vi.fn(),batch:vi.fn(),receipt:vi.fn(),list:vi.fn(),source:vi.fn(),execute:vi.fn()}));
vi.mock("@/lib/api/product-collection",()=>({readCollectionBatch:f.batch,readCollectionItem:f.item}));
vi.mock("@/lib/api/supply-chain",async()=>({...await import("@/lib/api/supply-error"),readSupplyTransfer:f.receipt,listSupplySources:f.list,readSupplySource:f.source}));
vi.mock("../listing/use-listing-command",()=>({useListingCommand:()=>({ready:true,execute:f.execute})}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
 user:{id:"actor"},effectiveOrganization:{id:"org"},effectiveMemberId:"member",
 permissions:[...(allowConfig?["workbench.agent.configure"]:[]),"workbench.agent.use","workbench.collection.read","workbench.supply.read","workbench.supply.manage","listingkit.image_agent.read","listingkit.image_agent.write"],
 registerOrganizationSwitchGuard:()=>()=>{}
})}));
const id=()=>crypto.randomUUID(),itemId=id(),contextId=id(),templateId=id(),runId=id(),batchId=id(),preparationId=id(),original=id();
const scope={userId:"actor",organizationId:"org"},member="member";
const scene={transferKey:id(),planKey:id(),confirmKey:id(),approvalKey:id(),value:"展示真实使用环境",image:"https://media.example.org/original.png",publicationId:id(),version:"1"};
const props={scope,itemId,member,scene};
const common={contextId,contextKind:"supply"};
const source={ContextKind:"supply",OperationID:contextId,ProductID:"p",OriginalPublicationID:scene.publicationId,OriginalVersion:"1",EffectiveVersion:"1"};
const item={id:itemId,batchId,revision:1,source:{productKey:"p",publicationId:scene.publicationId,version:"1",kind:"own"}};
const fixed={id:contextId,preparationId,collectionItemId:itemId,collectionRevision:1,source:item.source};
const route={BindingID:"a".repeat(64),RevisionID:"b".repeat(64)};
const option={provider:"openai",channelName:"Company",model:"gpt-image-2.5-flare-2026-09-08",route,unitVersion:"provider-image-count-v1",resolution:"1024x1024",quality:"auto",points:"0"};
const sha="b".repeat(64),digest="c".repeat(64),assetId=id(),slotId="generic-product-scene";
const asset={id:"selected-"+sha,presentation:{group:"carousel",order:1},run_id:runId,plan_revision:1,slot_id:slotId,role:"gallery",url:"https://media.example.org/generated.png"};
const template={templateId,agentId:"product.image.agent",lifecycle:"ACTIVE",revision:"1",version:"1",schemaVersion:"image-config-v1",name:"Scene",targetPlatform:"product",createdAt:"2026-10-12T00:00:00Z",image:genericImagePresets[1].image as ImageSetTemplate};
const homeImage:ImageSetTemplate={...template.image,background:"居家场景 · 侧光"};
const homeTemplate={...template,image:homeImage,name:"My scene",templateId:id()};
const manual={...scene,manual:true as const,home:{key:id(),image:homeImage}};
let active=template,allowConfig=false,reply:"ok"|"lost"|"missing"|"wrong"="ok";
let unobserved=false,lostApproval=false,beforeSend=false,prepared=false,confirmed=false,approved=false,lose=false,other=false,hasAssets=false,wrongApproval=false;
let items=[template],posts:string[]=[];
function run(){
 return {runId,status:unobserved&&confirmed?"executing":confirmed?"awaiting_final_approval":"awaiting_plan_approval",generationAdmitted:confirmed,
  confirmationActionId:confirmed?(other?id():scene.confirmKey):"",executionModeAvailable:true,generationAllowed:true,executionMode:"default",modeRevision:"0",
  modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:runId,Digest:sha},unitVersion:option.unitVersion,template:{templateId:active.templateId,revision:"1"},
  memberTemplate:active.image,planRevision:1,planDigest:sha,quoteDigest:digest,images:1,points:"0",settledPoints:"0",resultDigest:confirmed?sha:"",
  approvalAvailable:confirmed,candidateSelectionAvailable:confirmed,regenerationAvailable:false,
  plan:{Source:source,Target:{Platform:"product",StoreID:"",Site:"",CategoryID:0},PerSlotReferences:true,Route:route,Text:{PolicyVersion:"image-reviewed-text-v1",Mode:"none",Language:"zh"}},
  slots:[{slotId,status:confirmed?"accepted":"pending",attempt:confirmed?1:0,errorCode:"",recipe:{Purpose:"usage_scene",Background:active.image.background,Language:"zh",
   Placement:{Group:"carousel",Order:1},References:[{AssetID:original}],Quote:{BillingMode:"usage_only",Points:"0",Provider:"openai",Model:option.model,Quality:"auto",Resolution:"1024x1024"}},
   candidates:confirmed?[{assetId,url:asset.url,width:1024,height:1024}]:[],closure:null}],
  originals:[{ID:original,DisplayURL:scene.image,Width:640,Height:640}],recoverableEffects:null,pendingCommand:null,block:null};
}
function respond(data:unknown,status=200){return new Response(JSON.stringify(data),{status,headers:{"content-type":"application/json"}})}
beforeEach(()=>{
 active=template;allowConfig=false;reply="ok";vi.clearAllMocks();localStorage.clear();
 lostApproval=unobserved=beforeSend=prepared=confirmed=approved=lose=other=hasAssets=wrongApproval=false;posts=[];
 items=[{...template,templateId:id(),image:genericImagePresets[0].image} as unknown as typeof template,template];
 f.item.mockResolvedValue({item,product:{images:[{url:scene.image}]}});f.batch.mockResolvedValue({id:batchId,revision:1,supplyTransferSupported:true});
 f.receipt.mockResolvedValue({preparation:{id:preparationId,sourceBatchId:batchId,count:1,sourceRevision:1}});
 f.list.mockResolvedValue({items:[fixed],total:1});f.source.mockResolvedValue({source:fixed,images:[{url:scene.image,id:original}]});
 f.execute.mockResolvedValue({preparation:{id:preparationId}});
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  const path=url.split("?")[0],action=path.split("/").at(-1)!;
  if(init.method==="POST")posts.push(action);
  const body=JSON.parse(String(init.body??"{}"));
  switch(action){
   case "templates":
    if(JSON.stringify(body)!==JSON.stringify({preset:"home-scene-v1"})||new Headers(init.headers).get("Idempotency-Key")!==manual.home.key)throw Error();
    if(reply!=="missing")items.push(homeTemplate);
    if(reply==="lost"||reply==="missing")throw Error("lost response");
    return respond({commandId:id(),operation:"create-template",agentId:"product.image.agent",templateId:reply==="wrong"?id():homeTemplate.templateId,revision:"1",version:"1",noop:false,committedAt:"2026-10-09T00:00:00Z"});
   case "sources":return respond({...common,source,manualReplacementAvailable:false,perSlotReferencesAvailable:true,evidence:{},originals:[{id:original,width:640,height:640,displayUrl:scene.image,originalPosition:1}]});
   case "member-settings":return respond({...common,activation:"ENABLED",mode:{mode:"default",revision:"0"}});
   case "member-templates":return respond({...common,items,nextCursor:""});
   case "model-options":return respond({...common,options:[option]});
   case scene.planKey:return prepared?respond(run()):respond({code:"IMAGE_NOT_FOUND"},404);
   case runId:return respond(run());
   case "prepare":
    active=body.template.templateId===homeTemplate.templateId?homeTemplate:template;
    if(body.template.templateId!==active.templateId||body.perSlot.selections[0].originalId!==original||body.route.BindingID!==route.BindingID||body.selectedTaskIds[0]!==slotId||new Headers(init.headers).get("Idempotency-Key")!==scene.planKey)return respond({},409);
    prepared=true;return respond(run(),201);
   case "confirm":
    if(body.actionId!==scene.confirmKey||body.planDigest!==sha)return respond({},409);
    if(beforeSend)throw Error("before send");confirmed=true;if(lose)throw Error("lost");
    return respond({runId,status:"accepted"},202);
   case "inventory":return respond({target:{head:{action_id:"",payload_hash:""},approval_action_id:hasAssets?id():"",assets:hasAssets?[asset]:[]},generic:null});
   case "preview":return respond({digest,head:{action_id:"",payload_hash:""},assets:[asset]});
   case "approve":if(lostApproval)throw Error();approved=true;return respond({runId,status:"accepted"},202);
   case scene.approvalKey:if(!approved)return respond({code:"IMAGE_ASSETS_NOT_READY"},409);if(approved)return respond({actionId:scene.approvalKey,selectionDigest:wrongApproval?sha:digest,assets:[asset]});
  }
  throw Error("unexpected request "+path);
 }));
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});
const open=()=>render(<ChatSceneCard {...props}/>);
async function click(name:string){const b=await screen.findByRole("button",{name});await waitFor(()=>expect(b).toBeEnabled());fireEvent.click(b)}
it("pins a single source, uses the exact scene preset and one human confirmation, then reviews on the original card",async()=>{
 f.receipt.mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404)).mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404));
 const page=open();
 await click("准备补图方案");await screen.findByRole("button",{name:"确认生成场景图"});
 expect(f.execute).toHaveBeenCalledWith("transfer",{batchId,expectedRevision:1,itemIds:[itemId]},scene.transferKey,true);
 expect(posts).toEqual(["prepare"]);
 await click("确认生成场景图");await screen.findByAltText("生成的使用场景图");
 expect(posts).toEqual(["prepare","confirm"]);
 page.unmount();items=[];open();await screen.findByAltText("生成的使用场景图");
 expect(posts).toEqual(["prepare","confirm"]);
 await click("选用这张图");await click("确认保存场景图");await screen.findByText("已采用场景图");
 expect(posts).toEqual(["prepare","confirm","preview","approve"]);
});
it("does not send again after a lost reply",async()=>{
 prepared=true;lose=true;open();await click("确认生成场景图");await screen.findByRole("alert");await click("查看原进度");
 await screen.findByAltText("生成的使用场景图");expect(posts).toEqual(["confirm"]);
});
it("rejects another confirmation and a changed source",async()=>{
 prepared=confirmed=other=true;open();await screen.findByRole("alert");expect(screen.queryByAltText("生成的使用场景图")).toBeNull();
 other=false;f.list.mockResolvedValue({items:[{...fixed,collectionItemId:id()}],total:1});await click("查看原进度");
 await screen.findByRole("alert");expect(posts).toEqual([]);
});
it("never uses a white preset for a scene or starts with a changed member",async()=>{
 items=items.slice(0,1);render(<ChatSceneCard {...props} member="other"/>);expect(f.item).not.toHaveBeenCalled();
 open();await click("准备补图方案");await screen.findByRole("alert");expect(posts).toEqual([]);
});
it("refuses to replace existing assets or accept another selection receipt",async()=>{
 prepared=confirmed=hasAssets=true;open();await click("选用这张图");await screen.findByRole("alert");expect(posts).toEqual([]);
 hasAssets=false;wrongApproval=true;await click("查看原进度");await click("选用这张图");await click("确认保存场景图");await screen.findByRole("alert");expect(screen.queryByText("已采用场景图")).toBeNull();
});
it("fails closed before any write on unavailable browser storage",async()=>{
 vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw Error()});open();await click("准备补图方案");await screen.findByRole("alert");
 expect(posts).toEqual([]);expect(f.execute).not.toHaveBeenCalled();
});

it("only explicitly continues the exact frozen confirmation after an interruption",async()=>{
 prepared=beforeSend=true;open();await click("确认生成场景图");await screen.findByRole("alert");
 await click("查看原进度");await screen.findByRole("button",{name:"继续原生成确认"});expect(posts).toEqual(["confirm"]);
 beforeSend=false;await click("继续原生成确认");await screen.findByAltText("生成的使用场景图");
 expect(posts).toEqual(["confirm","confirm"]);
});

it("does not mistake admission for a workflow receipt or retry approval silently",async()=>{
 prepared=unobserved=lose=true;open();await click("确认生成场景图");await screen.findByRole("alert");
 await click("查看原进度");await screen.findByRole("button",{name:"继续原生成确认"});
 expect(posts).toEqual(["confirm"]);
 items=[];lose=false;await click("继续原生成确认");await waitFor(()=>expect(posts).toEqual(["confirm","confirm"]));await screen.findByText(/正在生成 1 张/);
 unobserved=false;await click("查看原进度");await click("选用这张图");lostApproval=true;await click("确认保存场景图");await screen.findByRole("alert");
 await click("查看原进度");await screen.findByRole("button",{name:"继续原图片保存"});
 expect(posts.filter(p=>p==="approve")).toHaveLength(1);
 lostApproval=false;await click("继续原图片保存");await screen.findByText("已采用场景图");
});

it("offers home scenes on demand without a recommendation and only sends after confirmation",async()=>{
 items.push(homeTemplate);
 const page=render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");
 expect(screen.queryByText("建议补一张使用场景图")).toBeNull();
 expect(posts).toEqual([]);
 await click("居家场景");await click("准备补图方案");
 await screen.findByRole("button",{name:"确认生成场景图"});
 expect(posts).toEqual(["prepare"]);
 await click("确认生成场景图");await screen.findByAltText("生成的使用场景图");
 expect(posts).toEqual(["prepare","confirm"]);
 page.unmount();render(<ChatSceneCard {...props} scene={manual}/>);
 await screen.findByAltText("生成的使用场景图");expect(posts).toEqual(["prepare","confirm"]);
});

it.each(["ok","lost"] as const)("prepares one verified home template on demand (%s)",async mode=>{
 allowConfig=true;reply=mode;
 const page=render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");await click("居家场景");expect(posts).toEqual([]);
 await click("准备补图方案");await screen.findByRole("button",{name:"确认生成场景图"});
 expect(active).toBe(homeTemplate);expect(posts).toEqual(["templates","prepare"]);
 page.unmount();render(<ChatSceneCard {...props} scene={manual}/>);
 await screen.findByRole("button",{name:"确认生成场景图"});expect(posts).toEqual(["templates","prepare"]);
 items=[template];await click("确认生成场景图");await screen.findByRole("alert");
 expect(posts).toEqual(["templates","prepare"]);
});
it.each(["missing","wrong"] as const)("does not continue on missing or incorrect template receipt (%s)",async mode=>{
 reply=mode;allowConfig=true;
 render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");await click("居家场景");await click("准备补图方案");
 await screen.findByRole("alert");await click("查看原进度");
 await screen.findByRole("button",{name:"准备补图方案"});
 expect(posts).toEqual(["templates"]);
 if(mode==="missing"){await click("准备补图方案");await screen.findByRole("alert");expect(posts).toEqual(["templates"])}
});
it("cannot create a template without configure access",async()=>{
 render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");await click("居家场景");await click("准备补图方案");await screen.findByRole("alert");
 expect(posts).toEqual([]);
});

it("recovers a missing template reply on the same home key, only after an explicit continuation",async()=>{
 reply="missing";allowConfig=true;
 const page=render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");await click("居家场景");await click("准备补图方案");
 await screen.findByRole("alert");page.unmount();
 render(<ChatSceneCard {...props} scene={manual}/>);
 await click("补场景图");expect(screen.getByRole("button",{name:"居家场景"})).toHaveAttribute("aria-pressed","true");
 await click("准备补图方案");await screen.findByRole("alert");expect(posts).toEqual(["templates"]);
 reply="ok";await click("继续原居家模板准备");await screen.findByRole("button",{name:"确认生成场景图"});
 expect(posts).toEqual(["templates","templates","prepare"]);
});

function galleryFixture(){
 const roles=["product_identity","usage_scene","structure","detail_closeup","product_overview","key_benefits"];
 const tasks=roles.map(purpose=>({id:purpose,purpose,brief:purpose}));
 const image={...template.image,carousel:tasks.slice(0,3),detail:tasks.slice(3)} as ImageSetTemplate;
 const gallery={conversationId:id(),messageId:id(),image,originals:[scene.image],key:id(),remainingKey:id(),remainingAction:id(),
  shots:roles.map((purpose,i)=>({purpose,decision:i===3||i===4?"recommend" as const:"covered" as const,image:scene.image,value:purpose}))};
 const previous=globalThis.fetch;
 const ids=[id(),id()],saved=new Map<string,ReturnType<typeof run>>();
 const requests:Record<string,unknown>[]=[];
 let fail=false;
 items.push({...template,image});
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  const path=url.split("?")[0],action=path.split("/").at(-1)!;
  const index=action===gallery.remainingKey||path.includes(ids[1])||new Headers(init.headers).get("Idempotency-Key")===gallery.remainingKey?1:0;
  const current=saved.get(ids[index]);
  if([scene.planKey,gallery.remainingKey,...ids].includes(action))return current?respond(current):respond({code:"IMAGE_NOT_FOUND"},404);
  const body=JSON.parse(String(init.body??"{}"));
  if(action==="prepare"){
   requests.push(body);posts.push(action);
   const initial=run(),task=roles[3+index];
   const result={...initial,runId:ids[index],memberTemplate:image,plan:{...initial.plan,gallery:body.gallery}};
   result.slots[0].slotId=result.slots[0].recipe.Purpose=task;
   saved.set(ids[index],result);
   return respond(result,201);
  }
  if(action==="confirm"&&current){
   posts.push(action);
   Object.assign(current,{generationAdmitted:true,status:"awaiting_final_approval",approvalAvailable:true,candidateSelectionAvailable:true,confirmationActionId:body.actionId,resultDigest:digest});
   Object.assign(current.slots[0],{status:"accepted",attempt:1,candidates:[{assetId,url:asset.url,width:1024,height:1024}]});
   if(fail)throw Error("reply lost");
   return respond({runId:ids[index],status:"accepted"},202);
  }
  return previous(url,init);
 }));
 return {open:()=>render(<ChatSceneCard {...props} scene={{...scene,gallery}}/>),gallery,requests,ids,lose:()=>{fail=true},saved};
}

it("keeps existing images without any submission if nothing is missing",async()=>{
 const a=galleryFixture();
 for(const shot of a.gallery.shots)shot.decision="covered";
 a.open();await screen.findByText(/无需生成/);
 expect(posts).toEqual([]);expect(f.execute).not.toHaveBeenCalled();
});
it("previews just one missing shot and requires an explicit confirmation even for the last one",async()=>{
 const a=galleryFixture(),view=a.open();
 await click("准备首张");await click("生成首张预览");
 await screen.findByRole("button",{name:"核对余图"});
 expect(posts).toEqual(["prepare","confirm"]);
 expect(a.requests[0]).toMatchObject({selectedTaskIds:["detail_closeup"],gallery:{firstKey:scene.planKey,shots:[{taskId:"detail_closeup",originalId:original},{taskId:"product_overview",originalId:original}]}});
 view.unmount();a.open();await click("核对余图");
 await screen.findByRole("button",{name:"确认首张并生成剩余 1 张"});
 expect(posts).toEqual(["prepare","confirm","prepare"]);
 expect(a.requests[1]).toMatchObject({selectedTaskIds:["product_overview"],gallery:{preview:{runId:a.ids[0],planDigest:sha,resultDigest:digest,assetId,attempt:1,slotId:"detail_closeup"}}});
 await click("确认首张并生成剩余 1 张");
 await screen.findByText(/余图已生成/);
 expect(posts).toEqual(["prepare","confirm","prepare","confirm"]);
});
it("recovers a lost first confirmation by reading only",async()=>{
 const a=galleryFixture(),v=a.open();a.lose();
 await click("准备首张");await click("生成首张预览");await screen.findByRole("alert");
 v.unmount();a.open();await screen.findByRole("button",{name:"核对余图"});
 expect(posts).toEqual(["prepare","confirm"]);
});

it("switches independently between verified previews in one gallery without sending another command",()=>{
 const a = galleryFixture();
 const base = run();
 const ready = (purpose: string, candidates = base.slots[0].candidates) => ({
  ...base.slots[0], slotId: purpose, status: "accepted" as const, attempt: 1, candidates,
 });
 const generated = [{assetId,url:asset.url,width:1024,height:1024}];
 render(<GalleryResults gallery={a.gallery} run={{...base, slots:[
  ready("detail_closeup", generated),
  ready("product_overview", [{...generated[0],assetId:id(),url:"https://media.example.org/overview.png"}]),
  ready("structure", generated),
 ]} as ImageSetRun}/>);
 expect(screen.getByRole("button",{name:"查看材质微距"})).toHaveAttribute("aria-pressed","true");
 expect(screen.getByAltText("生成的材质微距")).toBeVisible();
 expect(screen.queryByRole("button",{name:"查看外观结构"})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"查看画册首屏"}));
 expect(screen.getByRole("button",{name:"查看画册首屏"})).toHaveAttribute("aria-pressed","true");
 expect(screen.getByAltText("生成的画册首屏")).toHaveAttribute("src","https://media.example.org/overview.png");
 expect(screen.queryByAltText("生成的材质微距")).toBeNull();
 expect(screen.getByAltText("参考原图")).toBeVisible();
 expect(posts).toEqual([]);
});
