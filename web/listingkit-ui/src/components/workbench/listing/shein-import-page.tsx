"use client";
import { listingBreadcrumbs } from "@/lib/workbench/console-navigation";
import {ResourceDialog} from "../resources/resource-dialog";
import {initialListingDraft} from "./draft-fields";
import {SheinSalesPanel} from "./shein-sales-panel";
import {ColorSplitPanel} from "./color-split-panel";
import {descriptionPlainText} from "@/lib/contracts/product-description";
import {DescriptionView} from "../description-view";
import Link from "next/link";
import {useRouter} from "next/navigation";
import {sheinImportHref} from "@/lib/contracts/shein-import-navigation";
import {useCallback,useEffect,useMemo,useRef,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Select} from "@/components/ui/select";
import {Table,TableBody,TableCell,TableHead,TableHeader,TableRow} from "@/components/ui/table";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {ListingCommandFeedback} from "./command-feedback";
import {useListingCommand} from "./use-listing-command";
import {listWorkbenchStores,type WorkbenchStore} from "@/lib/api/workbench-stores";
import {readLocalDraftContext,readSupplySource,readSupplyCompletionDraft,readCompletionRevision,readSupplyRecord,readSupplyTarget,supplyRules,previewSheinImport,SupplyAPIError,type SupplyScope} from "@/lib/api/supply-chain";
import {colorSplitReceiptSchema,targetReceiptSchema,type SupplySourceDetail,type SupplyCompletionDraft,type SupplyTarget,type SupplyTargetInput,type SupplyRules,type SheinImportSelection} from "@/lib/contracts/supply-chain";
import {completionDraftHref} from "@/lib/contracts/completion-draft-navigation";
import {listingStageHref} from "@/lib/workbench/listing-navigation";

type Props={localAvailable?:boolean;officialAvailable?:boolean;draftKind?:"local"|"official";localTrial?:boolean;familyId?:string;sourceId:string;preparationId?:string;itemId?:string;revision?:number;recordId?:string};
const emptySelection=():SheinImportSelection=>({title:false,description:false,attributes:[],skus:[]});
const failure=(e:unknown)=>e instanceof SupplyAPIError?e.code:"DEPENDENCY_UNAVAILABLE";
const display=(value:unknown)=>typeof value==="string"?value:JSON.stringify(value??null,null,2);

export function SheinImportPage(props:Props){
 const context=useWorkbenchContext(),userId=context.user?.id,organizationId=context.effectiveOrganization?.id;
 const scope=useMemo(()=>userId&&organizationId?{userId,organizationId}:null,[userId,organizationId]);
 if(context.isLoading||context.isSwitching)return <ConsoleState kind="loading" title="正在确认当前企业"/>;
 if(!scope||context.error||context.blockingError||context.selectionRequired)return <ConsoleState kind="error" title="请先确认登录身份与当前企业"/>;
 if(!context.permissions.includes("workbench.supply.read"))return <ConsoleState kind="unavailable" title="当前身份没有供应链查看权限"/>;
 return <DraftPurpose key={`${userId}:${organizationId}:${JSON.stringify(props)}`} {...props} scope={scope} canManage={context.permissions.includes("workbench.supply.manage")} canReadStores={context.permissions.includes("workbench.store.read")}/>;
}
function DraftPurpose({scope,...props}:Props&{scope:SupplyScope;canManage:boolean;canReadStores:boolean}){
 const router=useRouter();
 const [kind,setKind]=useState<"local"|"official"|undefined>(props.draftKind),[dirty,setDirty]=useState(false),[next,setNext]=useState<"local"|"official">();
 const keep=useRef<HTMLButtonElement>(null);
 const recordKind=useRef(props.draftKind);
 const purposeScope=useMemo(()=>({...scope,draftKind:kind,draftSourceId:props.sourceId}),[scope,kind,props.sourceId]);
 const choose=(value:"local"|"official")=>{
  if(value===kind)return;
  if(dirty){setNext(value);return}
  switchKind(value);
 };
 function switchKind(value:"local"|"official"){
  if(!recordKind.current)recordKind.current=value;
  setNext(undefined);setDirty(false);setKind(value);
  const url=new URL(window.location.href);url.searchParams.set("draftKind",value);if(kind||props.draftKind){url.searchParams.delete("target");url.searchParams.delete("family")};router.replace(url.pathname+url.search,{scroll:false});
 }
 const unavailable=kind==="local"&&!props.localAvailable||kind==="official"&&props.officialAvailable===false;
 return <div className="space-y-4"><Card className="flex flex-wrap items-center gap-3 p-4" aria-label="草稿用途"><span className="font-medium">草稿用途</span><Button variant={kind==="local"?"default":"outline"} disabled={!props.localAvailable} onClick={()=>choose("local")}>本地测试草稿</Button><Button variant={kind==="official"?"default":"outline"} disabled={props.officialAvailable===false} onClick={()=>choose("official")}>正式平台草稿</Button></Card>
 {kind&&!unavailable?<div onChangeCapture={()=>setDirty(true)}><ImportSource key={kind} {...props} recordId={recordKind.current===kind?props.recordId:undefined} familyId={kind==="official"&&recordKind.current===kind?props.familyId:undefined} draftKind={kind} localTrial={kind==="local"} scope={purposeScope} onSaved={()=>setDirty(false)}/></div>:<ConsoleState kind="unavailable" title={unavailable?"此用途未开通":"请选择草稿用途"}>测试稿始终禁止发布；正式稿按目标店铺的官方规则准备。</ConsoleState>}
 {next?<ResourceDialog title="切换草稿用途？" onClose={()=>setNext(undefined)} initialFocusRef={keep}><p>当前选择尚未保存。继续编辑可保留内容；放弃后切换到另一类草稿。</p><div className="mt-4 flex gap-2"><Button ref={keep} variant="outline" onClick={()=>setNext(undefined)}>继续编辑</Button><Button variant="destructive" onClick={()=>switchKind(next)}>放弃修改并切换</Button></div></ResourceDialog>:null}</div>;
}
function ImportSource({scope,canManage,canReadStores,onSaved,...props}:Props&{scope:SupplyScope;canManage:boolean;canReadStores:boolean;onSaved:()=>void}){
 const router=useRouter();
 const [data,setData]=useState<{detail:SupplySourceDetail;candidate:SupplyCompletionDraft;initialBase?:SupplyTarget;localContext?:Awaited<ReturnType<typeof readLocalDraftContext>>}>(),[error,setError]=useState(false),[reload,setReload]=useState(0);
 const [storeId,setStoreId]=useState(""),[stores,setStores]=useState<WorkbenchStore[]>([]),[storePage,setStorePage]=useState(1),[storeTotal,setStoreTotal]=useState(0),[storeError,setStoreError]=useState(false);
 const [receipt,setReceipt]=useState<SupplyTarget>();
 const refreshSource=()=>{setData(undefined);setError(false);setStoreError(false);setReload(n=>n+1)};
 const loadStorePage=(next:number)=>{setStoreId("");setReceipt(undefined);setStores([]);setStoreError(false);setStorePage(next)};
 const recoverColor=(saved:SupplyTarget)=>{
  const partition=saved.input.colorPartition;
  if(!partition||saved.source.id!==props.sourceId||storeId&&saved.input.storeId!==storeId)return;
  router.replace(`${sheinImportHref(saved.source.id,saved.source.preparationId,saved.source.source.kind==="own"?saved.source.collectionItemId:undefined,partition.completionDraft.revision,partition.baseRecordId)}&family=${partition.familyId}`,{scroll:false});
 };
 const command=useListingCommand(scope,(result,intent)=>{
  if(intent.route==="create-color-split"){recoverColor(colorSplitReceiptSchema.parse(result).records[0]);return}
  if(intent.route!=="save-target")return;
  const saved=targetReceiptSchema.parse(result).record;
  if("result" in saved&&saved.input.colorPartition){recoverColor(saved);return}
  if(saved.source.id===props.sourceId&&"result" in saved&&saved.input.storeId===storeId&&(saved.input.sheinImport||saved.input.sheinSalesMapping||saved.localTrial)){
   setReceipt(saved);onSaved();
   const url=new URL(window.location.href);url.searchParams.set("draftKind",props.localTrial?"local":"official");url.searchParams.set("target",saved.id);router.replace(url.pathname+url.search,{scroll:false});
  }
 });
 useEffect(()=>{const c=new AbortController();let live=true;
  void (async()=>{
   const detail=await readSupplySource(scope,props.sourceId,c.signal);
   if(props.preparationId&&props.preparationId!==detail.source.preparationId||props.itemId&&(props.itemId!==detail.source.collectionItemId||detail.source.source.kind!=="own"))throw new Error("Navigation differs");
   const candidate=props.revision?await readCompletionRevision(scope,props.sourceId,props.revision,c.signal):await readSupplyCompletionDraft(scope,props.sourceId,c.signal);
   if(JSON.stringify(candidate.source)!==JSON.stringify(detail.source))throw new Error("Candidate source differs");
   let localContext:Awaited<ReturnType<typeof readLocalDraftContext>>|undefined;
   if(props.localTrial&&props.localAvailable)localContext=await readLocalDraftContext(scope,props.sourceId,candidate.id,candidate.revision,c.signal);
   if(props.localTrial&&!localContext)throw new Error("Local context unavailable");
   const initialBase=props.recordId?await readSupplyRecord(scope,props.recordId,c.signal):undefined;
   if(initialBase&&JSON.stringify(initialBase.source)!==JSON.stringify(detail.source))throw new Error("Target source differs");
   if(live){setData({detail,candidate,initialBase,localContext});if(initialBase)setStoreId(initialBase.input.storeId);else if(props.localTrial&&localContext)setStoreId(localContext.storeId)}
  })().catch(()=>{if(live)setError(true)});return()=>{live=false;c.abort()};
 },[scope,props.sourceId,props.preparationId,props.itemId,props.revision,props.recordId,props.localAvailable,props.localTrial,reload]);
 const candidateId=data?.candidate.id,candidateRevision=data?.candidate.revision;
 useEffect(()=>{
  if(props.localTrial||!props.localAvailable||!candidateId||!candidateRevision)return;
  const c=new AbortController();let live=true;
  void readLocalDraftContext(scope,props.sourceId,candidateId,candidateRevision,c.signal).then(localContext=>{
   if(live)setData(current=>current?.candidate.id===candidateId?{...current,localContext}:current);
  }).catch(()=>{});
  return()=>{live=false;c.abort()};
 },[scope,props.localTrial,props.localAvailable,props.sourceId,candidateId,candidateRevision]);
 useEffect(()=>{if(!canReadStores)return;const c=new AbortController();let live=true;
  void listWorkbenchStores({page:storePage,pageSize:100,platform:"shein",status:"active"},scope.organizationId,c.signal).then(result=>{if(live){setStores(result.items);setStoreTotal(result.pagination.total)}}).catch(()=>{if(live){setStores([]);setStoreError(true)}});return()=>{live=false;c.abort()};
 },[scope,canReadStores,storePage,reload]);
 if(error)return <ConsoleState kind="error" title="带入资料读取失败">请确认原草稿、登录权限和返回上下文。<Button variant="outline" onClick={refreshSource}>重新读取资料</Button></ConsoleState>;
 if(!data)return <ConsoleState kind="loading" title="正在读取固定候选版本"/>;
 const {detail,candidate,initialBase}=data,source=detail.source,item=source.source.kind==="own"?source.collectionItemId:undefined;
 const list=`/workbench/listing/missing?preparation=${source.preparationId}`;
 const locked=command.busy||!!command.pending;
 const availableStores=stores.filter(s=>props.localTrial?s.id===data.localContext?.storeId:s.id!==data.localContext?.storeId&&s.serviceStatus==="active"&&s.connectionStatus==="connected");
 const writesAllowed=canManage&&(!props.localTrial||!!data.localContext?.writesEnabled);
 return <ConsolePage title="SHEIN 带入预览" description="选定候选资料，预览覆盖结果，再确认保存为当前用途平台草稿的新版本。" breadcrumbs={[...listingBreadcrumbs,{label:"待补全",href:list},{label:"SHEIN 带入预览"}]} actions={<div className="flex flex-wrap gap-2"><Button asChild variant="outline"><Link href={completionDraftHref(source.id,source.preparationId,item)}>返回草稿</Link></Button>{item?<Button asChild variant="outline"><Link href={`/workbench/data/mine/own/${item}`}>返回商品</Link></Button>:null}<Button asChild variant="outline"><Link href={list}>返回待补全列表</Link></Button></div>}>
  <div className="space-y-5"><p role="status" className="font-medium">{props.localTrial?"本地测试 · 不可发布":"正式平台草稿 · 保存不代表发布"}</p><ListingCommandFeedback state={command}/>{receipt?<Card role="status" className="space-y-2 p-5"><p>本次已保存 Target R{receipt.revision}{receipt.input.sheinImport||receipt.input.sheinSalesMapping?` · 使用候选 R${(receipt.input.sheinImport??receipt.input.sheinSalesMapping)?.completionDraft.revision}`:" · 基础草稿"}</p><p className="text-sm text-muted-foreground">这是本次操作的保存回执，可能已有后续版本。未执行发布；重新读取目标后才能再次带入。</p></Card>:null}
   <Card className="space-y-3 p-5"><p>候选 R{candidate.revision} · 固定来源 V{source.source.version}</p><p className="text-sm text-muted-foreground">当前候选后续保存不会改变本次选择。{candidate.content.structured?"属性和 SKU 取自此候选保存版本。":"此版本未保存结构化候选资料，仅能带入文字。"}</p><label className="grid gap-2 text-sm">SHEIN 店铺<Select aria-label="SHEIN 店铺" disabled={!canReadStores||locked} value={storeId} onChange={e=>{setStoreId(e.target.value);setReceipt(undefined)}}><option value="">选择目标店铺</option>{initialBase&&!stores.some(s=>s.id===initialBase.input.storeId)?<option value={initialBase.input.storeId}>已保存草稿的店铺 · {initialBase.input.storeId}</option>:null}{availableStores.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}</Select></label>{!canReadStores?<p className="text-sm text-muted-foreground">当前身份没有店铺列表查看权限。</p>:storeError?<p role="alert">店铺列表读取失败。<Button variant="outline" onClick={refreshSource}>重新读取资料</Button></p>:!stores.length?<p className="text-sm text-muted-foreground">当前没有可选择的 SHEIN 店铺，请先在店铺中心配置。</p>:null}{storeTotal>100?<div className="flex gap-2"><Button variant="outline" disabled={storePage===1||locked} onClick={()=>loadStorePage(storePage-1)}>上一页店铺</Button><Button variant="outline" disabled={storePage*100>=storeTotal||locked} onClick={()=>loadStorePage(storePage+1)}>下一页店铺</Button></div>:null}</Card>
   {!canManage?<p role="alert" className="text-sm text-muted-foreground">当前身份没有供应链管理权限，不能预览或确认带入。</p>:null}
   {storeId?<ImportMapping localTrial={props.localTrial} familyId={props.familyId} key={`${storeId}:${reload}`} scope={scope} detail={detail} candidate={candidate} storeId={storeId} initialBase={initialBase?.input.storeId===storeId?initialBase:undefined} canManage={writesAllowed} command={command} receipt={receipt} resetReceipt={()=>setReceipt(undefined)}/>:null}
  </div>
 </ConsolePage>;
}

function ImportMapping({localTrial=false,familyId,scope,detail,candidate,storeId,initialBase,canManage,command,receipt,resetReceipt}:{localTrial?:boolean;familyId?:string;scope:SupplyScope;detail:SupplySourceDetail;candidate:SupplyCompletionDraft;storeId:string;initialBase?:SupplyTarget;canManage:boolean;command:ReturnType<typeof useListingCommand>;receipt?:SupplyTarget;resetReceipt:()=>void}){
 const [bootstrap,setBootstrap]=useState<SupplyTargetInput>();
 const [splitMode,setSplitMode]=useState(!!familyId);
 const [salesMode,setSalesMode]=useState(false);
 const [base,setBase]=useState<SupplyTarget>(),[rules,setRules]=useState<SupplyRules>(),[loading,setLoading]=useState(true),[error,setError]=useState<string>(),[reload,setReload]=useState(0);
 const [selection,setSelection]=useState<SheinImportSelection>(()=>({...emptySelection(),title:candidate.content.title.length>0})),[preview,setPreview]=useState<SupplyTargetInput>(),[previewing,setPreviewing]=useState(false),[conflictCleared,setConflictCleared]=useState(false);
 const epoch=useRef(0),abort=useRef<AbortController|null>(null);
 const cancelPreview=useCallback(()=>{epoch.current++;abort.current?.abort()},[]);
 const conflict=command.error==="REVISION_CONFLICT"&&!conflictCleared||error==="REVISION_CONFLICT";
 const locked=!canManage||loading||command.busy||!!command.pending||!command.ready||!!receipt||conflict;
 const currentTarget=receipt??base;
 const platformHref=localTrial?completionDraftHref(detail.source.id,detail.source.preparationId,detail.source.collectionItemId):listingStageHref(error==="NOT_FOUND"||currentTarget?.result.ready_for_upload?"waiting":"missing",{preparation:detail.source.preparationId,store:storeId,mode:"platform"});
 useEffect(()=>{const c=new AbortController();let live=true;
  void (async()=>{let target:SupplyTarget;
   try{target=reload===0&&initialBase?initialBase:await readSupplyTarget(scope,detail.source.id,storeId,c.signal)}catch(e){
    if(!localTrial||!canManage||!(e instanceof SupplyAPIError)||e.code!=="NOT_FOUND")throw e;
    const rule=await supplyRules(scope,{sourceId:detail.source.id,storeId,expectedRevision:0,effectiveVersion:detail.source.source.version,draft:initialListingDraft(detail)},c.signal);
    if(!rule.initialInput?.localTrial)throw new Error("Local bootstrap missing");
    if(live){setBootstrap(rule.initialInput);setRules(rule)}return;
   }
   if(live)setBootstrap(undefined);if(JSON.stringify(target.source)!==JSON.stringify(detail.source))throw new Error("Baseline differs");
   const rule=canManage?await supplyRules(scope,{sourceId:detail.source.id,storeId,expectedRevision:target.revision,effectiveVersion:target.effectiveVersion,...target.applyReceiptId?{applyReceiptId:target.applyReceiptId}:{},draft:target.input.draft},c.signal):undefined;
   if(live){setBase(target);setRules(rule)}
  })().catch(e=>{if(live)setError(failure(e))}).finally(()=>{if(live)setLoading(false)});return()=>{live=false;c.abort();cancelPreview()};
 },[scope,detail,candidate,storeId,initialBase,canManage,reload,cancelPreview,localTrial]);
 function change(next:SheinImportSelection){epoch.current++;abort.current?.abort();setPreviewing(false);setPreview(undefined);setSelection(next);setError(undefined)}
 async function prepare(){if(locked||!base||!rules||previewing)return;const mine=++epoch.current,c=new AbortController();abort.current=c;setPreviewing(true);setPreview(undefined);setError(undefined);
  try{const result=await previewSheinImport(scope,{sourceId:detail.source.id,baseRecordId:base.id,completionDraft:{recordId:candidate.id,revision:candidate.revision},selection},c.signal);if(epoch.current===mine)setPreview(result.input)}catch(e){if(epoch.current===mine)setError(failure(e))}finally{if(epoch.current===mine)setPreviewing(false)}
 }
 function reread(){cancelPreview();setLoading(true);setError(undefined);setBase(undefined);setBootstrap(undefined);setRules(undefined);setSelection({...emptySelection(),title:candidate.content.title.length>0});setPreviewing(false);setPreview(undefined);setConflictCleared(true);resetReceipt();setReload(n=>n+1)}
 const attrs=rules?.rules.attributes.attribute_infos.filter(a=>a.attribute_is_show===1&&a.attribute_status!==null&&a.attribute_status!==1&&(a.attribute_type===3||a.attribute_type===4)&&a.data_dimension===1&&a.attribute_mode!==null&&a.attribute_mode>=0&&a.attribute_mode<=4)??[];
 const targets=base?.input.draft.product.skc_list.flatMap((skc,i)=>skc.sku_list.map((sku,j)=>({key:`${i}:${j}`,label:`SKC ${i+1} / SKU ${j+1} · ${sku.supplier_sku||"未填写编码"} · ${sku.sale_attribute_list.map(a=>`${a.attribute_id}:${a.attribute_value_id??a.attribute_extra_value??""}`).join(" / ")}`})))??[];
 const warehouses=rules?.rules.application_type==="fully_managed"||rules?.rules.warehouses.length===0?[{id:"",label:"无仓总库存"}]:(rules?.rules.warehouses.filter(w=>w.warehouseType===1&&w.saleCountryList.includes("US")).map(w=>({id:w.warehouseCode,label:w.warehouseName}))??[]);
 const currency=rules?.rules.application_type==="self_operated"?"USD":rules?.rules.fill.currency;
 const validSelection=(selection.title||selection.description||selection.attributes.length>0||selection.skus.length>0)&&selection.attributes.every(row=>attrs.some(a=>a.attribute_id===row.attributeId&&(a.attribute_mode===0||row.optionId!==undefined)))&&selection.skus.every(row=>(row.price||row.stock)&&(!row.stock||warehouses.some(w=>w.id===row.warehouseId)));
 const changes: {label:string;before:unknown;after:unknown}[]=[];
 if(base&&preview?.sheinImport){const before=base.input.draft.product,after=preview.draft.product,chosen=preview.sheinImport.selection;
  if(chosen.title)changes.push({label:"英文标题",before:before.multi_language_name_list.filter(v=>v.language==="en"),after:after.multi_language_name_list.filter(v=>v.language==="en")});if(chosen.description)changes.push({label:"英文描述",before:before.multi_language_desc_list?.filter(v=>v.language==="en"),after:after.multi_language_desc_list?.filter(v=>v.language==="en")});
  for(const row of chosen.attributes)changes.push({label:`商品属性 ${row.attributeId}`,before:before.product_attribute_list.filter(v=>v.attribute_id===row.attributeId),after:after.product_attribute_list.filter(v=>v.attribute_id===row.attributeId)});
  for(const row of chosen.skus){const b=before.skc_list[row.skcIndex].sku_list[row.skuIndex],a=after.skc_list[row.skcIndex].sku_list[row.skuIndex],label=`SKC ${row.skcIndex+1} / SKU ${row.skuIndex+1}`;if(row.price)changes.push({label:`${label} ${rules?.rules.application_type==="self_operated"?"售价":"供货价"}`,before:rules?.rules.application_type==="self_operated"?b.price_info_list:b.cost_info,after:rules?.rules.application_type==="self_operated"?a.price_info_list:a.cost_info});if(row.stock)changes.push({label:`${label} 库存（保留其他仓）`,before:b.stock_info_list,after:a.stock_info_list})}
 }
 return <div className="space-y-5">{localTrial?<Card className="space-y-3 p-5"><p className="font-semibold">本地试用 · 合成规则 · 不可发布</p><p className="text-sm text-muted-foreground">同一份草稿保留所有真实 SKU；原商品、R1 和图片保持不变，价格不自动换汇，平台图片仍待批准。</p><Button variant="outline" disabled={loading||command.busy||!!command.pending} onClick={reread}>重新读取目标草稿</Button></Card>:null}{bootstrap&&!loading?<Card className="space-y-3 p-5"><h2 className="font-semibold">创建基础平台草稿</h2><p>将原商品的三条 SKU 带入同一份本地草稿，库存和价格暂不填写。下一步再选择 R1 的文字和明确库存。</p><Button disabled={locked||!!receipt} onClick={()=>command.execute("save-target",bootstrap)}>确认创建基础草稿</Button></Card>:null}{loading?<ConsoleState kind="loading" title="正在读取目标草稿与当前店铺规则"/>:null}{error?<Card className="space-y-3 p-5" role="alert"><p>{error==="REVISION_CONFLICT"?"目标版本或规则已变化，请重新读取并重新预览。":error==="NOT_FOUND"?"此店铺尚无已保存的平台草稿，请先准备分类、SKU 和图片并保存。":error==="NOT_READY"?"映射值与当前币种、仓库或属性规则不匹配，请调整选择后重新预览。":"当前目标草稿或规则不可用，请检查权限和店铺配置后重新读取。"}</p><Button asChild variant="outline"><Link href={platformHref}>{localTrial?"返回候选草稿":"前往平台草稿"}</Link></Button></Card>:null}{conflict&&command.error?<p role="alert" className="text-destructive">目标版本或规则已变化，请重新读取并重新预览。</p>:null}
  {base?<><Card className="space-y-2 p-5"><h2 className="font-semibold">目标平台草稿 R{base.revision}</h2><Link className="text-sm text-primary underline" href={platformHref}>{localTrial?"返回候选草稿":"返回平台草稿"}</Link><p className="text-sm text-muted-foreground">目标有效商品 V{base.effectiveVersion} · 分类 {base.input.draft.product.category_id} · {rules?.rules.application_type==="self_operated"?"自营零售价":rules?.rules.application_type==="semi_managed"?"半托管供货价":rules?.rules.application_type==="fully_managed"?"全托管供货价":"尚未读取规则"} {currency??"币种未配置"}</p><><Table aria-label="已保存的平台草稿 SKU"><TableHeader><TableRow><TableHead>已保存 SKU</TableHead><TableHead>颜色组</TableHead><TableHead>库存</TableHead></TableRow></TableHeader><TableBody>{base.input.draft.product.skc_list.flatMap((group,i)=>group.sku_list.map((sku,j)=><TableRow key={`${i}:${j}`}><TableCell>{sku.supplier_sku}</TableCell><TableCell>{i+1}</TableCell><TableCell>{sku.stock_info_list.length?sku.stock_info_list.map(stock=>`${stock.inventory_num}（${stock.supplier_warehouse_name||stock.supplier_warehouse_id||"总库存"}）`).join(" / "):"未填写"}</TableCell></TableRow>))}</TableBody></Table><p className="text-sm text-muted-foreground">平台图片待批准；原商品图库和图片归属保持不变。</p></></Card>
   {familyId&&!salesMode?<ColorSplitPanel onOpenChange={setSplitMode} scope={scope} detail={detail} candidate={candidate} base={base} rules={rules} canManage={canManage} familyId={familyId}/>:null}
   {!splitMode&&rules?.rules.application_type==="self_operated"&&!base.input.colorPartition?<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={locked||previewing} onClick={()=>{cancelPreview();setPreview(undefined);setSalesMode(v=>!v)}}>{salesMode?"返回文字与数值带入":"映射颜色与销售规格"}</Button></div>:null}
   {salesMode&&rules&&!splitMode?<SheinSalesPanel key={base.id} scope={scope} detail={detail} candidate={candidate} base={base} rules={rules} locked={locked} execute={input=>{setConflictCleared(false);void command.execute("save-target",input)}} onRefresh={reread} refreshBlocked={command.busy||!!command.pending}/>:null}
   <div hidden={splitMode||salesMode}><fieldset disabled={locked||previewing||!rules} className="space-y-5 disabled:opacity-70"><Card className="space-y-3 p-5"><h2 className="font-semibold">文字</h2><label className="flex gap-2"><input type="checkbox" aria-label="带入标题" checked={selection.title} onChange={e=>change({...selection,title:e.target.checked})}/>带入英文标题</label><p className="whitespace-pre-wrap break-words text-sm">{candidate.content.title||"（空标题）"}</p><label className="flex gap-2"><input type="checkbox" aria-label="带入描述" checked={selection.description} onChange={e=>change({...selection,description:e.target.checked})}/>带入英文描述</label><DescriptionView value={candidate.content.description} format={candidate.content.descriptionFormat} source/>{candidate.content.descriptionFormat?<div className="space-y-2 rounded-md bg-muted p-3 text-sm"><p>平台仅带入文字，排版、链接地址和描述插图不会复制。原富文本保留在候选草稿。</p><p className="whitespace-pre-wrap break-words">{descriptionPlainText(candidate.content.description,candidate.content.descriptionFormat)||"（空描述）"}</p></div>:null}</Card>
    <Card className="space-y-4 p-5"><h2 className="font-semibold">商品属性映射</h2><p className="text-sm text-muted-foreground">选择当前店铺的 SPU 属性与已有值；未映射的候选跳过，目标原属性保留。同一目标属性的全部旧值会被选中值替换。</p>{candidate.content.structured?.attributes.map((a,index)=>{const row=selection.attributes.find(v=>v.sourceIndex===index),attribute=attrs.find(v=>v.attribute_id===row?.attributeId);return <div key={index} className="grid gap-3 rounded-lg border p-3 md:grid-cols-3"><p className="break-words text-sm">{a.name}：{a.value||"（空值）"}</p><Select aria-label={`候选属性 ${index+1} 的目标`} value={row?.attributeId??""} onChange={e=>change({...selection,attributes:[...selection.attributes.filter(v=>v.sourceIndex!==index),...e.target.value?[{sourceIndex:index,attributeId:Number(e.target.value)}]:[]]})}><option value="">跳过此属性</option>{attrs.map(a=><option disabled={selection.attributes.some(v=>v.sourceIndex!==index&&v.attributeId===a.attribute_id)} key={a.attribute_id} value={a.attribute_id}>{a.attribute_name} · {a.attribute_id}</option>)}</Select>{attribute&&attribute.attribute_mode!==0?<Select aria-label={`候选属性 ${index+1} 的平台值`} value={row?.optionId??""} onChange={e=>change({...selection,attributes:selection.attributes.map(v=>v.sourceIndex===index?{sourceIndex:index,attributeId:attribute.attribute_id,...e.target.value?{optionId:Number(e.target.value)}:{}}:v)})}><option value="">选择平台值</option>{attribute.value_info_list.filter(v=>v.is_show===1).map(v=><option key={v.attribute_value_id} value={v.attribute_value_id}>{v.attribute_value}</option>)}</Select>:attribute?<p className="text-sm">使用候选原值：{a.value}</p>:null}</div>})}{!candidate.content.structured?.attributes.length?<p className="text-sm text-muted-foreground">此版本没有已保存的候选属性。</p>:null}</Card>
    <Card className="overflow-hidden"><div className="space-y-2 p-5"><h2 className="font-semibold">SKU 映射与取值</h2><p className="text-sm text-muted-foreground">每个来源和目标各选一次，不新增 SKU。未选项保留；未填不能带入。价格不换算或舍入；库存选择一个仓库，不分摊。</p></div><Table className="min-w-[900px]"><TableHeader><TableRow><TableHead>固定来源 SKU</TableHead><TableHead>目标 SKU</TableHead><TableHead>价格</TableHead><TableHead>库存</TableHead></TableRow></TableHeader><TableBody>{candidate.content.structured?.variants.map((v,index)=>{const source=detail.product.variants?.[v.sourceIndex],row=selection.skus.find(v=>v.sourceIndex===index);const patch=(fields:Partial<SheinImportSelection["skus"][number]>)=>{if(row)change({...selection,skus:selection.skus.map(v=>v.sourceIndex===index?{...v,...fields}:v)})};return <TableRow key={index}><TableCell className="max-w-64 whitespace-normal"><p>SKU {index+1} · {source?.sku||source?.title||"未填写编码"}</p><p className="text-xs text-muted-foreground">{source?.attributes?.map(a=>`${a.name}：${a.value}`).join(" / ")}</p></TableCell><TableCell><Select aria-label={`来源 SKU ${index+1} 的目标`} value={row?`${row.skcIndex}:${row.skuIndex}`:""} onChange={e=>{const [skcIndex,skuIndex]=e.target.value.split(":").map(Number);change({...selection,skus:[...selection.skus.filter(v=>v.sourceIndex!==index),...e.target.value?[{sourceIndex:index,skcIndex,skuIndex,price:false,stock:false,warehouseId:""}]:[]]})}}><option value="">跳过此 SKU</option>{targets.map(t=><option disabled={selection.skus.some(v=>v.sourceIndex!==index&&`${v.skcIndex}:${v.skuIndex}`===t.key)} value={t.key} key={t.key}>{t.label}</option>)}</Select></TableCell><TableCell><p>{v.price?`${v.price.amount} ${v.price.currency}`:"未填写"}</p><label className="flex gap-2"><input type="checkbox" aria-label={`带入价格 SKU ${index+1}`} disabled={!row||!v.price||v.price.currency!==currency} checked={row?.price??false} onChange={e=>patch({price:e.target.checked})}/>带入价格</label>{v.price&&v.price.currency!==currency?<p className="text-xs text-destructive">需要 {currency??"已配置的币种"}</p>:null}</TableCell><TableCell><p>{v.stock===null?"未填写":v.stock}</p><label className="flex gap-2"><input type="checkbox" aria-label={`带入库存 SKU ${index+1}`} disabled={!row||v.stock===null||v.stock>99999} checked={row?.stock??false} onChange={e=>patch({stock:e.target.checked,warehouseId:""})}/>带入库存</label>{row?.stock?<Select aria-label={`库存仓库 SKU ${index+1}`} value={row.warehouseId||"__none"} onChange={e=>patch({warehouseId:e.target.value==="__none"?"":e.target.value})}><option value="__none">{warehouses.some(w=>!w.id)?"无仓总库存":"请选择仓库"}</option>{warehouses.filter(w=>w.id).map(w=><option value={w.id} key={w.id}>{w.label}</option>)}</Select>:null}</TableCell></TableRow>})}</TableBody></Table>{!candidate.content.structured?.variants.length?<p className="p-5 text-sm text-muted-foreground">此版本没有已保存的候选 SKU 资料。</p>:null}</Card>
   </fieldset></div></>:null}<section hidden={splitMode||salesMode}>
  <div className="flex flex-wrap gap-3"><Button disabled={locked||previewing||!validSelection||!base||!rules||!!error&&error!=="NOT_READY"} onClick={()=>void prepare()}>{previewing?"正在生成预览":"预览带入结果"}</Button><Button variant="outline" disabled={command.busy||!!command.pending||loading} onClick={reread}>重新读取目标版本</Button></div>
  {preview?<Card className="overflow-hidden"><div className="space-y-2 p-5"><h2 className="font-semibold">本次覆盖预览</h2><p className="text-sm text-muted-foreground">候选 R{preview.sheinImport?.completionDraft.revision} → Target R{preview.expectedRevision+1}。只覆盖以下字段；其他语言、属性、仓库、图片、分类、品牌、规格和包装保持原样。保存后继续使用原平台校验，不代表可发布。</p></div><Table><TableHeader><TableRow><TableHead>字段</TableHead><TableHead>保存前</TableHead><TableHead>确认后</TableHead></TableRow></TableHeader><TableBody>{changes.map((row,i)=><TableRow key={i}><TableCell>{row.label}</TableCell><TableCell className="max-w-96 whitespace-pre-wrap break-all align-top">{display(row.before)}</TableCell><TableCell className="max-w-96 whitespace-pre-wrap break-all align-top">{display(row.after)}</TableCell></TableRow>)}</TableBody></Table></Card>:null}
  <Button disabled={locked||previewing||!preview} onClick={()=>{if(preview&&!locked){setConflictCleared(false);void command.execute("save-target",preview)}}}>确认保存为新平台草稿版本</Button></section>
 </div>;
}
