"use client";
import { useState } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { ConsoleState } from "../console/console-page";
import { fetchProductTitleProposals } from "@/lib/api/product-title-review-client";
import { requestAIWorkbench } from "@/lib/api/ai-workbench";
import { ReportError, reportRequest } from "@/lib/api/report-center";
import { reportSourceSchema, reviewLocator, type ReportScope, type ReportEntry, type ReportSource } from "@/lib/contracts/report-center";
import styles from "./report-page.module.css";
import {offlineRequest} from "@/lib/api/offline-shein-records";
import {offlineList} from "@/lib/contracts/offline-shein-records";
const reviewStates:Record<string,string>={pending:"待审核",accepted:"已接受",rejected:"已拒绝",applied:"已应用"};
type SourceMode = "review" | "task" | "detail" | "target" | "offline";
export function ReportSourcePicker({ scope, authorizationKey, disabled, tasksAvailable, titleReviewAvailable, targetAvailable, offlineAvailable, initialSource, save }: { scope: ReportScope; authorizationKey: string; disabled: boolean; tasksAvailable: boolean; titleReviewAvailable: boolean; targetAvailable: boolean; offlineAvailable:boolean; initialSource?:ReportEntry; save: (source: ReportSource) => void }) {
  const initialTargetRecord=initialSource?.kind==="SHEIN_TARGET_RECORD"?initialSource.id:undefined;
  const initialOfflineRecord=initialSource?.kind==="SHEIN_RECORD"?initialSource.id:undefined;
  const title=initialSource?.kind==="TITLE_REVIEW"&&titleReviewAvailable?initialSource:undefined;
  const [mode, setMode] = useState<SourceMode>(title?"detail":offlineAvailable&&(initialOfflineRecord||!titleReviewAvailable&&!targetAvailable)?"offline":targetAvailable && (initialTargetRecord || !titleReviewAvailable) ? "target" : "review"), [cursor, setCursor] = useState("");
  const [locator, setLocator] = useState(""), [detailID, setDetailID] = useState(title?.id??""), [locatorError, setLocatorError] = useState("");
  const linked=mode==="detail" && title?.id===detailID ? title : undefined;
  const query = useQuery({ queryKey: ["report-sources", scope.userId, scope.organizationId, authorizationKey, mode, mode === "target" ? "SHEIN_TARGET_RECORD" : mode==="offline"?"SHEIN_RECORD":"TITLE_REVIEW", cursor, mode === "target" ? initialTargetRecord : mode==="offline"?initialOfflineRecord:detailID,linked?.version], enabled:mode==="offline"?offlineAvailable: mode === "target" ? targetAvailable && !!initialTargetRecord : titleReviewAvailable && (mode !== "detail" || !!detailID), queryFn: async ({ signal }) => {
    if (mode === "target") return { sources: [await reportRequest(scope, `/sources/SHEIN_TARGET_RECORD/${initialTargetRecord}`, reportSourceSchema, signal)], next: "" };
    if(mode==="offline"&&initialOfflineRecord)return{sources:[await reportRequest(scope,`/sources/SHEIN_RECORD/${initialOfflineRecord}`,reportSourceSchema,signal)],next:""};
    if (mode === "detail") return { sources: [await reportRequest(scope, `/sources/TITLE_REVIEW/${detailID}`, reportSourceSchema, signal)], next: "" };
    let refs: { kind: "TITLE_REVIEW" | "SHEIN_RECORD"; id: string }[], next = "";
    if(mode==="offline"){const page=await offlineRequest(scope,`?limit=20${cursor?`&cursor=${cursor}`:""}`,offlineList,signal);refs=page.items.map(i=>({kind:"SHEIN_RECORD",id:i.record_id}));next=page.next_cursor??"";}
    else if (mode === "review") { const page = await fetchProductTitleProposals({ ...scope, limit: 20, ...(cursor ? { cursor } : {}), signal }); refs = page.items.filter(i=>!i.workbench_scoped).map(i => ({ kind: "TITLE_REVIEW", id: i.proposal_id })); next = page.next_cursor ?? ""; }
    else { const page = await requestAIWorkbench({ scope, signal, method: "GET", route: "task-list", path: `tasks?limit=20${cursor ? `&after=${cursor}` : ""}` }); refs = [...new Set(page.tasks.flatMap(i => !i.businessScope && i.reviewId ? [i.reviewId] : []))].map(id => ({ kind: "TITLE_REVIEW", id })); next = page.next; }
    const sources: ReportSource[] = [];
    // Original admin lists can contain others' records. Only the private source
    // adapter's successful metadata response is admitted into this selector.
    for (let start = 0; start < refs.length; start += 4) { const batch = await Promise.allSettled(refs.slice(start, start + 4).map(ref => reportRequest(scope, `/sources/${ref.kind}/${ref.id}`, reportSourceSchema, signal))); for (const result of batch) { if (result.status === "fulfilled") sources.push(result.value); else if (!(result.reason instanceof ReportError && result.reason.code === "NOT_FOUND")) throw result.reason; } }
    signal.throwIfAborted(); return { sources, next };
  }, retry: false, gcTime: 0, staleTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false });
  return <div className={styles.picker}>
    <p>选择来源并手动保存当前展示版本。若来源在保存前变化，会拒绝本次保存。</p>
    <div className={styles.filters} role="group" aria-label="保存报告用途">
      <Button variant={mode!=="target"&&mode!=="offline"?"secondary":"outline"} aria-pressed={mode!=="target"&&mode!=="offline"} disabled={disabled||!titleReviewAvailable} onClick={()=>{setMode("review");setCursor("");}}>标题审核</Button>
      <Button variant={mode==="target"||mode==="offline"?"secondary":"outline"} aria-pressed={mode==="target"||mode==="offline"} disabled={disabled||!targetAvailable&&!offlineAvailable} onClick={()=>{setMode(targetAvailable?"target":"offline");setCursor("");}}>商品资料</Button>
    </div>
    {mode==="target"||mode==="offline"?<><div className={styles.filters} role="group" aria-label="保存报告平台"><span>平台</span><Button variant="secondary" aria-pressed="true">SHEIN</Button></div><div className={styles.filters} role="group" aria-label="商品资料来源">{targetAvailable?<Button variant={mode==="target"?"secondary":"outline"} aria-pressed={mode==="target"} disabled={disabled} onClick={()=>{setMode("target");setCursor("");}}>已保存商品资料</Button>:null}{offlineAvailable?<Button variant={mode==="offline"?"secondary":"outline"} aria-pressed={mode==="offline"} disabled={disabled} onClick={()=>{setMode("offline");setCursor("");}}>资料与检查结果</Button>:null}</div><p>报告保留保存时的内容，不会重新检查商品。</p></>:<div className={styles.filters}>{titleReviewAvailable ? ([["review", "待处理标题审核"], ["detail", "已有审核详情"], ["task", "业务任务中的标题结果"]] as const).filter(([value]) => value !== "task" || tasksAvailable).map(([value, label]) => <Button key={value} aria-pressed={mode === value} variant={mode === value ? "secondary" : "outline"} disabled={disabled} onClick={() => { setMode(value); setCursor(""); }}>{label}</Button>) : null}</div>}
    {linked ? <Button variant="ghost" disabled={disabled} onClick={()=>setDetailID("")}>选择其他审核详情</Button> : mode === "detail" ? <form className={styles.filters} onSubmit={e => {
      e.preventDefault(); const id = reviewLocator(locator, window.location.origin);
      if (!id) { setDetailID(""); setLocatorError("请输入当前应用的标题审核详情链接或有效 ID。"); return; }
      setLocatorError(""); if (id === detailID) void query.refetch(); else setDetailID(id);
    }}>
      <label htmlFor="report-review-locator">标题审核详情链接或 ID</label>
      <input id="report-review-locator" value={locator} maxLength={2048} disabled={disabled} onChange={e => { setLocator(e.target.value); setDetailID(""); setLocatorError(""); }} />
      <Button type="submit" variant="outline" disabled={disabled || query.isFetching}>读取当前详情</Button>
      {locatorError ? <p role="alert">{locatorError}</p> : null}
    </form> : null}
    {mode === "target" && !initialTargetRecord ? <p>从<Link href="/workbench/listing/ready" prefetch={false}>商品刊登</Link>选择已保存的 SHEIN 资料，再选择“添加已有结果”。</p> : mode === "detail" && !detailID ? <p>从已有标题审核详情复制链接，可保存已应用或已拒绝的本人结果。</p> : query.isPending || query.isFetching ? <ConsoleState kind="loading" title="正在核实本人可保存的来源" /> : query.isError ? <ConsoleState kind="error" title="来源读取失败">未找到本人来源，或原来源权限、服务暂不可用。<Button variant="outline" onClick={() => void query.refetch()}>重试</Button></ConsoleState>
      : linked && query.data.sources.some(({ref})=>ref.kind!==linked.kind || ref.id!==linked.id || ref.version!==linked.version)
        ? <ConsoleState kind="unavailable" title="原审核记录已变化或不匹配">请回到任务中心查看最新提案，再选择要保存的版本。</ConsoleState> : <>
      {linked && <p>将保存标题审核修订 {linked.version.split(":")[0]}（{reviewStates[linked.version.split(":")[1]]}）。</p>}
      <ul className={styles.sources}>{query.data.sources.map(source => <li key={`${source.ref.kind}:${source.ref.id}:${source.ref.version}`}><div><strong>{source.title}</strong><details><summary>来源信息</summary><small>版本 {source.ref.version}{source.storeId ? ` · 店铺 ${source.storeId}` : ""}</small></details></div><Button disabled={disabled} onClick={() => save(source)}>保存此版本</Button></li>)}</ul>
      {query.data.sources.length === 0 ? <p>本页暂无本人可保存的结果。</p> : null}
      {query.data.next && query.data.next !== cursor ? <Button variant="outline" disabled={disabled} onClick={() => setCursor(query.data.next)}>查看下一页来源</Button> : null}
      {cursor ? <Button variant="ghost" disabled={disabled} onClick={() => setCursor("")}>返回首批来源</Button> : null}
    </>}
  </div>;
}
