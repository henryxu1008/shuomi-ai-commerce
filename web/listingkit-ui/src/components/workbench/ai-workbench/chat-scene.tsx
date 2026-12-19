"use client";

import Image from "next/image";
import {useCallback,useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import type {CollectionScope} from "@/lib/api/product-collection";
import type {SavedScene} from "@/lib/contracts/ai-workbench";
import {ImageSetError,imageSetRequest} from "@/lib/api/product-image-set";
import {imageSetRunSchema,imageSetAcceptedSchema,imageSetPreviewSchema,type ImageSetRun,type ImageSetSelection} from "@/lib/contracts/product-image-set";
import {useListingCommand} from "../listing/use-listing-command";
import {GalleryPlan,GalleryRequirements,GalleryResults} from "./chat-gallery";
import {GalleryWorkspace} from "./chat-gallery-workspace";
import type {Fixed} from "./chat-scene-model";
import {galleryShots,isHome,sceneSource,scenePlan,readScene,sceneSelection,verifyScene,approvedScene,SceneIssue,exactSceneAsset} from "./chat-scene-model";

type Props={scope:CollectionScope;member:string;itemId:string;scene:SavedScene};
type Action="read"|"prepare"|"confirm"|"preview"|"approve";
type State={run:ImageSetRun;fixed:Fixed;approved?:string;preview?:ImageSetSelection};
const rights=["workbench.agent.use","workbench.collection.read","workbench.supply.read","workbench.supply.manage","listingkit.image_agent.read","listingkit.image_agent.write"];
export function ChatSceneCard(props:Props){
 const context=useWorkbenchContext();
 if(context.isLoading||context.isSwitching||context.error||context.blockingError||context.selectionRequired||
    context.user?.id!==props.scope.userId||context.effectiveOrganization?.id!==props.scope.organizationId||context.effectiveMemberId!==props.member||
    !rights.every(p=>context.permissions.includes(p)))return null;
 if(props.scene.gallery)return <SceneGallery gallery={props.scene.gallery} key={JSON.stringify([props.scope.organizationId,props.scope.userId,props.member,props.scene.gallery.conversationId,props.scene.gallery.messageId,props.scene.planKey])} {...props}/>;
 return <SceneSession key={props.scene.planKey} {...props}/>;
}

function SceneGallery(props:Props&{gallery:NonNullable<SavedScene["gallery"]>}){
 const [editing,setEditing]=useState(false);
 const hasRun = galleryShots(props.scene).length>0;
 const [verified,setVerified] = useState({first:!hasRun,remainingRequired:false,remaining:false});
 const markFirst = useCallback((fresh:boolean,remainingRequired=false)=>setVerified({first:fresh,remainingRequired,remaining:false}),[]);
 const markRemaining = useCallback((fresh:boolean)=>setVerified(value=>({...value,remaining:fresh})),[]);
 const visible = verified.first && (!verified.remainingRequired || verified.remaining);
 return <section aria-label="商品套图" className="mx-auto grid w-full min-w-0 max-w-xl gap-3 rounded-xl border bg-muted/20 p-3 text-sm">
  {!editing&&<GalleryPlan gallery={props.gallery} showOriginals={visible}/>}
  {hasRun?<SceneSession {...props} editing={editing} onEditing={setEditing} galleryVisible={visible} onGalleryValidation={markFirst} onRemainingValidation={markRemaining}/>:props.scene.manual&&<SceneSession {...props} scene={{...props.scene,gallery:undefined}}/>}
 </section>;
}

type GalleryValidation = {galleryVisible?:boolean;onGalleryValidation?:(fresh:boolean,remainingRequired?:boolean)=>void;onRemainingValidation?:(fresh:boolean)=>void};
function galleryAwaitingReview(run:ImageSetRun|undefined){
 return run?.status==="awaiting_final_approval"&&run.approvalAvailable&&!run.pendingCommand&&!run.recoverableEffects?.length&&
   run.slots.every(s=>s.status==="accepted"&&s.candidates.length===1);
}
function SceneSession({scope,scene,itemId,member,first,previewLoaded,editing,onEditing,galleryVisible,onGalleryValidation,onRemainingValidation}:Props&{first?:ImageSetRun;previewLoaded?:boolean;editing?:boolean;onEditing?:(v:boolean)=>void}&GalleryValidation){
 const {gallery}=scene;
 const planKey=first?gallery!.remainingKey:scene.planKey;
 const confirmKey=first?gallery!.remainingAction:scene.confirmKey;
 const context=useWorkbenchContext();
 const transfer=useListingCommand(scope,()=>{});
 const [data,setData]=useState<State>();
 const [busy,setBusy]=useState(true),[problem,setProblem]=useState("");
 const [resume,setResume]=useState<"transfer"|"config"|"plan"|"confirm"|"approve">();
 const [collapsed,setCollapsed]=useState(!gallery&&!!scene.manual);
 const [home,setHome]=useState(false);
 const canConfigure=context.permissions.includes("workbench.agent.configure");
 const active=useRef<AbortController|null>(null);
 const marker="shuomi:chat-scene:"+planKey+":";
 const run=data?.run,slot=run?.slots[0],candidate=slot?.candidates[0];
 const [imageState,setImageState]=useState<{key:string;loaded:boolean}>();
 const [reload,setReload]=useState(0);
 const imageKey=JSON.stringify([run?.runId,run?.planDigest,run?.resultDigest,slot?.attempt,candidate?.assetId,candidate?.url,reload]);
 const blockedByPreview=!!first&&!previewLoaded&&!run?.generationAdmitted;
 const showingHome=run?isHome(run,scene):home;
 const waiting=run&&["planning","executing","evaluating","repairing"].includes(run.status);
 const ownPending=transfer.pending?.key===scene.transferKey&&transfer.pending.route==="transfer"&&!transfer.foreign;
 const uncertain="暂时未核实这次补图的结果，请查看原进度。不会自动重发。";

 // These markers can only prevent a second submission. Evidence and the four
 // operation IDs come from the original services, including after a reload.
 async function step(action:Action,continueOriginal=false){
  if(active.current||action==="confirm"&&blockedByPreview)return;
  const controller=new AbortController(),signal=controller.signal;
  active.current=controller;
  setBusy(true);setProblem("");setResume(undefined);
  // Keep old data for the existing command identity, not for display during revalidation.
  if(gallery)onGalleryValidation?.(false);
  try{
   const saveOnce=(name:string,value:string)=>{
    const previous=localStorage.getItem(marker+name);
    if(previous!==null){
     if(continueOriginal&&resume===name&&previous===value)return;
     throw new SceneIssue(uncertain);
    }
    localStorage.setItem(marker+name,value);
   };
   if(action==="read"&&localStorage.getItem(marker+"home")===scene.home?.key)setHome(true);
   const rememberChoice=()=>{
    if(home&&scene.home)localStorage.setItem(marker+"home",scene.home.key);
    else localStorage.removeItem(marker+"home");
   };
   let source=await sceneSource(scope,itemId,scene,signal);
   if(!source.fixed){
    if(localStorage.getItem(marker+"plan")||ownPending)throw new SceneIssue(uncertain);
    if(localStorage.getItem(marker+"transfer")&&!continueOriginal){
     if(localStorage.getItem(marker+"transfer")===JSON.stringify(source.command))setResume("transfer");
     throw new SceneIssue("尚未查到原商品转入结果，可继续核实或沿用同一次操作。");
    }
    if(action!=="prepare"){if(!signal.aborted){setData(undefined);onGalleryValidation?.(true)}return}
    if(!transfer.ready||transfer.pending||transfer.busy)throw new SceneIssue("请先核实上一次商品操作。");
    rememberChoice();
    saveOnce("transfer",JSON.stringify(source.command));
    const received=await transfer.execute("transfer",source.command,scene.transferKey,true);
    signal.throwIfAborted();
    if(!received)throw new SceneIssue("还没有核实图片来源，请查看原进度。");
    source=await sceneSource(scope,itemId,scene,signal);
    if(!source.fixed)throw new SceneIssue(uncertain);
   }
   const fixed=source.fixed,images=fixed.scope;
   const current={fixed,scene,first};
   if(first&&action!=="read"){
    const preview=await readScene({fixed,scene},signal);
    if(!preview||preview.runId!==first.runId||preview.planDigest!==first.planDigest||preview.status!==first.status||
     preview.resultDigest!==first.resultDigest||!preview.approvalAvailable)throw new SceneIssue("首张结果已变化，请重新打开商品卡核对。");
   }
   let latest=await readScene(current,signal);
   if(!latest){
    if(localStorage.getItem(marker+"confirm")||run)throw new SceneIssue(uncertain);
    if(localStorage.getItem(marker+"plan")&&!continueOriginal){
     setResume("plan");throw new SceneIssue("尚未查到原方案。可按原图和原方案继续准备。");
    }
    if(action!=="prepare"){if(!signal.aborted){setData(undefined);onGalleryValidation?.(true)}return}
    rememberChoice();
    const configKey=gallery?.key??scene.home?.key;
    const create=canConfigure&&configKey&&!(continueOriginal&&resume==="plan")?()=>{
     if(localStorage.getItem(marker+"config")===configKey&&!(continueOriginal&&resume==="config")){
      setResume("config");
      throw new SceneIssue("未查到原图片模板。可以沿用原请求继续准备，不会生成图片。");
     }
     saveOnce("config",configKey);
    }:undefined;
    const live=await scenePlan(fixed,scene,signal,home,create,first?.template,first);
    saveOnce("plan",JSON.stringify(live.body));
    const prepared=await imageSetRequest(images,"prepare",imageSetRunSchema,{requestKey:planKey,body:live.body,signal});
    verifyScene(prepared,current,live);
    latest=await readScene(current,signal);
    if(!latest||latest.runId!==prepared.runId||latest.planDigest!==prepared.planDigest)throw new SceneIssue(uncertain);
   }
   if(action==="prepare"&&isHome(latest,scene)!==home)throw new SceneIssue("这件商品已有另一份补图方案。请查看原进度并核对，不会重新生成。");
   if(action!=="read"&&action!=="prepare"&&(!run||run.runId!==latest.runId||run.planDigest!==latest.planDigest||
     run.planRevision!==latest.planRevision||run.quoteDigest!==latest.quoteDigest||run.resultDigest!==latest.resultDigest))
    throw new SceneIssue("补图状态已变化，请查看原进度后再核对。");
   const resumeStart=continueOriginal&&resume==="confirm"&&latest.status==="executing"&&latest.generationAdmitted;
   if(action==="confirm"&&(resumeStart||latest.status==="awaiting_plan_approval"&&!latest.generationAdmitted&&!latest.confirmationActionId)&&latest.generationAllowed&&!latest.pendingCommand){
    // An admitted task can only resume its frozen workflow. Current options govern new dispatch.
    if(!resumeStart)verifyScene(latest,current,await scenePlan(fixed,scene,signal,isHome(latest,scene),undefined,latest.template,first));
    const body={actionId:confirmKey,planRevision:latest.planRevision,planDigest:latest.planDigest,quoteDigest:latest.quoteDigest};
    saveOnce("confirm",JSON.stringify(body));
    await imageSetRequest(images,"confirm",imageSetAcceptedSchema,{runId:latest.runId,body,signal});
    localStorage.setItem(marker+"received",confirmKey);
    latest=await readScene(current,signal);
    if(!latest)throw new SceneIssue(uncertain);
   }
   const unobserved=latest.status==="executing"&&localStorage.getItem(marker+"received")!==confirmKey;
   if(localStorage.getItem(marker+"confirm")&&(!latest.generationAdmitted||unobserved)){
    if((unobserved||latest.status==="awaiting_plan_approval")&&latest.generationAllowed&&!latest.pendingCommand){
     setData({run:latest,fixed});setResume("confirm");
    }
    throw new SceneIssue(uncertain);
   }
   if(!latest.generationAdmitted&&latest.status==="awaiting_plan_approval"&&(!latest.generationAllowed||latest.pendingCommand))
    throw new SceneIssue("图片智能体当前无法启动这次生成，请核对原任务状态。");
   const state:State={run:latest,fixed};
   if(action==="preview"){
    const selection=await sceneSelection(current,latest,signal);
    const preview=await imageSetRequest(images,"preview",imageSetPreviewSchema,{runId:latest.runId,body:selection,signal});
    exactSceneAsset(latest,preview.assets);
    state.preview={...selection,selectionDigest:preview.digest};
   }
   if(action==="approve"&&data?.preview?.selectionDigest){
    const selection=await sceneSelection(current,latest,signal);
    if(JSON.stringify({...selection,selectionDigest:data.preview.selectionDigest})!==JSON.stringify(data.preview))throw new SceneIssue(uncertain);
    saveOnce("approve",data.preview.selectionDigest);
    await imageSetRequest(images,"approve",imageSetAcceptedSchema,{runId:latest.runId,body:data.preview,signal});
   }
   const digest=localStorage.getItem(marker+"approve");
   if(!gallery&&(digest||latest.status==="completed")){
    try{state.approved=await approvedScene(current,latest,digest,signal)}
    catch(error){
     if(error instanceof ImageSetError&&error.status===409&&error.code==="IMAGE_ASSETS_NOT_READY"&&digest&&latest.approvalAvailable){
      const selection=await sceneSelection(current,latest,signal);
      const preview=await imageSetRequest(images,"preview",imageSetPreviewSchema,{runId:latest.runId,body:selection,signal});
      if(preview.digest!==digest)throw new SceneIssue(uncertain);
      exactSceneAsset(latest,preview.assets);
      setData({...state,preview:{...selection,selectionDigest:digest}});setResume("approve");
     }
     throw error;
    }
   }
   if(!signal.aborted){
    if(!run)setCollapsed(false);
    setData(state);
    if(gallery)onGalleryValidation?.(true,!first&&galleryShots(scene).length>1&&galleryAwaitingReview(state.run));
   }
  }catch(e){
   if(!signal.aborted)setProblem(e instanceof SceneIssue?e.message:uncertain);
  }finally{
   if(active.current===controller)active.current=null;
   if(!signal.aborted)setBusy(false);
  }
 }
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!active.current),[context]);
 useEffect(()=>{
  const controller=new AbortController();
  queueMicrotask(()=>{if(!controller.signal.aborted)void step("read")});
  return ()=>{controller.abort();active.current?.abort()};
  // Mounted per authorized message and immutable scene plan.
  // eslint-disable-next-line react-hooks/exhaustive-deps
 },[]);
 useEffect(()=>{
  if(!waiting||busy||problem||collapsed)return;
  const timer=setTimeout(()=>void step("read"),5000);
  return ()=>clearTimeout(timer);
 });
 const generated=data?.approved??candidate?.url;
 const canChoose=run?.status==="awaiting_final_approval"&&run.candidateSelectionAvailable&&run.approvalAvailable&&slot?.status==="accepted"&&generated;
 const count=galleryShots(scene).length-1;
 const ready=!!run&&(run.status==="completed"||run.status==="awaiting_final_approval"&&(run.approvalAvailable||!!run.pendingCommand))&&
    !!run.resultDigest&&!run.recoverableEffects?.length&&run.slots.every(s=>s.status==="accepted"&&s.candidates.length===1);
 const complete=!!gallery&&ready&&(!!first||count===0);
 useEffect(()=>{if(complete){onEditing?.(true);return ()=>onEditing?.(false)}},[complete,onEditing]);
 if(gallery){
  if(complete&&run&&data&&galleryVisible&&!busy&&!problem)return <>
   <GalleryWorkspace key={run.resultDigest} scene={scene} run={run} fixed={data.fixed} first={first}/>
   <details className="text-xs text-muted-foreground"><summary className="cursor-pointer">{first?"余图已生成":"首张已生成"} · 查看构图依据</summary>
    {gallery.expansion?<ol>{gallery.expansion.frames.map((frame,i)=><li key={i}>{gallery.originals.length+i+1}. {frame.value}</li>)}</ol>:<GalleryRequirements gallery={gallery} run={run} first={first}/>}
   </details>
  </>;
  const prepare=first?"核对余图":"准备首张";
  const confirm=first?"确认首张并生成剩余 "+count+" 张":"生成首张预览";
  return <div className="grid gap-2 border-t pt-3">
   {!editing&&<>
   {(run||!busy&&!problem)&&<GalleryRequirements gallery={gallery} run={run} first={first}/>}
   {run&&galleryVisible&&!busy&&!problem&&<GalleryResults key={imageKey} run={run} gallery={gallery} onPreview={first?undefined:loaded=>setImageState({key:imageKey,loaded})}/>}
   {!first&&ready&&imageState?.key===imageKey&&!imageState.loaded&&<div className="flex flex-wrap items-center gap-2">
    <span role="alert">首张暂时无法显示，请重新加载后再确认。</span>
    <Button type="button" size="sm" variant="outline" onClick={()=>setReload(n=>n+1)}>重新加载首张</Button>
   </div>}
   {blockedByPreview&&run?.status==="awaiting_plan_approval"&&<p className="text-xs">首张显示后才能确认生成余图。</p>}
   {run&&(run.status==="awaiting_plan_approval"||resume==="confirm")&&<p className="text-xs leading-relaxed text-muted-foreground">企业 OpenAI · {run.images} 张 · {slot?.recipe.Quote.Resolution} · 按企业账户实际用量计费。{!first&&count>0?"其余图片等你看过首张再生成。":""}</p>}
   {problem?<p role="alert">{problem}</p>:
    !run?<p className="text-xs leading-relaxed text-muted-foreground">{first?"核对其余 "+count+" 张的方案，不会开始生成。":canConfigure?"优先复用企业套图模板，缺少时会保存一份，不改默认。":"使用企业已有套图模板。"}</p>:
    waiting?<p role="status">正在生成{first?"余图":"首张预览"}，完成后会显示在这里。</p>:
    run.status==="awaiting_plan_approval"?null:
    ready?<p role="status">{first?"余图已生成，尚未采用。":count?"请核对首张的外观、纹样和文字。":"首张已生成，待你核对。原图保持不变。"}</p>:
    <p role="status">尚未得到完整结果，请核对原任务。不会自动重试。</p>}
   <div className="flex flex-wrap gap-2">
    {resume&&resume!=="approve"&&<Button type="button" size="sm" disabled={busy||resume==="config"&&!canConfigure||resume==="confirm"&&blockedByPreview} onClick={()=>void step(resume==="confirm"?"confirm":"prepare",true)}>{resume==="confirm"?"继续原生成确认":"继续原方案准备"}</Button>}
    {ownPending&&<Button type="button" variant="outline" size="sm" disabled={busy||transfer.busy} onClick={transfer.verify}>核实原商品操作</Button>}
    {problem||waiting||run&&run.status!=="awaiting_plan_approval"?
     <Button type="button" size="sm" variant="outline" disabled={busy} onClick={()=>void step("read")}>查看原进度</Button>:
     !run?<Button type="button" size="sm" disabled={busy||!!transfer.pending||!transfer.ready} onClick={()=>void step("prepare")}>{prepare}</Button>:
     run.status==="awaiting_plan_approval"?<Button type="button" size="sm" disabled={busy||!run.generationAllowed||blockedByPreview} onClick={()=>void step("confirm")}>{confirm}</Button>:null}
   </div>
   </>}
   {!problem&&!busy&&!first&&ready&&count>0&&<SceneSession onEditing={onEditing} key={run.resultDigest} scope={scope} galleryVisible={galleryVisible} onGalleryValidation={onRemainingValidation} scene={scene} itemId={itemId} member={member} first={run} previewLoaded={imageState?.key===imageKey&&imageState.loaded}/>}
  </div>;
 }
 if(collapsed)return <Button type="button" variant="outline" size="sm" disabled={busy} onClick={()=>setCollapsed(false)}>{!run&&scene.manual?"补场景图":"查看补图与原图"}</Button>;
 return <section aria-label="商品补图" className="mx-auto grid w-full min-w-0 max-w-xl gap-3 rounded-xl border bg-muted/30 p-3 text-sm">
  <header className="flex flex-wrap items-center justify-between gap-2">
   <h4 className="font-medium">{data?.approved?"已采用场景图":generated?"请核对补图":run?showingHome?"居家场景 · 1 张":"通用场景 · 1 张":scene.manual?"补一张场景图":"建议补一张使用场景图"}</h4>
   <button type="button" className="text-xs text-muted-foreground hover:underline" disabled={busy} onClick={()=>setCollapsed(true)}>{scene.manual||run?"收起":"保留原图"}</button>
  </header>
  {!run&&scene.home&&!problem&&<div role="group" aria-label="选择场景" className="flex flex-wrap gap-2">
   <Button type="button" size="sm" variant={home?"default":"outline"} aria-pressed={home} disabled={busy} onClick={()=>setHome(true)}>居家场景</Button>
   <Button type="button" size="sm" variant={!home?"default":"outline"} aria-pressed={!home} disabled={busy} onClick={()=>setHome(false)}>通用场景</Button>
  </div>}
  <div className={generated?"grid grid-cols-2 gap-3":"flex flex-wrap items-center gap-3"}>
   <figure className={generated?"min-w-0":"w-20 shrink-0"}>
    <Image unoptimized alt="参考原图" width={320} height={320} className="aspect-square w-full rounded-lg bg-white object-contain" src={"/api/image-proxy?url="+encodeURIComponent(scene.image)}/>
    <figcaption className="mt-1 text-center text-xs text-muted-foreground">商品原图</figcaption>
   </figure>
   {generated?<figure className="min-w-0"><Image unoptimized alt="生成的使用场景图" width={320} height={320} src={generated} className="aspect-square w-full rounded-lg object-contain"/>
    <figcaption className="mt-1 text-center text-xs text-muted-foreground">{data?.approved?"已采用":canChoose?"AI 生成 · 待采用":"AI 生成 · 待核对"}</figcaption></figure>:
    <div className="min-w-0 flex-1 space-y-1"><p>{showingHome?scene.home?.image.background:scene.value}</p><p className="text-xs text-muted-foreground">保留商品外观、图案和数量，只换环境，不加文字。</p></div>}
  </div>
  {problem?<div role="alert" className="space-y-2"><p>{problem}</p></div>:
   data?.approved?<p role="status">场景图已保存为这件商品的正式素材。商品原图未改动。</p>:
   !run?<p className="text-xs text-muted-foreground">{showingHome&&canConfigure?"优先复用企业模板，缺少时会保存居家模板，不改默认。":""}准备方案后，等你确认才生成。</p>:
   waiting?<p role="status">{busy?"正在核对原任务…":"正在生成 1 张场景图，完成后会显示在这里。"}</p>:
   run.status==="awaiting_plan_approval"?<p>生成 1 张 {slot?.recipe.Quote.Resolution} 场景图，不加文字。将原图发送至企业 OpenAI，按企业账户用量计费。</p>:
   canChoose?<p>{data?.preview?"确认后仅将这张场景图存为正式素材，商品原图保留。":"请检查外观、颜色和细节。未采用的补图不会加入正式素材。"}</p>:
   <p role="status">这次补图尚未得到可采用的结果。原图已保留，请核对原任务。</p>}
  <div className="flex flex-wrap gap-2">
   {resume&&<Button disabled={busy||(resume==="config"&&!canConfigure)} size="sm" onClick={()=>void step(resume==="approve"?"approve":resume==="confirm"?"confirm":"prepare",true)}>{resume==="approve"?"继续原图片保存":resume==="confirm"?"继续原生成确认":resume==="config"?"继续原居家模板准备":"继续原补图准备"}</Button>}
   {ownPending&&<Button variant="outline" size="sm" disabled={busy||transfer.busy} onClick={transfer.verify}>核实原商品操作</Button>}
   {problem||waiting||run&&!canChoose&&!data?.approved&&run.status!=="awaiting_plan_approval"?
    <Button size="sm" variant="outline" disabled={busy} onClick={()=>void step("read")}>查看原进度</Button>:
    !run?<Button size="sm" disabled={busy||!!transfer.pending||!transfer.ready} onClick={()=>void step("prepare")}>{busy?"正在核对原图…":"准备补图方案"}</Button>:
    run.status==="awaiting_plan_approval"?<Button disabled={busy} onClick={()=>void step("confirm")}>确认生成场景图</Button>:
    !data?.approved&&canChoose?<Button disabled={busy} onClick={()=>void step(data?.preview?"approve":"preview")}>{data?.preview?"确认保存场景图":"选用这张图"}</Button>:null}
  </div>
 </section>;
}
