"use client";
import {analysisStopMessage,canLeaveResumeVerification,canRetryResume,matchesDecisionRequest,ownedDecisionUsage} from "@/lib/contracts/product-selection";
import Link from "next/link";
import {useEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Input} from "@/components/ui/input";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ConfigurationError,configurationRequest,type ConfigurationScope} from "@/lib/api/agent-configuration";
import {MarketAPIError} from "@/lib/api/supply-market";
import {inspectResearch,prepareResearch,executeResearch,readResearchPreparation,readResearchRun,recentResearchRuns} from "@/lib/api/research-analysis";
import {matchesResearchInspection} from "@/lib/api/research-handoff";
import {catalogEntrySchema} from "@/lib/contracts/agent-configuration";
import {executionModeViewSchema} from "@/lib/contracts/execution-mode";
import {researchAnalysisInput,researchAnalysisIntent,researchPrepareSchema,researchSavedPreparation,type ResearchAnalysisIntent,type ResearchInspection} from "@/lib/contracts/research-analysis";
import type {ResearchCandidate} from "@/lib/contracts/market-research";
import {factLabel,savedFactValue} from "../agents/product-selection-flow";
import {preparedRunActions} from "../agents/prepared-run";
import {executionModeLabels} from "../agents/execution-mode-settings";
import {configurationError} from "../agents/agent-configuration-hooks";
import {useResourcePending} from "../resources/resource-pending";
import {ResearchComparisonResults} from "./research-comparison-results";
import productGrid from "../collections/product-grid.module.css";
import styles from "./research-panel.module.css";
export function analysisChoices(selected:ResearchCandidate[]){return selected.map(c=>({candidateId:c.id,expectedRevision:String(c.revision),linkId:c.selectedLinkId,evidenceDigest:c.evidenceDigest,selection:{itemId:c.observation?.ref.selection.itemId,expectedRevision:String(c.observation?.ref.selection.revision),originalPublicationId:c.observation?.ref.selection.publicationId,originalVersion:c.observation?.ref.selection.version}}));}
function matches(out:ResearchInspection|undefined,input:unknown){const parsed=researchAnalysisInput.safeParse(input);return !!out&&parsed.success&&matchesResearchInspection(out,parsed.data);}
type Prepared = Awaited<ReturnType<typeof readResearchPreparation>>;
type PrepareIntent = Extract<ResearchAnalysisIntent,{kind:"prepare"}>;

// The owner orders the candidates by collection item. Compare the strict,
// parsed records independently of selection order, including the source link.
function matchesPreparation(intent:PrepareIntent, prepared:Prepared) {
 const {input}=prepared;
 return prepared.contextId===intent.projectId && prepared.requestKey===intent.key &&
  input.requestKey===intent.key && input.goalSummary===intent.body.goalSummary &&
  prepared.modeRevision===intent.body.expectedModeRevision && input.expectedModeRevision===prepared.modeRevision &&
  input.candidates.length===intent.body.candidates.length &&
  intent.body.candidates.every(choice=>input.candidates.some(row=>JSON.stringify(row)===JSON.stringify(choice)));
}

function ResearchBudget({prepared}:{prepared:Prepared}) {
 return <><p>所选 {prepared.input.candidates.length} 件商品 · 最多调用AI2次 · 处理用量上限 {prepared.maximumTokens} tokens</p>{prepared.billingMode==="usage_only"?<p>企业自有模型由企业向厂商付费，不消耗硕米 AI 点数。</p>:<p>本次费用估算上限 {(prepared.maximumCostMicros/1e6).toFixed(6)} {prepared.currency} · 每次AI处理费用估算上限 {(prepared.maximumCallCostMicros/1e6).toFixed(6)} {prepared.currency}</p>}{prepared.billingMode==="platform_points"&&prepared.referencePriceVersion?<p>参考价版本：{prepared.referencePriceVersion}。费用按此版本估算，不代表厂商最终账单。</p>:null}</>;
}

const recommendationNames={TEST_CANDIDATE:"建议测试",RESEARCH_MORE:"建议进一步了解",NOT_RECOMMENDED:"建议暂不选择"};
export function ResearchAnalysisFlow({scope,projectId,selected,archived,view,showComparison=true,evidenceReadKey="",evidenceReadable=true,comparisonReadable=evidenceReadable}:{scope:ConfigurationScope;projectId:string;selected:ResearchCandidate[];archived:boolean;view:"research"|"selection";showComparison?:boolean;evidenceReadKey?:string;evidenceReadable?:boolean;comparisonReadable?:boolean}){
 const context=useWorkbenchContext(),queries=useQueryClient();
 const identity={expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId};
 const namespace=["research-analysis",projectId,context.effectiveMemberId??""];
 const pending=useResourcePending(identity,namespace,researchAnalysisIntent,{storage:"local",maxLength:16384});
 const preparation=useResourcePending(identity,[...namespace,"prepared"],researchSavedPreparation,{storage:"local",maxLength:16384});
 const cached=preparation.command;
 const [goal,setGoal]=useState("请根据本次保存样本比较差异，说明缺项和后续核实建议。"),[busy,setBusy]=useState(false),[failure,setFailure]=useState<unknown>(),[chosen,setChosen]=useState<string>(),[after,setAfter]=useState(""),[absentKey,setAbsentKey]=useState<string>();
 const [attempt,setAttempt]=useState(0);
 const original=pending.command;
 const execution=original&&original.kind!=="prepare"?original:null;
 const absent=!!original&&absentKey===original.key;
 const active=useRef(true),flight=useRef(false),controller=useRef<AbortController|null>(null);
 useEffect(()=>{active.current=true;return()=>{active.current=false;controller.current?.abort();};},[]);
 const register=context.registerOrganizationSwitchGuard;
 useEffect(()=>register(()=>!flight.current&&!pending.command&&!pending.error&&!preparation.error),[register,pending.command,pending.error,preparation.error]);
 const keys=[...namespace,scope.userId,scope.organizationId,context.permissions],input=researchAnalysisInput.safeParse({candidates:analysisChoices(selected)}),signature=JSON.stringify(input.success?input.data:null);
 const receiptKey=execution?.key??cached?.key;
 const recoveryAttempt=execution?attempt:null;
 const receiptQueryKey=(key?:string)=>[...keys,"receipt",key,evidenceReadKey,recoveryAttempt,evidenceReadable];
 const restored=useQuery({
  queryKey:receiptQueryKey(receiptKey),
  queryFn:({signal})=>readResearchPreparation(scope,projectId,receiptKey!,signal),
  enabled:!!receiptKey&&evidenceReadable&&view==="selection"&&(!execution||!busy),retry:false,staleTime:Infinity,gcTime:0,
 });
 const receipt=restored.data?.input&&!restored.error&&!restored.isFetching&&restored.data.contextId===projectId&&
  restored.data.requestKey===receiptKey&&restored.data.input.requestKey===receiptKey&&
  restored.data.modeRevision===restored.data.input.expectedModeRevision?restored.data:undefined;
 const saved=cached&&receipt&&cached.projectId===projectId&&receipt.requestKey===cached.key?
  {...cached,input:receipt.input,prepared:receipt}:undefined;
 const facts=useQuery({queryKey:[...keys,"facts",evidenceReadKey,signature],queryFn:({signal})=>inspectResearch(scope,projectId,input.success?input.data:null,signal),enabled:false,retry:false});
 const catalog=useQuery({queryKey:[...keys,"catalog"],queryFn:({signal})=>configurationRequest(scope,"product.research.agent",catalogEntrySchema,{signal}),enabled:view==="selection",retry:false});
 const entry=catalog.data;
 const mode=useQuery({queryKey:[...keys,"mode"],queryFn:({signal})=>configurationRequest(scope,"execution-modes/registered_agent/product.research.agent",executionModeViewSchema,{signal}),enabled:view==="selection"&&!!entry&&entry.agent.activation!=="NOT_ENABLED",retry:false});
 const historyAvailable=entry?.canReadRuns || catalog.error instanceof ConfigurationError && catalog.error.status===404;
 const recent=useQuery({queryKey:[...keys,"recent",after],queryFn:({signal})=>recentResearchRuns(scope,projectId,after,signal),enabled:view==="selection"&&!!historyAvailable,retry:false});
 const pointer=execution?.key??chosen??saved?.key;
 const runKey=[...keys,"run",pointer,evidenceReadKey];
 const run=useQuery({queryKey:runKey,queryFn:({signal})=>readResearchRun(scope,projectId,pointer!,signal),enabled:!!pointer&&evidenceReadable,staleTime:0,retry:false,refetchInterval:q=>q.state.data?.phase==="running"?3000:false,refetchIntervalInBackground:false});
 const actions=preparedRunActions(execution?receipt:saved?.prepared,pointer?{contextId:projectId,key:pointer}:null,run);
 const denied=(e:unknown)=>e instanceof MarketAPIError&&[403,401].includes(e.status);
 const mismatchedRun=!!run.data&&!!execution&&!matchesDecisionRequest(execution,run.data);
 const masked=mismatchedRun||!!execution&&denied(restored.error)||denied(failure)||denied(facts.error)||denied(run.error)||!!run.error&&!(run.error instanceof MarketAPIError&&run.error.status===404);
 const evidencePending=!evidenceReadable||run.isFetching;
 const operationLocked=!!cached&&!saved||busy||!!pending.command||pending.error||!pending.ready||preparation.error||!preparation.ready;
 const locked=operationLocked||!evidenceReadable;
 const comparisonLocked=operationLocked||!comparisonReadable;
 const textReady=!!entry?.canUse&&entry.agent.activation==="ENABLED"&&entry.capabilities.some(c=>c.id==="text.generate"&&c.readiness==="AVAILABLE");
 const goalCheck=researchPrepareSchema.shape.goalSummary.safeParse(goal.trim());
 const factsMatch=!facts.error&&facts.data?.projectId===projectId&&input.success&&matchesResearchInspection(facts.data,input.data);
 const selectedComparison=comparisonReadable&&!facts.isFetching&&factsMatch?facts.data:undefined;
 const display=masked||facts.error||run.isFetching?undefined
   :!evidencePending&&run.data&&!run.error?run.data.inspection
   :!original&&(!pointer||pointer===saved?.key)?selectedComparison:undefined;
 const comparisonOriginals=display&&input.success&&matchesResearchInspection(display,input.data)?selected:[];
 const preparedFactsMatch=!!saved&&factsMatch&&!facts.isFetching&&matches(facts.data,{candidates:saved.input.candidates});
 const modeMatch=!!saved&&!mode.error&&mode.data?.revision===saved.prepared.modeRevision;
 const showRun=run.data&&!run.error&&!masked&&!evidencePending?run.data:undefined;
 const settingsReady=view==="selection"&&context.permissions.includes("workbench.collection.read")&&textReady&&!catalog.error&&!catalog.isFetching&&!!mode.data&&!mode.error&&!mode.isFetching;
 const originalPreparation=execution&&receipt&&matchesDecisionRequest(execution,receipt)?receipt:undefined;
 const retryInput=original?.kind==="prepare"&&absent?original.body:originalPreparation?.input;
 const resumeMatches=execution?.kind==="resume"&&!!showRun&&canRetryResume(execution,showRun)&&
  showRun.usageStatus!=="unknown_reserved"&&showRun.usageStatus!=="pending"&&
  showRun.goalSummary===execution.body.feedback&&showRun.goalSummary===retryInput?.goalSummary&&
  showRun.modeRevision===retryInput?.expectedModeRevision&&showRun.billingMode===originalPreparation?.billingMode;
 const retryEligible=!!original&&original.projectId===projectId&&settingsReady&&!archived&&evidenceReadable&&comparisonReadable&&
  !masked&&!preparation.error&&!!retryInput&&retryInput.expectedModeRevision===mode.data?.revision&&
  (original.kind==="prepare"?absent&&!cached:original.kind==="start"?actions.canStart&&(!cached||!!saved):resumeMatches);
 // A new page has no selected rows. Ask the original project owner to inspect
 // the frozen candidates. Never substitute the currently selected products.
 const review=useQuery({
  queryKey:[...keys,"original",original?.key,evidenceReadKey,attempt,retryInput?.candidates],
  queryFn:({signal})=>inspectResearch(scope,projectId,{candidates:retryInput!.candidates},signal),
  enabled:retryEligible&&!busy,retry:false,staleTime:Infinity,gcTime:0,
 });
 const reviewed=retryEligible&&retryInput&&!busy&&!review.isFetching&&!review.error&&review.data?.projectId===projectId&&
  matchesResearchInspection(review.data,retryInput)?review.data:undefined;
 async function inspect(){
  if(flight.current||comparisonLocked||archived||!input.success||facts.isFetching)return;
  flight.current=true;
  setBusy(true);
  setFailure(undefined);
  try{
   const {data}=await facts.refetch({throwOnError:true});
   if(data?.projectId!==projectId||!matchesResearchInspection(data,input.data)){
    throw new Error("所选商品资料已变化，请刷新后重新选择。");
   }
   if(active.current&&!saved&&!pending.command)setChosen(undefined);
  }catch(e){
   if(active.current)setFailure(e);
  }finally{
   flight.current=false;
   if(active.current)setBusy(false);
  }
 }
 function isCurrentPreparation(){
  try {
   const current=preparation.read();
   return !!saved&&!pending.read()&&current?.projectId===projectId&&current.key===saved.key;
  } catch {return false;}
 }
 function requireCurrent(intent:ResearchAnalysisIntent){
  if(JSON.stringify(pending.read())!==JSON.stringify(researchAnalysisIntent.parse(intent))||
    JSON.stringify(preparation.read())!==JSON.stringify(cached)){
   throw new Error("其他页面已更改原操作，请刷新后核对。");
  }
 }
 function acceptPreparation(intent:PrepareIntent,prepared:Prepared){
  if(!active.current)return;
  if(!matchesPreparation(intent,prepared))throw new MarketAPIError("OUTCOME_UNKNOWN",502);
  requireCurrent(intent);
  preparation.persist({key:intent.key,projectId});
  pending.clear(intent);
  queries.setQueryData(receiptQueryKey(intent.key),prepared);
  setChosen(intent.key);
 }
 async function send(intent:ResearchAnalysisIntent){
 if(flight.current||!active.current||!pending.ready||intent.projectId!==projectId||archived||!settingsReady||!evidenceReadable)return;
 if(original){
  if(intent!==original||!reviewed)return;
 }else if(intent.kind==="start"&&(!actions.canStart||!preparedFactsMatch||!modeMatch||!isCurrentPreparation())){
  setFailure(new Error("请重新核对本次准备的依据和权限版本。"));return;
 }else if(intent.kind==="resume"&&(!showRun||!canRetryResume(intent,showRun)||showRun.modeRevision!==mode.data?.revision))return;
 flight.current=true;setBusy(true);setFailure(undefined);setAbsentKey(undefined);const abort=new AbortController();controller.current=abort;
 let freshStart=false;
 try{
 if(original){
  requireCurrent(intent);
  if(intent.kind==="start"&&!cached)preparation.persist({key:intent.key,projectId});
 }else{
  freshStart=intent.kind==="start"&&!pending.read();
  pending.persist(intent);
 }
 if(intent.kind==="prepare"){
 const prepared=await prepareResearch(scope,intent,abort.signal);
 acceptPreparation(intent,prepared);
 }else{
 const result=await executeResearch(scope,intent,abort.signal);
 if(!matchesDecisionRequest(intent,result)||intent.kind==="resume"&&BigInt(result.revision)<=BigInt(intent.body.revision))throw new MarketAPIError("OUTCOME_UNKNOWN",502);
 if(active.current){pending.clear(intent);setChosen(intent.key);queries.setQueryData([...keys,"run",intent.key,evidenceReadKey],result);void recent.refetch();}
 }
 }catch(e){
  if(!active.current)return;
  if(freshStart&&e instanceof MarketAPIError&&e.status===409&&e.code==="CONFIGURATION_CHANGED"&&e.operationMayExist===false){
   try{
    const original=preparation.read();
    if(original?.key===intent.key)preparation.clear(original);
    pending.clear(intent);
   }catch(storageError){setFailure(storageError);return;}
   setChosen(undefined);
   void queries.resetQueries({queryKey:[...keys,"facts"]});
   void mode.refetch();
   setFailure(new Error("本次分析尚未开始。请重新查看商品资料，并按当前分析设置重新准备。"));
  }else {
   setAttempt(value=>value+1);
   setFailure(e);
   if(intent.kind!=="prepare")void run.refetch();
  }
 }finally{flight.current=false;if(active.current)setBusy(false);}
 }
 async function verify(leave=false){const intent=pending.command;if(!intent||intent.projectId!==projectId||flight.current)return;flight.current=true;setBusy(true);setFailure(undefined);setAbsentKey(undefined);const abort=new AbortController();controller.current=abort;
 try{if(intent.kind==="prepare"){
 const prepared=await readResearchPreparation(scope,projectId,intent.key,abort.signal);
 acceptPreparation(intent,prepared);
 }else{
 const {data:result}=await run.refetch({throwOnError:true});if(!active.current)return;
 if(!result||!matchesDecisionRequest(intent,result))throw new MarketAPIError("OUTCOME_UNKNOWN",502);
 requireCurrent(intent);
 setChosen(intent.key);
 if(intent.kind==="start"&&!cached&&originalPreparation)preparation.persist({key:intent.key,projectId});
 if(intent.kind==="start"||BigInt(result.revision)>BigInt(intent.body.revision)||(leave&&canLeaveResumeVerification(intent,result)))pending.clear(intent);
 }
 }catch(e){
  if(active.current){
   setFailure(e);
   const missing=e instanceof MarketAPIError&&e.status===404&&e.code==="NOT_FOUND";
   setAbsentKey(missing&&e.operationMayExist===false?intent.key:undefined);
   if(missing)setAttempt(value=>value+1);
  }
 }finally{flight.current=false;if(active.current)setBusy(false);}}
 const canClear=!!saved&&!locked&&!masked&&actions.canClear;
 if(view==="research"&&!showComparison)return null;
 return <>
 <Card id="research-summary" tabIndex={-1} className={styles.section}><div className={styles.heading}><div><h3>{view==="research"?"重点商品比较":"价格与特点比较"}</h3><p>选 2–5 件商品。不同币种和报价条件分别比较。</p></div><Button variant={view==="research"?"default":"outline"} disabled={comparisonLocked||archived||!input.success||facts.isFetching} onClick={()=>void inspect()}>查看所选商品比较</Button></div>
 {facts.isFetching?<p role="status">正在确认所选商品资料…</p>:null}{facts.error?<p role="alert">部分商品资料暂时无法确认，请刷新后重新选择。</p>:null}
 {display?<ResearchComparisonResults inspection={display} originals={comparisonOriginals}/>:null}
 </Card>
 {failure?<p role="alert">{failure instanceof Error&&!(failure instanceof MarketAPIError)?failure.message:configurationError(failure)}</p>:null}
 {pending.error||preparation.error?<p role="alert">本次操作记录暂时无法读取，请检查浏览器设置后继续。</p>:null}
 {pending.command?<Card className={styles.section}><h3>查询本次分析结果</h3><p className="wrap-anywhere">操作编号 {pending.command.key}，分析结果还待确认。查询只读取原记录，不会调用 AI。</p>
 {reviewed&&retryInput&&mode.data?<section className={styles.confirmation} aria-label="核对原分析内容">
  <h4>{pending.command.kind==="prepare"?"重新准备原分析":pending.command.kind==="start"?"重试原分析":"继续原分析"}</h4>
  <p className="wrap-anywhere">原分析目标 · {retryInput.goalSummary}</p>
  <ul className={styles.citations}>{reviewed.candidates.map(c=><li key={c.research.CandidateID}>
   {String(c.facts.find(f=>f.path==="title")?.value??"商品")} · {c.observation.site.toUpperCase()} {c.observation.asin} · 样本版本 {c.research.CandidateRevision} · 资料版本 {c.ref.ItemRevision} · 原始记录版本 {c.ref.CatalogVersion}
  </li>)}</ul>
  <p>操作设置 · {executionModeLabels[mode.data.mode]} · 版本 {retryInput.expectedModeRevision}</p>
  {originalPreparation?<><ResearchBudget prepared={originalPreparation}/>
   <p>{pending.command.kind==="resume"?"重试可能继续原分析，上限为整次分析的原预算。":"若上次未开始，重试可能启动原分析并产生费用。"}</p>
  </>:<p>重新准备不会调用 AI，确认用量与费用后才会开始分析。</p>}
 </section>:<p role="status">{showRun&&pending.command.kind==="start"?"已查到原分析，请查询结果确认。":view==="research"?"请到选品页核对原分析内容。":"暂未核实原商品、分析设置或执行权限。请先查询原记录，已保留本次操作。"}</p>}
 <div className={styles.actions}><Button disabled={busy} onClick={()=>void verify()}>查询本次分析结果</Button><Button variant="outline" disabled={busy||!reviewed} onClick={()=>void send(pending.command!)}>{pending.command.kind==="prepare"?"按原内容重新准备":"按原内容重试分析"}</Button>
 {pending.command.kind==="resume"&&showRun&&canLeaveResumeVerification(pending.command,showRun)?<>
 <p>上次继续请求是否生效仍需查看原记录。退出只关闭本页提示，不会再次提交。</p>
 <Button variant="outline" disabled={busy} onClick={()=>void verify(true)}>保留记录并退出核实</Button>
 </>:null}
 {absent&&pending.command.kind==="prepare"?<Button variant="outline" disabled={busy} onClick={()=>{const intent=pending.command;if(!intent||intent.kind!=="prepare"||intent.key!==absentKey||flight.current)return;pending.clear(intent);setAbsentKey(undefined);setChosen(undefined);setFailure(undefined);void queries.resetQueries({queryKey:[...keys,"facts"]});}}>取消本次准备并重新选择</Button>:null}</div>{absent?<p>尚未查到这次操作记录。请先核对原分析内容。</p>:null}</Card>:null}
 {pointer&&evidencePending?<p role="status">正在重新确认本次分析使用的资料，比较结果和建议暂时不显示。</p>:null}
 {view==="selection"?<Card id="research-analysis" tabIndex={-1} className={styles.section}><div className={styles.heading}><div><h3>AI分析建议</h3><p>AI 建议会保存在本次分析记录中。是否选择商品以及选择理由，仍由你逐件确认。</p></div><Button asChild variant="outline"><Link href="/workbench/agents/mine/product.research.agent" prefetch={false}>AI分析设置</Link></Button></div>
 {!textReady?<p>AI 分析暂未开通。你仍可比较商品资料并记录选品决定。</p>:null}
 {catalog.error?<p role="status">暂时无法查看 AI 分析设置。</p>:null}
 <Button variant="ghost" disabled={busy} onClick={()=>{void catalog.refetch();void mode.refetch();}}>刷新分析设置</Button>
 {(cached||execution)&&(!receipt||execution&&!originalPreparation)?<p role="status">{restored.isFetching?"正在核实原准备…":"暂时无法核实原准备，已保留请求编号。"}<Button disabled={restored.isFetching||!evidenceReadable} onClick={()=>void restored.refetch()}>核实原准备</Button></p>:null}
 {!cached&&!pending.command?<><label className={styles.goal}>这次想重点了解什么<Input aria-label="这次想重点了解什么" value={goal} disabled={locked} onChange={e=>setGoal(e.target.value)}/></label><Button disabled={locked||archived||!settingsReady||!factsMatch||!goalCheck.success} onClick={()=>{if(!input.success||!goalCheck.success||!mode.data)return;const key=crypto.randomUUID();void send({kind:"prepare",projectId,key,body:{...input.data,requestKey:key,expectedModeRevision:mode.data.revision,goalSummary:goalCheck.data}});}}>准备AI分析</Button></>:null}
 {saved&&!actions.current?<Button variant="outline" disabled={locked} onClick={()=>{setChosen(saved.key);setFailure(undefined);}}>返回本次分析</Button>:null}
 {actions.unavailable?<p role="status">暂时无法核实本次运行，已保留原请求。</p>:null}
 {actions.current&&!actions.canClear?<Button variant="outline" disabled={locked||run.isFetching} onClick={()=>{setFailure(undefined);void run.refetch();}}>核实本次分析</Button>:null}
 {original?.kind==="start"?<Button variant="outline" disabled>分析另一组商品</Button>:null}
 {saved&&!original&&!masked&&evidenceReadable?<section className={styles.confirmation} aria-label="确认本次AI分析"><h4>确认本次AI分析</h4><p>{saved.input.goalSummary}</p><ResearchBudget prepared={saved.prepared}/><p>本次操作确认方式：{mode.data?executionModeLabels[mode.data.mode]:"待核对"}。点击确认后才开始分析。</p>{!modeMatch?<p role="status">分析的操作设置尚未确认或已变化，请重新确认后再准备。</p>:null}{!preparedFactsMatch?<p>请重新查看本次选中的商品资料，确认与准备分析时一致。</p>:null}<div className={styles.actions}><Button disabled={locked||archived||!settingsReady||!modeMatch||!preparedFactsMatch||!actions.canStart} onClick={()=>void send({kind:"start",projectId,key:saved.key,body:{configurationSnapshotRef:saved.prepared.configurationSnapshotRef}})}>确认生成AI建议</Button><Button variant="outline" disabled={!canClear} onClick={()=>{if(!canClear||!isCurrentPreparation())return;preparation.clear(cached!);setChosen(undefined);setFailure(undefined);}}>分析另一组商品</Button></div><small>更换商品只结束本页的待确认准备；已有分析记录和已发生的费用仍会保留。</small></section>:null}
 {masked?<p role="alert">本次分析使用的部分资料现在无法查看，比较结果和建议暂时不显示；已有操作记录仍会保留。</p>:null}
 {showRun?<section className={styles.result}><h4>{showRun.validated?"AI建议已生成":showRun.phase==="running"?"AI正在分析":"AI分析还未完成"}</h4><p>本次关注的问题：{showRun.goalSummary}</p>{showRun.stopReason?<p>{analysisStopMessage(showRun.stopReason)}</p>:null}<p>{showRun.billingMode==="usage_only"?"企业自有模型，不消耗硕米 AI 点数。"+ownedDecisionUsage(showRun):showRun.usageStatus==="unknown_reserved"?"这次分析的结果或费用还未确认，请查询操作结果。":`已记录处理用量 ${showRun.tokens} tokens · 费用估算 ${(showRun.costMicros/1e6).toFixed(6)} ${showRun.currency}`}</p>
 {showRun.validated&&showRun.proposal?<><p>{showRun.proposal.overview}</p><Citations ids={showRun.proposal.overviewEvidenceIds} inspection={showRun.inspection!}/>
  <div className={productGrid.grid}>{showRun.proposal.assessments.map(a=><article className={productGrid.card} key={a.candidateId}><h4>{recommendationNames[a.recommendation]} · {String(showRun.inspection?.candidates.find(c=>c.research.CandidateID===a.candidateId)?.facts.find(f=>f.path==="title")?.value??a.candidateId)}</h4><p>{a.advice}</p><Citations ids={a.evidenceIds} inspection={showRun.inspection!}/></article>)}</div>
 </>:null}{showRun.unresolved.length?<p>待核实：{showRun.unresolved.join("；")}</p>:null}
 {showRun.phase==="interrupted"&&showRun.canResume===false?<p role="status" aria-label="分析已暂停">本次分析已暂停，无法继续。请先核对项目资料。如需重新分析，请重新选择资料并确认预算。</p>:null}
 {showRun.canResume===true&&showRun.phase==="interrupted"?<Button disabled={locked||archived||!settingsReady||showRun.modeRevision!==mode.data?.revision} onClick={()=>void send({kind:"resume",projectId,key:showRun.requestKey,body:{configurationSnapshotRef:showRun.configurationSnapshotRef,revision:showRun.revision,feedback:showRun.goalSummary}})}>继续本次分析</Button>:null}</section>:null}
 {historyAvailable?<section><h4>我的分析记录</h4>{recent.error?<p role="alert">分析记录暂时无法完整显示。</p>:recent.data?.items.length?<ul>{recent.data.items.map(r=><li key={r.runId}><Button variant="ghost" disabled={busy||!evidenceReadable||!!pending.command} onClick={()=>{setChosen(r.requestKey);setFailure(undefined);}}>{new Date(r.startedAt).toLocaleString("zh-CN")} · {r.phase==="human_review_required"?"查看建议":"查看分析进度"}</Button></li>)}</ul>:<p>这页还没有可查看的分析记录。</p>}<div className={styles.actions}><Button variant="outline" disabled={busy} onClick={()=>void recent.refetch()}>刷新分析记录</Button>{after?<Button variant="outline" disabled={busy} onClick={()=>setAfter("")}>返回第一页记录</Button>:null}{recent.data?.nextCursor?<Button variant="outline" disabled={busy} onClick={()=>setAfter(recent.data!.nextCursor)}>下一页分析记录</Button>:null}</div></section>:null}
 </Card>:null}
 </>;
}
function Citations({ids,inspection}:{ids:string[];inspection:ResearchInspection}){return <ul className={styles.citations}>{ids.map(id=>{const candidate=inspection.candidates.find(c=>c.facts.some(f=>f.id===id)),fact=candidate?.facts.find(f=>f.id===id);return <li key={id}>依据 · {candidate?.observation.site.toUpperCase()} {candidate?.observation.asin} · {fact?factLabel(fact.path):"未提供的信息"}：{savedFactValue(fact)}</li>;})}</ul>;}
