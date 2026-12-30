import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import {Button} from "@/components/ui/button";
import type { ContentValue, ProductTitleProposal } from "@/lib/api/product-title-review";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { canRepeatReviewAction, contentValueLabels, type CopyDraft } from "./content-review-presentation";

import {useReviewSync,type SyncState} from "./review-draft-sync";
import { clearInaccessible, permittedFields, originalEdit, readDrafts, removeEntry, removeImageSubmission, reviewTarget, reviewVersion, saveDraft,
  type Draft, type Entry } from "./review-draft-storage";
export { reviewTarget, reviewDraftIdentity } from "./review-draft-storage";

export const reviewAccessDenied = (error: unknown) => error instanceof ProductTitleReviewError &&
  (error.status === 401 || error.status === 403 || error.status === 409 &&
    ["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"].includes(error.code));
export const reviewDraftRevoked = (error: unknown) => error instanceof ProductTitleReviewError &&
  (error.status === 403 || error.status === 404);

export function reviewReadProblem(error: unknown) {
  if (error instanceof ProductTitleReviewError) {
    if (error.status === 503) return "商品文案审核服务暂不可用。";
    if (error.status === 504) return "商品文案审核请求超时。";
  }
  return "";
}

type Editor = { recovery?:string; cloud?: SyncState; binding: string; active?: Entry; others: Entry[]; failed?: boolean; markFailed?: boolean };

// Chat may temporarily unmount the message list. Keep the in-memory copy
// (including edits made with unavailable storage) inside its authority boundary.
export function useReviewDrafts(revoked = false) {
  const [editors] = useState(() => new Map<string,Editor>());
  useLayoutEffect(() => {
    if (!revoked) return;
    editors.forEach((_, id) => clearInaccessible(id));
    editors.clear();
  }, [editors, revoked]);
  return editors;
}
export const ReviewDraftContext = createContext<ReturnType<typeof useReviewDrafts> | undefined>(undefined);

export function sameReviewVersion(before: ProductTitleProposal, current: ProductTitleProposal) {
  return reviewVersion(current) === reviewVersion(before) && reviewTarget(current) === reviewTarget(before);
}

function openEditor(id: string, data: ProductTitleProposal, binding: string, before?: Editor): Editor {
  const version = reviewVersion(data);
  const target = reviewTarget(data);
  let entries: Entry[] = [];
  let failed = false;
  try { entries = readDrafts(id, data); } catch { failed = true; }
  // Preserve unsaved in-memory changes across transient outages. Never let
  // a different window's latest write silently replace the active editor.
  const current = before?.active;
  if (current && current.draft.target === target &&
      (failed || current.failed || entries.some(e => e.key === current.key))) {
    entries = [current,...entries.filter(e => e.key !== current.key)];
  }
  const same = entries.filter(e => e.draft.version === version);
  const active = same.find(e => e.draft.sent) ?? same[0];
  return {binding, active, others:entries.filter(e => e !== active), failed};
}

export function useReviewDraft(id: string, data: ProductTitleProposal | undefined, userId: string,
  permissions: readonly string[], clear = false) {
  const local = useReviewDrafts();
  const editors = useContext(ReviewDraftContext) ?? local;
  const [editor,setEditor] = useState<Editor>();
  const service=useReviewSync(id);
  const target = data && reviewTarget(data);
  const version = data && reviewVersion(data);
  const editable = data && canRepeatReviewAction(data, "edit", permissions, userId);
  const binding = editable && !clear && service!==null ? JSON.stringify([id,target,version]) : undefined;
  if (editor && editor.binding !== binding) setEditor(undefined);
  const publish = useCallback((next: Editor) => {
    editors.set(id,next);
    setEditor(next);
  },[editors,id]);
  // A receipt can arrive after a refetch has already opened a newer edit.
  // Pin the submitted record, independently of the currently visible revision.
  const submitted = useRef<Entry | undefined>(undefined);
  const retire = useCallback((record?: Entry) => {
    if (!record || record.draft.identity !== id) return;
    const removed = removeEntry(record);
    const held = editors.get(id);
    if (!held) return;
    const same = (e?: Entry) => e === record || !!e?.key && e.key === record.key;
    if (same(held.active)) publish({...held,active:undefined,failed:!removed,markFailed:false});
    else if (held.others.some(same)) publish({...held,others:held.others.filter(e=>!same(e))});
  },[id, editors, publish]);
  const discard = useCallback(() => {
    retire(submitted.current);
    submitted.current = undefined;
  },[retire]);

  function editCommitted(key: string) {
    const held = editors.get(id);
    const record = [submitted.current,held?.active,...(held?.others ?? [])].find(entry => {
      const sent = entry?.draft.sent;
      return sent && "key" in sent && sent.key === key;
    });
    if (record && record === submitted.current) discard();
    else retire(record);
  }
  function imageCommitted(key: string) {
    const sent = submitted.current?.draft.sent;
    if (sent && "image" in sent && sent.image === key) discard();
    else removeImageSubmission(id,key);
  }

  useLayoutEffect(() => {
    if (submitted.current && submitted.current.draft.identity !== id) submitted.current = undefined;
    if (clear) {
      clearInaccessible(id);
      submitted.current = undefined;
      editors.delete(id);
    }
    if (!binding || !data || editor?.binding === binding) return;
    let current = true;
    queueMicrotask(() => {
      if (!current) return;
      const next = openEditor(id,data,binding,editors.get(id));
      if (service && !next.active?.draft.sent) {
        if (next.active && !next.active.draft.sync) {
          // A pre-sync local edit has no remote baseline. Never assume a
          // nonempty server draft is an ancestor of this browser's copy.
          next.active=saveDraft({...next.active.draft,sync:{change:crypto.randomUUID()}},next.active);
        }
        next.cloud={phase:"loading"};
      }
      if (next.active?.draft.sent && !submitted.current) submitted.current = next.active;
      publish(next);
    });
    return () => { current = false; };
  },[binding,clear,data,editor?.binding,editors,id,publish,service]);

  const visible = binding && editor?.binding===binding ? editor : undefined;
  const cloud=visible?.cloud;
  const entry = visible?.active;
  const current = entry?.draft;
  const phase=cloud?.phase;
  const ready = (!binding || !!visible) && phase!=="loading";
  const blocked = !!current?.sent || phase==="conflict" || phase==="stale" || phase==="denied" || service===null;

  const install=useCallback((next:Editor, result:SyncState) => {
    const remote=result.remote;
    if (!remote || !target || !version || !data) return;
    const draft:Draft={identity:id,target,version,updated:Date.now(),values:remote.values??{},scope:remote.scope};
    if (remote.values && !permittedFields(data,draft)) {
      publish({...next,cloud:{phase:"denied"}});
      return;
    }
    if (next.active) removeEntry(next.active);
    publish({...next,failed:false,markFailed:false,cloud:{phase:"clean",base:remote.draft_version},
      recovery:remote.values && (!next.active || next.cloud?.phase==="conflict") ? remote.draft_version : next.recovery,
      active:remote.values?{draft,restored:true}:undefined});
  },[data,id,publish,target,version]);

  useEffect(()=>{
    if (!service || !visible || !target || !version || !phase || visible.active?.draft.sent ||
        !["loading","saving","waiting"].includes(phase)) return;
    let live=true, started=false;
    const valid=()=>live && editors.get(id)===visible;
    const run=async()=>{
      if (started || !valid()) return;
      started=true;
      const result=await service.sync({identity:id,target,version},visible.active,phase!=="saving",valid);
      if (!valid()) return;
      if (result.phase==="clean") {
        install(visible,result);
        return;
      }
      if (result.phase==="denied") {
        clearInaccessible(id);
        publish({binding:visible.binding,others:[],cloud:result});
        return;
      }
      publish({...visible,cloud:result});
    };
    const timer=window.setTimeout(run,phase==="waiting"?8000:phase==="saving"?350:0);
    window.addEventListener("online",run);
    return ()=>{live=false; window.clearTimeout(timer);window.removeEventListener("online",run)};
  },[service,id,visible,target,version,phase,editors,publish,install]);

  function write(values:Record<string,string>, scope?:string, base=cloud?.base, clearDraft=false) {
    if (!visible || !target || !version) return;
    // Chat and listing can edit the same proposal at once. A write in
    // another editor is not a predecessor of this editor's change.
    const sending=service?.sending(id);
    const prior=sending && sending===current?.sync?.change?sending:current?.sync?.prior;
    const sync=service?{change:crypto.randomUUID(),base:base??current?.sync?.base,
      prior,...clearDraft?{clear:true as const}:{}}:undefined;
    const active=saveDraft({identity:id,target,version,values,scope,updated:Date.now(),sync},entry);
    publish({...visible,active,failed:active.failed,markFailed:false,cloud:sync?{phase:"saving",base:sync.base}:undefined});
  }
  function markSent(sent: NonNullable<Draft["sent"]>) {
    if (!visible || !entry) return true;
    const sync=entry.draft.sync??(service?{change:crypto.randomUUID(),base:cloud?.base}:undefined);
    const active = saveDraft({...entry.draft, sync, sent, updated:Date.now()},entry);
    if (active.failed && (entry.key || service)) {
      publish({...visible,markFailed:true});
      return false;
    }
    submitted.current = active;
    publish({...visible,active,failed:active.failed,markFailed:false});
    return true;
  }
  function unsent() {
    const held = editors.get(id);
    const record = submitted.current;
    submitted.current = undefined;
    if (!record || held?.active !== record) return;
    const active = saveDraft({...record.draft, sent:undefined, updated:Date.now()},record);
    publish({...held,active,failed:active.failed,cloud:service?{phase:"loading"}:undefined});
  }
  const copyDraft: CopyDraft | undefined = visible && target && version && !blocked ? {
    recovery:visible.recovery, values: current?.sync?.clear?undefined:current?.values, scope: current?.scope,
    update: (values, scope) => {
      if (!values || !Object.keys(values).length) {
        if (!entry) return;
        if (!service) return retire(entry);
        return write({},undefined,undefined,true);
      }
      write(values,scope);
    },
  } : undefined;
  const request = current && data ? originalEdit(data,current) : undefined;
  const listing = typeof current?.sent === "object" && "listing" in current.sent;
  const previous = visible ? <>
    {phase==="conflict" && cloud?.remote && <div role="alert" className="space-y-2">
      <p>另一台设备{cloud.remote.values?"已修改草稿":"已清除草稿"}。请选择要保留的内容。</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <div><strong>本机修改</strong><DraftText values={current?.values}/></div>
        <div><strong>服务器草稿</strong><DraftText values={cloud.remote.values}/></div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" onClick={()=>install(visible,cloud)}>使用服务器草稿</Button>
        {current && <Button onClick={()=>write(current.values,current.scope,cloud.remote?.draft_version,current.sync?.clear)}>
          {current.sync?.clear?"确认清除服务器草稿":"保留本机修改"}</Button>}
      </div>
    </div>}
    {phase==="stale" && <p role="alert">提案或当前身份已变化，已暂停同步。请重新读取提案。</p>}
    {phase==="denied" && <p role="alert">当前无法访问这份草稿，请重新核对账号、企业和审核权限。</p>}
    {visible.markFailed ? <p role="alert">未能记录本次操作，修改尚未提交。请检查浏览器存储空间后重试。</p> :
      !blocked && (visible.failed || entry?.failed) ? <p role="alert">浏览器存储不可用或空间不足，最新修改仅保留在当前页面。</p> :
      current?.sent ? <p role="status">修改结果待核实，请先在{listing?"刊登":current?.sent && "image" in current.sent?"图片译文":"任务中心"}核实原操作。</p> :
      phase==="invalid" ? <p role="alert">草稿内容过长或范围不符，尚未同步。请调整后再试。</p> :
      phase==="waiting" ? <p role="status">连接暂不可用，草稿等待同步。</p> :
      phase==="saving" ? <p role="status">正在保存草稿…</p> :
      phase==="clean" && entry ? <p className="text-sm text-muted-foreground">草稿已同步</p> :
      !phase && entry && <p className="text-sm text-muted-foreground">{entry.restored?"已恢复上次未提交的修改":"草稿已自动保存到此浏览器"}</p>}
    {!blocked && visible.others.filter(e=>!e.draft.sent && !e.draft.sync?.clear).map(({draft,key})=><details key={key ?? draft.updated} className="my-2">
      <summary>{draft.version===version?"查看其他窗口保留的修改":"提案修订已变化，查看旧版未提交的修改"}</summary>
      <p>请核对当前内容。旧修改不会自动填入或提交。</p>
      {Object.entries(draft.values).map(([field,value]) => <p key={field} className="whitespace-pre-wrap break-words">
        {contentValueLabels[field as ContentValue["field"]] ?? "卖点"}：{value}
      </p>)}
    </details>)}
  </> : null;
  return { copyDraft, previous, discard, ready, blocked, markSent, unsent, imageCommitted, editCommitted,
    original: listing ? undefined : request, listing: listing ? request : undefined };
}


function DraftText({values}:{values?:Record<string,string>}) {
  if (!values || !Object.keys(values).length) return <p>无草稿</p>;
  return <>{Object.entries(values).map(([field,value])=><p className="whitespace-pre-wrap break-words" key={field}>
    {contentValueLabels[field as ContentValue["field"]]??"卖点"}：{value||"（留空）"}
  </p>)}</>;
}
