"use client";
import Link from "next/link";
import {useRouter} from "next/navigation";
import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {researchRequest,ResearchError} from "@/lib/api/market-research";
import type {ProjectScope} from "@/lib/api/project-center";
import {researchPage,researchReceipt,researchIntent,selectionOf,type ResearchCommand,type ResearchCandidate} from "@/lib/contracts/market-research";
import {CollectionPicker} from "../pod/collection-picker";
import {CollectionProductImage} from "../collections/collection-product-image";
import productGrid from "../collections/product-grid.module.css";
import {useResourcePending} from "../resources/resource-pending";
import {ResearchAnalysisFlow,analysisChoices} from "./research-analysis-flow";
import {encodeResearchSample,resolveResearchSample} from "@/lib/workbench/research-sample";
import {ResearchComparison} from "./research-comparison";
import {amazonMarket,researchMissingLabel,researchQuote} from "./research-comparison-results";
import {SheinUSTrialPanel} from "./shein-us-trial-panel";
import {ResearchSupplierReview} from "./research-supplier-review";
import {readResearchTargets,ResearchCommandReview} from "./research-command-review";
import {ResearchAssessments} from "./research-assessments";
import type {AssessmentRef} from "@/lib/contracts/research-assessment";
import {researchStep} from "@/lib/workbench/research-navigation";
import styles from "./research-panel.module.css";
import type {ResearchInspection} from "@/lib/contracts/research-analysis";
import {readCollectionBatch} from "@/lib/api/product-collection";
import {verifyResearchHandoff} from "@/lib/api/research-handoff";
import {advanceHandoffRevision,candidateMatchesJob,handoffToken,researchHandoffAllowed,type ResearchHandoff} from "@/lib/workbench/research-handoff";
import {researchHandoffScope,useResearchHandoff} from "./research-handoff-provider";
import {ConfirmedOpportunity,ResearchOpportunity} from "./research-opportunity";
function ResearchTransferButton({disabled,prepare}:{disabled:boolean;prepare:()=>Promise<string|undefined>}) {
 const router=useRouter();
 return <Button disabled={disabled} onClick={async()=>{const href=await prepare();if(href)router.push(href);}}>核对 1 件商品</Button>;
}
const states:Record<string,string>={TO_RESEARCH:"待研究",PENDING_CONFIRMATION:"待人工确认",APPROVED_FOR_TEST:"批准测试",REJECTED:"已否决"};
const failures:Record<string,string>={REVISION_CONFLICT:"商品资料或选择已更新，请刷新后重新确认。",PROJECT_ARCHIVED:"项目已归档，只能查看。",NOT_FOUND:"记录不存在或当前不可访问。",FORBIDDEN:"权限已变化，请重新确认企业。",OUTCOME_UNKNOWN:"暂时还不能确认操作结果，请先查询这次操作。",SOURCE_NOT_SUPPORTED:"这份资料暂不能用于调研，本次未添加到项目。请选择已保存且支持调研的资料。"};
export function ResearchPanel({scope,projectId,archived,view="embedded",sample="",initialAfter="",returnQuery="",workflowStep="",showSheinTrial=false,showResearchFixture=false,showResearchPaginationFixture=false,researchToken,opportunityInspection}:{researchToken?:string;opportunityInspection?:ResearchInspection;scope:ProjectScope;projectId:string;archived:boolean;view?:"embedded"|"research"|"selection";sample?:string;initialAfter?:string;returnQuery?:string;workflowStep?:string;showSheinTrial?:boolean;showResearchFixture?:boolean;showResearchPaginationFixture?:boolean}){
 const context=useWorkbenchContext();
 const {store,draft}=useResearchHandoff();
 const scopeKey=researchHandoffScope(context);
 const special=researchToken!==undefined;
 const bound=draft?.scope===scopeKey && draft.projectId===projectId ? draft : null;
 const active=bound?.confirmed && handoffToken(bound)===researchToken ? bound : null;
 const canRead=context.permissions.includes("workbench.collection.read");
 const canWrite=!archived&&context.permissions.includes("workbench.project.manage")&&canRead&&
  (!special||!!active&&!active.transfer?.dispatched);
 const transferFlight=useRef<AbortController|null>(null);
 useEffect(()=>()=>transferFlight.current?.abort(),[]);
 useEffect(()=>{
  if (archived && store?.getSnapshot()?.projectId===projectId) store.clear();
 },[archived,store,projectId]);
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["research",projectId],researchIntent,{maxLength:65536});
 const [items,setItems]=useState<ResearchCandidate[]>([]),[after,setAfter]=useState(initialAfter),[next,setNext]=useState(""),[refresh,setRefresh]=useState(0),[loading,setLoading]=useState(true),[incomplete,setIncomplete]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState(false),[picker,setPicker]=useState(false),[unsupported,setUnsupported]=useState<string[]>([]),[chosen,setChosen]=useState<string[]>([]),[compare,setCompare]=useState(false);
 const [review,setReview]=useState<{command:NonNullable<typeof pending.command>;scopeKey:string;targets:string[]}>();
  const [openedSupplier,setOpenedSupplier]=useState("");
 const [loadedCostPage,setLoadedCostPage]=useState("");
 const [openedAssessment,setOpenedAssessment]=useState<string|null>(null);
 const [assessmentChoices,setAssessmentChoices]=useState<Record<string,{ref:AssessmentRef;readKey:string}|undefined>>({});
 const costPageKey=JSON.stringify([scope.userId,scope.organizationId,context.effectiveMemberId,projectId,after,refresh,canRead,canWrite,archived]);
 const reviewScope=JSON.stringify([costPageKey,context.permissions,researchToken,active?.confirmed?.representative]);
 const allowedHere=(body:ResearchCommand)=>!special||!!active&&!!store&&"candidateId" in body&&
  active.confirmed?.representative===body.candidateId&&["review","decide","reset","save_assessment"].includes(body.action);
 const verified=review&&review.command===pending.command&&review.scopeKey===reviewScope&&canWrite&&
  !loading&&!busy&&loadedCostPage===costPageKey?review:undefined;
 const selected=items.filter(v=>chosen.includes(v.id)&&v.observation&&!("shein" in v.observation));
 const sampleContext=JSON.stringify([scope.userId,scope.organizationId,projectId]);
 const outgoingChoices=selected.length>=2?JSON.stringify(analysisChoices(selected)):"";
 const [sampleLink,setSampleLink]=useState<{context:string;choices:string;value:string}>();
 const currentLink=sampleLink?.context===sampleContext && sampleLink.choices===outgoingChoices?sampleLink:undefined;
 useEffect(()=>{
  if(!outgoingChoices || special || view==="embedded") return;
  let cancelled=false;
  function finish(value:string) {
    if(!cancelled) setSampleLink({context:sampleContext,choices:outgoingChoices,value});
  }
  void encodeResearchSample(sampleContext,outgoingChoices).then(finish,()=>finish(""));
  return()=>{cancelled=true;};
 },[outgoingChoices,sampleContext,special,view]);
 const lifetime=useRef<AbortController|null>(null),flight=useRef(false),handoff=useRef(false);
 const section=view==="embedded"?undefined:researchStep(view,workflowStep)?.section;
 useEffect(()=>{if(loading||!section)return;const target=document.getElementById(section);target?.focus({preventScroll:true});target?.scrollIntoView?.({block:"start"});},[loading,section]);
 useEffect(()=>{const controller=new AbortController();lifetime.current=controller;return()=>controller.abort();},[]);
 const register=context.registerOrganizationSwitchGuard;
 useEffect(()=>register(()=>!flight.current&&!pending.command&&!pending.error),[register,pending.command,pending.error]);
 useEffect(()=>{const controller=new AbortController();void Promise.resolve().then(async()=>{if(controller.signal.aborted)return;setLoading(true);setReview(undefined);setLoadedCostPage("");setItems([]);setCompare(false);setError("");if(!canRead){setLoading(false);return;}try{const page=await researchRequest(scope,projectId,researchPage,controller.signal,{after});if(!controller.signal.aborted){setItems(page.items);setNext(page.nextCursor??"");setIncomplete(page.incomplete);setLoadedCostPage(costPageKey);
 if(!handoff.current&&sample){
  const current=analysisChoices(page.items.filter(v=>v.observation&&!("shein" in v.observation)));
  try {
   const matching=await resolveResearchSample(sample,sampleContext,current);
   if(controller.signal.aborted)return;
   handoff.current=true;
   setChosen(matching??[]);
   if(!matching)setError("所选商品资料已更新或暂时无法查看，请重新选择。");
  } catch {
   if(controller.signal.aborted)return;
   handoff.current=true;
   setChosen([]);
   setError("之前选择的商品暂时无法确认，请重新选择。");
  }
 }
 else setChosen(old=>old.filter(id=>page.items.some(c=>c.id===id&&c.observation)));
}}catch(e){if(!controller.signal.aborted)setError(message(e));}finally{if(!controller.signal.aborted)setLoading(false);}});return()=>controller.abort();},[scope,projectId,after,refresh,canRead,sample,sampleContext,costPageKey]);
 const reload=()=>setRefresh(v=>v+1);
 const locked=busy||loading||!!pending.command||!pending.ready||pending.error||!canWrite;

 function invalidateChoice() {
  const current=store?.getSnapshot();
  if (view==="research" && current && current.projectId===projectId && current.scope===scopeKey)
   store?.start(current.scope,current.projectId,current.job);
 }
 function advanceRevision(snapshot:ResearchHandoff|null,candidate:string,before:number,revision?:number,approved=false) {
  if (!snapshot || !store || !revision) return;
  const next=advanceHandoffRevision(snapshot,candidate,before,revision,approved);
  if (next!==snapshot) store.replace(snapshot,next);
 }
 async function startTransfer() {
  if (!active || !store || !active.job.batchId || active.transfer?.dispatched || transferFlight.current || !canWrite ||
      !researchHandoffAllowed(context.permissions,true)) return;
  const controller=new AbortController();
  transferFlight.current=controller;
  setBusy(true);setError("");
  try {
   const [,batch]=await Promise.all([
    verifyResearchHandoff(scope,active,controller.signal,true),
    readCollectionBatch(scope,active.job.batchId,AbortSignal.any([controller.signal,AbortSignal.timeout(10_000)])),
   ]);
   if (controller.signal.aborted || store.getSnapshot()!==active) return;
   if (batch.id!==active.job.batchId || batch.archivedAt || !batch.supplyTransferSupported ||
       active.transfer && active.transfer.revision!==batch.revision) throw new Error("Batch changed");
   const next=active.transfer?active:{...active,transfer:{key:crypto.randomUUID(),revision:batch.revision}};
   if (store.replace(active,next)) return "/workbench/data/mine/research-transfer?handoff="+handoffToken(next);
  } catch {
   if (!controller.signal.aborted && store.getSnapshot()===active) store.start(active.scope,active.projectId,active.job);
  } finally {
   if (transferFlight.current===controller) transferFlight.current=null;
   if (!controller.signal.aborted) setBusy(false);
  }
 }
 async function submit(body:ResearchCommand,original=pending.command){
  const controller=lifetime.current;if(!controller||controller.signal.aborted||flight.current)return;
  if(!canWrite||original&&verified?.command!==original)return;
  const intent=original??{key:crypto.randomUUID(),body};
  if(!allowedHere(intent.body))return;
  flight.current=true;setBusy(true);setError("");setReview(undefined);
  try{
   if (active) {
    try {await verifyResearchHandoff(scope,active,controller.signal);}
    catch {
     if (!controller.signal.aborted && store?.getSnapshot()===active) store.start(active.scope,active.projectId,active.job);
     return;
    }
    if (controller.signal.aborted || store?.getSnapshot()!==active) return;
   } else invalidateChoice();
   try{
    if(original){
     if(JSON.stringify(pending.read())!==JSON.stringify(original)){
      setError("原操作已更改，请刷新后核对。");return;
     }
    }else pending.persist(intent);
   }catch{setError("无法保存原操作，请恢复会话存储后继续。");return;}
   const receipt=await researchRequest(scope,projectId,researchReceipt,controller.signal,{intent});
   if(!controller.signal.aborted){
    if (active && "candidateId" in intent.body) advanceRevision(active,intent.body.candidateId,intent.body.expectedRevision,receipt.revisions[intent.body.candidateId],intent.body.action==="decide"&&intent.body.state==="APPROVED_FOR_TEST");
    pending.clear(intent);setPicker(false);reload();return receipt;
   }
  }
  catch(e){if(controller.signal.aborted)return;setError(message(e));if(e instanceof ResearchError&&e.code==="SOURCE_NOT_SUPPORTED"){pending.clear(intent);const rejected=intent.body.action==="link"?intent.body.selections.map(s=>s.itemId):[];setUnsupported(old=>[...old,...rejected]);return;}if(e instanceof ResearchError&&["INVALID_REQUEST","REVISION_CONFLICT","PROJECT_ARCHIVED"].includes(e.code)){pending.clear(intent);reload();}}
  finally{flight.current=false;if(!controller.signal.aborted)setBusy(false);}
 }
 async function lookup(){
  const intent=pending.command,controller=lifetime.current;
  if(!intent||!controller||flight.current)return;
  flight.current=true;setBusy(true);setError("");setReview(undefined);
  try{
   const receipt=await researchRequest(scope,projectId,researchReceipt,controller.signal,{lookup:intent.key});
   if(controller.signal.aborted)return;
   if(active&&"candidateId" in intent.body)advanceRevision(active,intent.body.candidateId,intent.body.expectedRevision,receipt.revisions[intent.body.candidateId],intent.body.action==="decide"&&intent.body.state==="APPROVED_FOR_TEST");
   pending.clear(intent);reload();
  }catch(e){
   if(controller.signal.aborted)return;
   if(!(e instanceof ResearchError&&e.code==="NOT_FOUND"&&e.status===404&&canWrite&&allowedHere(intent.body))){
    setError(message(e));return;
   }
   try{
    const targets=await readResearchTargets(scope,projectId,intent.body,after,controller.signal);
    if(controller.signal.aborted)return;
    if(targets)setReview({command:intent,scopeKey:reviewScope,targets});
    else setError("尚未核实原商品或资料版本。请回到原商品所在页，刷新后重新查询。原操作已保留。");
   }catch{
    if(!controller.signal.aborted)setError("原资料暂时无法查看。请恢复权限或刷新后再查询，原操作已保留。");
   }
  }finally{
   flight.current=false;if(!controller.signal.aborted)setBusy(false);
  }
 }
 const groups=new Map<string,ResearchCandidate[]>();for(const v of selected.filter(v=>v.state==="APPROVED_FOR_TEST")){const batch=v.observation!.batchId;groups.set(batch,[...(groups.get(batch)??[]),v]);}
 const navigationQuery=new URLSearchParams(returnQuery);
 navigationQuery.delete("step");
 navigationQuery.delete("sample");
 navigationQuery.delete("candidateAfter");
 if(currentLink?.value){
  navigationQuery.set("sample",currentLink.value);
  if(after)navigationQuery.set("candidateAfter",after);
 }
 const target=(center:"research"|"selection")=>(center==="research"?"/workbench/data/research/":"/workbench/supply/selection/")+projectId+(navigationQuery.size?"?"+navigationQuery:"");
 const comparisonQuery=new URLSearchParams(navigationQuery);
 comparisonQuery.set("step","summary");
 const comparing=!!outgoingChoices&&!currentLink?.value;
 const centerLinkLabel=view==="research"?"进入智能选品":"返回市场调研";
 return <section className={styles.panel+(view!=="embedded"?" "+styles.center:"")} aria-label="研究选品"><header className={styles.heading}><div><small>产品研究</small><h2>{view==="embedded"?"研究选品":view==="research"?"调研资料":"商品评估"}</h2><p>查看收集到的商品资料，比较重点商品，再记录选品理由。</p></div><div className={styles.actions}><Button variant="outline" disabled={busy} onClick={reload}>刷新商品资料</Button>{view!=="embedded" && !(view==="research" && bound)?comparing&&!special?<Button variant="outline" disabled>{centerLinkLabel}</Button>:<Button variant="outline" asChild><Link href={special?"/workbench/data/research/"+projectId:target(view==="research"?"selection":"research")} prefetch={false}>{centerLinkLabel}</Link></Button>:null}</div></header>
 {currentLink && !currentLink.value?<p role="status">暂时无法携带所选商品，请重新选择。</p>:null}
 {archived?<p role="status">项目已归档，研究记录只读。</p>:null}
 {view==="research" && store && scopeKey && canWrite && researchHandoffAllowed(context.permissions)?
  <ResearchOpportunity scope={scope} scopeKey={scopeKey} projectId={projectId} store={store} draft={bound} selected={selected} after={after}
   showResearchFixture={showResearchFixture} showResearchPaginationFixture={showResearchPaginationFixture} canStartQuery={!showResearchFixture&&context.permissions.includes("workbench.data-market.use")} blocked={locked||!!error||incomplete} onJobChange={()=>{setChosen([]);setCompare(false);}}/>:null}
 {active && opportunityInspection?<ConfirmedOpportunity draft={active} inspection={opportunityInspection}/>:null}
 {pending.error?<p role="alert">本次操作记录暂时无法读取，请检查浏览器设置后刷新。</p>:null}
 {pending.command?<Card className={styles.section}>
  <p>上一次操作还没有确认结果。</p>
  {verified&&<ResearchCommandReview body={verified.command.body} targets={verified.targets}/>}
  <div className={styles.actions}>
   <Button disabled={busy} onClick={()=>void lookup()}>查询操作结果</Button>
   {verified&&<Button variant="outline" onClick={()=>void submit(verified.command.body,verified.command)}>按原内容重试</Button>}
  </div>
 </Card>:null}
 {error?<p role="alert">{error}</p>:null}
 {view!=="selection"?<Card id="research-sources" tabIndex={-1} className={styles.section}><div className={styles.heading}><div><h3>收集与整理资料</h3><p>把已保存的 Amazon 商品资料或 SHEIN 美国站商品卡片添加到项目。SHEIN 卡片可查看和切换资料。</p></div><div className={styles.actions}><Button variant="outline" asChild><Link href="/workbench/data/market" prefetch={false}>去收集资料</Link></Button>{canWrite?<Button disabled={locked} onClick={()=>setPicker(v=>!v)}>添加已有商品资料</Button>:null}</div></div>{picker?<CollectionPicker scope={scope} kind="product" productLayout="grid" authorizationKey={JSON.stringify([projectId,context.permissions])} disabled={locked} isEligible={item=>(item.source.kind==="amazon_data"||item.source.kind==="shein_us_data")&&!unsupported.includes(item.id)} emptyMessage="这页还没有可添加的商品资料。" onSelect={item=>void submit({action:"link",selections:[selectionOf(item)]},null)}/>:null}
 {view==="research"&&showSheinTrial&&canRead&&context.permissions.includes("workbench.data-market.use")?<SheinUSTrialPanel key={JSON.stringify([scope,projectId])} scope={scope} projectId={projectId} canWrite={canWrite}/>:null}</Card>:null}
 {!special?<Card id="research-evidence" tabIndex={-1} className={styles.section}><div className={styles.heading}><div><h3>已收集的商品</h3><p>这里展示已收集的商品资料。销量、市场需求、利润或合规情况尚未核实，不能据此下结论。</p></div><span>{chosen.length} / 5 项已选</span></div>
 {!canRead?<p>当前身份没有商品资料查看权限。</p>:loading?<p role="status">正在加载商品资料…</p>:!items.length&&!error?<p>还没有添加商品资料。</p>:null}
 {incomplete?<p role="status">部分商品资料暂时无法确认，请刷新后再查看。</p>:null}
 <div className={productGrid.grid} role="group" aria-label="已收集的商品">{items.map(v=><CandidateCard view={view} key={v.id+":"+v.revision} value={v} checked={selected.some(c=>c.id===v.id)} toggle={()=>{invalidateChoice();setCompare(false);setChosen(old=>old.includes(v.id)?old.filter(id=>id!==v.id):old.length<5?[...old,v.id]:old);}} disabled={locked} canWrite={canWrite} chooseDisabled={!v.observation||"shein" in v.observation||busy||!!pending.command||(!chosen.includes(v.id)&&chosen.length>=5)} command={body=>void submit(body,null)}/>)}</div>
 <div className={styles.actions}>{after?<Button variant="outline" onClick={()=>{invalidateChoice();setChosen([]);setAfter("");}}>返回第一页商品</Button>:null}{next?<Button variant="outline" onClick={()=>{invalidateChoice();setChosen([]);setAfter(next);}}>下一页商品</Button>:null}
 {view==="research"&&section==="research-evidence"&&!archived&&selected.length>=2?comparing?<Button disabled>前往比较</Button>:<Button asChild><Link href={`/workbench/data/research/${projectId}?${comparisonQuery}`} prefetch={false} scroll={false}>前往比较</Link></Button>:null}
 </div></Card>:null}
 {special?null:view==="embedded"?<Card className={styles.section}><h3>重点商品比较</h3><p>选择2–5件商品，比较价格和特点。需要 AI 建议时，先核对所选商品和分析目标；现有资料不能代表整个市场。</p><Button disabled={selected.length<2||selected.length>5||busy||loading} onClick={()=>setCompare(true)}>比较所选商品</Button>{compare&&selected.length>=2?<ResearchComparison key={JSON.stringify(selected.map(v=>v.evidenceDigest))} scope={scope} items={selected.map(v=>v.observation!.item)}/>:null}</Card>:<ResearchAnalysisFlow scope={scope} projectId={projectId} selected={selected} archived={archived} view={view} showComparison={view==="selection"||section==="research-summary"} evidenceReadKey={JSON.stringify([refresh,after])} evidenceReadable={canRead&&!loading&&!error&&!incomplete} comparisonReadable={canRead&&!loading&&!error&&loadedCostPage===costPageKey}/>}
 {view==="selection"?<Card id="research-decisions" tabIndex={-1} className={styles.section}>
   <h3>评估与选品决定</h3><p>先查看商品资料，再逐件记录选择理由。AI 建议仅供参考，暂未开通 AI 也可继续作决定。</p>
   <div className={`${productGrid.grid} ${styles.decisionGrid}`}>{items.filter(v=>!special||active?.confirmed?.representative===v.id).map(v=>{
    const assessmentKey=JSON.stringify([scope,projectId,v.id,v.selectedLinkId,v.evidenceDigest]);
    return <article key={assessmentKey} className={`${productGrid.card} ${styles.candidate}`}>
     {v.observation ? <CollectionProductImage url={v.observation.item?.thumbnailUrl} alt="" /> : null}
     <div className={styles.heading}><h4>{v.observation?.title||"这份资料暂时无法查看"}</h4><span className={styles.badge}>{states[v.state]}</span></div>
     {v.reason?<p>当前理由：{v.reason}</p>:null}
          {v.supplierReview&&canRead&&<div className="grid min-w-0 gap-3">
      <div><Button type="button" variant="secondary" aria-expanded={openedSupplier===v.id} onClick={()=>setOpenedSupplier(openedSupplier===v.id?"":v.id)}>{openedSupplier===v.id?"收起货源核对":"核对已保存货源"}</Button></div>
      {openedSupplier===v.id&&<ResearchSupplierReview key={JSON.stringify([scope,projectId,v.id,v.revision,canWrite,context.permissions])}
       scope={scope} projectId={projectId} candidateId={v.id} canWrite={canWrite} onSaved={(revision,before)=>{if(before!==undefined)advanceRevision(active,v.id,before,revision);reload();}}/>}
     </div>}
     {v.assessment&&canRead&&<ResearchAssessments scope={scope} projectId={projectId} candidate={v} canWrite={canWrite} disabled={locked} expanded={openedAssessment===assessmentKey} onExpandedChange={open=>setOpenedAssessment(open?assessmentKey:null)}
      onSave={body=>submit(body,null)} selectedRef={assessmentChoices[assessmentKey]?.ref} onChoose={ref=>setAssessmentChoices(old=>({...old,[assessmentKey]:ref?{ref,readKey:costPageKey}:undefined}))}/>}
     <CandidateDecision value={v} canWrite={canWrite} disabled={locked||!!assessmentChoices[assessmentKey]&&assessmentChoices[assessmentKey]?.readKey!==costPageKey} assessmentRef={assessmentChoices[assessmentKey]?.readKey===costPageKey?assessmentChoices[assessmentKey]?.ref:undefined} command={body=>void submit(body,null)}/>
    </article>;
   })}</div>
 </Card>:null}
 {special?<Card id="research-transfer" tabIndex={-1} className={styles.section}>
  <h3>转入待上传</h3>
  <p>仅转入本次确认的代表商品。请先批准本次选品，再核对这 1 件商品。若已在之前批准，可点「重新了解这件商品」重新评估。</p>
  <ResearchTransferButton disabled={locked||incomplete||!!error||!researchHandoffAllowed(context.permissions,true)||
   !items.some(candidate=>candidate.id===active?.confirmed?.representative && candidate.state==="APPROVED_FOR_TEST" &&
    !!active && active.confirmed?.approvalRevision===candidate.revision && candidateMatchesJob(candidate,active.job) &&
    active.confirmed?.choices.some(choice=>choice.candidateId===candidate.id && choice.expectedRevision===String(candidate.revision)))}
   prepare={startTransfer}/>
 </Card>:view!=="research"?<Card id="research-transfer" tabIndex={-1} className={styles.section}><h3>转入待上传</h3><p>勾选已批准测试的商品，再到“我的数据”核对。分批收集的资料需要分别确认；批准测试不代表已采购、已上架或已完成合规检查。</p>{groups.size===0?<p>请先选择已批准测试、且资料可以查看的商品。</p>:<div className={styles.actions}>{[...groups].map(([batch,values],i)=><Button key={batch} variant="outline" asChild><Link prefetch={false} href={"/workbench/data/mine?"+new URLSearchParams({batchId:batch,transfer:JSON.stringify(values.map(v=>v.observation!.ref.selection))})}>批次 {i+1} · 核对 {values.length} 件商品</Link></Button>)}</div>}<p className={styles.muted}>是否转入成功，请到“商品刊登”查看处理结果。</p></Card>:null}
 </section>;
}
function message(e:unknown){return e instanceof ResearchError?failures[e.code]??"服务暂不可用，请重新读取。":"服务暂不可用，请重新读取。";}
function CandidateCard({value:v,checked,toggle,disabled,chooseDisabled,canWrite,command,view}:{view:"embedded"|"research"|"selection";value:ResearchCandidate;checked:boolean;toggle:()=>void;disabled:boolean;chooseDisabled:boolean;canWrite:boolean;command:(body:ResearchCommand)=>void}){
 const o=v.observation;
 return <article className={`${productGrid.card} ${styles.candidate}`} data-selected={checked}>
 {o ? <CollectionProductImage url={o.item?.thumbnailUrl} alt="" /> : null}
 <div className={styles.candidateIdentity}>
  <label className={styles.select}><input type="checkbox" checked={checked} disabled={chooseDisabled} onChange={toggle}/><strong>{o?.title||"这份资料暂时无法查看"}</strong></label>
  <span className={styles.candidateState}>{states[v.state]}</span>
 </div>
 {o?<>{ "shein" in o ? <><SHEINCardFacts observation={o}/><details><summary>资料来源详情</summary><p>资料版本：{o.ref.selection.version} · 解析版本：{o.parserVersion}</p><p>资料校验编号：{o.ref.checksum}</p><p>Publication：{o.ref.selection.publicationId}</p><p>Job：{o.ref.jobId}</p></details></> : <AmazonCardFacts observation={o}/> }
  {o.sourceUrl?<a href={o.sourceUrl} target="_blank" rel="noreferrer">查看来源页面</a>:null}
 </>:<p>项目仍保留这件商品和已有选择记录；当前无法查看的商品资料不再显示。</p>}
 {v.reason&&view!=="selection"?<p>当前理由：{v.reason}</p>:null}
 {v.evidence.length>0?<details><summary>已收集的资料记录（最近20条及当前使用资料）</summary>{v.evidence.map(l=><div className={styles.evidence} key={l.id}><span>{l.observation?`${l.observation.capturedAt||"收集时间未知"} · v${l.observation.ref.selection.version}`:"这份资料暂时无法查看"}</span>{canWrite&&view!=="selection"?<span className={styles.actions}>{l.observation&&l.id!==v.selectedLinkId?<Button size="sm" variant="outline" disabled={disabled} onClick={()=>command({action:"select",candidateId:v.id,expectedRevision:v.revision,linkId:l.id})}>使用这份资料</Button>:null}<Button size="sm" variant="ghost" disabled={disabled} onClick={()=>command({action:"unlink",candidateId:v.id,expectedRevision:v.revision,linkId:l.id})}>从项目移除</Button></span>:null}</div>)}</details>:null}
 {view!=="selection"?<CandidateDecision value={v} canWrite={canWrite&&view!=="research"} disabled={disabled} command={command}/>:null}</article>;
}
function AmazonCardFacts({observation:o}:{observation:Exclude<NonNullable<ResearchCandidate["observation"]>,{shein:unknown}>}){
 const price=o.price!=null&&o.currency?researchQuote(o.price,o.currency):null;
 const query=o.query;
 const range=query?.mode==="keyword"?"关键词 "+query.keyword:query?.mode==="category"?"类目 "+query.categoryNode:query?.asinCount+" 件指定商品";
 return <>
  <p className={styles.candidateQuote}>
   <span>{amazonMarket(o.site)} · {o.asin}</span>
   {price?<strong>{o.priceBasis==="synthetic_listing_offer"?"示例报价":"页面报价"} {price}</strong>:<span>暂无可比报价</span>}
   {o.missing.includes("availability")?<span>库存未知</span>:null}
  </p>
  <details>
   <summary>查看资料与缺项</summary>
   <dl>
    <dt>资料来源</dt><dd>{"fixtureVersion" in o?"合成原件":o.parserVersion?.startsWith("amazon-zenrows-search-")?"Amazon 搜索结果第一页":"Amazon 公开商品页面"}</dd>
    {query?<><dt>收集范围</dt><dd>{range} · 最多 {query.limit} 件</dd></>:null}
    {o.capturedAt?<><dt>收集时间</dt><dd>{new Date(o.capturedAt).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai",hour12:false})}</dd></>:null}
    {o.missing.length?<><dt>资料缺项</dt><dd>{[...new Set(o.missing.map(researchMissingLabel))].join("、")}</dd></>:null}
   </dl>
  </details>
 </>;
}
const sheinMissingLabels:Record<string,string>={title:"商品标题",capturedAt:"收集时间",variantId:"具体规格",price:"卡片展示价","price.promotionNote":"优惠条件","price.taxIncluded":"是否含税","price.unit":"计价单位"};
function SHEINCardFacts({observation:o}:{observation:Extract<NonNullable<ResearchCandidate["observation"]>,{shein:unknown}>}){
 const {price,nativeGoodsId}=o.shein;
 return <><p>美国站 · {nativeGoodsId}</p><dl>
  <dt>资料来源</dt><dd>SHEIN 美国站商品卡片</dd>
  <dt>资料收集范围</dt><dd>{o.query.mode==="category"?"类目 "+o.query.categoryRef:"关键词 "+o.query.keyword}</dd>
  <dt>卡片展示价</dt><dd>{price?price.currency+" "+price.amount:"价格未知"}</dd>
  {price?.promotionNote?<><dt>优惠条件</dt><dd>{price.promotionNote}</dd></>:null}
  {price?.taxIncluded!=null?<><dt>税费口径</dt><dd>{price.taxIncluded?"含税":"不含税"}</dd></>:null}
  {price?.unit?<><dt>计价单位</dt><dd>{price.unit}</dd></>:null}
  <dt>收集时间</dt><dd>{o.capturedAt||"未知"}</dd>
  <dt>还缺少的信息</dt><dd>{o.missing.length?o.missing.map(field=>sheinMissingLabels[field]??field).join("、"):"这份资料没有列出缺少的信息"}</dd>
 </dl><p>此卡片可用于查看研究资料。</p></>;
}

function CandidateDecision({value:v,canWrite,disabled,command,assessmentRef}:{value:ResearchCandidate;canWrite:boolean;disabled:boolean;assessmentRef?:AssessmentRef;command:(body:ResearchCommand)=>void}){
 const [reason,setReason]=useState("");const change={candidateId:v.id,expectedRevision:v.revision,evidenceDigest:v.evidenceDigest!};
 const assessment=assessmentRef?{assessmentRef}:{};
 return <>{canWrite&&v.observation&&!("shein" in v.observation)?<div className={styles.decision}>{v.state==="TO_RESEARCH"?<Button disabled={disabled} onClick={()=>command({action:"review",...change})}>开始评估</Button>:v.state==="PENDING_CONFIRMATION"?<><p>{assessmentRef?"本次明确引用经营评估："+assessmentRef.assessmentId:"本次未引用经营评估"}</p><label>选择理由<textarea value={reason} onChange={e=>setReason(e.target.value)} maxLength={4096} rows={3}/></label><div className={styles.actions}><Button disabled={disabled||!reason.trim()} onClick={()=>command({action:"decide",...change,...assessment,state:"APPROVED_FOR_TEST",reason:reason.trim()})}>批准测试</Button><Button variant="outline" disabled={disabled||!reason.trim()} onClick={()=>command({action:"decide",...change,...assessment,state:"REJECTED",reason:reason.trim()})}>放弃该商品</Button></div></>:null}{v.state!=="TO_RESEARCH"?<Button variant="outline" disabled={disabled} onClick={()=>command({action:"reset",...change})}>重新了解这件商品</Button>:null}</div>:null}
 {v.history.length?<details><summary>过往选择记录（最近20条）</summary>{v.history.map(h=><div key={h.revision} className={styles.evidence}><p>{states[h.state]} · {h.at} · r{h.revision}</p>{h.reason?<p>{h.reason}</p>:null}{h.assessmentRef?<p>引用经营评估：{h.assessmentRef.assessmentId}</p>:null}<small>{h.evidenceDigest?"当时使用的资料："+h.evidenceDigest:"当时这份资料暂时无法查看"}</small></div>)}</details>:null}</>;
}
