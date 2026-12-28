import {configurationRequest,ConfigurationError} from "@/lib/api/agent-configuration";
import {configReceiptSchema} from "@/lib/contracts/agent-configuration";
import {canTransferItem} from "@/lib/contracts/product-collection";
import {readCollectionBatch,readCollectionItem,type CollectionScope} from "@/lib/api/product-collection";
import {listSupplySources,readSupplySource,readSupplyTransfer,SupplyAPIError} from "@/lib/api/supply-chain";
import {imageSetRequest,ImageSetError,type ImageSetScope} from "@/lib/api/product-image-set";
import {genericImagePresets,matchesGenericImagePreset} from "@/lib/image-template-presets";
import type {SavedScene} from "@/lib/contracts/ai-workbench";
import type {ImageAgentTemplate} from "@/lib/contracts/image-set-configuration";
import {imageMemberSettingsSchema,imageMemberTemplatesSchema,imageGenerationOptionsSchema,imageSetSourcesSchema,
 imageSetRunSchema,imageSetInventorySchema,imageSetApprovalSchema,providerImageUsageUnit,
 type ImageSetPrepare,type ImageSetRun,type ImageSetSelection,type ImageSetInventory} from "@/lib/contracts/product-image-set";

export class SceneIssue extends Error {}
const changed="商品、原图或补图方案已变化。请重新核对，原图仍保留。";
const preset=genericImagePresets.find(p=>p.image.carousel[0]?.purpose==="usage_scene")!;
const task=preset.image.carousel[0]!;

export async function sceneSource(scope:CollectionScope,itemId:string,scene:SavedScene,signal:AbortSignal){
 const first=await readCollectionItem(scope,itemId,signal);
 const batch=await readCollectionBatch(scope,first.item.batchId,signal);
 const {item,product}=await readCollectionItem(scope,itemId,signal);
 if(item.id!==itemId||batch.id!==first.item.batchId||!canTransferItem(batch,item)||
    item.source.kind!=="own"||item.source.version!==scene.version||item.source.publicationId!==scene.publicationId||
    !product.images?.some(i=>i.url===scene.image)||scene.gallery?.originals.some(url=>!product.images?.some(i=>i.url===url)))throw new SceneIssue(changed);
 const command={batchId:batch.id,expectedRevision:batch.revision,itemIds:[itemId]};
 const receipt=await readSupplyTransfer(scope,scene.transferKey,signal).catch(e=>{
  if(e instanceof SupplyAPIError&&e.status===404&&e.code==="NOT_FOUND")return null;
  throw e;
 });
 if(!receipt)return {command};
 const p=receipt.preparation;
 if(p.count!==1||p.sourceBatchId!==batch.id||p.sourceRevision>batch.revision)throw new SceneIssue(changed);
 const page=await listSupplySources(scope,p.id,{limit:2},signal),one=page.items[0];
 if(!one||page.total!==1||page.items.length!==1||page.nextCursor)throw new SceneIssue(changed);
 const fixed=await readSupplySource(scope,one.id,signal);
 for(const source of [one,fixed.source]){
  if(source.id!==one.id||source.preparationId!==p.id||source.collectionItemId!==item.id||source.collectionRevision!==item.revision||
    source.source.kind!=="own"||source.source.version!==scene.version||source.source.publicationId!==scene.publicationId||
    source.source.productKey!==item.source.productKey)throw new SceneIssue(changed);
 }
 const photo=fixed.images.filter(i=>i.url===scene.image);
 if(fixed.contentChanged||fixed.adopted||photo.length!==1)throw new SceneIssue(changed);
 return {command,fixed:{scope:{...scope,kind:"supply" as const,contextId:one.id},product:item.source.productKey,original:photo[0].id,images:fixed.images}};
}

export type Fixed=NonNullable<Awaited<ReturnType<typeof sceneSource>>["fixed"]>;
type SceneTemplate=Pick<ImageAgentTemplate,"image">;
type Exact={templateId:string;revision:string};
async function sceneTemplate(scope:ImageSetScope,query:string,signal:AbortSignal,desired:SceneTemplate,exact?:Exact):Promise<ImageAgentTemplate|undefined>{
 let cursor="";
 const visited=new Set<string>();
 do{
  if(visited.has(cursor))throw new SceneIssue(changed);
  visited.add(cursor);
  const page=await imageSetRequest(scope,"member-templates",imageMemberTemplatesSchema,{signal,query:query+(cursor?"&cursor="+encodeURIComponent(cursor):"")});
  const matched=page.items.find(t=>(!exact||t.templateId===exact.templateId&&t.version===exact.revision)&&matchesGenericImagePreset(t,desired));
  if(matched)return matched;
  cursor=page.nextCursor;
 }while(cursor);
}

// Only an explicit prepare can supply beforeCreate. Reads and confirmation
// must never change the enterprise catalog.
async function ensurePreset(gallery:boolean,scope:ImageSetScope,query:string,signal:AbortSignal,home:NonNullable<SavedScene["home"]>,beforeCreate:()=>void){
 beforeCreate();
 let exact:Exact|undefined;
 try{
  const result=await configurationRequest(scope,"product.image.agent/templates",configReceiptSchema,{
   method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":home.key},body:JSON.stringify({preset:gallery?"product-gallery-v1":"home-scene-v1"}),signal
  });
  if(result.operation!=="create-template"||result.agentId!=="product.image.agent"||!result.templateId||!result.version)throw new SceneIssue(changed);
  exact={templateId:result.templateId,revision:result.version};
 }catch(error){
  if(error instanceof SceneIssue)throw error;
  if(error instanceof ConfigurationError&&error.status===403)throw new SceneIssue("你没有保存企业模板的权限，请联系管理员准备图片模板。");
  if(error instanceof ConfigurationError&&error.status===409)throw new SceneIssue("原图片模板已变更，请先在图片智能体中核对。");
  signal.throwIfAborted();
 }
 // The member read supplies the authoritative version even if the reply was lost.
 const template=await sceneTemplate(scope,query,signal,home,exact);
 if(!template)throw new SceneIssue("还没查到可用的图片模板，请稍后核对。不会自动重复创建。");
 return template;
}

export function isHome(run:ImageSetRun,scene:SavedScene){
 return !!(scene.home&&run.memberTemplate&&matchesGenericImagePreset({image:run.memberTemplate,lifecycle:"ACTIVE",targetPlatform:"product"},scene.home));
}

type Stage=NonNullable<ImageSetPrepare["gallery"]>;
export function galleryShots(scene:SavedScene){
 return scene.gallery?.shots.filter(shot=>shot.decision==="recommend")??[];
}
function galleryStage(scene:SavedScene,fixed:Fixed,first?:ImageSetRun):Stage|undefined{
 const gallery=scene.gallery;
 if(!gallery)return;
 const shots=galleryShots(scene).map(({purpose,image})=>{
  const match=fixed.images.filter(i=>i.url===image);
  if(!image||!gallery.originals.includes(image)||match.length!==1)throw new SceneIssue(changed);
  return {taskId:purpose,originalId:match[0].id};
 });
 if(!shots.length)throw new SceneIssue(changed);
 const stage:Stage={conversationId:gallery.conversationId,messageId:gallery.messageId,firstKey:scene.planKey,firstAction:scene.confirmKey,shots,expansion:gallery.expansion,...(gallery.storyboard?{storyboardDigest:gallery.storyboard.digest}:{})};
 if(first){
  const slot=first.slots[0];
  if(shots.length<2||first.status!=="awaiting_final_approval"||!first.approvalAvailable||!first.resultDigest||
    first.pendingCommand||first.recoverableEffects?.length||slot.status!=="accepted"||slot.candidates.length!==1||
    first.confirmationActionId!==scene.confirmKey)throw new SceneIssue(changed);
  stage.preview={runId:first.runId,planRevision:first.planRevision,planDigest:first.planDigest,resultDigest:first.resultDigest,
   slotId:slot.slotId,attempt:slot.attempt,assetId:slot.candidates[0].assetId};
 }
 return stage;
}
export async function scenePlan(fixed:Fixed,scene:SavedScene,signal:AbortSignal,home=false,beforeCreate?:()=>void,exact?:Exact,first?:ImageSetRun){
 const desired=scene.gallery??(home?scene.home:preset);
 if(!desired)throw new SceneIssue(changed);
 const {scope,original,product}=fixed;
 const query=new URLSearchParams({effectiveCatalogVersion:scene.version}).toString();
 const [sources,settings,routes,found]=await Promise.all([
  imageSetRequest(scope,"sources",imageSetSourcesSchema,{query,signal}),
  imageSetRequest(scope,"member-settings",imageMemberSettingsSchema,{query,signal}),
  imageSetRequest(scope,"model-options",imageGenerationOptionsSchema,{signal}),
  sceneTemplate(scope,query,signal,desired,exact)
 ]);
 const source=sources.source;
 if(!sources.perSlotReferencesAvailable||source.ProductID!==product||source.OriginalPublicationID!==scene.publicationId||
    source.OriginalVersion!==scene.version||source.EffectiveVersion!==scene.version||source.ApplyReceiptID||
    !sources.originals.some(o=>o.id===original&&(o.managed||o.displayUrl===scene.image)))throw new SceneIssue(changed);
 if(settings.activation!=="ENABLED"||!settings.mode||settings.mode.mode==="read_only")throw new SceneIssue("商品图片智能体还不能生成图片，请核对使用权限。");
 // Chat uses only the dedicated image route. Manual editing requires explicit selection in the product flow.
 const owned=routes.options.filter(o=>!o.ability&&o.provider==="openai"&&o.unitVersion===providerImageUsageUnit&&o.route);
 if(owned.length!==1)throw new SceneIssue("请在图片智能体中核对企业 OpenAI 连接，当前无法确定用哪一个生成。");
 const option=owned[0];
 const gallery=galleryStage(scene,fixed,first);
 if(gallery?.shots.some((shot,i)=>!sources.originals.some(o=>o.id===shot.originalId&&(o.managed||o.displayUrl===galleryShots(scene)[i].image))))throw new SceneIssue(changed);
 if(first&&(first.plan.Route?.BindingID!==option.route?.BindingID||first.plan.Route?.RevisionID!==option.route?.RevisionID))throw new SceneIssue(changed);
 let template=found;
 if(!template){
  if(exact)throw new SceneIssue(changed);
  const configured=scene.gallery??(home?scene.home:undefined);
  if(!configured)throw new SceneIssue("还没有可用的「通用使用场景」模板。请在图片智能体中添加后重试。");
  if(!beforeCreate)throw new SceneIssue(scene.gallery?"请有图片智能体配置权限的成员先准备商品套图模板。":"企业还没有居家模板，请有图片智能体配置权限的成员先准备。");
  template=await ensurePreset(!!gallery,scope,query,signal,configured,beforeCreate);
 }
 const body:ImageSetPrepare={route:option.route,text:{mode:"none"},expectedModeRevision:settings.mode.revision,
  template:{templateId:template.templateId,revision:template.version},target:{Platform:"product"},
  selectedTaskIds:[task.id],effectiveCatalogVersion:scene.version,perSlot:{selections:[{taskId:task.id,originalId:original}]}};
 if(gallery){
  const selections=first?gallery.shots.slice(1):gallery.shots.slice(0,1);
  body.gallery=gallery;
  body.selectedTaskIds=selections.map(s=>s.taskId);
  body.perSlot={selections};
 }
 return {body,option,fixed,scene,desired,first};
}
type Plan=Awaited<ReturnType<typeof scenePlan>>;
export type Alternative={parent:ImageSetRun;slotId:string;requestId:string;actionId:string};
type Binding=Pick<Plan,"fixed"|"scene">&{first?:ImageSetRun;alternative?:Alternative};
export function redoStage(stage:Stage,redo:Alternative){
 const {parent,slotId}=redo,slot=parent.slots.find(s=>s.slotId===slotId);
 if(!slot||slot.status!=="accepted"||slot.candidates.length!==1||!parent.resultDigest)throw new SceneIssue(changed);
 return {...stage,redo:{runId:parent.runId,planRevision:parent.planRevision,planDigest:parent.planDigest,resultDigest:parent.resultDigest,
  slotId,attempt:slot.attempt,assetId:slot.candidates[0].assetId}};
}
export function verifyScene(run:ImageSetRun,{fixed,scene,first,alternative}:Binding,live?:Plan){
 const option=live?.option;
 if(live && (run.slots[0]?.recipe.Background!==live.desired.image.background||run.template?.templateId!==live.body.template?.templateId||run.template?.revision!==live.body.template?.revision||
   run.plan.Route?.BindingID!==option?.route?.BindingID||run.plan.Route?.RevisionID!==option?.route?.RevisionID||
   run.modeRevision!==live.body.expectedModeRevision||run.slots[0]?.recipe.Quote.Model!==option?.model||
   run.slots[0]?.recipe.Quote.Resolution!==option?.resolution||run.slots[0]?.recipe.Quote.Quality!==option?.quality))throw new SceneIssue(changed);
 const {Source:s,Target:t,Route:r}=run.plan;
 const base=galleryStage(scene,fixed,first);
 const stage=base&&alternative?redoStage(base,alternative):base;
 if(JSON.stringify(run.plan.gallery)!==JSON.stringify(stage))throw new SceneIssue(changed);
 const shots=stage?(alternative?stage.shots.filter(s=>s.taskId===alternative.slotId):first?stage.shots.slice(1):stage.shots.slice(0,1)):[{taskId:task.id,originalId:fixed.original}];
 const action=alternative?.actionId??(first?scene.gallery?.remainingAction:scene.confirmKey);
 if(alternative&&(run.plan.Regeneration?.RunID!==alternative.parent.runId||run.plan.Regeneration.ColorRework||shots.length!==1||run.template?.templateId!==alternative.parent.template?.templateId||run.template?.revision!==alternative.parent.template?.revision||r?.BindingID!==alternative.parent.plan.Route?.BindingID||r?.RevisionID!==alternative.parent.plan.Route?.RevisionID))throw new SceneIssue(changed);
 if(first&&(first.template?.templateId!==run.template?.templateId||first.template?.revision!==run.template?.revision||
  first.plan.Route?.BindingID!==r?.BindingID||first.plan.Route?.RevisionID!==r?.RevisionID))throw new SceneIssue(changed);
 if(run.images!==shots.length||run.slots.length!==shots.length||run.unitVersion!==providerImageUsageUnit||run.points!=="0"||
   !run.template||
   s.OperationID!==fixed.scope.contextId||s.ContextKind!=="supply"||s.ProductID!==fixed.product||
   s.OriginalPublicationID!==scene.publicationId||s.OriginalVersion!==scene.version||s.EffectiveVersion!==scene.version||s.ApplyReceiptID||
   t.Platform!=="product"||t.StoreID||t.Site||t.RecordID||t.CategoryID||(!alternative&&run.plan.Regeneration)||run.plan.Method||run.plan.ColorImages||
   !run.plan.PerSlotReferences||run.plan.Text.Mode!=="none"||!r||r.BindingID.startsWith("editing-")||
   run.slots.some((slot,i)=>{
    const q=slot.recipe.Quote;
    return slot.slotId!==shots[i].taskId||slot.recipe.Purpose!==(stage?.expansion?.frames[stage.shots.indexOf(shots[i])]?.purpose??(stage?shots[i].taskId:task.purpose))||!!slot.recipe.VisibleText?.length||
     slot.recipe.References.length!==1||slot.recipe.References[0].AssetID!==shots[i].originalId||q?.Provider!=="openai"||!q.Model||q.BillingMode!=="usage_only"||
     stage&&slot.recipe.Background!==scene.gallery?.image.background||
     live&&(q.Model!==option?.model||q.Resolution!==option?.resolution||q.Quality!==option?.quality);
   })||run.policyAdoption||
   (run.generationAdmitted||run.confirmationActionId)&&run.confirmationActionId!==action)throw new SceneIssue(changed);
 return run;
}
export async function readScene(plan:Binding,signal:AbortSignal){
 let run:ImageSetRun;
 try{
  run=await imageSetRequest(plan.fixed.scope,"verify-prepare",imageSetRunSchema,{requestKey:plan.alternative?.requestId??(plan.first?plan.scene.gallery!.remainingKey:plan.scene.planKey),signal});
 }catch(e){
  if(e instanceof ImageSetError&&e.status===404&&e.code==="IMAGE_NOT_FOUND")return;
  throw e;
 }
 const current=await imageSetRequest(plan.fixed.scope,"read",imageSetRunSchema,{runId:run.runId,signal});
 const desired=plan.scene.gallery??(isHome(current,plan.scene)?plan.scene.home:preset);
 if(!desired||!current.memberTemplate||!matchesGenericImagePreset({image:current.memberTemplate,lifecycle:"ACTIVE",targetPlatform:"product"},desired)||
    current.slots[0]?.recipe.Background!==desired.image.background||
    current.runId!==run.runId||current.planDigest!==run.planDigest||current.quoteDigest!==run.quoteDigest||current.planRevision!==run.planRevision)throw new SceneIssue(changed);
 return verifyScene(current,plan);
}

export async function sceneSelection(plan:Binding,run:ImageSetRun,signal:AbortSignal):Promise<ImageSetSelection>{
 const slot=run.slots[0],candidate=slot.candidates[0];
 if(!candidate||slot.status!=="accepted"||!run.approvalAvailable||!run.candidateSelectionAvailable||run.status!=="awaiting_final_approval")throw new SceneIssue(changed);
 const {target}=await imageSetRequest(plan.fixed.scope,"inventory",imageSetInventorySchema,{runId:run.runId,signal});
 if(target.assets.length||target.head.action_id||target.approval_action_id)throw new SceneIssue("已有正式图片。请在图片智能体中一起核对，避免覆盖原来的选择。");
 return {actionId:plan.scene.approvalKey,planRevision:run.planRevision,resultDigest:run.resultDigest,expectedHead:target.head,
  choices:[{kind:"generated",run_id:run.runId,plan_revision:run.planRevision,slot_id:slot.slotId,attempt:slot.attempt,
   asset_id:candidate.assetId,result_digest:run.resultDigest,presentation:{group:"carousel",order:1}}]};
}

export function exactSceneAsset(run:ImageSetRun,assets:ImageSetInventory["target"]["assets"]){
 const asset=assets[0];
 // The Asset owner issues a new ID when selecting a candidate.
 if(assets.length!==1||asset.run_id!==run.runId||asset.plan_revision!==run.planRevision||
   asset.slot_id!==task.id||asset.url!==run.slots[0].candidates[0]?.url||
   asset.presentation?.group!=="carousel"||asset.presentation.order!==1||asset.presentation.color||asset.presentation.variant_id)throw new SceneIssue(changed);
 return asset;
}

export async function approvedScene(plan:Binding,run:ImageSetRun,digest:string|null,signal:AbortSignal){
 const receipt=await imageSetRequest(plan.fixed.scope,"approval",imageSetApprovalSchema,{runId:run.runId,approvalId:plan.scene.approvalKey,signal});
 if(receipt.actionId!==plan.scene.approvalKey||digest&&receipt.selectionDigest!==digest)throw new SceneIssue(changed);
 return exactSceneAsset(run,receipt.assets).url;
}
