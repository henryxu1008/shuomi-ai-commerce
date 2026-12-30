"use client";

import {createContext, useContext, useEffect, useLayoutEffect, useMemo, type PropsWithChildren} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {requestReviewDraft, type ReviewDraftInput, type ReviewDraftView} from "@/lib/api/product-review-draft";
import {ProductTitleReviewError} from "@/lib/api/product-title-review-client";
import {queuedEdits, removeEntry, reviewDraftIdentity, type Draft, type Entry} from "./review-draft-storage";

export type SyncState = {
  phase:"loading"|"saving"|"waiting"|"clean"|"conflict"|"stale"|"denied"|"invalid";
  base?:string;
  remote?:ReviewDraftView;
};
type DraftAddress = Pick<Draft,"identity"|"target"|"version">;

function matches(remote:ReviewDraftView, draft:Draft) {
  if (draft.sync?.clear) return !remote.values;
  return remote.scope === draft.scope && !!remote.values &&
    Object.keys(remote.values).length === Object.keys(draft.values).length &&
    Object.entries(draft.values).every(([name,value])=>remote.values?.[name]===value);
}

// A session lives above the page router. Only records for this exact
// membership and grants may resume when a different page is open.
class ReviewSync {
  private readonly active = new Map<string,number>();
  private readonly pending = new Map<string,Promise<SyncState>>();
  private readonly changes = new Map<string,string>();
  private controller = new AbortController();

  constructor(private readonly identity:string) {}

  owns(id:string) {
    const [user,org,member,proposal,roles,permissions]=JSON.parse(id);
    return !!proposal && this.identity===reviewDraftIdentity(user,org,member,"",roles,permissions);
  }

  attach(id:string) {
    this.active.set(id,(this.active.get(id)??0)+1);
    return () => {
      const count=(this.active.get(id)??1)-1;
      if (count) this.active.set(id,count);
      else this.active.delete(id);
    };
  }

  sending(id:string) { return this.changes.get(id); }

  start() {
    const controller = this.controller = new AbortController();
    const resume = async () => {
      for (const entry of queuedEdits()) {
        if (controller.signal.aborted || !navigator.onLine) return;
        const {identity}=entry.draft;
        if (!this.owns(identity) || this.active.has(identity)) continue;
        await this.sync(entry.draft,entry,true);
      }
    };
    const retry = () => { void resume(); };
    const start = window.setTimeout(retry,900);
    const interval = window.setInterval(retry,30000);
    window.addEventListener("online",retry);
    window.addEventListener("focus",retry);
    return () => {
      controller.abort();
      window.clearTimeout(start);
      window.clearInterval(interval);
      window.removeEventListener("online",retry);
      window.removeEventListener("focus",retry);
    };
  }

  sync(address:DraftAddress, entry?:Entry, check=false, valid=()=>true):Promise<SyncState> {
    const id=address.identity;
    const signal=this.controller.signal;
    const task=(this.pending.get(id)??Promise.resolve()).then(async():Promise<SyncState>=>{
      if (signal.aborted || !valid() || !navigator.onLine) return {phase:"waiting"};
      try {
        if (!this.owns(id) || entry?.draft.sent) return {phase:"denied"};
        const [userId,organizationId,memberId,proposalId]=JSON.parse(id);
        const [targetId,,,product_key]=JSON.parse(address.target);
        const [base_version,expected_revision,expected_state]=JSON.parse(address.version);
        if (targetId!==proposalId) return {phase:"invalid"};
        const detail={product_key,base_version,expected_revision,expected_state};
        const send=(input:ReviewDraftInput)=>requestReviewDraft({userId,organizationId,memberId,proposalId,input,
          signal:AbortSignal.any([signal,AbortSignal.timeout(10000)])});
        const read=()=>send({...detail,action:"read"});
        const change=entry?.draft.sync;
        if (!entry || !change) return {phase:"clean",remote:await read()};
        // A sibling tab can finish the same upload and retire the local
        // record first. Only a matching receipt may resolve it without a choice.
        const retired=()=>entry.key && !entry.failed && localStorage.getItem(entry.key)===null;
        const reconcile=async():Promise<SyncState>=>{
          const remote=await read();
          return remote.mutation_id===change.change && matches(remote,entry.draft)?
            {phase:"clean",remote}:{phase:"conflict",remote};
        };
        if (retired()) return await reconcile();
        let base=change.base;
        if (check || change.prior || base===undefined) {
          const remote=await read();
          if (remote.mutation_id===change.change && matches(remote,entry.draft)) return {phase:"clean",remote};
          if (remote.draft_version!==(base??"0") && !(change.prior && remote.mutation_id===change.prior)) {
            return {phase:"conflict",remote};
          }
          base=remote.draft_version;
        }
        if (signal.aborted || !valid()) return {phase:"waiting",base};
        if (retired()) return await reconcile();
        this.changes.set(id,change.change);
        const action={...detail,draft_version:base,mutation_id:change.change};
        try {
          const remote=await send(change.clear?{...action,action:"clear"}:
            {...action,action:"save",values:entry.draft.values,scope:entry.draft.scope});
          if (remote.mutation_id!==change.change || !matches(remote,entry.draft)) return {phase:"waiting",base};
          return {phase:"clean",remote};
        } catch (error) {
          if (!(error instanceof ProductTitleReviewError && error.status===409)) throw error;
          const remote=await read();
          if (remote.mutation_id===change.change && matches(remote,entry.draft)) return {phase:"clean",remote};
          if (remote.draft_version===base) return {phase:"stale"};
          return {phase:"conflict",remote};
        }
      } catch (error) {
        if (error instanceof ProductTitleReviewError) {
          if ([403,404].includes(error.status)) return {phase:"denied"};
          if (error.status===401) return {phase:"stale"};
          if (error.status===409) return {phase:"stale"};
          if ([400,413,422].includes(error.status)) return {phase:"invalid"};
        }
        return {phase:"waiting",base:entry?.draft.sync?.base};
      } finally { this.changes.delete(id); }
    });
    this.pending.set(id,task);
    void task.then(state=>{
      if (this.pending.get(id)===task) this.pending.delete(id);
      if (entry && state.phase==="clean" && !signal.aborted) removeEntry(entry);
    });
    return task;
  }
}

const SyncContext=createContext<ReviewSync|null|undefined>(undefined);

export function ReviewDraftSyncProvider({children}:PropsWithChildren) {
  const c=useWorkbenchContext();
  const account=c.user?.id && c.effectiveOrganization?.id && c.effectiveMemberId && Array.isArray(c.roles) &&
    !c.selectionRequired && !c.error && !c.blockingError && !c.isLoading && !c.isSwitching ?
    reviewDraftIdentity(c.user.id,c.effectiveOrganization.id,c.effectiveMemberId,"",c.roles,c.permissions) : null;
  const service=useMemo(()=>account?new ReviewSync(account):null,[account]);
  useLayoutEffect(()=>service?.start(),[service]);
  return <SyncContext.Provider value={service}>{children}</SyncContext.Provider>;
}

export function useReviewSync(id:string) {
  const service=useContext(SyncContext);
  const owner=service && id && service.owns(id) ? service : service===undefined ? undefined : null;
  useEffect(()=>owner?.attach(id),[id,owner]);
  return owner;
}
