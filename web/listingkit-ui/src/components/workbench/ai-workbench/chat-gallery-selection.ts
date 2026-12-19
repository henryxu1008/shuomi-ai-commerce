import {imageSetRequest} from "@/lib/api/product-image-set";
import {imageSetAcceptedSchema,imageSetApprovalSchema,imageSetInventorySchema,imageSetPreviewSchema,imageSetRunSchema,
 type ImageSetRun,type ImageSetInventory,type ImageSetSelection} from "@/lib/contracts/product-image-set";
import type {SavedScene} from "@/lib/contracts/ai-workbench";
import {readScene,redoStage,scenePlan,SceneIssue,verifyScene,type Alternative,type Fixed} from "./chat-scene-model";
import {labels} from "./chat-gallery";

export type Group={fixed:Fixed;scene:SavedScene;first?:ImageSetRun;run:ImageSetRun};
export type Photo={key:string;name:string;url:string;src:string;reference?:string;alternate?:Alternative;choice:Omit<ImageSetSelection["choices"][number],"presentation">};
export type Versions=Record<string,ImageSetRun>;
type Assets=ImageSetInventory["target"]["assets"];
const mismatch="图片与当前商品或保存结果不一致，请重新打开会话核对。";
export const unknownSave="还没有核实保存结果，请查看原进度。不会重复提交。";
const originalURL=(url:string)=>"/api/image-proxy?url="+encodeURIComponent(url);

export function photos({fixed,scene,first,run}:Group):Photo[]{
 const gallery=scene.gallery!;
 const list:Photo[]=gallery.originals.map((url,i)=>{
  const found=fixed.images.filter(img=>img.url===url);
  if(found.length!==1)throw new SceneIssue(mismatch);
  return {key:"original-"+i,url,src:originalURL(url),name:"原图 "+(i+1),choice:{kind:"source",source_id:found[0].id}};
 });
 const shots=gallery.shots.filter(s=>s.decision==="recommend");
 for(const parent of first?[first,run]:[run]){
  for(const slot of parent.slots){
   const shot=shots.find(s=>s.purpose===slot.slotId);
   if(!shot?.image||!slot.candidates[0])throw new SceneIssue(mismatch);
   const keys=parent.galleryAlternatives?.[slot.slotId];
   const name=labels[slot.recipe.Purpose]??"生成图";
   list.push({...candidate(parent,slot),key:slot.slotId,name,reference:originalURL(shot.image),
    alternate:keys?{parent,slotId:slot.slotId,...keys}:undefined});
  }
 }
 return list;
}
function candidate(parent:ImageSetRun,slot:ImageSetRun["slots"][number]){
 const {url,assetId}=slot.candidates[0];
 return {url,src:url,choice:{kind:"generated" as const,run_id:parent.runId,plan_revision:parent.planRevision,slot_id:slot.slotId,
  attempt:slot.attempt,asset_id:assetId,result_digest:parent.resultDigest}};
}
export function alternativeImage(photo:Photo,child?:ImageSetRun){
 const slot=child?.slots[0];
 if(!child||!slot||slot.status!=="accepted"||slot.candidates.length!==1||child.status!=="awaiting_final_approval"||
    !child.candidateSelectionAvailable||!child.approvalAvailable||child.pendingCommand||child.recoverableEffects?.length||slot.slotId!==photo.key)return;
 return {...photo,...candidate(child,slot)};
}
function childBinding(group:Group,alternative:Alternative){
 return {scene:group.scene,fixed:group.fixed,first:alternative.parent===group.first?undefined:group.first,alternative};
}
export async function readVersions(group:Group,list:Photo[],signal:AbortSignal){
 const versions:Versions={};
 for(const photo of list){
  if(!photo.alternate)continue;
  const child=await readScene(childBinding(group,photo.alternate),signal);
  if(child)versions[photo.key]=child;
 }
 return versions;
}
function once(key:string,value:string){
 if(localStorage.getItem(key)!==null)throw new SceneIssue("已有操作等待核对，请查看原进度。");
 localStorage.setItem(key,value);
}
export async function regenerate(group:Group,redo:Alternative,shown:ImageSetRun|undefined,signal:AbortSignal){
 const binding=childBinding(group,redo);
 const {scene,fixed,first}=binding;
 const marker="shuomi:gallery:"+redo.requestId;
 const existing=await readScene(binding,signal);
 if(!shown&&existing)return existing;
 const original=await readScene({fixed,scene,first},signal);
 if(!original||original.status!=="awaiting_final_approval"||!original.regenerationAvailable||original.planDigest!==redo.parent.planDigest||
    original.runId!==redo.parent.runId||original.resultDigest!==redo.parent.resultDigest||original.pendingCommand)throw new SceneIssue(mismatch);
 const live=await scenePlan(fixed,scene,signal,false,undefined,original.template,first);
 const stage=redoStage(live.body.gallery!,redo);
 const selections=stage.shots.filter(shot=>shot.taskId===redo.slotId);
 if(selections.length!==1)throw new SceneIssue(mismatch);
 if(!shown){
  const body={...live.body,gallery:stage,perSlot:{selections},selectedTaskIds:[redo.slotId]};
  once(marker,original.resultDigest);
  const child=await imageSetRequest(fixed.scope,"regenerate",imageSetRunSchema,{runId:original.runId,requestKey:redo.requestId,body,signal});
  verifyScene(child,binding,live);
 }else{
  if(!existing||existing.runId!==shown.runId||existing.planDigest!==shown.planDigest||existing.quoteDigest!==shown.quoteDigest||
    existing.status!=="awaiting_plan_approval"||existing.generationAdmitted||existing.confirmationActionId||existing.pendingCommand||!existing.generationAllowed)throw new SceneIssue(mismatch);
  verifyScene(existing,binding,live);
  const body={actionId:redo.actionId,planRevision:existing.planRevision,planDigest:existing.planDigest,quoteDigest:existing.quoteDigest};
  once(marker+":confirm",existing.planDigest);
  await imageSetRequest(fixed.scope,"confirm",imageSetAcceptedSchema,{runId:existing.runId,body,signal});
 }
 const latest=await readScene(binding,signal);
 if(!latest)throw new SceneIssue(mismatch);
 return latest;
}

export const saveKey=(g:Group)=>"shuomi:gallery:save:"+g.scene.approvalKey;
function ordered(assets:Assets,list:Photo[]){
 const keys=new Set<string>();
 if(!assets.length)throw new SceneIssue(mismatch);
 return assets.map((a,i)=>{
  const found=list.filter(p=>p.url===a.url&&(p.choice.kind==="source"?!a.run_id&&!a.plan_revision&&!a.slot_id:
   a.run_id===p.choice.run_id&&a.plan_revision===p.choice.plan_revision&&a.slot_id===p.key));
  if(found.length!==1||keys.has(found[0].key)||a.presentation?.group!=="carousel"||a.presentation.order!==i+1||a.presentation.color||a.presentation.variant_id)throw new SceneIssue(mismatch);
  keys.add(found[0].key);
  return found[0];
 });
}
async function inventory(group:Group,signal:AbortSignal){
 return (await imageSetRequest(group.fixed.scope,"inventory",imageSetInventorySchema,{runId:group.run.runId,signal})).target;
}
function requireEmpty(target:ImageSetInventory["target"]){
 if(target.head.action_id||target.head.payload_hash||target.approval_action_id||target.assets.length)throw new SceneIssue("商品已有选用图片。请在自有商品中核对，当前选择不会覆盖它们。");
}
export async function savedGallery(group:Group,list:Photo[],signal:AbortSignal){
 const target=await inventory(group,signal),approvalId=group.scene.approvalKey;
 const pending=localStorage.getItem(saveKey(group));
 if(target.approval_action_id!==approvalId){
  requireEmpty(target);
  if(pending||group.run.pendingCommand||group.run.status==="completed")throw new SceneIssue(unknownSave);
  return;
 }
 const receipt=await imageSetRequest(group.fixed.scope,"approval",imageSetApprovalSchema,{runId:group.run.runId,approvalId,signal});
 if(target.head.action_id!==approvalId||!target.head.payload_hash||receipt.actionId!==approvalId||
   pending&&pending!==receipt.selectionDigest||JSON.stringify(receipt.assets)!==JSON.stringify(target.assets))throw new SceneIssue(mismatch);
 return ordered(receipt.assets,list);
}
export async function selectionPreview(group:Group,selected:Photo[],signal:AbortSignal){
 const {scene,run,fixed}=group;
 if(!selected.length||run.status!=="awaiting_final_approval"||!run.approvalAvailable||!run.candidateSelectionAvailable||run.pendingCommand||
   run.recoverableEffects?.length||localStorage.getItem(saveKey(group)))throw new SceneIssue(mismatch);
 const target=await inventory(group,signal);
 requireEmpty(target);
 const body:ImageSetSelection={actionId:scene.approvalKey,planRevision:run.planRevision,resultDigest:run.resultDigest,expectedHead:target.head,
  choices:selected.map((p,i)=>({...p.choice,presentation:{group:"carousel",order:i+1}}))};
 const preview=await imageSetRequest(fixed.scope,"preview",imageSetPreviewSchema,{runId:run.runId,body,signal});
 const result=ordered(preview.assets,selected);
 if(result.length!==selected.length||result.some((p,i)=>p!==selected[i])||preview.head.action_id||preview.head.payload_hash)throw new SceneIssue(mismatch);
 return {...body,selectionDigest:preview.digest};
}
export async function approveGallery(group:Group,selection:ImageSetSelection,signal:AbortSignal){
 if(!selection.selectionDigest)throw new SceneIssue(mismatch);
 requireEmpty(await inventory(group,signal));
 once(saveKey(group),selection.selectionDigest);
 await imageSetRequest(group.fixed.scope,"approve",imageSetAcceptedSchema,{runId:group.run.runId,body:selection,signal});
}
