"use client";

import {useCallback,useEffect,useRef,useState} from "react";
import {WalmartCopyReviewPanel} from "./walmart-copy-review-panel";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {Textarea} from "@/components/ui/textarea";
import {listWorkbenchStores,type WorkbenchStore} from "@/lib/api/workbench-stores";
import {previewWalmartCopy,readWalmartDraft,saveWalmartDraft,SupplyAPIError,type SupplyScope} from "@/lib/api/supply-chain";
import {walmartCopySaveInput,type WalmartCopyDraft,type WalmartCopySave,type WalmartTextPreview} from "@/lib/contracts/supply-chain";

type Props={scope:SupplyScope;itemId:string;preview?:WalmartTextPreview;canManage:boolean;close:()=>void};
type Attempt={key:string;input:WalmartCopySave};
type Text=WalmartCopySave["content"];
type Active={view:WalmartCopyDraft;original?:WalmartTextPreview;differentSource:boolean};

const empty:Text={title:"",description:""};
const same=(a:Text,b:Text)=>a.title===b.title&&a.description===b.description;
const denied=(err:unknown)=>err instanceof SupplyAPIError&&(err.status===401||err.status===403||err.code==="IDENTITY_CONTEXT_CHANGED");
const draftText=(p?:WalmartTextPreview):Text=>p?{title:p.content.productName,description:p.content.shortDescription}:empty;

export function OriginalShopifyText({source}:{source:WalmartTextPreview["source"]}){
  return <div className="min-w-0 space-y-3 break-words text-sm leading-6">
    <p className="whitespace-pre-wrap">{source.description}</p>
    {source.sellingPoints?.length?<div>
      <h4 className="font-medium">同版商品的已审卖点</h4>
      <ul className="list-disc ps-5">{source.sellingPoints.map((point,i)=><li key={i}>{point}</li>)}</ul>
    </div>:null}
  </div>;
}

export function WalmartDraftEditor({scope,itemId,preview,canManage,close}:Props){
  const heading=useRef<HTMLHeadingElement>(null);
  const request=useRef<AbortController>(null);
  const [stores,setStores]=useState<WorkbenchStore[]>();
  const [pageno,setPageno]=useState(1);
  const [pages,setPages]=useState(1);
  const [storeIssue,setStoreIssue]=useState("");
  const [store,setStore]=useState("");
  const [active,setActive]=useState<Active>();
  const [text,setText]=useState<Text>(empty);
  const [busy,setBusy]=useState(false);
  const [notice,setNotice]=useState("");
  const [blocked,setBlocked]=useState(false);
  const [pending,setPending]=useState<Attempt>();
  const [retryAllowed,setRetryAllowed]=useState(false);
  const [reviewOpen,setReviewOpen]=useState(false);

  useEffect(()=>{
    heading.current?.focus();
    return ()=>request.current?.abort();
  },[]);
  useEffect(()=>{
    const ctl=new AbortController();
    void listWorkbenchStores({page:pageno,pageSize:100,platform:"walmart",status:"active"},scope.organizationId,ctl.signal).then(result=>{
      if(ctl.signal.aborted)return;
      setStores(result.items.filter(s=>s.platform==="walmart"&&s.region==="US"));
      setPages(Math.max(1,Math.ceil(result.pagination.total/100)));
      setStoreIssue("");
    }).catch(()=>{
      if(!ctl.signal.aborted){setStores([]);setStoreIssue("暂时无法读取可用店铺，请返回后重试。");}
    });
    return ()=>ctl.abort();
  },[pageno,scope.organizationId]);

  function run(fn:(signal:AbortSignal)=>Promise<void>){
    if(request.current)return;
    const ctl=new AbortController();
    request.current=ctl;
    setBusy(true);
    void fn(ctl.signal).finally(()=>{
      if(ctl.signal.aborted || request.current!==ctl)return;
      request.current=null;
      setBusy(false);
    });
  }

  function open(nextStore:string){
    setStore(nextStore);
    setNotice("");
    setBlocked(false);
    setActive(undefined);
    setText(empty);
    if(!nextStore)return;
    run(async signal=>{
      try{
        const view=await readWalmartDraft(scope,itemId,nextStore,signal);
        const differentSource=!!preview && !!view.draft && view.draft.receiptId!==preview.source.receiptId;
        let original=preview;
        if(view.draft && !view.draft.outdated && canManage && !preview){
          // Re-opening the saved target never substitutes today's head. Ask
          // for just the original receipt if that copy is still editable.
          original=await previewWalmartCopy(scope,itemId,view.draft.receiptId,signal).catch(error=>{
            if(denied(error))throw error;
            return undefined;
          });
        }
        if(signal.aborted)return;
        setActive({view,original,differentSource});
        setText(view.draft?.content??draftText(original));
      }catch(err){
        if(signal.aborted)return;
        setNotice(denied(err)?"你现在没有这个店铺的草稿访问权限。":"暂时无法打开这个店铺的草稿。请选择店铺后重试。");
      }
    });
  }

  function setSaved(view:WalmartCopyDraft){
    setActive(v=>v?{...v,view}:v);
    setText(view.draft?.content??empty);
    setPending(undefined);
    setRetryAllowed(false);
    setNotice("");
  }

  const hide=useCallback(()=>{
    setReviewOpen(false);
    // A permission failure does not leave previously authorized text on
    // screen or let this component keep a retry for a revoked store.
    setActive(undefined);
    setText(empty);
    setPending(undefined);
    setRetryAllowed(false);
    setNotice("当前身份或店铺权限已变更，无法核对保存结果。");
  },[]);

  function send(attempt:Attempt) {
    run(async signal=>{
      setNotice("");
      try{
        const view=await saveWalmartDraft(scope,itemId,store,attempt.key,attempt.input,signal);
        if(!signal.aborted)setSaved(view);
      }catch(err){
        if(signal.aborted)return;
        if(denied(err) || err instanceof SupplyAPIError&&err.status===404){hide();return;}
        if(err instanceof SupplyAPIError&&err.code==="REVISION_CONFLICT"){
          setPending(undefined);
          setBlocked(true);
          setNotice("原稿或此店草稿已变更。你填写的文字还在；复制后返回打开已保存的版本。");
        }else if(err instanceof SupplyAPIError&&[400,413].includes(err.status)){
          setPending(undefined);
          setNotice("文案未保存。请检查标题和描述的长度。");
        }else{
          setPending(attempt);
          setRetryAllowed(false);
          setNotice("保存结果暂未确认，请先查询。");
        }
      }
    });
  }

  function recover(attempt:Attempt) {
    run(async signal=>{
      try{
        const v=await readWalmartDraft(scope,itemId,store,signal,attempt.key);
        if(signal.aborted)return;
        if(v.targetProof!==attempt.input.targetProof || v.draft?.receiptId!==attempt.input.receiptId ||
          v.draft.revision!==attempt.input.expectedRevision+1 || !same(v.draft.content,attempt.input.content)){
          setNotice("暂时无法确认这次保存。请稍后查询原结果。");
          return;
        }
        setSaved(v);
      }catch(err){
        if(signal.aborted)return;
        if(denied(err)){hide();return;}
        const missing=err instanceof SupplyAPIError&&err.status===404;
        setRetryAllowed(missing);
        setNotice(missing?"还没查到这次保存，可以按原内容重试。":"暂时无法查询这次保存，请稍后重试。");
      }
    });
  }

  const stored=active?.view.draft;
  const original=active?.original??(store?undefined:preview);
  const editable=!!active && !!active.original?.originProof && canManage && !active.differentSource && !stored?.outdated;
  const changed=!!active && !same(text,stored?.content??draftText(active.original));
  const inProgress=busy||!!pending;
  const localized=(stored?.sourceLanguage??original?.source.language)!=="en-US";
  const review=stored?.localReview;

  if(reviewOpen&&stored&&editable){
    return <div className="p-4"><WalmartCopyReviewPanel key={store+":"+stored.id} scope={scope} item={itemId} store={store} saved={stored}
      cancel={()=>setReviewOpen(false)} accepted={v=>{setSaved(v);setReviewOpen(false);heading.current?.focus();}} permissionLost={hide}/></div>;
  }

  function save(){
    if(!active||!active.original?.originProof||!editable||inProgress||blocked||(stored&&!changed))return;
    const input=walmartCopySaveInput.safeParse({receiptId:active.original.source.receiptId,originProof:active.original.originProof,
      targetProof:active.view.targetProof,expectedRevision:stored?.revision??0,content:text});
    if(!input.success){setNotice("文案未保存。请检查标题和描述的长度。");return;}
    send({key:crypto.randomUUID(),input:input.data});
  }

  return <div className="space-y-5 p-5" aria-busy={busy}>
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 ref={heading} tabIndex={-1} className="font-semibold outline-none">Walmart 美国站草稿</h3>
        {active?<Badge variant="secondary">{stored&&!changed?`已保存 · 第 ${stored.revision} 版`:"未保存"}</Badge>:null}
        {review&&!changed&&<Badge variant="outline">{review.state==="confirmed"?"本地确认 · 未提交":"本地审核待复核"}</Badge>}
      </div>
      <Button variant="outline" size="sm" onClick={close} disabled={busy}>返回刊登记录</Button>
    </div>
    <div className="space-y-2">
      <label className="grid max-w-md gap-2 text-sm font-medium">目标店铺
        <Select value={store} disabled={inProgress||!stores?.length||changed} onChange={e=>open(e.target.value)}>
          <option value="">{stores?"选择 Walmart 美国店铺":"正在读取店铺…"}</option>
          {stores?.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}
        </Select>
      </label>
      {pages>1&&<div className="flex gap-2">
        <Button variant="ghost" size="sm" disabled={pageno===1||!!store} onClick={()=>{setStores(undefined);setPageno(pageno-1)}}>上一页店铺</Button>
        <Button variant="ghost" size="sm" disabled={pageno===pages||!!store} onClick={()=>{setStores(undefined);setPageno(pageno+1)}}>下一页店铺</Button>
      </div>}
      {storeIssue?<p role="alert" className="text-sm">{storeIssue}</p>:
        stores?.length===0?<p className="text-sm text-muted-foreground">当前没有可选的 Walmart 美国店铺。</p>:null}
    </div>
    {notice&&<div role="alert" className="rounded-lg bg-muted/50 p-3 text-sm leading-6">{notice}
      {pending&&<div className="mt-2 flex flex-wrap gap-2">
        <Button size="sm" variant="outline" disabled={busy} onClick={()=>recover(pending)}>查询保存结果</Button>
        {retryAllowed&&<Button size="sm" variant="outline" disabled={busy} onClick={()=>send(pending)}>按原内容重试</Button>}
      </div>}
    </div>}
    {store && !active && !notice && busy?<p role="status" className="text-sm">正在读取此店草稿…</p>:null}
    {stored?.outdated&&<p className="text-sm font-medium">商品资料已更新，已保存的草稿仅供查看。</p>}
    {review&&!changed&&<details className="space-y-2 rounded-lg border p-3 text-sm">
      <summary className="cursor-pointer font-medium">查看本地审核资料</summary>
      <div className="space-y-1 break-words leading-6">
        <p>{review.rule.productType} · 美国英语 · {new Date(review.reviewedAt).toLocaleString("zh-CN",{hour12:false})}</p>
        <p>{review.input.identifier.productIdType} {review.input.identifier.productId} · {review.input.condition==="New"?"全新":review.input.condition} · US${review.input.price} · {review.input.shippingWeight} 磅</p>
        <p>{review.state==="confirmed"?"这版资料已在硕米确认，未提交 Walmart。":"草稿、规则或主图已变化，旧确认仅供查看。请重新审核。"}</p>
      </div>
    </details>}
    {active?.differentSource&&<p className="text-sm font-medium">此店已有另一份原稿的草稿，不会覆盖。请从「打开 Walmart 草稿」继续。</p>}
    {stored&&!editable? <div className="space-y-2 rounded-lg bg-muted/50 p-4 text-sm">
      <p className="text-muted-foreground">来自 Shopify 草稿 V{stored.sourceVersion} · {stored.sourceLanguage}</p>
      <h4 className="break-words font-medium">{stored.content.title||"未填写标题"}</h4>
      <p className="whitespace-pre-wrap break-words">{stored.content.description||"未填写描述"}</p>
    </div>:null}
    {active&&!stored&&!editable?<p className="text-sm text-muted-foreground">这个店铺还没有保存草稿。</p>:null}
    {editable&&original&&<div className="grid gap-5 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
      <div className="min-w-0 space-y-3 rounded-lg bg-muted/50 p-4">
        <p className="text-sm text-muted-foreground">Shopify 草稿 · V{original.source.version} · {original.source.language}</p>
        <h4 className="break-words font-medium">{original.source.title}</h4>
        <OriginalShopifyText source={original.source}/>
      </div>
      <div className="min-w-0 space-y-3">
        <p className="text-sm text-muted-foreground">{localized&&(!text.title.trim()||!text.description.trim())?
          "待本地化 · 请填写美国英语文案。":review?.state==="confirmed"&&!changed?"美国英语 · 已完成本地审核。":"美国英语 · 待审核。"}</p>
        <label className="grid gap-2 text-sm font-medium">商品标题
          <Input value={text.title} lang="en-US" onChange={e=>setText({...text,title:e.target.value})} readOnly={inProgress}/>
        </label>
        <label className="grid gap-2 text-sm font-medium">商品描述
          <Textarea value={text.description} rows={5} lang="en-US" onChange={e=>setText({...text,description:e.target.value})} readOnly={inProgress}/>
        </label>
        {(!review||changed)&&<p className="text-sm leading-6 text-muted-foreground">{review&&changed?
          "修改文案后需要重新审核本版资料。":"保存文案后可补齐此店刊登资料。"}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <Button disabled={inProgress||blocked||!!stored&&!changed} onClick={save}>{busy&&!pending?"正在保存…":"保存草稿"}</Button>
          {stored&&!changed&&!!text.title.trim()&&!!text.description.trim()&&<Button variant="outline" disabled={inProgress||blocked}
            onClick={()=>setReviewOpen(true)}>{review?"重新审核资料":"补齐资料并审核"}</Button>}
          {changed&&!notice&&!inProgress&&<span className="text-xs text-muted-foreground">返回将放弃未保存的修改。</span>}
        </div>
      </div>
    </div>}
  </div>;
}
