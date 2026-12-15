"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {ModelRouteError, modelRouteRequest, type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {formatCurrencyMicros} from "@/lib/contracts/model-route-pricing";
import {
 bailianVerificationReceipt, currentBailianVerification,
 bailianShortTaskVerificationReceipt, currentBailianShortTaskVerification,
 bailianProductPlanningVerificationReceipt, currentBailianProductPlanningVerification,
 bailianSellingPointsVerificationReceipt,currentBailianSellingPointsVerification,sellingPointsVerificationReference,
 bailianSellingPointsGenerationVerificationReceipt,currentBailianSellingPointsGenerationVerification,sellingPointsVerificationVersionHeader,
} from "@/lib/contracts/platform-model-channels";
import {AccountDialog} from "./account-dialog";
import styles from "./model-route-pricing.module.css";

const resultMessages = {
 "checking": "正在核对回复和用量。可以返回后重新读取结果。",
 "verified": "回复和用量已核对。开放前还需确认企业用途和 AI 点数预算。",
 "not-verified": "本次验证未通过，请核对渠道配置和已返回的用量。",
 "unconfirmed": "本次结果未能确认，请核对百炼用量记录。",
};
const checkTime = new Intl.DateTimeFormat("zh-CN",{dateStyle:"short",timeStyle:"medium"});

type Props = {scope:ModelRouteScope; member:string; connectionId:string; revision:string; canStart:boolean; shortTaskAvailable?:boolean};

const modes = {
 standard:{operation:"bailian-verification", label:"标准调用", start:"验证调用", reread:"重新读取验证结果", dialog:"验证千问调用", pending:"待核对调用和用量",
  current:currentBailianVerification, receipt:bailianVerificationReceipt, verified:resultMessages.verified},
 shortTask:{operation:"bailian-short-task-verification", label:"短任务模式", start:"验证短任务模式", reread:"重新读取短任务验证结果", dialog:"验证千问短任务模式", pending:"待核对短任务模式",
  current:currentBailianShortTaskVerification, receipt:bailianShortTaskVerificationReceipt, verified:"短任务模式的回复和用量已核对。"},
 productPlanning:{operation:"bailian-product-planning-verification", label:"商品规划格式", start:"验证商品规划格式", reread:"重新读取商品规划格式验证结果", dialog:"验证千问商品规划格式", pending:"待核对商品规划格式",
  current:currentBailianProductPlanningVerification, receipt:bailianProductPlanningVerificationReceipt, verified:"商品规划格式和本次用量已核对。"},
 sellerPlan:{operation:"bailian-selling-points-plan-verification",label:"项目卖点规划格式",start:"核验卖点规划格式",reread:"读取原核验结果",dialog:"核验项目卖点规划格式",pending:"卖点规划格式待核验",
  current:currentBailianSellingPointsVerification,receipt:bailianSellingPointsVerificationReceipt,verified:"规划格式和本次用量已核对。"},
 sellerContent:{operation:"bailian-selling-points-content-verification",label:"项目卖点生成格式",start:"核验卖点生成格式",reread:"读取原核验结果",dialog:"核验项目卖点生成格式",pending:"卖点生成格式待核验",
  current:currentBailianSellingPointsGenerationVerification,receipt:bailianSellingPointsGenerationVerificationReceipt,verified:"生成格式和本次用量已核对。"},
};
type VerificationRead = ReturnType<(typeof modes)[keyof typeof modes]["current"]["parse"]>;
type VerificationReceipt = ReturnType<(typeof modes)[keyof typeof modes]["receipt"]["parse"]>;

export function BailianVerification(props:Props) {
 return <>
  <VerificationMode {...props} mode="standard"/>
  {props.shortTaskAvailable && <VerificationMode {...props} mode="shortTask"/>}
  <VerificationMode {...props} mode="productPlanning"/>
  <VerificationMode {...props} mode="sellerPlan"/>
  <VerificationMode {...props} mode="sellerContent"/>
 </>;
}

function VerificationMode({scope,member,connectionId,revision,canStart,mode}:Props & {mode:keyof typeof modes}) {
 const config=modes[mode], productPlanning=mode==="productPlanning", generation=mode==="sellerContent", selling=mode==="sellerPlan"||generation;
 const versionHeaders=generation?{[sellingPointsVerificationVersionHeader]:"2"}:undefined;
 const path = `/platform-channels/${connectionId}/${config.operation}`;
 const [attemptReference,setAttemptReference] = useState("");
 const [confirmedReference,setConfirmedReference] = useState("");
 const referenceKey = ["model-verification",scope.organizationId,scope.userId,path].join(":");
 useEffect(()=>{
  if(!selling)return;
  const mounted = new AbortController();
  queueMicrotask(()=>{
   if(mounted.signal.aborted)return;
   try {
    const prior=sellingPointsVerificationReference.safeParse(sessionStorage.getItem(referenceKey));
    setAttemptReference(prior.success?prior.data:"");
   } catch {}
  });
  return ()=>mounted.abort();
 },[referenceKey,selling]);
 const client=useQueryClient();
 const queryKey=(reference:string)=>selling?["model-services",scope,path,revision,reference]:["model-services",scope,path,revision];
 const readPath=attemptReference?path+"?verificationReference="+encodeURIComponent(attemptReference):path;
 const query = useQuery({queryKey:queryKey(attemptReference),
  queryFn:({signal})=>modelRouteRequest<VerificationRead>(scope,readPath,config.current,{signal,headers:versionHeaders}),
  retry:false,refetchOnWindowFocus:false,gcTime:0});
 const [confirming,setConfirming] = useState(false);
 const [sending,setSending] = useState(false);
 const [message,setMessage] = useState("");
 const [mustRead,setMustRead] = useState(false);
 const active = useRef<AbortController|null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 const result = query.data?.result;
 const evidence = result && "evidence" in result ? result.evidence : undefined;
 const capped = result && "capped" in result ? result.capped : undefined;
 const quote=result&&"quote" in result?result.quote:undefined;
 const followUp=quote&&"verificationVersion" in quote&&quote.verificationVersion===2;
 const previous=result&&"previousAttempt" in result?result.previousAttempt:undefined;
 const reference=result&&"verificationReference" in result?result.verificationReference:"";
 const continuation=result?.continuation;
 const recovering=result?.recoveryAvailable===true;
 const canSubmit=result?.status==="not-started" || !!continuation || recovering;
 const ready=canSubmit && !query.isError && !query.isFetching && canStart && !mustRead && !!member &&
  (!selling || !!reference && (recovering || !!quote && (!!continuation || !attemptReference)));
 const actionLabel=recovering?"恢复原核验回执":continuation?"继续核验":followUp?"另做一次生成核验":config.start;

 async function start() {
  if (!ready || active.current || selling&&confirmedReference!==reference) return;
  const controller = new AbortController();
  active.current = controller;
  setSending(true);
  setConfirming(false);
  setMessage("");
  try {
   if(selling){
    setAttemptReference(confirmedReference);
    try {sessionStorage.setItem(referenceKey,confirmedReference)} catch {}
   }
   const request = {method:"POST",signal:controller.signal,
    headers:{"Content-Type":"application/json","Idempotency-Key":crypto.randomUUID(),...versionHeaders},
    body:JSON.stringify({expectedMemberId:member,credentialRevision:revision,
      ...(selling?{verificationReference:confirmedReference}:{})})} as const;
   const response=await modelRouteRequest<VerificationReceipt>(scope,path,config.receipt,request);
   if(selling){
    client.setQueryData(queryKey(confirmedReference),{organizationId:scope.organizationId,result:response.result});
   }else if (!controller.signal.aborted && (await query.refetch()).isError) setMustRead(true);
  } catch(error) {
   if (controller.signal.aborted) return;
   const code = error instanceof ModelRouteError ? error.code : "OUTCOME_UNKNOWN";
   if (code==="NEEDS_CONFIGURATION") setMessage(productPlanning||selling ?
    "请先通过当前连接的短任务验证，并确认已关联有效的参考价。" :
    "请确认渠道已启用，且关联了有效、满足测试费用上限的参考价。");
   else if (code==="FORBIDDEN") setMessage("当前账号无权验证此渠道。");
   else {
    setMustRead(true);
    setMessage("请重新读取本次验证结果。");
   }
  } finally {
   active.current = null;
   if (!controller.signal.aborted) setSending(false);
  }
 }

 async function reread() {
  const read = await query.refetch();
  if (!read.isError && read.data?.result) {
   setMustRead(false);
   setMessage("");
  }
 }

 function readCurrent() {
  try {sessionStorage.removeItem(referenceKey)} catch {}
  setAttemptReference("");
  setMessage("");
  setMustRead(false);
 }

 function readPrevious(reference:string) {
  setAttemptReference(reference);
  setMessage("");
  setMustRead(false);
 }
 // Older backends do not expose the format checks.
 if (productPlanning&&!result || selling&&!attemptReference&&!result&&query.error instanceof ModelRouteError&&query.error.status===404) return null;
 return <section className={styles.stack} aria-label={config.label}>
  {sending && <p role="status">正在验证调用…</p>}
  {result && result.status!=="not-started" && <p role="status">{result.status==="verified" ? config.verified : continuation ? "可以继续本次核验。" : resultMessages[result.status]}</p>}
  {result?.checkedAt && <p>记录时间 <time dateTime={result.checkedAt}>{checkTime.format(new Date(result.checkedAt))}</time></p>}
  {result?.normal && <p>{productPlanning||selling ? "格式测试" : "普通回复"} · 输入 {result.normal.inputTokens} Token · 输出 {result.normal.outputTokens} Token · 参考费用 ¥{formatCurrencyMicros(result.normal.referenceCostMicros)}</p>}
  {capped && <p>输出上限测试 · 输入 {capped.inputTokens} Token · 输出 {capped.outputTokens} Token · 参考费用 ¥{formatCurrencyMicros(capped.referenceCostMicros)}</p>}
  {evidence && <div className="break-all">
   <p>核验记录 {evidence.revision}</p>
   <p>测试版本 {evidence.probeVersion}</p>
   <p>格式校验值 {evidence.schemaSha256}</p>
  </div>}
  {(productPlanning||selling) && result?.status==="verified" && !evidence && <p>这份结果当前不能用于发布，请核对渠道和参考价。</p>}
  {message && <p role="alert">{message}</p>}
  {query.isError && <p role="alert">{selling&&query.error instanceof ModelRouteError&&query.error.code==="NEEDS_CONFIGURATION"
   ?"请先通过当前连接的短任务验证，并确认已关联有效、符合费用上限的参考价。"
   :"暂时无法读取验证结果。"}</p>}
  {result?.status==="not-started" && <p>{followUp
   ? "前次结果待核实。新的生成核验参考费用最多 ¥"+formatCurrencyMicros(quote.maximumReferenceCostMicros)+"。"
   : config.pending}</p>}
  {(query.isError||mustRead||result?.status==="checking"||(productPlanning||selling)&&result?.status==="unconfirmed")&&
   <Button variant="outline" disabled={query.isFetching||sending} onClick={()=>void reread()}>{config.reread}</Button>}
  {previous&&<Button variant="outline" disabled={query.isFetching||sending} onClick={()=>readPrevious(previous.verificationReference)}>查看前次核验</Button>}
  {selling&&attemptReference&&(!quote||generation&&!followUp)&&<Button variant="outline" disabled={query.isFetching||sending} onClick={readCurrent}>读取当前价目的核验</Button>}
  {canSubmit && canStart && <Button variant="outline" disabled={!ready||sending} onClick={()=>{setConfirmedReference(reference);setConfirming(true)}}>{actionLabel}</Button>}
  {confirming && <AccountDialog title={config.dialog} onClose={()=>setConfirming(false)}>
   {followUp&&!continuation&&!recovering&&<p>前次结果待核实，这次会另发一条测试。</p>}
   {!recovering&&<p>测试型号 qwen4-max。仅发送固定的合成内容，不包含企业商品或对话。核验通过后仍需单独开放。</p>}
   {continuation==="capped"&&<p>普通回复已核对，本次只发送一条输出上限测试。</p>}
   <p>{recovering?"将读取已保存的原核验结果，无需再次发送测试。":<>{selling&&quote ? "将用此渠道向百炼发送一条合成测试，参考费用最多 ¥"+formatCurrencyMicros(quote.maximumReferenceCostMicros)+"。" :
    (continuation==="capped"?"":productPlanning?"将用此渠道向百炼发送一条测试，核对商品规划的回复格式和用量。":"将用此渠道向百炼发送最多两条短测试。")+"参考费用最多 ¥0.05。"}
    费用由平台渠道承担。企业 AI 点数不参与结算。</>}</p>
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setConfirming(false)}>取消</Button>
    <Button disabled={!ready||selling&&confirmedReference!==reference} onClick={()=>void start()}>{recovering?"确认恢复回执":continuation?"确认继续核验":"开始验证"}</Button>
   </div>
  </AccountDialog>}
 </section>;
}
