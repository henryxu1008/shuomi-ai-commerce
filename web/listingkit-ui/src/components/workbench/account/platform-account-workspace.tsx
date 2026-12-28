"use client";

import {useId,useRef,useState,type ReactNode,type RefObject} from "react";
import Link from "next/link";
import {ArrowLeft, ArrowRight, Box, Check, ChevronDown, Plus, Search, Settings2, TestTube2, Unplug, X} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {AccountDialog} from "./account-dialog";
import {PlatformAccountName,type PlatformAccountNameOptions} from "./platform-account-name";
import {ProviderFirstUseStatus} from "./provider-first-use-status";
import {ProviderMark} from "./common-model-providers";
import {ModelCategoryFilter,abilityLabel,matchesCategory,type ModelCategory} from "./model-category";
import {channelTemplate} from "@/lib/contracts/channel-credentials";
import {documentedProviderServices} from "@/lib/contracts/provider-services";
import {ServiceSummary} from "./provider-directory";
import {textRegistrationOnlyNotice} from "./provider-models";
import {StatePill} from "./model-workspace";
import css from "./platform-provider-detail.module.css";
import {PreferencesForm} from "./platform-model-preferences-form";
import {platformModelServicesPath,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";
import styles from "./provider-model-workspace.module.css";
import platform from "./platform-model-workspace.module.css";

type Channel={id:string;label:string;template?:string;endpoint?:string;enabled:boolean;hasKey:boolean};
type AccountModel={name:string;abilities?:readonly string[];status?:string;byAbility?:boolean;verified:boolean;textProbeVerified?:boolean;hasPrice:boolean;count:number;draftOnly?:true;verify?:boolean;bailianDraft?:true;accountVersionChanged?:boolean};
type Props={
 channels:Channel[];current:Channel;models:AccountModel[];
 category?:ModelCategory;onCategoryChange?:(value:ModelCategory)=>void;
 busy:boolean;directory:ReactNode;accountCheck:ReactNode;toolbarCheck?:ReactNode;canVerify:boolean;canConfigure:boolean;
 accountManagement:{canWrite:boolean;onRotate?:()=>void;onDisable?:()=>void;nameEditor?:PlatformAccountNameOptions};
 services?:ReactNode;imageOnly?:boolean;onAccountList?:()=>void;renderPreferences?:(model:string)=>ReactNode;
 headingRef:(node:HTMLHeadingElement|null)=>void;
 selectedModel?:string;onSelectModel:(model:string)=>void;
 renderPrice:(model:string)=>ReactNode;
 renderEnterpriseAccess?:(model:string)=>ReactNode;
 renderAbilities?:(model:string,body:ReactNode,heading:ReactNode)=>ReactNode;
 renderDirectTest?:(model:AccountModel)=>ReactNode;textTests?:boolean;
 onSwitch:(channel:string)=>void;onAdd?:()=>void;addLabel?:string;addHint?:string;listHeading?:RefObject<HTMLHeadingElement|null>;
 onConfigure?:(model:string)=>void;onCompleteRegistration?:(model:string)=>void;priceHref?:string;verification?:ReactNode;verificationModel?:string;renderLocalModelCheck?:(model:AccountModel,actions:{register?:()=>void;reviewPrice?:()=>void;hasProbeEntry:boolean})=>ReactNode;renderTextProbe?:(model:string)=>ReactNode;renderOrdinaryChatProbe?:(model:string)=>ReactNode;renderTestStatus?:(model:string)=>ReactNode;
 storageOnly:boolean;setup:boolean;detail:boolean;
 bailianDrafts?:{available:boolean;unavailable:boolean;directoryAvailable?:boolean};
 firstUse?:{directoryAvailable:boolean};
};
function state(channel:Channel){
 return !channel.enabled?"已停用":channel.hasKey?"密钥已保存":"尚未保存密钥";
}
export function PlatformAccountWorkspace({channels,current,models,category="all",onCategoryChange,busy,directory,accountCheck,toolbarCheck,accountManagement,canVerify,canConfigure,textTests,renderEnterpriseAccess,renderAbilities=(_model,body)=>body,
 onSwitch,onAdd,addLabel,addHint,listHeading,renderDirectTest,onConfigure,onCompleteRegistration,priceHref,verification,verificationModel,renderLocalModelCheck,renderTextProbe,renderOrdinaryChatProbe,renderTestStatus,storageOnly,setup,detail,services,imageOnly,headingRef,selectedModel,onSelectModel,renderPrice,bailianDrafts,firstUse,onAccountList,renderPreferences}:Props) {
 const Heading=detail?"h2":"h3";
 const overviewHref=withPlatformServiceType(platformModelServicesPath,category);
 const [diagnostic,setDiagnostic]=useState<string>();const testTrigger=useRef<HTMLButtonElement>(null),testStatusID=useId();
 const [choose,setChoose]=useState(false);
 const [filter,setFilter]=useState("");
 const [modelQuery,setModelQuery]=useState("");
 const modelInput=useRef<HTMLInputElement>(null);
 const query=modelQuery.trim().toLowerCase();
 const matching=models.filter(item=>matchesCategory(item.abilities,category));
 const visibleModels=matching.filter(item=>item.name.toLowerCase().includes(query));
 const [accountOpen,setAccountOpen]=useState(false);
 const accountTrigger=useRef<HTMLButtonElement>(null);
 const selection=matching.find(item=>item.name===selectedModel)??visibleModels[0];
 const enterpriseAccess=selection&&renderEnterpriseAccess?.(selection.name);
 const textProbe=selection?renderTextProbe?.(selection.name):null;
 const ordinaryProbe=selection?renderOrdinaryChatProbe?.(selection.name):null;
 const accountVerification=selection?.name===verificationModel&&canConfigure&&selection?.verify?verification:null;
 const hasRealProbe=!!(textProbe||ordinaryProbe||accountVerification);
 const options=channels.filter(item=>item.label.toLowerCase().includes(filter.toLowerCase().trim()));
 const template=channelTemplate.safeParse(current.template);
 const accountProfile=template.success?documentedProviderServices(template.data):undefined;
 const canUse=current.enabled&&current.hasKey&&!storageOnly;
 const bailianSetup=current.template==="platform-bailian-text-setup-v1";
 function pick() {
  setFilter("");setChoose(true);
 }
 function status(model:AccountModel){
  if(current.enabled&&current.hasKey&&category!=="all"&&category!=="text")return "查看能力和开放范围";
  if(model.status)return model.status;
  return model.bailianDraft&&!textTests?"已登记，未测试":!current.enabled?"渠道已停用":model.draftOnly?"已登记 · 未开放":!current.hasKey?"待补密钥":model.count?"已开放 "+model.count+" 家":
   model.textProbeVerified&&!model.verified?"文字已核验 · 未开放":model.verify===true&&!model.verified?"已登记 · 待核验":!model.hasPrice?"待关联参考价":(model.verify??canVerify)&&!model.verified?"用量待核对":"未开放";
 }
 const showFirstUse=!!firstUse&&current.enabled&&current.hasKey&&!imageOnly&&category==="all";
 const needsRegistration=showFirstUse&&!models.length&&!!onAdd;
 const canSetPrice=showFirstUse&&!!selection&&!enterpriseAccess&&!selection.draftOnly&&!selection.hasPrice&&!!onConfigure;
 const canComplete=showFirstUse&&!!selection?.draftOnly&&!selection.bailianDraft&&!!onCompleteRegistration;
 const modelStatus=bailianDrafts?.unavailable?"暂时无法读取型号":
  !selection?models.length?"请调整搜索条件":"尚未添加型号":selection.status?selection.name+" · "+selection.status:selection.verified?selection.name+" · 已核验":
  selection.textProbeVerified?selection.name+" · 文字已核验，业务用途待核验":selection.name+" · 已登记，未核验";
 const usageStatus=bailianDrafts?.unavailable?"暂时无法确认企业开放状态":selection?.byAbility?"各项能力分别设置开放企业":
  selection?.count?"已设置向 "+selection.count+" 家企业开放":"尚未向企业开放";
 const next=needsRegistration?<Button type="button" disabled={busy} onClick={onAdd}>
   {firstUse?.directoryAvailable?"从提供方加载型号":"添加型号"}</Button>:
  canComplete?<Button type="button" disabled={busy||!canUse} onClick={()=>onCompleteRegistration?.(selection!.name)}>补全型号设置</Button>:
  canSetPrice?<Button type="button" disabled={busy||!canUse} onClick={()=>onConfigure?.(selection!.name)}>设置参考价</Button>:
  bailianDrafts?.unavailable?"暂时无法读取型号，请刷新后再试。":
  selection?.byAbility?"在型号详情查看测试、参考价和开放范围。测试不会自动开放。":
  selection&&textTests&&textRegistrationOnlyNotice(current.template)?"当前仅可查看和登记文本型号。":
  selection&&textTests&&enterpriseAccess?"在型号详情查看测试、参考价和开放范围。测试不会自动开放。":
  selection&&textTests?"在型号详情测试文字回复。测试不会向企业开放。":
  selection?.bailianDraft?"已保存型号草稿；当前没有可执行的连接测试。":
  !selection?addHint??"当前账号不能添加型号；请核对渠道权限。":
  selection.verified?"可在型号详情核对价格和企业开放范围。":
  textProbe||ordinaryProbe?"可在型号详情进行连接测试；测试不会向企业开放。":
  "查看型号详情，核对用途和参考价；保存账号不会启用型号。";
 return <div className={styles.workspace}>
  <header className={css.titleLine}><div><h1 ref={headingRef} tabIndex={-1} className={css.pageTitle}>提供方模型</h1>
    <p>添加型号后，按需要测试各项能力。核对通过后，可直接在型号详情设置开放企业。</p></div>
    <div className={css.actions}>
     {onAccountList&&<Button type="button" variant="outline" size="sm" disabled={busy} onClick={onAccountList}>返回提供方账号</Button>}
     <Button asChild variant="ghost" size="sm"><Link href={overviewHref} prefetch={false}><ArrowLeft size={15} aria-hidden/>返回型号列表</Link></Button>
    </div>
   </header>
  <Card className={styles.toolbar+" "+css.accountBar}>
   <div className={styles.selector}><ProviderMark template={current.template} size={30}/><div>
    <div className={css.accountName}><Heading className={platform.name}><button type="button" className={platform.pick} title="切换平台渠道" aria-pressed="true" aria-haspopup="dialog" disabled={busy} onClick={pick}>{current.label}<ChevronDown aria-hidden size={15}/></button></Heading>
    <button ref={accountTrigger} type="button" title="管理账号" aria-label="管理账号" aria-haspopup="dialog" disabled={busy} onClick={()=>setAccountOpen(true)}><Settings2 size={15} aria-hidden/></button></div>
    <p>{imageOnly?"图片模型":storageOnly?(bailianSetup?"文本模型":"服务账号"):"提供方账号"}{current.endpoint?" · "+current.endpoint.replace(/^https?:\/\//,""):""}</p>
   </div></div>
   <div className={css.actions}><StatePill attention={!current.enabled||!current.hasKey}>{textTests||!current.enabled||!current.hasKey?state(current):
    enterpriseAccess?models.some(m=>m.verified)?"已有型号通过测试":"按型号测试":"连接未测试"}</StatePill>
    <div className={css.localCheck}>{toolbarCheck??<Button type="button" variant="outline" disabled title="此账号没有连接配置检查入口"><Unplug size={15} aria-hidden/>核对连接设置</Button>}</div><div className={css.directorySlot}>{directory}</div></div>
  </Card>
  {accountOpen&&<AccountDialog title="账号管理" className={platform.accountManagementFrame} returnFocusRef={accountTrigger} onClose={()=>setAccountOpen(false)}>
   <div className={platform.accountManagement}>
    <dl className={platform.facts}>
     <div><dt>账号名称</dt><dd>{current.label}</dd></div>
     <div><dt>账号状态</dt><dd>{current.enabled?"已启用":"已停用"}</dd></div>
     <div><dt>密钥状态</dt><dd>{current.hasKey?"已保存":"尚未保存"}</dd></div>
     {current.endpoint&&<div className={platform.managementAddress}><dt>服务地址</dt><dd>{current.endpoint}</dd></div>}
    </dl>
    {accountManagement.nameEditor&&<PlatformAccountName {...accountManagement.nameEditor}/>}
    {!accountManagement.canWrite?<p>当前只能查看账号，不能修改资料、换密钥或停用。</p>:
      !accountManagement.onRotate?<p>当前账号未开放密钥更新。已保存的账号和型号会保留。</p>:
      !current.enabled?<p>重新启用需要填写密钥。原有型号和企业开放范围会保留，启用后可能恢复使用。</p>:null}
    <div className={styles.settingActions}>
     {accountManagement.onRotate&&<Button type="button" disabled={busy} onClick={()=>{setAccountOpen(false);accountManagement.onRotate?.()}}>
      {current.enabled?"更换服务密钥":"重新启用（需填写密钥）"}</Button>}
     {accountManagement.onDisable&&<Button type="button" variant="outline" disabled={busy} onClick={()=>{setAccountOpen(false);accountManagement.onDisable?.()}}>停用渠道</Button>}
    </div>
    {accountCheck}
    {accountProfile&&<details><summary>提供方公开服务类型</summary><ServiceSummary profile={accountProfile}/></details>}
   </div>
  </AccountDialog>}
  {choose&&<AccountDialog title="切换平台渠道" onClose={()=>setChoose(false)}>
   <div className={platform.switcher}>
    <input aria-label="查找平台渠道" placeholder="查找平台渠道" type="search"
     value={filter} onChange={event=>setFilter(event.currentTarget.value)}/>
    {options.map(item=><button type="button" key={item.id} aria-pressed={item.id===current.id}
     disabled={busy} onClick={()=>{setChoose(false);onSwitch(item.id)}}>
     <ProviderMark template={item.template} size={23}/><span>{item.label}<small>{state(item)}</small></span>
     {item.id===current.id&&<Check size={16} aria-hidden/>}
    </button>)}
    {!options.length&&<p role="status">没有找到匹配的渠道。</p>}{onAccountList&&<Button type="button" variant="outline" onClick={onAccountList}>管理平台渠道</Button>}
   </div>
  </AccountDialog>}
  {showFirstUse&&<ProviderFirstUseStatus modelStatus={modelStatus} usageStatus={usageStatus} next={next}/>}
  {imageOnly&&services}
  {!imageOnly&&onCategoryChange&&<ModelCategoryFilter value={category} onChange={onCategoryChange} items={models.map(m=>m.abilities??[])}/>}
  {!imageOnly&&<div className={styles.split}>
   <aside className={styles.left}>
    <Card className={styles.list}>
     <div className={platform.line}>
      <h2 ref={listHeading} tabIndex={-1}>已添加 <small className={platform.count}>{matching.length}</small></h2>
      {onAdd&&!needsRegistration&&<Button size="sm" variant="ghost" disabled={busy} onClick={onAdd}>
       <Plus size={15} aria-hidden/>{addLabel??"添加型号"}</Button>}
     </div>
     {!models.length&&<p>{bailianSetup?"尚未添加型号。":storageOnly?"暂无可用型号":"尚未添加型号。"}</p>}
     {addHint&&<p>{addHint}</p>}
     {(models.length>4||modelQuery)&&<div className={css.modelSearch}>
      <Search size={15} aria-hidden/>
      <input ref={modelInput} type="search" aria-label="查找已添加模型" placeholder="查找已添加模型" value={modelQuery}
       onChange={event=>setModelQuery(event.currentTarget.value)}/>
      {modelQuery&&<button type="button" aria-label="清空型号搜索" onClick={()=>{setModelQuery("");modelInput.current?.focus()}}>
       <X size={15} aria-hidden/>
      </button>}
     </div>}
     {!!models.length&&!visibleModels.length&&<p role="status">{matching.length?"没有匹配的型号。":"该分类暂无已添加型号。"}</p>}
     <div className={css.listScroller} role="group" aria-label="已添加的型号">{visibleModels.map(model=><button type="button" key={model.name} aria-pressed={selection===model}
      className={platform.option} onClick={()=>onSelectModel(model.name)}>
      <Box size={17} aria-hidden/><span><strong>{model.name}</strong>
       {onCategoryChange&&status(model)!==abilityLabel(model.abilities)&&<small>{abilityLabel(model.abilities)}</small>}
       <small>{status(model)}</small></span>
      {selection===model&&<Check aria-hidden size={15}/>}
     </button>)}</div>
    </Card>
   </aside>
   <div className={styles.left}>
    <Card className={styles.detail}>
     {selection?renderAbilities(selection.name,<><header className={css.detailHead}><div><h2>{selection.name}</h2>
      {selection.status?<p>{selection.status}</p>:(selection.verified||selection.textProbeVerified)&&<p>{selection.verified?"业务用途已核验":"文字与用量已核验"}</p>}</div>
      {renderDirectTest?.(selection)??<>
      <Button ref={testTrigger} size="sm" variant="outline" type="button" aria-haspopup="dialog" aria-describedby={testStatusID}
       disabled={busy||(!hasRealProbe&&!renderLocalModelCheck)}
       title="查看此型号的检查和测试；打开不会请求提供方" onClick={()=>setDiagnostic(selection.name)}><TestTube2 size={15} aria-hidden/>测试模型</Button>
      <p role="status" id={testStatusID} className={css.modelTestStatus}>
       {!current.enabled?"渠道已停用，不能调用模型。":!current.hasKey?"尚未保存密钥，不能调用模型。":
        renderTestStatus?.(selection.name)??(hasRealProbe?"打开查看此型号的测试条件。":
         selection.draftOnly?"此型号只有登记草稿，暂不能调用测试。":"此型号暂未开放调用测试。")}
      </p>
      </>}
      {textTests&&hasRealProbe&&<Button ref={testTrigger} size="sm" variant="link" type="button" aria-haspopup="dialog"
       disabled={busy} onClick={()=>setDiagnostic(selection.name)}>核对用量与用途</Button>}
      </header>
      <section className={css.priceFoot}><div>{!!selection.count&&<strong>已设置向 {selection.count} 家企业开放</strong>}
       <strong>{renderPrice(selection.name)??(enterpriseAccess?"待自动关联参考价":"待定价")}</strong>
       {enterpriseAccess??
        <p>{selection.bailianDraft&&!textTests?"只登记在当前百炼账号；未调用提供方，未向企业开放。":selection.draftOnly?"仅登记型号，尚不能向企业开放。":"核对该型号的参考价和用量后，才能向企业开放。"}</p>}</div>
       {enterpriseAccess?null:selection.draftOnly&&onCompleteRegistration&&!selection.bailianDraft&&!canComplete?<Button type="button" variant="outline" disabled={busy||!canUse} onClick={()=>onCompleteRegistration(selection.name)}>补全型号设置</Button>:
       !selection.draftOnly&&onConfigure&&!canSetPrice?<Button type="button" variant="outline" disabled={busy||!canUse} onClick={()=>onConfigure(selection.name)}>价格与企业开放 <ArrowRight size={15} aria-hidden/></Button>:
       priceHref&&selection===models[0]&&!selection.draftOnly?<Button type="button" variant="outline" asChild><Link href={priceHref} prefetch={false}>价格与企业开放 <ArrowRight size={15} aria-hidden/></Link></Button>:
        <span className={css.note}>{selection.draftOnly?"完成型号登记后再设置价格与企业开放。":"此型号没有可用的价格与企业开放操作。"}</span>}</section>
      {renderPreferences?.(selection.name)??<PreferencesForm model={selection.name} unavailable="此型号没有可保存的独立登记记录。"/>}
      {diagnostic===selection.name&&<AccountDialog returnFocusRef={testTrigger} className={css.modelTestDialog} title={"测试模型 · "+selection.name} onClose={()=>setDiagnostic(undefined)}>
       <p className={css.diagnosticAccount}>服务账号：{current.label}</p>
       {hasRealProbe&&<div className={css.diagnosticBody}>{textProbe}{ordinaryProbe}{accountVerification}</div>}
       {renderLocalModelCheck?.(selection,{
        hasProbeEntry:hasRealProbe,
        register:selection.draftOnly&&!selection.bailianDraft&&canUse&&onCompleteRegistration?()=>{setDiagnostic(undefined);onCompleteRegistration(selection.name);}:undefined,
        reviewPrice:!selection.draftOnly&&!selection.hasPrice&&canUse&&onConfigure?()=>{setDiagnostic(undefined);onConfigure(selection.name);}:undefined,
       })}
       {!hasRealProbe&&!renderLocalModelCheck&&<p>当前型号没有可执行的调用测试。</p>}</AccountDialog>}
     </>,<header className={css.detailHead}><h2>{selection.name}</h2></header>):<div className={platform.note}><h2>型号详情</h2><p>{matching.length?"请调整搜索条件查看已添加型号。":models.length?"请切换分类查看其他已添加型号。":bailianDrafts?.unavailable?"暂时无法读取已登记的百炼型号，请刷新。":bailianSetup&&!bailianDrafts?.available?"百炼账号已保存。当前尚未开放在此账号登记和测试型号，不需要重新填写密钥。":setup&&!onAdd?"此渠道只保存密钥，不能添加、测试或使用模型。":"此渠道没有已添加的型号。"}</p></div>}
    </Card>
   </div>
  </div>}
 </div>;
}
