import type {ImageSetTemplate} from "@/lib/contracts/image-set-configuration";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {render,screen,cleanup,fireEvent,waitFor,within} from "@testing-library/react";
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
 permissions:[...(allowConfig?["workbench.agent.configure"]:[]),"workbench.agent.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","listingkit.image_agent.read","listingkit.image_agent.write"],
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
it.each([true,false])("excludes manual OpenAI edits from the dedicated Chat scene path, dedicated route present=%s",async dedicated=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const manualEdit={...option,ability:"editing",model:"official-image",quality:"low",
  route:{BindingID:"editing-11111111-1111-8111-8111-111111111111",RevisionID:"saved-v1"}};
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?
  Promise.resolve(respond({...common,options:dedicated?[manualEdit,option]:[manualEdit]})):base(url,init));
 open();await click("准备补图方案");
 if(dedicated)await screen.findByRole("button",{name:"确认生成场景图"});
 else expect(await screen.findByRole("alert")).toHaveTextContent(/核对企业 OpenAI/);
 expect(posts).toEqual(dedicated?["prepare"]:[]);
});
it("never resumes a manual editing route through the Chat scene confirmation",async()=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const previous=run();
 previous.plan.Route={BindingID:"editing-11111111-1111-8111-8111-111111111111",RevisionID:"saved-v1"};
 previous.slots[0].recipe.Quote.Quality="low";
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes(scene.planKey)||String(url).endsWith(runId)?
  Promise.resolve(respond(previous)):base(url,init));
 open();await screen.findByRole("alert");
 expect(screen.queryByRole("button",{name:"确认生成场景图"})).toBeNull();
 expect(posts).toEqual([]);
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
 expect(screen.getByText("生成 1 张 1024x1024 场景图，不加文字。将原图发送至企业 OpenAI。")).toBeVisible();
 expect(screen.queryByText(/按企业账户用量计费/)).toBeNull();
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

function galleryFixture(extra?:{id:string;url:string}[]){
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
  if(action==="sources"&&extra)return respond({...common,source,manualReplacementAvailable:false,perSlotReferencesAvailable:true,evidence:{},originals:extra.map((i,n)=>({id:i.id,width:640,height:640,displayUrl:i.url,originalPosition:n+1}))});
  if(action==="prepare"){
   requests.push(body);posts.push(action);
   const initial=run(),base=initial.slots[0];
   const slots=body.selectedTaskIds.map((slotId:string)=>({...base,slotId,recipe:{...base.recipe,References:[{AssetID:body.gallery.shots.find((s:{taskId:string})=>s.taskId===slotId).originalId}],Purpose:body.gallery?.expansion?.frames[body.gallery.shots.findIndex((shot:{taskId:string})=>shot.taskId===slotId)]?.purpose??slotId}}));
   const result={...initial,runId:ids[index],slots,images:slots.length,memberTemplate:image,plan:{...initial.plan,gallery:body.gallery}};
   saved.set(ids[index],result);
   return respond(result,201);
  }
  if(action==="confirm"&&current){
   posts.push(action);
   Object.assign(current,{generationAdmitted:true,status:"awaiting_final_approval",approvalAvailable:true,candidateSelectionAvailable:true,confirmationActionId:body.actionId,resultDigest:digest});
   current.slots.forEach((slot,i)=>Object.assign(slot,{status:"accepted",attempt:1,candidates:[{assetId:i?assetId+i:assetId,url:index===0?asset.url:asset.url+"?n="+i,width:1024,height:1024}]}));
   if(fail)throw Error("reply lost");
   return respond({runId:ids[index],status:"accepted"},202);
  }
  return previous(url,init);
 }));
 return {open:()=>render(<ChatSceneCard {...props} scene={{...scene,gallery}}/>),gallery,requests,ids,lose:()=>{fail=true},saved};
}

function installPhotoDialog(){
 HTMLDialogElement.prototype.showModal=function(){this.open=true};
 HTMLDialogElement.prototype.close=function(){this.open=false};
}
it("inspects a reused detail in the saved original, without creating an image job or keeping it across messages",async()=>{
 installPhotoDialog();
 const a=galleryFixture(),second="https://media.example.org/close.png";
 for(const shot of a.gallery.shots)shot.decision="covered";
 a.gallery.originals.push(second);
 a.gallery.shots[2].image=second;
 a.gallery.shots[3].image=second;
 const view=a.open();
 const opener=screen.getByRole("button",{name:/查看原图 2/});
 expect(opener).toHaveTextContent("材质微距");
 opener.focus();
 fireEvent.click(opener);
 const dialog=screen.getByRole("dialog");
 const image=within(dialog).getByRole("img");
 expect((image as HTMLImageElement).src).toBe(location.origin+"/api/image-proxy?url="+encodeURIComponent(second));
 const zoom=within(dialog).getByRole("button",{name:/原始尺寸/});
 fireEvent.click(zoom);
 expect(zoom).toHaveAttribute("aria-pressed","true");
 fireEvent.click(within(dialog).getByRole("button",{name:"关闭"}));
 expect(opener).toHaveFocus();
 fireEvent.click(opener);
 view.rerender(<ChatSceneCard {...props} scene={{...scene,gallery:{...a.gallery,messageId:id()}}}/>);
 expect(screen.queryByRole("dialog")).toBeNull();
 expect(posts).toEqual([]);expect(f.execute).not.toHaveBeenCalled();
});

it("keeps reused, uncertain and unphotographed details out of a mixed preview",async()=>{
 const a=galleryFixture();
 const shots=a.gallery.shots;
 shots[3].decision="covered";
 const gallery={...a.gallery,shots:shots.map((s,i)=>i===2||i===5?{
  ...s,image:undefined,decision:i===2?"photograph" as const:"unsure" as const,value:i===2?"需实拍鞋底":"请核实图案"
 }:s)};
 render(<ChatSceneCard {...props} scene={{...scene,gallery}}/>);
 expect(screen.getByText(/需要实拍.*鞋底/)).toBeVisible();
 expect(screen.getByText(/待核实.*核实图案/)).toBeVisible();
 await click("准备首张");
 await screen.findByRole("button",{name:"生成首张预览"});
 expect(screen.getByText(/企业 OpenAI · 1 张/)).toBeVisible();
 expect(screen.queryByText(/按企业账户实际用量计费/)).toBeNull();
 expect(a.requests[0]).toMatchObject({selectedTaskIds:["product_overview"],gallery:{shots:[{taskId:"product_overview",originalId:original}]}});
 expect(posts).toEqual(["prepare"]);
});

it("compares the actual reference and one preview without generating remaining shots",async()=>{
 installPhotoDialog();
 const a=galleryFixture(),view=a.open();
 await click("准备首张");await click("生成首张预览");
 const open=await screen.findByRole("button",{name:/对照.*材质微距/});
 fireEvent.click(open);
 const dialog=within(screen.getByRole("dialog"));
 const [source,preview]=dialog.getAllByRole("img");
 expect((source as HTMLImageElement).src).toBe(location.origin+"/api/image-proxy?url="+encodeURIComponent(scene.image));
 expect(preview).toHaveAttribute("src",asset.url);
 fireEvent.error(preview);
 expect(await dialog.findByRole("alert")).toBeVisible();
 expect(dialog.getAllByRole("img")).toEqual([source]);
 view.rerender(<ChatSceneCard {...props} member="different" scene={{...scene,gallery:a.gallery}}/>);
 expect(screen.queryByRole("dialog")).toBeNull();
 expect(posts).toEqual(["prepare","confirm"]);
});

it("keeps existing images without any submission if nothing is missing",async()=>{
 const a=galleryFixture();
 for(const shot of a.gallery.shots)shot.decision="covered";
 a.open();await screen.findByText(/无需生成/);
 expect(screen.queryByText(/实际模板要求|逐张核对/)).toBeNull();
 expect(posts).toEqual([]);expect(f.execute).not.toHaveBeenCalled();
});
it("separates the analysis suggestion from the first shot's template before confirmation and on reload",async()=>{
 const a=galleryFixture(),brief="在温润浅米色背景下方完整展示商品。";
 a.gallery.shots[3].decision="covered";
 a.gallery.shots[4].value="建议白底首屏";
 a.gallery.image.detail[1].brief=brief;
 const view=a.open();
 await waitFor(()=>expect(screen.getByRole("button",{name:"准备首张"})).toBeEnabled());
 expect(screen.getByText(/整理建议/)).toBeVisible();
 expect(screen.getByText(/白底首屏/).closest("details")).not.toBeNull();
 expect(screen.getByText(brief).closest("li")).toHaveTextContent("画册首屏");
 expect(screen.getByText(/小字.*图案/)).toBeVisible();
 await click("准备首张");
 await screen.findByRole("button",{name:"生成首张预览"});
 expect(screen.getByText(/首张.*实际模板要求/)).toBeVisible();
 expect(screen.getByText(brief)).toBeVisible();
 view.unmount();a.open();
 await screen.findByRole("button",{name:"生成首张预览"});
 expect(screen.getByText(brief)).toBeVisible();
 expect(posts).toEqual(["prepare"]);
});
it("does not show a new gallery brief while recovering a mismatched original run",async()=>{
 const a=galleryFixture(),view=a.open();
 await click("准备首张");await screen.findByRole("button",{name:"生成首张预览"});
 view.unmount();
 a.gallery.image=structuredClone(a.gallery.image);
 a.gallery.image.detail[0].brief="改版后才有的构图";
 a.open();
 expect(screen.queryByText(/改版后才有的构图/)).toBeNull();
 await screen.findByRole("alert");
 expect(screen.queryByText(/实际模板要求|改版后才有的构图/)).toBeNull();
 expect(posts).toEqual(["prepare"]);
});
it("keeps the original task order and shows only the requested slots for a multi-shot remainder",async()=>{
 const a=galleryFixture();
 a.gallery.shots[0].decision="recommend";
 a.gallery.image.carousel[0].brief="主图保留原有阴影";
 a.gallery.image.detail[0].brief="微距展示纹路";
 a.gallery.image.detail[1].brief="画册上方留白";
 a.open();await click("准备首张");
 await screen.findByRole("button",{name:"生成首张预览"});
 expect(screen.getByText("主图保留原有阴影")).toBeVisible();
 expect(screen.queryByText("微距展示纹路")).toBeNull();
 await click("生成首张预览");await click("核对余图");
 await screen.findByRole("button",{name:"确认首张并生成剩余 2 张"});
 const list=screen.getByText("微距展示纹路").closest("ul");
 expect(list).toHaveTextContent(/材质微距.*微距展示纹路.*画册首屏.*画册上方留白/);
 expect(list).not.toHaveTextContent("主图保留原有阴影");
 expect(posts).toEqual(["prepare","confirm","prepare"]);
});
it("previews just one missing shot and requires an explicit confirmation even for the last one",async()=>{
 const a=galleryFixture();
 a.gallery.image.detail[0].brief="原图可见的边缘微距";
 a.gallery.image.detail[1].brief="浅色背景上方留白";
 const view=a.open();
 await click("准备首张");await click("生成首张预览");
 await waitFor(()=>expect(screen.getByRole("button",{name:"核对余图"})).toBeEnabled());
 expect(screen.getByText("原图可见的边缘微距").closest("li")).toHaveTextContent("材质微距");
 expect(screen.getByText("浅色背景上方留白").closest("li")).toHaveTextContent("画册首屏");
 expect(posts).toEqual(["prepare","confirm"]);
 expect(a.requests[0]).toMatchObject({selectedTaskIds:["detail_closeup"],gallery:{firstKey:scene.planKey,shots:[{taskId:"detail_closeup",originalId:original},{taskId:"product_overview",originalId:original}]}});
 view.unmount();a.open();await click("核对余图");
 await screen.findByRole("button",{name:"确认首张并生成剩余 1 张"});
 expect(screen.getByText(/余图.*实际模板要求/)).toBeVisible();
 expect(screen.getByText("浅色背景上方留白")).toBeVisible();
 expect(posts).toEqual(["prepare","confirm","prepare"]);
 expect(a.requests[1]).toMatchObject({selectedTaskIds:["product_overview"],gallery:{preview:{runId:a.ids[0],planDigest:sha,resultDigest:digest,assetId,attempt:1,slotId:"detail_closeup"}}});
 fireEvent.load(await screen.findByAltText("生成的材质微距"));
 await click("确认首张并生成剩余 1 张");
 fireEvent.click(await screen.findByText(/余图已生成/));
 expect(screen.getByText("浅色背景上方留白")).toBeVisible();
 expect(posts).toEqual(["prepare","confirm","prepare","confirm"]);
});
it("recovers a lost first confirmation by reading only",async()=>{
 const a=galleryFixture(),v=a.open();a.lose();
 await click("准备首张");await click("生成首张预览");await screen.findByRole("alert");
 v.unmount();a.open();await screen.findByRole("button",{name:"核对余图"});
 expect(posts).toEqual(["prepare","confirm"]);
});

it("labels a different saved primary without moving the original evidence or starting generation",async()=>{
 const a=galleryFixture();
 a.gallery.originals.unshift("https://media.example.org/new-cover.jpg");
 f.item.mockResolvedValue({item,product:{images:a.gallery.originals.map(url=>({url}))}});
 a.open();
 expect(await screen.findByText("原主图建议 · 沿用 · 图 2")).toBeInTheDocument();
 expect(await screen.findByRole("button",{name:/查看原图 1 · 当前主图/})).toBeEnabled();
 expect(screen.queryByRole("button",{name:/查看原图 2 · 商品主图/})).toBeNull();
 expect(a.requests).toHaveLength(0);
});

it("counts shared originals once, previews one of five requested compositions and pauses across reopen",async()=>{
 const originals=[scene.image,"https://media.example.org/2.jpg","https://media.example.org/3.jpg"];
 const images=originals.map((url,i)=>({url,id:i?id():original}));
 const a=galleryFixture(images);
 const frames=["窗边","沙发","地毯","晨光","特写"].map((value,i)=>({purpose:i<4?"usage_scene" as const:"detail_closeup" as const,value}));
 const expansion={total:8,style:"浅米色家居风",frames};
 const gallery={...a.gallery,expansion,assessment:a.gallery.shots.map(s=>s.purpose==="detail_closeup"?{...s,decision:"photograph" as const,value:"需补拍接缝"}:s),originals,
 shots:frames.map(({value},i)=>({purpose:"extra-"+(i+1),decision:"recommend" as const,value,image:i===2?"https://media.example.org/3.jpg":scene.image}))};
 f.item.mockResolvedValue({item,product:{images:gallery.originals.map(url=>({url}))}});
 f.source.mockResolvedValue({source:fixed,images});
 const open=()=>render(<ChatSceneCard {...props} scene={{...scene,gallery}}/>);
 const view=open();
 expect(screen.getByText(/共 8 张/)).toBeVisible();
 expect(screen.getAllByText(/浅米色家居风/).length).toBeGreaterThan(0);
 await click("准备首张");
 await click("生成首张预览");
 await screen.findByRole("button",{name:"核对余图"});
 expect(a.requests[0]).toMatchObject({gallery:{shots:expect.arrayContaining([{taskId:"extra-3",originalId:images[2].id}])}});
 expect(a.requests[0]).toMatchObject({selectedTaskIds:["extra-1"],gallery:{expansion}});
 expect(posts).toEqual(["prepare","confirm"]);
 view.unmount();open();
 await screen.findByRole("button",{name:"核对余图"});
 expect(posts).toEqual(["prepare","confirm"]);
 await click("核对余图");
 const proceed=await screen.findByRole("button",{name:"确认首张并生成剩余 4 张"});
 expect(proceed).toBeDisabled();
 fireEvent.error(screen.getByAltText("生成的使用场景"));
 expect(proceed).toBeDisabled();
 await click("重新加载首张");
 fireEvent.load(screen.getByAltText("生成的使用场景"));
 await waitFor(()=>expect(proceed).toBeEnabled());
 expect(screen.getAllByText(/需补拍接缝/)[0]).toBeVisible();
 expect(a.requests[1]).toMatchObject({selectedTaskIds:["extra-2","extra-3","extra-4","extra-5"],gallery:{expansion,preview:{slotId:"extra-1",assetId}}});
 expect(posts).toEqual(["prepare","confirm","prepare"]);
 await click("确认首张并生成剩余 4 张");
 const area=await screen.findByRole("region",{name:"选用商品图"});
 expect(within(area).getByText("已选 8 / 8")).toBeVisible();
 expect(screen.queryByText(/请先核对首张的外观/)).toBeNull();
 await click("移出原图 2");
 expect(within(area).getByText("已选 7 / 8")).toBeVisible();
 await click("恢复原图 2");
 expect(within(area).getByText("已选 8 / 8")).toBeVisible();
});

async function completedGallery(){
 const a=galleryFixture(),page=a.open();
 const api=globalThis.fetch;
 const keys={requestId:id(),actionId:id()},childId=id();
 let redo:ReturnType<typeof run>|undefined;
 type Choice={kind:string;run_id:string;slot_id:string;presentation:typeof asset.presentation};
 let chosen:Choice[]=[],published:typeof asset[]=[];
 const head={action_id:"",payload_hash:""};
 const calls:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  const path=url.split("?")[0],action=path.split("/").at(-1)!;
  const body=JSON.parse(String(init.body??"{}"));
  if(action===keys.requestId||action===childId)return redo?respond(redo):respond({code:"IMAGE_NOT_FOUND"},404);
  if(action==="regenerate"){
   calls.push(action);
   expect(new Headers(init.headers).get("Idempotency-Key")).toBe(keys.requestId);
   const parent=a.saved.get(a.ids[0])!;
   expect(body.gallery.redo).toMatchObject({runId:a.ids[0],slotId:"detail_closeup",assetId});
   const one=run();
   redo={...one,runId:childId,memberTemplate:a.gallery.image,slots:[{...parent.slots[0],status:"pending",candidates:[],attempt:0}],
    plan:Object.assign({},parent.plan,{gallery:body.gallery,Regeneration:{RunID:a.ids[0]}})};
   return respond(redo,201);
  }
  if(action==="confirm"&&path.includes(childId)&&redo){
   calls.push("redo");
   expect(body.actionId).toBe(keys.actionId);
   Object.assign(redo,{status:"awaiting_final_approval",approvalAvailable:true,generationAdmitted:true,candidateSelectionAvailable:true,confirmationActionId:body.actionId,resultDigest:digest});
   Object.assign(redo.slots[0],{status:"accepted",attempt:1,candidates:[{assetId:id(),url:asset.url+"?new",width:1024,height:1024}]});
   return respond({runId:childId,status:"accepted"},202);
  }
  if(action==="inventory"&&approved)return respond({target:{head:{action_id:scene.approvalKey,payload_hash:sha},approval_action_id:scene.approvalKey,assets:published},generic:null});
  if(action==="preview"){
   calls.push(action);
   chosen=body.choices;
   published=chosen.map((c,i)=>({...asset,id:"selected-"+i,run_id:c.run_id??"",slot_id:c.slot_id??"",plan_revision:c.run_id?1:0,presentation:c.presentation,
    url:c.run_id?(c.run_id===childId?redo!:a.saved.get(c.run_id)!).slots[0].candidates[0].url:scene.image}));
   return respond({head,digest,assets:published});
  }
  if(action==="approve"){
   calls.push(action);
   expect(body.choices).toEqual(chosen);
   expect(body.selectionDigest).toBe(digest);
   expect(path).toContain(a.ids[1]);
   if(!unobserved){
    approved=true;
    Object.assign(a.saved.get(a.ids[1])!,{status:"completed",approvalAvailable:false});
   }
   if(lostApproval)throw Error();
   return respond({runId:a.ids[1],status:"accepted"},202);
  }
  if(action===scene.approvalKey&&approved)return respond({actionId:scene.approvalKey,selectionDigest:wrongApproval?sha:digest,assets:published});
  if(action==="confirm"&&path.includes(a.ids[0]))Object.assign(a.saved.get(a.ids[0])!,{galleryAlternatives:{detail_closeup:keys},regenerationAvailable:true});
  return api(url,init);
 }));
 await click("准备首张");await click("生成首张预览");
 await click("核对余图");fireEvent.load(await screen.findByAltText("生成的材质微距"));
 await click("确认首张并生成剩余 1 张");
 await screen.findByRole("region",{name:"选用商品图"});
 return {a,page,calls,selected:()=>chosen,childId};
}
function denyGalleryRead(endpoint:string){
 const api=globalThis.fetch;
 let denied=true;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(denied&&url.split("?")[0].endsWith(endpoint))return respond({code:"FORBIDDEN"},403);
  return api(url,init);
 }));
 return ()=>{denied=false};
}
it("requires a fresh preview after access is denied just before approval",async()=>{
 const {calls}=await completedGallery();
 await click("核对所选图片");
 await screen.findByRole("button",{name:"确认保存 3 张"});
 const restore=denyGalleryRead("/inventory");
 await click("确认保存 3 张");
 await screen.findByRole("alert");
 expect(screen.queryAllByRole("img")).toHaveLength(0);
 restore();
 await click("查看原进度");
 await screen.findByRole("region",{name:"选用商品图"});
 expect(screen.queryByRole("button",{name:"确认保存 3 张"})).toBeNull();
 expect(calls).toEqual(["preview"]);
 await click("核对所选图片");
 await screen.findByRole("button",{name:"确认保存 3 张"});
 expect(calls).toEqual(["preview","preview"]);
},15000);
it.each(["inventory","approval"])("hides gallery photos when the %s read loses access and recovers without resubmitting",async action=>{
 const {a,page,calls}=await completedGallery();
 await click("核对所选图片");await click("确认保存 3 张");
 await screen.findByText("已保存到自有商品");
 page.unmount();
 const restore=denyGalleryRead(action==="inventory"?"/inventory":"/approvals/"+scene.approvalKey);
 a.open();
 await screen.findByRole("alert");
 expect(screen.queryAllByRole("img")).toHaveLength(0);
 expect(screen.queryByRole("button",{name:/放大/})).toBeNull();
 restore();
 await click("查看原进度");
 await screen.findByText("已保存到自有商品");
 expect(screen.getAllByRole("img")).toHaveLength(3);
 expect(calls).toEqual(["preview","approve"]);
},15000);
it("uses a new version only after selection and recovers a mixed ordered gallery when the save response is lost",async()=>{
 const {a,page,calls,selected,childId}=await completedGallery();
 await click("查看材质微距，第 2 张");
 await click("重新生成");
 await screen.findByRole("button",{name:"确认重做这一张"});
 expect(screen.getByText("沿用原图和构图，将参考原图再次发送给企业 OpenAI。")).toBeVisible();
 expect(screen.queryByText(/按实际用量计费/)).toBeNull();
 expect(calls).toEqual(["regenerate"]);
 await click("确认重做这一张");
 await click("使用新版");
 await click("设为主图");
 await click("核对所选图片");
 await screen.findByRole("button",{name:"确认保存 3 张"});
 expect(selected().map(c=>c.run_id)).toEqual([childId,undefined,a.ids[1]]);
 expect(selected().map(c=>c.presentation.order)).toEqual([1,2,3]);
 lostApproval=true;await click("确认保存 3 张");
 await screen.findByRole("alert");page.unmount();a.open();
 await screen.findByText("已保存到自有商品");
 expect(screen.getByRole("button",{name:"查看材质微距，主图"})).toBeEnabled();
 expect(calls).toEqual(["regenerate","redo","preview","approve"]);
 expect(f.execute).not.toHaveBeenCalled();
},15000);
it("allows originals alone, never reposts an unresolved save and refuses another window's result",async()=>{
 const {a,page,calls,selected}=await completedGallery();
 await click("移出材质微距");await click("移出画册首屏");
 await click("核对所选图片");await screen.findByRole("button",{name:"确认保存 1 张"});
 expect(selected()).toMatchObject([{kind:"source",source_id:original}]);
 unobserved=true;lostApproval=true;
 await click("确认保存 1 张");
 await screen.findByRole("alert");page.unmount();
 const again=a.open();await screen.findByText("正在核对保存结果");
 expect(screen.queryByText("确认保存 1 张")).toBeNull();
 again.unmount();approved=true;wrongApproval=true;a.open();
 await screen.findByRole("alert");expect(screen.queryByText("已保存到自有商品")).toBeNull();
 expect(calls).toEqual(["preview","approve"]);
},15000);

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

it("pins just the chosen original when another source blocks whole-batch transfer",async()=>{
 f.batch.mockResolvedValue({id:batchId,revision:1,count:2,supplyTransferSupported:false,selectableSourceKinds:["own"]});
 f.receipt.mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404)).mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404));
 open();
 await click("准备补图方案");
 await waitFor(()=>expect(f.execute).toHaveBeenCalledWith("transfer",{batchId,expectedRevision:1,itemIds:[itemId]},scene.transferKey,true));
 expect(posts).not.toContain("confirm");
});
