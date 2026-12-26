"use client";

import { useEffect, useRef, useState } from "react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  KnowledgeError, knowledgeId, knowledgeRequest, matchesUpload, uploadReceiptSchema,
  type KnowledgeScope, type KnowledgeSource, type UploadReceipt,
} from "@/lib/api/knowledge";
import { useResourcePending } from "../resources/resource-pending";
import { pendingPayloadDigest } from "../resources/pending-payload";

// Only the dispatch gap needs a browser clue. Admitted uploads are recoverable
// from the Knowledge owner even on another device. Never persist file bytes,
// filenames, source names or a bearer credential.
const pendingSchema = z.strictObject({
  key: knowledgeId,
  target: z.strictObject({sourceId: knowledgeId, version: z.number().int().positive().safe()}).optional(),
  digest: z.string().regex(/^[0-9a-f]{64}$/),
});
type PendingUpload = z.infer<typeof pendingSchema>;
export type Upload = {
  key: string;
  target?: PendingUpload["target"];
  // An already admitted revision is recovered by its owner's receipt, not a browser marker.
  admittedRevision?: string;
  file: File;
  name: string;
};

async function digest(scope:KnowledgeScope,baseId:string,upload:Upload) {
  const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256", await upload.file.arrayBuffer()));
  return pendingPayloadDigest(JSON.stringify([scope.userId,scope.organizationId,baseId,upload.key,upload.target?.sourceId,upload.target?.version,
    upload.name,upload.file.name,Array.from(bytes)]));
}

// A same-page retry reuses its frozen multipart body. A new selection (even
// of the same filename) is a different object and must be checked from bytes.
const checkedUploads=new WeakMap<Upload,string>();

export function usePendingUpload(scope: KnowledgeScope, baseId?: string) {
  const pending = useResourcePending(
    {expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
    ["knowledge-upload",baseId??""], pendingSchema, {storage:"local"},
  );
  // An old click must not queue until a successful upload has cleared its marker.
  // Hold the same slot across the first file read, dispatch and receipt handling.
  async function withUpload(upload:Upload,retry:boolean,current:()=>boolean,send:()=>Promise<void>) {
    try {
      if(!baseId||!navigator.locks)throw new KnowledgeError("UPLOAD_NOT_RECORDED",400);
      await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{
        if(!lock)throw new KnowledgeError("UPLOAD_BUSY",409);
        const original=retry&&!upload.admittedRevision;
        const check=()=>{
          const saved=pending.read();
          if(original ? saved?.key!==upload.key || saved.digest!==pending.command?.digest : !!saved)
            throw new KnowledgeError("UPLOAD_CHANGED",409);
          if(!current())throw new KnowledgeError("UPLOAD_NOT_RECORDED",400);
        };
        check();
        if(!upload.admittedRevision){
          const marker={key:upload.key,target:upload.target,digest:checkedUploads.get(upload)??await digest(scope,baseId,upload)};
          check();
          if(original&&marker.digest!==pending.command?.digest)throw new KnowledgeError("UPLOAD_MISMATCH",400);
          if(!retry)pending.persist(marker);
          checkedUploads.set(upload,marker.digest);
        }
        await send();
      });
    } catch(error) {
      if(error instanceof KnowledgeError)throw error;
      throw new KnowledgeError("UPLOAD_NOT_RECORDED",400);
    }
  }
  function forget(key: string) {
    try {
      const current=pending.read();
      if(current?.key===key)pending.clear(current);
    } catch {
      // A tab with unreadable recovery data must not replace it or infer failure.
    }
  }
  async function verified(key:string){
    await navigator.locks.request(pending.storageKey,()=>forget(key));
  }
  return {pending, withUpload, forget, verified};
}

type Props = {
  scope: KnowledgeScope;
  baseId: string;
  busy: boolean;
  retry: (upload:Upload)=>void;
  onReadError: (error:unknown)=>void;
  onVerified: (receipt:UploadReceipt)=>void;
} & ({source:KnowledgeSource;pending?:never}|{pending:PendingUpload;source?:never});

export function UploadRecovery({scope,baseId,source,pending,busy,retry,onReadError,onVerified}: Props) {
  const [receipt,setReceipt]=useState<UploadReceipt>();
  const [missing,setMissing]=useState(false);
  const [error,setError]=useState("");
  const [checking,setChecking]=useState(false);
  const [file,setFile]=useState<File>();
  const [name,setName]=useState("");
  const controller=useRef<AbortController|null>(null);
  useEffect(()=>()=>controller.current?.abort(),[]);
  const latest=source?.latestRevision;
  const formVisible=receipt?.canRestore||missing;
  const locked=busy||checking;
  const lookup=pending?(pending.target?"revision_create":"source_create"):"revision";
  const id=pending?.key??latest?.id;
  async function check(){
    if(!id||locked)return;
    setChecking(true);
    setError("");
    const abort=controller.current=new AbortController();
    try {
      const data=await knowledgeRequest(scope,"knowledge-bases/"+baseId+"/uploads/"+lookup+"/"+id,uploadReceiptSchema,{signal:abort.signal});
      if(abort.signal.aborted)return;
      if(!matchesUpload(data,baseId,lookup,id)||source&&data.sourceId!==source.id||
        pending?.target&&(data.sourceId!==pending.target.sourceId||data.expectedVersion!==pending.target.version)){
        throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");
      }
      if(pending||!data.canRestore)onVerified(data);
      else setReceipt(data);
    } catch(e) {
      if(abort.signal.aborted)return;
      onReadError(e);
      if(pending&&e instanceof KnowledgeError&&e.status===404&&e.code==="KNOWLEDGE_NOT_FOUND"){
        setMissing(true);
      } else setError("暂时不能核对原上传，请确认当前身份和资料状态后重试。");
    } finally {
      if(!abort.signal.aborted)setChecking(false);
    }
  }
  const badFile=!!file&&(file.size>10*1024*1024||!!latest&&(file.name!==latest.filename||file.size!==latest.sizeBytes));
  function submit(){
    if(locked||!file||badFile||!file.size)return;
    if(receipt?.canRestore&&receipt.name){
      retry({key:receipt.key,name:receipt.name,admittedRevision:receipt.revisionId,file,target:receipt.expectedVersion?
        {sourceId:receipt.sourceId,version:receipt.expectedVersion}:undefined});
      return;
    }
    if(!pending||!missing||!name.trim())return;
    retry({key:pending.key,target:pending.target,name:name.trim(),file});
  }
  const label=pending?"核对原上传":"恢复原上传";
  return <section className="knowledge-upload" aria-label={label}>
    {pending&&<p role="status">有一次上传的结果尚未确认，请先核对原上传。</p>}
    {!formVisible&&<Button variant="outline" disabled={locked} onClick={()=>void check()}>{label}</Button>}
    {formVisible&&<>
      <p>{missing?"尚未查到回执。请选择原文件并填写原资料名称，仅继续这一次上传。":
        "请选择最初上传的同一文件，继续保存这个版本，不会新建版本。"}</p>
      <label>重新选择原文件<input type="file" disabled={locked} accept=".txt,.md,.markdown,.pdf,.docx"
        onChange={e=>{const selected=e.target.files?.[0];setFile(selected);setError("");setName([...selected?.name??""].slice(0,120).join(""));}}/></label>
      {missing&&<label>原资料名称<Input disabled={locked} value={name} onChange={e=>setName(e.target.value)}/></label>}
      {badFile&&<p role="alert">文件名或大小不一致，请选择原文件。</p>}
      <div className="knowledge-actions">
        <Button disabled={locked||!file||!file.size||badFile||missing&&!name.trim()} onClick={()=>void submit()}>提交原上传</Button>
        <Button variant="outline" disabled={locked} onClick={()=>{setReceipt(undefined);setMissing(false);setFile(undefined);setError("");}}>取消恢复</Button>
      </div>
    </>}
    {error&&<p role="alert">{error}</p>}
  </section>;
}
