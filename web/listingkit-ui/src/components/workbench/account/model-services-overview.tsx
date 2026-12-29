import {isVisionPreset,missingVisionModel,reasonLabels} from "./model-unavailable-reasons";
import {Fragment} from "react";
import type { z } from "zod";
import Link from "next/link";
import {ChevronRight,PencilLine,RefreshCw} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { modelChannelLabel, type ModelOption, type routeCurrent } from "@/lib/contracts/model-route-pricing";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import {useTextChoice} from "./model-workspace-data";
import {disabledSearch,SearchServiceSettings,useEnterpriseSearch} from "./search-service-settings";
import {defaultModelEditorId,FeeDetails,ModelName} from "./model-workspace";
import {BusinessServiceRow,businessFeeLabel,serviceSourceLabel} from "./business-service-row";
import panel from "./model-workspace.module.css";
import {modelServicesHref,modelServicesPath,type ModelServiceCategory} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import styles from "./model-route-pricing.module.css";

const labels = {
  text: "企业默认文本模型",
  multimodal: "图片理解模型",
  "image-generation": "商品图片模型",
};
const categoryOrder = ["text", "multimodal", "image-generation"] as const;
const priceReasons = new Set(["OFFICIAL_PRICE_MISSING", "PRICE_OR_FX_NOT_APPLICABLE", "PRICE_APPLICABILITY_MISSING"]);

type ChatStatus = "checking" | "unknown" | "closed" | "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE";
type Props = {
  current?: z.infer<typeof routeCurrent>;
  checking: boolean;
  chat: ChatStatus;
  credentials: boolean;
  platformPricesHref?: string;
  disabled: boolean;
  onSelectModel: (category: ModelServiceCategory) => void;
  onCredentials: (model: ModelOption) => void;
  onRefresh: () => void;
  compact?: boolean;
  linkDefaults?: boolean;
  imageDefaults?:boolean;
  defaultEditor?:{scope:ModelRouteScope;render:(category:typeof categoryOrder[number],content:React.ReactNode)=>React.ReactNode};
  workspace?:{scope:ModelRouteScope;member:string;textChoice?:React.ReactNode;plainChat?:React.ReactNode;more?:React.ReactNode;imageChoice?:(category:Exclude<typeof categoryOrder[number],"text">)=>React.ReactNode};
};

function modelStatus(model: ModelOption | undefined, status: Props["current"], checking: boolean) {
  if (checking) return "正在检查";
  if (status?.status === "UNCONFIGURED") return "尚未发布模型";
  if (!model) return status?.revision?.payload.sharedModels?.schemaVersion===2 && status.preview ? "尚未选择" : "模型配置暂时无法确认";
  if (isVisionPreset(model)) return missingVisionModel;
  if (model.ready) return "模型配置符合条件";
  if (model.reason === "OFFICIAL_PRICE_MISSING") return "缺少适用参考价";
  if (model.reason && priceReasons.has(model.reason)) return "参考价或汇率暂不适用";
  if (model.reason === "CREDENTIAL_NOT_ADMITTED") return "渠道暂不可用，请核对渠道配置";
  if (model.reason === "PROTOCOL_AND_COST_BOUND_MISSING") return "还不能生成图片，请先设置图片服务";
  return reasonLabels[model.reason??""]??"当前型号不可用，请重新读取状态或改选其他型号";
}

const chatLabels: Record<ChatStatus, string> = {
  checking: "正在检查",
  unknown: "暂时无法确认 Chat 任务规划能否使用",
  closed: "当前企业暂未开放 Chat",
  AVAILABLE: "Chat 任务规划可用",
  NEEDS_CONFIGURATION: "请核对企业默认文本模型和对应业务的模型设置。",
  UNAVAILABLE: "Chat 任务规划暂不可用",
};

export function ModelServicesOverview({ current, checking, chat, credentials, platformPricesHref, disabled, onSelectModel, onCredentials, onRefresh, compact=false, linkDefaults=false, imageDefaults=false, defaultEditor, workspace }: Props) {
  const text=useTextChoice(workspace?.scope??defaultEditor?.scope, !!current?.textChoiceEnabled&&!checking&&!disabled);
  const choice=text.isSuccess&&!text.isFetching&&text.data.view.revision===current?.revision?.id?text.data.view.current:undefined;
  // A background read hides stale summaries, but must not remove an open editor.
 const hasDefaults=!!current||!!defaultEditor||!!workspace?.imageChoice;
 const rows = categoryOrder.filter(category=>category!=="image-generation"||!imageDefaults&&hasDefaults).map(category => {
    const published = current?.preview?.models.find(option => option.category === category);
    // The preview can omit the payer. Use only the same published choice and never infer fees from a name.
    const same=category==="text"&&current?.textChoiceEnabled&&published?.ready&&choice?.ready&&
      published.reference.id===choice.reference.id&&published.reference.version===choice.reference.version&&
      published.channel===choice.channel&&published.model===choice.model&&
      (!published.source||published.source===choice.source)&&(!published.billingMode||published.billingMode===choice.billingMode);
    const model=same?{...published,source:choice.source,billingMode:choice.billingMode}:published;
    const preset=isVisionPreset(model);
    const qualification = modelStatus(model, current, checking);
    const ready = qualification === "模型配置符合条件";
    return { category, model:preset?undefined:model, qualification, ready, preset };
  });
  if(workspace)return <WorkspaceOverview {...{workspace, current, checking, chat, credentials, platformPricesHref, disabled, onRefresh, rows}}/>;
  if(compact)return <section className={styles.prototypeDefaults} data-paired={imageDefaults||undefined} aria-label="企业默认模型" role="region">{rows.map(({category,model,qualification})=>{
    const content=<><span>{category==="multimodal"?"图片理解":category==="text"?"企业默认 · 文本模型":"企业默认 · 商品图片"}<PencilLine size={15} aria-hidden="true"/></span>
     {model?<><ModelName model={model}> · {serviceSourceLabel(model.source)}</ModelName>
      <small>{model.ready?businessFeeLabel(model):qualification}</small></>:<strong>{qualification}</strong>}</>;
    if(defaultEditor)return <Fragment key={category}>{defaultEditor.render(category,content)}</Fragment>;
    return linkDefaults&&!disabled&&!checking?<Link prefetch={false} className={styles.prototypeDefaultCard} key={category}
      aria-label={"修改"+labels[category]} href={modelServicesPath+"?view="+(category==="text"?"text":"images#"+defaultModelEditorId(category))}>{content}</Link>:
     <button className={styles.prototypeDefaultCard} type="button" key={category} aria-label={"修改"+labels[category]} disabled={disabled||checking}
      onClick={()=>model?.reason==="CREDENTIAL_NOT_ADMITTED"&&credentials?onCredentials(model):onSelectModel(category)}>{content}</button>;
   })}</section>;
  rows.sort((first, second) => Number(first.ready) - Number(second.ready));

  return <Card className={styles.panel}>
    <div className={styles.sectionHeader}>
      <div>
        <h2>使用概览</h2>
        <p>这里显示企业默认模型。已单独指定的业务用途使用各自的型号。</p>
      </div>
      <Button variant="outline" disabled={checking} onClick={onRefresh}>重新读取状态</Button>
    </div>
    <p role="status">{chatLabels[chat]}</p>
    <div className={styles.modelGrid}>
      {rows.map(({ category, model, qualification, ready }) => {
        const credentialProblem = model?.reason === "CREDENTIAL_NOT_ADMITTED";
        const priceProblem = model?.reason && priceReasons.has(model.reason);

        const action = current?.status === "UNCONFIGURED" ? "去选模型" : "查看模型";
        return <section className={styles.modelCard} aria-label={labels[category]} key={category}>
          <h3 data-model-service={category} tabIndex={-1}>{labels[category]}</h3>
          <span className={styles.overviewStatus} data-ready={ready} role="status">{qualification}</span>

          {model && model.model !== "UNKNOWN" && <p>{model.model} · {modelChannelLabel(model.channel, model.channelName)}</p>}
          {credentialProblem && !credentials && <p>请联系本企业渠道管理员。</p>}
          {priceProblem && !platformPricesHref && <p>请联系平台维护人员检查参考价与汇率。</p>}
          {!checking && (credentialProblem && credentials && model
            ? <Button variant="outline" disabled={disabled} onClick={() => onCredentials(model)}>查看渠道配置</Button>
            : priceProblem && platformPricesHref && !disabled
              ? <Button asChild variant="outline"><Link href={platformPricesHref} prefetch={false}>查看平台参考价与汇率</Link></Button>
              : <Button variant="outline" disabled={disabled} onClick={() => onSelectModel(category)}>{action}</Button>)}
        </section>;
      })}
    </div>
  </Card>;
}

type WorkspaceProps = Pick<Props,"current"|"checking"|"chat"|"credentials"|"platformPricesHref"|"disabled"|"onRefresh">&{
 workspace:NonNullable<Props["workspace"]>;
 rows:{category:typeof categoryOrder[number];model?:ModelOption;qualification:string;ready:boolean;preset:boolean}[];
};
const businessNames={
 text:{title:"任务与文案",description:"企业默认文本模型"},
 multimodal:{title:"看图分析",description:"企业默认图片理解模型"},
 "image-generation":{title:"生图与图片编辑",description:"企业默认商品图片模型"},
};
function WorkspaceOverview({workspace:{scope,member,textChoice,plainChat,more,imageChoice},current,checking,chat,credentials,platformPricesHref,disabled,onRefresh,rows}:WorkspaceProps){
 const search=useEnterpriseSearch(scope,member,!disabled&&!!member);
 const response=search.isSuccess&&!search.isFetching&&!disabled&&search.data.organizationId===scope.organizationId&&
  search.data.actorId===scope.userId&&search.data.memberId===member?search.data.result:undefined;
 const source=response?.selection.source;
 const active=source?response.options.find(option=>option.source===source&&option.available):undefined;
 const checkingSearch=!!member&&search.isFetching;
 const searchOff=disabledSearch(search.error);
 const unavailable=!current&&!checking;
 const blocked=disabled||checking||unavailable;
 return <Card className={panel.defaults}>
   <header className={panel.header}>
    <h2>模型配置</h2>
    <div className={panel.tools}>
     <button type="button" className={panel.link} aria-label="重新读取状态" title="重新读取状态" disabled={checking}
      onClick={()=>{onRefresh();if(member&&!disabled)void search.refetch()}}><RefreshCw size={15} aria-hidden/></button>
     <FeeDetails/>
    </div>
   </header>
   {unavailable&&<p className={panel.warning} role="alert">暂时无法确认企业的模型设置。<Button variant="link" disabled={checking} onClick={onRefresh}>重新读取</Button></p>}
   <table className={panel.table}>
    <thead><tr>{["业务用途","型号 / 服务","来源与费用","状态","操作"].map(label=><th scope="col" key={label}>{label}</th>)}</tr></thead>
    <tbody>
    {plainChat??<BusinessServiceRow title="普通聊天" description="不执行任务的文字问答" category="text"
     status={checking?"读取中":unavailable?"待确认":"沿用原设置"} identity={checking?"正在读取…":"未单独设置"}
     note={!checking&&!unavailable?"这不等同于任务与文案的默认模型。":undefined}/>}
    {rows.map(({category,model,ready,qualification,preset})=>{
     const credentialProblem=model?.reason==="CREDENTIAL_NOT_ADMITTED";
     const priceProblem=model?.reason&&priceReasons.has(model.reason);
     const action=credentialProblem&&credentials?{href:providerWorkspaceHref("enterprise",{step:"list"}),label:"查看账号"}:
      priceProblem&&platformPricesHref?{href:platformPricesHref,label:"查看参考价"}:
      {href:modelServicesHref(category,scope.organizationId),label:ready?"更换":"去配置"};
     const label=checking?"读取中":unavailable?"待确认":ready?"已配置":!model?"未配置":"暂不可用";
     const note=!checking&&!unavailable&&(!ready&&model?qualification:
      category==="text"&&chat!=="AVAILABLE"&&chat!=="checking"&&chat!=="unknown"?chatLabels[chat]:
      category==="image-generation"&&ready?"图片编辑以具体功能的支持情况为准。":undefined);
     return <BusinessServiceRow key={category} {...businessNames[category]} category={category}
      showBilling={!preset}
      identity={model?<>{!ready&&model.model!=="UNKNOWN"&&<small>原配置</small>}<ModelName model={model}/></>:checking?"正在读取…":unavailable?"未能读取":preset?qualification:"尚未选择"}
      source={model?.source} fee={ready?businessFeeLabel(model):undefined} note={note||undefined} status={label}
      ready={ready} attention={!ready&&!checking}
      action={category==="text"&&textChoice?textChoice:
       category!=="text"&&!credentialProblem&&!priceProblem&&imageChoice?imageChoice(category):
       blocked?undefined:<Link className={panel.link}
       aria-label={action.label+businessNames[category].title} href={action.href} prefetch={false}>{action.label}<ChevronRight size={16} aria-hidden/></Link>}/>;
    })}
    <BusinessServiceRow title="联网搜索" description="Chat 查询公开资料" category="search"
     identity={active?.name??(checkingSearch?"正在读取…":source?"原服务暂不可用":response?"尚未选择搜索服务":searchOff?"当前未开通":"未能确认当前服务")}
     source={source==="owned"?"enterprise":source==="platform"?"platform":undefined}
     status={checkingSearch?"读取中":active?"已配置":response?source?"暂不可用":"未配置":searchOff?"未开通":"待确认"}
     ready={!!active} attention={!checkingSearch&&!active}
     note={source&&!active?"不会自动改用其他服务。":undefined}
     action={member&&!disabled?<SearchServiceSettings inline workspace scope={scope} member={member} disabled={disabled}
      configure owned={false} platform={false} canWrite={false}/>:undefined}/>
    </tbody>
   </table>
   {more}
 </Card>;
}
