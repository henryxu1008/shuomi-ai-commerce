"use client";

import {useLayoutEffect,useRef,useState} from "react";
import {useQuery,useQueryClient,type QueryClient} from "@tanstack/react-query";
import {WorkbenchAPIError} from "@/lib/api/workbench-stores";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import type {AITaskSubject} from "@/lib/contracts/ai-workbench";
import {ChatListingAdvice,recheckChoice,type AdviceChoice} from "./chat-listing-advice";
import {ChatListingGoalImage} from "./chat-listing-goal-image";
import {CollectionPicker} from "../pod/collection-picker";
import {listChatShopifyStores} from "./chat-shopify-stores";
import {readProductGaps,type GapField} from "./chat-product-gaps";

const labels:Record<GapField,string>={title:"标题",description:"描述",sellingPoints:"卖点"};
const fields:GapField[]=["title","description","sellingPoints"];

// A review may finish while a different product is open. Invalidate only
// authoritative goal/fact reads for this product and conversation, never a command.
export function refreshReviewedListingGoals(client:QueryClient,scope:AIScope,access:string,conversation:string,itemId:string,state:string){
  if(state!=="rejected"&&state!=="applied")return;
  void client.invalidateQueries({queryKey:["listing-goal",scope.userId,scope.organizationId,access,conversation],predicate:query=>{
    if(query.queryKey[6]==="facts")return query.queryKey[7]===itemId;
    const value=query.state.data;
    return !!value&&typeof value==="object"&&"selected" in value&&value.selected===true&&"itemId" in value&&value.itemId===itemId;
  }});
}

// This view has no executor. Only clicks submit a selection or bind a reviewed
// version. A gap goes back to the ordinary composer; a bound goal goes back to
// the original message's listing receipt.
type ListingGoalProps={
  scope:AIScope;access:string;conversation:string;message:string;selectedInHistory:boolean;archived?:boolean;research?:boolean;fixedOwn?:{id:string;title:string};
  available:Record<GapField,boolean>;canChoose:boolean;canFill:boolean;canBind:boolean;imageRead?:boolean;imageWrite?:boolean;
  visibleMessages:Map<string,{sequence:number;target:string;review:boolean}>;onChoose:(subject:AITaskSubject,field:GapField)=>void;onBound:()=>void;onReadHistory:()=>void;onManual?:()=>void;
};
export function ChatListingGoal(props:ListingGoalProps){
  // A scope change must unmount pending advice reads and every preselected field.
  const identity=[props.scope.userId,props.scope.organizationId,props.access,props.conversation,props.message,props.fixedOwn?.id];
  return <ScopedListingGoal key={JSON.stringify(identity)} {...props}/>;
}
function ScopedListingGoal({scope,access,conversation,message,selectedInHistory,archived=false,research=false,fixedOwn,available,canChoose,canFill,canBind,imageRead=false,imageWrite=false,visibleMessages,onChoose,onBound,onReadHistory,onManual}:ListingGoalProps){
  const [expanded,setExpanded]=useState(false),[picked,setItem]=useState<{id:string;title:string;advice?:AdviceChoice}>(),[store,setStore]=useState("");
  const item:{id:string;title:string;advice?:AdviceChoice}|undefined=fixedOwn??picked;
  const [busy,setBusy]=useState(false),[error,setError]=useState("");
  const [adviceEpoch,setAdviceEpoch]=useState(0),[adviceNotice,setAdviceNotice]=useState("");
  const active=useRef<AbortController|null>(null),keys=useRef(new Map<string,string>());
  const verifyingAdvice=useRef<AbortController|null>(null),mounted=useRef(false);
  const manualAuthority=useRef({onManual,selectedInHistory});
  useLayoutEffect(()=>{manualAuthority.current={onManual,selectedInHistory};},[onManual,selectedInHistory]);
  function commandKey(kind:string,identity:unknown){
    const fingerprint=JSON.stringify([kind,identity]);
    let key=keys.current.get(fingerprint);
    if(!key){key=crypto.randomUUID();keys.current.set(fingerprint,key);}return key;
  }
  useLayoutEffect(()=>{mounted.current=true;return ()=>{mounted.current=false;active.current?.abort();};},[]);
  function discardAdvice(){setItem(i=>i?.advice?undefined:i);setAdviceNotice("");}
  const base="chat/conversations/"+conversation+"/listing", path=base+"/goals/"+message+"/selection";
  const key=["listing-goal",scope.userId,scope.organizationId,access,conversation,message];
  const client=useQueryClient();
  const goal=useQuery({queryKey:key,retry:false,gcTime:0,staleTime:0,
    queryFn:({signal})=>requestAIWorkbench({scope,path,route:"listing-goal-read",method:"GET",signal})});
  const ready=goal.isSuccess&&!goal.isFetching&&(!fixedOwn||!goal.data.selected||goal.data.itemId===fixedOwn.id)?goal.data:undefined;
  const selected=ready?.selected?ready:undefined;
  const shopsKey=["goal-shopify-stores",scope.userId,scope.organizationId,access];
  const shops=useQuery({queryKey:shopsKey,enabled:!!selected||expanded,
    retry:false,gcTime:0,staleTime:0,queryFn:({signal})=>listChatShopifyStores(scope.organizationId,signal)});
  const eligible=shops.isSuccess&&!shops.isFetching?shops.data:undefined;
  // An explicitly revoked store must not come back selected when access is
  // restored. A pending refetch or an outage proves nothing about that choice.
  if(item?.advice&&store&&!selected&&((eligible&&!eligible.some(s=>s.id===store))||
    (shops.isError&&shops.error instanceof WorkbenchAPIError&&shops.error.status===403)))setStore("");
  const chosenShop=eligible?.find(shop=>shop.id===(selected?.storeId??store));
  const adviceAllowed=!fixedOwn&&canChoose&&!archived&&!selectedInHistory&&ready?.selected===false;
  const [previousAccess,setPreviousAccess]=useState(adviceAllowed);
  if(previousAccess!==adviceAllowed){
    setPreviousAccess(adviceAllowed);
    if(!adviceAllowed&&item?.advice){setItem(undefined);setStore("");}
  }
  const canChooseNow=useRef(false);
  const canConfirmAdvice=adviceAllowed&&!!chosenShop;
  useLayoutEffect(()=>{canChooseNow.current=canConfirmAdvice;if(!canConfirmAdvice)verifyingAdvice.current?.abort();},[canConfirmAdvice]);
  const gaps=useQuery({queryKey:[...key,"facts",selected?.itemId,selected?.itemVersion],enabled:!!selected&&!!chosenShop,
    retry:false,gcTime:0,staleTime:0,queryFn:({signal})=>readProductGaps(scope,selected!.itemId,conversation,signal)});
  const latest=selected&&chosenShop&&gaps.isSuccess&&!gaps.isFetching&&gaps.data.subject.catalogVersion===String(selected.itemVersion)?gaps.data:undefined;
  const held=latest?.workState!=="clear";
  const awaiting=selectedInHistory&&ready?.selected===false;
  async function act(kind:"select"|"bind"){
    if(active.current||archived||!ready||!chosenShop||awaiting)return;
    const ctrl=new AbortController();active.current=ctrl;setBusy(true);setError("");
    try{
      if(kind==="select"&&!selected&&canChoose&&item&&store===chosenShop.id){
        if(item.advice){
          verifyingAdvice.current=ctrl;
          try{await recheckChoice(scope,item.advice,ctrl.signal);}catch{
            if(!ctrl.signal.aborted){setItem(undefined);setStore("");setAdviceEpoch(n=>n+1);setAdviceNotice("这份建议已变化或无法核实，请重新选择商品。");}
            return;
          }
          verifyingAdvice.current=null;
          if(ctrl.signal.aborted||!canChooseNow.current)return;
          // Query observers can render a tick after a revocation has reached their cache.
          const g=client.getQueryState<typeof ready>(key),s=client.getQueryState<typeof eligible>(shopsKey);
          if(g?.status!=="success"||g.fetchStatus!=="idle"||g.data?.selected!==false||
             s?.status!=="success"||s.fetchStatus!=="idle"||!s.data?.some(row=>row.id===store)){
            return; // Never submit against an unverified goal/store; observers handle confirmed revocation.
          }
        }
        const view=await requestAIWorkbench({scope,path,route:"listing-goal-select",method:"POST",key:commandKey(kind,[item.id,store]),signal:ctrl.signal,body:{itemId:item.id,storeId:store}});
        if(!view.selected||view.itemId!==item.id||view.storeId!==store)throw Error();
        if(!ctrl.signal.aborted){setExpanded(false);await goal.refetch();}
      }else if(kind==="bind"&&selected&&latest&&!held&&latest.present.title&&selected.mainImageApproved&&canBind){
        const bound=await requestAIWorkbench({scope,path:base+"/messages/"+message,route:"message-listing-bind",method:"POST",key:commandKey(kind,[selected.itemId,selected.storeId,selected.itemVersion]),signal:ctrl.signal,
          body:{itemId:selected.itemId,storeId:selected.storeId,goalItemVersion:selected.itemVersion}});
        if(!bound.bound||bound.itemId!==selected.itemId||bound.storeId!==selected.storeId||bound.selectedProduct.boundVersion!==String(selected.itemVersion)||bound.stale)throw Error();
        if(!ctrl.signal.aborted)onBound();
      }
    }catch{
      if(!ctrl.signal.aborted){
        setError(kind==="select"?"未确认这次选择。请先核对原消息；已保存的商品和店铺不能更换。":"未能确认这次核对。请重读原记录，检查商品版本、店铺权限和核准图片，不要重复提交。");
        onReadHistory();
      }
    }finally{if(mounted.current)setBusy(false);if(verifyingAdvice.current===ctrl)verifyingAdvice.current=null;active.current=null;}
  }
  // A second tab may have saved a selection since this card rendered. Only a
  // successful, current negative lookup may hand this message to manual listing.
  async function openManual(){
    if(active.current||archived||!onManual||ready?.selected!==false||selectedInHistory||error)return;
    const ctrl=new AbortController();active.current=ctrl;setBusy(true);
    try{
      const checked=await goal.refetch();
      if(ctrl.signal.aborted)return;
      const current=manualAuthority.current;
      if(checked.isSuccess&&checked.data.selected===false&&!current.selectedInHistory&&current.onManual){current.onManual();return;}
      if(checked.isError)setError("无法核实这条消息是否已有计划，不能改走手动核对。");
      onReadHistory();
    }finally{if(!ctrl.signal.aborted)setBusy(false);active.current=null;}
  }
  function reread(){setError("");void goal.refetch();if(selected&&chosenShop)void gaps.refetch();if(selected||expanded)void shops.refetch();onReadHistory();}
  return <section aria-label="Shopify 草稿计划" className="grid min-w-0 gap-2 rounded-lg border bg-background p-3 text-sm text-foreground">
    <h3 className="font-semibold">准备 Shopify 草稿</h3>
    {fixedOwn&&<p>已保存的自有商品：{fixedOwn.title||fixedOwn.id}。选择目标店铺后继续核对这件商品。</p>}
    {research&&<p>经营资料只是市场参考。请选择要试卖的自有商品，系统不会把调研样品直接刊登。</p>}
    {archived&&<p>会话已归档，只能查看原计划和记录。</p>}
    {!ready||awaiting?<p role="status">{goal.isError||awaiting?"无法核实这条消息的原计划或权限，暂不能继续。":"正在读取这条消息的计划…"}</p>:
      !selected&&archived?<p>这条消息没有已选商品和店铺。</p>:!selected?<><p>选定商品和店铺后，先检查已有资料，只补缺项。不会自动生成或发布。</p>
        {!expanded?<Button size="sm" variant="outline" disabled={!canChoose||busy} onClick={()=>setExpanded(true)}>{fixedOwn?"选择目标店铺":research?"选择自有商品和店铺":"选择商品和店铺"}</Button>:
          <>{!fixedOwn&&<CollectionPicker scope={scope} authorizationKey={access} kind="product" disabled={!canChoose||busy} onSelect={v=>{setAdviceNotice("");setAdviceEpoch(n=>n+1);setItem({id:v.id,title:v.title||v.source.productKey});}}
            isEligible={v=>v.source.kind==="own"&&!v.archivedAt} emptyMessage="没有可选的已保存自有商品。"/>}
          {canChoose&&!research&&!fixedOwn&&<ChatListingAdvice key={adviceEpoch} scope={scope} disabled={busy} onReset={discardAdvice} onChoose={choice=>{
            setAdviceNotice("");setStore("");setItem({id:choice.result.recommendation.itemId,title:choice.result.recommendation.title,advice:choice});
          }}/>}
          {adviceNotice&&<p role="status">{adviceNotice}</p>}
          {item&&(!item.advice||canChoose)&&<p>已选商品：{item.title}</p>}
          <label>目标店铺<Select value={store} disabled={!canChoose||busy||!eligible?.length} onChange={e=>setStore(e.target.value)}><option value="">请选择已授权的 Shopify 店铺</option>
            {eligible?.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}</Select></label>
          {shops.isError||eligible?.length===0?<p role="status">目前没有可核实的 Shopify 店铺。</p>:null}
          <Button size="sm" disabled={!canChoose||busy||!!error||!item||!chosenShop} onClick={()=>void act("select")}>用这件商品和店铺开始</Button></>}
        {!fixedOwn&&!selectedInHistory&&!error&&!busy&&onManual&&<Button size="sm" variant="link" onClick={()=>void openManual()}>直接核对刊登</Button>}
      </>:<>
        <p>商品：{latest?.productKey??selected.itemId} · 店铺：{chosenShop?.name??"待核对"}</p>
        {!latest?<p role="status">{shops.isFetching||gaps.isFetching?"正在核对最新资料和店铺…":"无法核实商品当前版本或店铺授权，不能继续。请重新核对。"}</p>:<>
          <p>当前版本 {latest.subject.catalogVersion} · 缺项生成语言：英文（en-US）</p>
          <ul className="grid gap-1">{fields.map(f=><li key={f}>{labels[f]}：{latest.present[f]?f==="sellingPoints"?"保留已有 "+latest.sellingPointCount+" 条":"保留已有内容":"未填写"}
            {!archived&&!latest.present[f]&&!held&&<>{available[f]?<Button size="sm" variant="link" disabled={!canFill||busy||!!error} onClick={()=>onChoose(latest.subject,f)}>补英文{labels[f]}</Button>:" · 当前未开通生成"}</>}
          </li>)}</ul>
          <p>主图：{selected.mainImageState==="approved"?"当前版本已核准":selected.mainImageState==="missing"?"尚无已核准主图。":"暂不能核验当前版本的主图，不能提交草稿。"}</p>
          {selected.mainImageState==="missing"&&!archived&&!held&&(imageRead?
            <ChatListingGoalImage key={JSON.stringify([selected.itemId,selected.itemVersion])} scope={scope} access={access} conversation={conversation}
              message={message} item={selected.itemId} version={selected.itemVersion} canWrite={imageWrite&&!busy&&!error} onAdopted={reread}/>:
            <p>当前身份无法查看可用原图或编辑模型，请检查图片权限。</p>)}
          <p className="text-muted-foreground">卖点可选；只保存到商品资料，不写入 Shopify 描述。</p>
          <p role="status">{held?latest.workState==="outstanding"?"已有待处理的方案，请先回到原消息完成审核。":"原方案或审核状态尚未核实，暂不能继续。":
            !latest.present.title?"下一步：补齐商品标题。":!latest.present.description?(selected.mainImageApproved?"描述未填写，可补齐，也可先核对草稿。":"描述可选。请先核实当前主图。"):selected.mainImageState==="unverified"?"主图状态待核实，请稍后重新核对。":!selected.mainImageApproved?"文案已齐，无需生成。请先核准当前主图。":"文案已齐，无需生成。下一步核对 Shopify 草稿。"}</p>
          {!archived&&!held&&latest.present.title&&selected.mainImageApproved&&<Button size="sm" disabled={!canBind||busy||!!error} onClick={()=>void act("bind")}>{latest.present.description?"核对 Shopify 草稿":"暂不补描述，核对 Shopify 草稿"}</Button>}
        </>}
        {selected.childMessageIds.length>0&&<div><p>本计划的内容任务</p>{selected.childMessageIds.map(child=>{const row=visibleMessages.get(child);return <div key={child}>
          {row?<Button variant="link" size="sm" onClick={()=>document.querySelector('[data-chat-message-id="'+row.target+'"]')?.scrollIntoView({block:"center"})}>查看第 {row.sequence} 条消息的{row.review?"审核":"任务"}</Button>:<span>任务原消息未在当前页，请加载对应会话记录。</span>}
        </div>;})}</div>}
      </>}
    {error&&<p role="alert">{error}</p>}
    {(selected||error||goal.isError||shops.isError||awaiting)&&<Button variant="ghost" size="sm" disabled={busy||goal.isFetching} onClick={reread}>重新核对原计划</Button>}
  </section>;
}
