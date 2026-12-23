"use client";

import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {OriginalSelectionRejected,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {ChatListingGoalImageEditor} from "./chat-listing-goal-image-editor";
import {ImagePreview} from "./chat-listing-goal-image-preview";

type Props={
  scope:AIScope;access:string;conversation:string;message:string;item:string;version:number;
  canWrite:boolean;onAdopted:()=>void;
};

// Query only the source/asset owner on entry; the edit application and its
// prices are consulted only on request or to recover a previously started edit.
export function ChatListingGoalImage(props:Props){
  const {scope,access,conversation,message,item,version,canWrite,onAdopted}=props;
  const base=`chat/conversations/${conversation}/listing/goals/${message}/image/`;
  const cache=["listing-goal-originals",scope.userId,scope.organizationId,access,conversation,message,item,version];
  const storage=JSON.stringify(["goal-original-pending",scope.userId,scope.organizationId,conversation,message,item,version]);
  const client=useQueryClient(),active=useRef<AbortController|null>(null),allowed=useRef(canWrite);
  const [id,setId]=useState(""),[seen,setSeen]=useState(""),[edit,setEdit]=useState(false);
  const [busy,setBusy]=useState(false),[notice,setNotice]=useState("");
  useLayoutEffect(()=>{allowed.current=canWrite;if(!canWrite)active.current?.abort();},[canWrite]);
  useEffect(()=>()=>{active.current?.abort();active.current=null;},[]);
  async function read(signal?:AbortSignal){
    const view=await requestAIWorkbench({scope,path:base+"originals",method:"GET",route:"goal-image-originals",signal});
    if(view.state==="originals"&&view.originals.some(o=>{
      if(!o.url.startsWith("/"))return false;
      const u=new URL(o.url,"https://preview.invalid");
      return u.pathname!==`/api/workbench/collections/items/${item}/images/originals/${o.id}`||
        u.searchParams.getAll("effectiveCatalogVersion").join(",")!==String(view.itemVersion);
    }))throw Error("Original preview does not match the selected product");
    return view;
  }
  const query=useQuery({queryKey:cache,staleTime:0,gcTime:0,retry:false,refetchOnWindowFocus:false,queryFn:async({signal})=>{
    // Only a read started AFTER a verified pre-claim refusal can unlock a fresh choice.
    const before=sessionStorage.getItem(storage),view=await read(signal);
    let pending=sessionStorage.getItem(storage);
    // A subsequently observed action for this very key is stronger than the old refusal.
    if(!signal.aborted&&pending===before&&view.requestKey&&pending==="rejected:"+view.requestKey){
      pending=view.requestKey;sessionStorage.setItem(storage,pending);
    }
    const reselect=!!before?.startsWith("rejected:")&&before===pending&&!signal.aborted&&
      view.state==="originals"&&!view.requestKey&&view.itemVersion===version;
    if(reselect){sessionStorage.removeItem(storage);pending=null;}
    return {view,pending,reselect};
  }});
  const data=query.isSuccess&&!query.isFetching&&query.data.view.itemVersion===version?query.data:undefined;
  const current=data?.view,photo=current?.state==="originals"?current.originals.find(p=>p.id===id):undefined;
  const key=photo?JSON.stringify([photo.id,photo.url,photo.selectionDigest]):"";
  const locked=!canWrite||busy||!!data?.pending;
  async function refresh(){
    const result=await query.refetch();
    if(!result.isSuccess||result.data.view.itemVersion!==version)return;
    setNotice("");
    if(result.data.view.state==="approved"){
      // Only the original request key proves whose operation succeeded.
      // A main image approved elsewhere is also ready for this draft.
      if(result.data.pending===result.data.view.requestKey)sessionStorage.removeItem(storage);
      onAdopted();
    }
  }
  async function adopt(){
    if(!photo||seen!==key||locked||!allowed.current||active.current)return;
    const ctrl=new AbortController();active.current=ctrl;setBusy(true);setNotice("");
    let requestKey:string|undefined,submitted=false;
    try{
      if(sessionStorage.getItem(storage)){await refresh();return;}
      const now=await read(ctrl.signal);
      if(ctrl.signal.aborted||!allowed.current)return;
      if(now.itemVersion!==version||now.state!=="originals"||!now.originals.some(p=>
        p.id===photo.id&&p.url===photo.url&&p.selectionDigest===photo.selectionDigest)){
        client.setQueryData(cache,{view:now,pending:null});setNotice("商品图片已变化，请重新核对。");return;
      }
      requestKey=crypto.randomUUID();
      // A lost response is resolved with a read, including after page reload.
      sessionStorage.setItem(storage,requestKey);submitted=true;
      client.setQueryData(cache,{view:now,pending:requestKey});
      await requestAIWorkbench({scope,path:base+"adopt-original",route:"goal-image-adopt-original",method:"POST",
        body:{itemVersion:version,originalId:photo.id,expectedSelectionDigest:photo.selectionDigest},key:requestKey,signal:ctrl.signal});
      if(!ctrl.signal.aborted)await refresh();
    }catch(error){
      if(!ctrl.signal.aborted&&error instanceof OriginalSelectionRejected&&requestKey===error.requestKey&&sessionStorage.getItem(storage)===requestKey){
        sessionStorage.setItem(storage,"rejected:"+requestKey);
        setId("");setSeen("");setNotice("这次采用未受理，正在核对商品原图。");
        await refresh();
      }else if(!ctrl.signal.aborted)setNotice(submitted?"尚未确认这次采用的结果，请核对原记录。不会重复提交。":"无法核实当前原图，尚未提交采用。");}
    finally{if(active.current===ctrl){active.current=null;setBusy(false);}}
  }
  if(!data?.pending&&(current?.state==="editing"||edit&&current?.state==="originals")){
    return <ChatListingGoalImageEditor {...props} initialOriginal={id} onBack={current.state==="originals"?()=>{setEdit(false);void refresh()}:undefined}/>;
  }
  return <section aria-label="商品主图" className="grid min-w-0 gap-2 rounded-md border bg-muted/20 p-3">
    <h4 className="font-medium">商品主图</h4>
    {!current&&<p role="status">{query.isFetching?"正在核对商品原图…":query.isSuccess?"商品版本已变化，请重新核对原计划。":"暂时无法读取原图，请重新核对。"}</p>}
    {current?.state==="originals"&&!data?.pending&&(current.originals.length?<>
      <label>选择原图<Select value={photo?.id??""} disabled={busy} onChange={e=>{setNotice("");setId(e.target.value);}}>
        <option value="">请选择这件商品的已授权原图</option>{current.originals.map(o=><option key={o.id} value={o.id}>{o.label}</option>)}</Select></label>
      {photo&&<ImagePreview key={key} url={photo.url} alt={"原图："+photo.label} onSeen={ok=>setSeen(old=>ok?key:old===key?"":old)}/>}
      <div className="flex flex-wrap gap-2"><Button size="sm" disabled={locked||!photo||seen!==key} onClick={()=>void adopt()}>用这张原图作主图（不扣点）</Button>
        <Button size="sm" variant="outline" disabled={locked} onClick={()=>setEdit(true)}>需要修图</Button></div>
    </>:<><p>原图已用作副图，不能重复采用。</p><Button size="sm" variant="outline" disabled={locked} onClick={()=>setEdit(true)}>需要修图</Button></>)}
    {current?.state==="approved"&&<p role="status">当前商品已有核准主图，可以继续原草稿。</p>}
    {current?.state==="blocked"&&<p role="status">{current.reason&&/[\u3400-\u9fff]/u.test(current.reason)?current.reason:"当前不能直接采用原图，请核对商品版本、原图和图片权限。"}</p>}
    {(current?.state==="unknown"||data?.pending&&(current?.state==="originals"||current?.state==="editing"))&&!notice&&<p role="status">尚未确认这次采用的结果，只核对原记录，不会重复提交。</p>}
    {!canWrite&&<p>当前只能查看，无法处理或采用主图。</p>}
    {data?.reselect&&!id&&!notice&&<p role="status">原图已变化，上次采用未受理。请重新选择并预览。</p>}
    {notice&&<p role="status">{notice}</p>}
    <Button size="sm" variant="ghost" disabled={busy||query.isFetching} onClick={()=>void refresh()}>核对主图原记录</Button>
  </section>;
}
