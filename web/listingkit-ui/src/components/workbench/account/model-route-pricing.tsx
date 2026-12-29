"use client";
import {ImageReferenceEstimate} from "./image-reference-estimate";
import {useEffect,useId,useRef,useState} from "react";
import Link from "next/link";
import {useSearchParams} from "next/navigation";
import {ArrowLeft} from "lucide-react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {z} from "zod";
import {automaticFXStatus} from "@/lib/contracts/model-route-pricing";
import {useProviderWorkspaceRoute,type ProviderWorkspaceRoute} from "./provider-workspace-route";
import {providerWorkspaceHref,providerModelHint,type ProviderModelHint} from "@/lib/contracts/provider-workspace-navigation";
import {ProviderOverviewDirectory} from "./provider-overview-directory";
import { SearchServiceSettings, useSearchSettingsAvailable, useSearchSettingsPending } from "./search-service-settings";
import {PlatformServiceWorkspace} from "./platform-service-types";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {useResourcePending} from "../resources/resource-pending";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {availableVisionQuote,dynamicVision,matchesRoutePreview,categorySelection,publishedModelManufacturers,canonicalPriceFacts,withoutPublicationVersion,officialRates,routeInput,priceInput,pricePreview,routeOptions,routeCurrent,routeHistory,routePreview,routeReceipt,modelLabels,modelChannelLabel,formatCurrencyMicros,parseCurrencyMicros,type RouteInput,type RouteRevision,type ModelOption,type PriceInput} from "@/lib/contracts/model-route-pricing";
import {modelServicesHref,modelServicesPath,platformModelPricesPath,platformModelServicesPath,platformSearchServicesPath,platformServiceTypeFromQuery,platformWorkspaceType,withPlatformServiceType,type ModelServiceCategory,type ModelServicesNavigation,type PlatformModelSection,type PlatformServiceType} from "@/lib/contracts/model-services-navigation";
import styles from "./model-route-pricing.module.css";
import providerStyles from "./common-model-providers.module.css";
import {compactReferenceRates,currentExchangeRate,pricePeriod,rateLabels} from "./model-price-period";
import {readWorkspace,temporaryReadFailure,useModelOffline} from "./model-workspace-data";
import {isVisionPreset,missingVisionModel,reasonLabels} from "./model-unavailable-reasons";
import {PlatformTestUsage} from "./platform-test-usage";
import {ProviderSelectionAvailability} from "./enterprise-text-models";
import {ChannelCredentialsManager} from "./channel-credentials";
import { MaintenanceEntryCard } from "./maintenance-entry-card";
import type {PlatformImageService} from "./platform-image-settings-entries";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {EnterpriseConversation,EnterpriseModelPurposes,EnterpriseImagePurposeChoices,EnterpriseRegisteredChat,EnterpriseTextChoice,PlatformChannelConfiguration,type PlatformTextPriceTarget} from "./model-channel-configuration";
import { ModelServicesOverview } from "./model-services-overview";

import {CategoryIcon, defaultModelEditorId, defaultsInfo, ModelName, PurposeShortcut, StatePill} from "./model-workspace";
import panel from "./model-workspace.module.css";
import {businessFeeLabel,serviceSourceLabel} from "./business-service-row";
import {AccountDialog} from "./account-dialog";

const defaults:RouteInput["selection"]={schemaVersion:1,unitVersion:"ai-micropoint-v1",defaultChannel:"openai-direct",text:{id:"openai-mini",version:"approved-default-v1"},image:{id:"openai-flare",version:"approved-default-v1"},multimodal:{id:"openai-mini",version:"approved-default-v1"}};
const categories=["text","image-generation","multimodal"] as const;
const keyFor={text:"text","image-generation":"image",multimodal:"multimodal"} as const;
function sameReference(first:ModelOption["reference"], second:ModelOption["reference"]){
 return first.id===second.id&&first.version===second.version;
}
const pendingSchema=z.strictObject({key:z.uuid(),input:z.union([routeInput,priceInput])});
function message(error:unknown){const code=error instanceof ModelRouteError?error.code:"UNAVAILABLE";return ({INVALID:"请检查填写内容，参考价与汇率最多保留六位小数。",CONFLICT:"当前版本已有更新，请重新读取后校验。",NEEDS_CONFIGURATION:"三类模型尚未全部满足准入，请查看具体缺口。",FORBIDDEN:"无此操作权限，或企业访问已撤销。",PERMISSION_DENIED:"无此操作权限，请确认权限后重试。",AUTHENTICATION_REQUIRED:"登录已失效，请重新登录。",ORGANIZATION_ACCESS_DENIED:"无当前企业访问权限。",ORGANIZATION_ACCESS_REVOKED:"当前企业访问已撤销。",ORGANIZATION_SUSPENDED:"当前企业暂不可用。",ORGANIZATION_SELECTION_REQUIRED:"请先选择当前企业。",OUTCOME_UNKNOWN:"发布结果待核实，请使用原请求键查询回执。",ORGANIZATION_CONTEXT_CHANGED:"当前企业已变化，请重新打开页面。",IDENTITY_CONTEXT_CHANGED:"登录身份已变化，请重新打开页面。"} as Record<string,string>)[code]??"配置服务暂不可用，编辑和原回执保留。"}
export function ModelRoutePricingEntry({scope}:{scope:ModelRouteScope}){
 const context=useWorkbenchContext();
 const {configure,credentials,channels,platform}=settingsPermissions(context.permissions);
 if (context.isLoading || context.isSwitching || context.error || context.blockingError || context.selectionRequired ||
     context.user?.id!==scope.userId || context.effectiveOrganization?.id!==scope.organizationId ||
     !(configure||credentials||channels||platform)) return null;
 return <>
   {(configure||credentials||channels)&&<MaintenanceEntryCard title="企业 AI 配置" description={configure?"查看当前企业使用的模型和渠道。":"维护当前企业自有的模型渠道和 Key。"} href={modelServicesPath} action="企业模型与服务" />}
   {platform&&<MaintenanceEntryCard title="平台 AI 配置" description="管理平台渠道、文本模型、图片模型、参考价与汇率。" href={platformModelServicesPath} action="平台设置" />}
 </>;
}

function settingsPermissions(permissions: string[]) {
 return {
  configure: permissions.includes("workbench.agent.configure"),
  credentials: permissions.includes("workbench.ai.credentials.manage"),
  channels: permissions.includes("workbench.ai.channels.manage"),
  platform: permissions.includes("listingkit.platform_admin"),
 };
}

type ModelSettingsSurface = "enterprise" | "platform";
type ImageSetupTarget = {connectionId:string;service:PlatformImageService};
type EnterpriseModelSection = "purposes" | "providers" | "provider-models" | "history" | "text" | "images" | "search";

export function ModelRoutePricingPage({expectedUserId,navigation,surface="enterprise",platformSection,enterpriseSection:requestedSection,workspaceNavigation=false,activeChannelId,imageTarget}:{expectedUserId:string;activeChannelId?:string;imageTarget?:ImageSetupTarget|null;navigation?:ModelServicesNavigation;surface?:ModelSettingsSurface;platformSection?:PlatformModelSection;enterpriseSection?:EnterpriseModelSection;workspaceNavigation?:boolean}){
 const context=useWorkbenchContext();
 const org=context.effectiveOrganization;
 const permissions=settingsPermissions(context.permissions);
 const platform=surface==="platform";
 const query=useSearchParams();
 const platformType=platformWorkspaceType(platformSection,platformServiceTypeFromQuery(query));
 const platformHome=withPlatformServiceType(platformModelServicesPath,platformType);
 const showPlatformReturn=workspaceNavigation&&platform&&!!platformSection&&platformSection!=="overview";


 const enterpriseAllowed=permissions.configure||permissions.credentials||permissions.channels;
 const allowed=platform?permissions.platform:enterpriseAllowed;
 const transientError=context.error&&(context.error.status===0||context.error.status>=500);
 const confirmedScope=org&&context.user?.id===expectedUserId&&!context.blockingError&&!context.selectionRequired&&(!context.error||transientError);
 const destination=!platform&&navigation?.organizationId===org?.id?navigation:undefined;
 const enterpriseSection=requestedSection??(workspaceNavigation&&destination?
  destination.category==="text"?"text":destination.category==="search"?"search":"images":undefined);
 const sectionAllowed=!enterpriseSection||(enterpriseSection==="providers"?permissions.credentials||permissions.channels:
  enterpriseSection==="provider-models"?permissions.channels:enterpriseSection==="search"?permissions.configure||permissions.credentials&&permissions.channels:permissions.configure);
 const title=platform?(platformSection==="providers"?"提供方模型":platformSection==="multimodal"?"看图分析":platformSection==="images"?"生图与图片编辑":platformSection==="prices"&&workspaceNavigation?"用量与费用":platformSection==="prices"?"参考价格与汇率":platformSection==="search"?"联网搜索":workspaceNavigation?"模型管理":"平台设置"):enterpriseSection==="purposes"&&workspaceNavigation?"默认模型":enterpriseSection==="purposes"?"按业务选模型":enterpriseSection==="providers"?"服务提供方":enterpriseSection==="provider-models"?"提供方模型":enterpriseSection==="history"?"变更记录":enterpriseSection==="text"?"企业文本模型":enterpriseSection==="images"?"图片模型":enterpriseSection==="search"?"联网搜索":"企业模型与服务";
 const overviewWorkspace=workspaceNavigation&&!platform&&!enterpriseSection;
 const instructions=platform?platformSection==="providers"?"按服务账号添加和管理型号。保存账号不等于向企业开放。":
  platformSection==="prices"?"查看平台测试用量，管理型号参考价与结算汇率。":
  platformSection==="search"?"设置平台搜索服务、使用上限和适用企业。":
  platformSection==="images"||platformSection==="multimodal"?"设置平台提供的图片服务及适用企业。":
  workspaceNavigation&&platformSection==="overview"?"选择型号，按能力测试。测试通过且价格适用后，设置开放企业。":"按渠道和型号维护参考价、用量核对与企业开放范围。":
  enterpriseSection==="purposes"?"新任务跟随默认模型。只有需要例外的业务才单独指定。":
  enterpriseSection==="provider-models"?"按企业自有渠道管理型号。关联型号不会改变企业默认设置。":
  enterpriseSection==="text"?"调整企业默认文本模型。仅影响跟随企业设置的用途。":
  enterpriseSection==="images"?"按能力设置企业默认模型。更改只影响新任务。":
  enterpriseSection==="search"?"管理 Chat 查询公开资料时使用的搜索服务。":
  enterpriseSection==="history"?"查看企业模型配置的发布记录，最新版本排在前面。":
  "查看当前使用的型号和费用来源。选用平台模型无需填写密钥。";
 const providerRoute=useProviderWorkspaceRoute(platform?"platform":"enterprise",confirmedScope?expectedUserId+":"+org.id+":"+(context.effectiveMemberId??""):undefined,
  workspaceNavigation&&(platform?platformSection==="providers":enterpriseSection==="providers"&&permissions.channels));
 const enterpriseSearchAllowed=permissions.configure||permissions.credentials&&permissions.channels;
 const otherSearchHref=platform&&enterpriseSearchAllowed&&org?modelServicesHref("search",org.id):!platform&&permissions.platform?platformSearchServicesPath:undefined;
 return <ConsolePage className={styles.modelPage} title={overviewWorkspace?"模型管理":title}
 hidePageHeader={!!providerRoute&&!!confirmedScope&&allowed}
 description={instructions} breadcrumbs={workspaceNavigation?undefined:[{label:"我的账户",href:"/workbench/account"},{label:"企业空间",href:"/workbench/account/organization"},{label:title}]}>
 {context.isLoading||context.isSwitching?<ConsoleState kind="loading" title="正在确认当前企业"/>
  :confirmedScope&&allowed&&!sectionAllowed?<ConsoleState kind="error" title="当前账号没有此项设置的权限">
   <Button variant="outline" asChild><Link href={modelServicesPath} prefetch={false}>返回模型与服务</Link></Button>
  </ConsoleState>:confirmedScope&&allowed?<>
   {workspaceNavigation&&!context.error&&(!providerRoute||providerRoute.location.step==="list")&&(
    platform?platformSection==="overview"?<nav aria-label="平台模型管理" className={styles.actions}>
     <Button variant="outline" asChild><Link href={withPlatformServiceType(providerWorkspaceHref("platform",{step:"list"}),platformType)} prefetch={false}>提供方模型</Link></Button>
    </nav>:null:
    <EnterpriseModelLinks section={enterpriseSection} permissions={permissions}/>
   )}
   {showPlatformReturn&&(!providerRoute||!["detail","add","setup"].includes(providerRoute.location.step))&&<Link className={providerStyles.back} href={platformHome} prefetch={false}><ArrowLeft size={15} aria-hidden/>返回平台模型与服务</Link>}
   {context.error&&workspaceNavigation&&<div className={styles.actions} role="alert">
    <span>暂时无法读取当前企业。请重新读取，确认身份和权限后再继续。</span>
    <Button variant="outline" disabled={context.isLoading||context.isSwitching} onClick={()=>void context.retry()}>重新读取企业状态</Button>
   </div>}
   {platform&&imageTarget===null?<ConsoleState kind="error" title="这条链接未指定有效的服务连接"/>:<ModelSettings workspace={workspaceNavigation} activeChannelId={activeChannelId}
   imageTarget={imageTarget??undefined} platformType={platform?platformType:undefined}
   key={JSON.stringify([expectedUserId,org.id,context.effectiveMemberId,context.permissions,context.roles,surface,destination,platformSection,enterpriseSection,activeChannelId,imageTarget])}
   scope={{userId:expectedUserId,organizationId:org.id}} name={org.name} configure={!platform&&permissions.configure} credentials={!platform&&permissions.credentials}
   channels={!platform&&permissions.channels} platform={platform} canMaintain={platform&&context.permissions.includes("listingkit.admin.write")}
   canLinkToPlatform={!platform&&permissions.platform} navigation={destination} platformSection={platformSection} enterpriseSection={enterpriseSection} otherSearchHref={otherSearchHref} providerRoute={providerRoute} overviewWorkspace={overviewWorkspace}/>}</>
  :<ConsoleState kind="error" title={platform?"无平台模型配置权限或当前企业不可用":"无模型配置权限或当前企业不可用"}>
  </ConsoleState>}
 </ConsolePage>;
}

function EnterpriseModelLinks({section,permissions}:{section?:EnterpriseModelSection;permissions:ReturnType<typeof settingsPermissions>}) {
 const {configure,credentials,channels}=permissions;
 const management=!section||section==="providers"||section==="provider-models"||!configure;
 const pages:ReadonlyArray<readonly [EnterpriseModelSection|undefined,string,boolean]>=management?[
  [undefined,"当前使用",configure],["providers","服务账号",credentials||channels],["provider-models","自有型号",channels],
  ["search","联网搜索",!configure&&credentials&&channels],
 ]:[
  ["purposes","按业务设置",configure],["text","文本模型",configure],["images","图片模型",configure],
  ["search","联网搜索",configure],["history","变更记录",configure],
 ];
 const visible=pages.filter(([, ,allowed])=>allowed);
 const platformLink=management&&configure;
 if(visible.length<2&&!platformLink)return null;
 return <nav className={styles.actions} aria-label={management?"企业模型管理":"默认模型设置"}>
  {visible.length>1&&visible.map(([view,label])=><Button key={label} asChild variant={view===section?"secondary":"ghost"} size="sm">
   <Link href={view?modelServicesPath+"?view="+view:modelServicesPath} aria-current={view===section?"page":undefined} prefetch={false}>{label}</Link>
  </Button>)}
  {platformLink&&<Button asChild variant="outline" size="sm">
   <Link href={modelServicesPath+"?view=purposes#business-models"} prefetch={false}>选用平台模型</Link>
  </Button>}
 </nav>;
}

type ModelSettingsArea = "enterprise" | "platform-text" | "platform-images" | "platform-multimodal" | "platform-prices" | "credentials" | "search";
type ModelDestination = { area: ModelSettingsArea; category?: ModelServiceCategory; model?: ModelOption };
const settingsKey = (scope: ModelRouteScope) => ["model-services",scope] as const;

async function readEnterpriseHistory(scope:ModelRouteScope,signal:AbortSignal){
 const history=await modelRouteRequest(scope,"/enterprise/history",routeHistory,{signal});
 if(history.revisions.some(item=>item.scope.organizationId!==scope.organizationId))throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
 return history;
}

function usePublishedModels(scope:ModelRouteScope,enabled=true) {
 return useQuery({queryKey:[...settingsKey(scope),"current"],queryFn:async({signal})=>{
  const current=await modelRouteRequest(scope,"/enterprise",routeCurrent,{signal});
  if(current.revision&&current.revision.scope.organizationId!==scope.organizationId)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return current;
 },enabled,retry:false,gcTime:0,refetchOnWindowFocus:false});
}

function ModelSettings({ scope, name, configure, platform, credentials, channels, canMaintain, canLinkToPlatform, navigation, platformSection, enterpriseSection, otherSearchHref, providerRoute, overviewWorkspace, workspace, activeChannelId,imageTarget,platformType }: { workspace:boolean;activeChannelId?:string;imageTarget?:ImageSetupTarget;platformType?:PlatformServiceType;scope: ModelRouteScope; name: string; configure: boolean; platform: boolean; credentials: boolean; channels:boolean; canMaintain: boolean; canLinkToPlatform:boolean; navigation?:ModelServicesNavigation; platformSection?:PlatformModelSection; enterpriseSection?:EnterpriseModelSection; otherSearchHref?:string; providerRoute?:ProviderWorkspaceRoute; overviewWorkspace:boolean }) {
 const context=useWorkbenchContext();
 const client=useQueryClient();
 const searchPending=useSearchSettingsPending(scope,context.effectiveMemberId??"");
 const [destination,setDestination]=useState<ModelDestination>(()=>({
  area:platform?(platformSection==="images"?"platform-images":platformSection==="multimodal"?"platform-multimodal":platformSection==="search"?"search":platformSection==="prices"?"platform-prices":"platform-text"):enterpriseSection==="search"||navigation?.category==="search"?"search":(enterpriseSection==="providers"&&(credentials||channels)||enterpriseSection==="provider-models"&&channels)?"credentials":configure?"enterprise":"credentials",
  category:configure?(navigation?.category??(enterpriseSection==="text"?"text":enterpriseSection==="images"?"image-generation":undefined)):undefined,
 }));
 const [draft,setDraft]=useState<RouteInput|null>(null);

 const [refreshState,setRefreshState]=useState<"idle"|"checking"|"failed">("idle");
 const pendingRefresh=useRef<Promise<void>|null>(null);
 const active=useRef(true);
 useEffect(()=>{
  active.current=true;
  return()=>{active.current=false};
 },[]);
 const areaHeading=useRef<HTMLDivElement>(null);
 const overview=useRef<HTMLDivElement>(null);
 const overviewCategory=useRef<ModelServiceCategory>(null);
 const published=usePublishedModels(scope,configure && !context.error);
 const {area,model}=destination;
 // Only the area tabs and the provider's Brave link depend on a separate availability check.
 const areaTabs=!workspace&&!platformSection&&!enterpriseSection;
 const providerSearchLink=area==="credentials"&&!overviewWorkspace&&providerRoute?.location.step!=="brave-search";
 const searchAvailable=useSearchSettingsAvailable(scope,areaTabs&&configure,
  (areaTabs||providerSearchLink)&&credentials&&channels,areaTabs&&platform);
 const [focusReference,setFocusReference]=useState<string>();
 const [focusChannel,setFocusChannel]=useState<string>();
 const retryDefaults=context.error?()=>void context.retry():
  published.data&&temporaryReadFailure(published.error)?()=>void published.refetch():undefined;
 const publishedRevision=published.data?.revision?.id??"NONE";
 const checkingDefaults=published.fetchStatus!=="idle"||!!retryDefaults;
 const hasDefaults=configure&&published.data&&(!published.isError||temporaryReadFailure(published.error));
 const textChoiceEnabled=!!hasDefaults&&published.data?.textChoiceEnabled===true;
 const checking=refreshState==="checking";
 const blocked=!!context.error||checking;

 function refresh(afterSave=false) {
  if(pendingRefresh.current&&!afterSave)return pendingRefresh.current;
  setRefreshState("checking");
  // A refresh already started before the receipt may have read the old version.
  const run=(pendingRefresh.current??Promise.resolve()).then(async()=>{
   if(!active.current)return;
   const results=await Promise.allSettled([
    client.invalidateQueries({queryKey:settingsKey(scope),predicate:query=>query.queryKey[2]!=="history"}, {throwOnError:true}),
    client.invalidateQueries({queryKey:[...settingsKey(scope),"history"]}),
    context.retry(),
   ]);
   if(pendingRefresh.current!==run)return;
   pendingRefresh.current=null;
   const failure=results.some(result=>result.status==="rejected" || result.value===null);
   if(active.current)setRefreshState(afterSave&&failure?"failed":"idle");
  });
  pendingRefresh.current=run;
  return run;
 }

 const searchParams=useSearchParams();
 const dedicatedPurposes=enterpriseSection==="purposes"&&configure&&area==="enterprise"&&!destination.category;
 const hint=providerModelHint(searchParams,scope.organizationId);
 const originModel=dedicatedPurposes?hint:undefined;
 const visionOrigin=workspace&&configure&&enterpriseSection==="images"&&hint?.media==="vision"?hint:undefined;
 function openSettings(next:ModelDestination, fromOverview?:ModelServiceCategory) {
  if(fromOverview)overviewCategory.current=fromOverview;
  setDestination(next);
  if(!next.category&&!next.model)areaHeading.current?.focus();
 }

 function returnToOverview() {
  const category=overviewCategory.current??navigation?.category;
  const heading=category&&overview.current?.querySelector<HTMLElement>(`[data-model-service="${category}"]`);
  (heading||overview.current)?.focus();
 }

 const areas = [
   { id: "enterprise", label: "企业模型", available: configure },
   { id: "credentials", label: textChoiceEnabled&&channels?"管理自有渠道":"服务账号和密钥", available: credentials||channels },
   { id: "platform-text", label: "文本模型", available: platform },
   { id: "platform-multimodal", label: "多模态理解", available: platform },
   { id: "platform-images", label: "生图与图片编辑", available: platform },
   { id: "platform-prices", label: "参考价格与汇率", available: platform },
   { id: "search", label: "搜索服务", available: searchAvailable.data===true||!!searchPending.command||searchPending.error||navigation?.category==="search"||platform&&platformSection==="search" },
 ] as const;
 const availableAreas = areas.filter(item => item.available);
 if(platform&&providerRoute?.location.step==="brave-search")return <div className={providerStyles.page}>
   <button className={providerStyles.back} type="button" onClick={()=>providerRoute.go({step:"list"})}><ArrowLeft aria-hidden size={15}/>返回提供方</button>
   <header className={providerStyles.header}><h1>Brave Search</h1></header>
   <SearchServiceSettings workspace disabled={blocked} scope={scope} member={context.effectiveMemberId??""}
     configure={false} owned={false} platform canWrite={canMaintain&&!blocked} platformView="account"/>
 </div>;
 if(!platform&&providerRoute?.location.step==="brave-search")return <div className={providerStyles.page}>
   <button className={providerStyles.back} type="button" onClick={()=>providerRoute.go({step:"list"})}><ArrowLeft aria-hidden size={15}/>返回提供方</button>
   <header className={providerStyles.header}><h1>企业 Brave 搜索账号</h1></header>
   {credentials&&channels?<SearchServiceSettings workspace disabled={blocked} scope={scope} member={context.effectiveMemberId??""}
    configure={false} owned platform={false} canWrite={false}/>:
    <ConsoleState kind="error" title="当前账号没有管理搜索账号的权限"/>}
 </div>;
 const member=context.effectiveMemberId??"";
 const route=context.aiWorkbenchCommerceRouteState;
 const sharedConversation=route==="SELECTED"||route==="UNAVAILABLE";
 const registeredChatEnabled=configure&&published.data?.registeredChatEnabled===true;
 const allowChatSelection=registeredChatEnabled&&!sharedConversation;
 const imageDefaults=configure&&published.data?.imageDefaultsEnabled===true;
 const imageSettings=imageDefaults&&hasDefaults&&<EnterpriseModelPurposes publishedRevision={publishedRevision} retryRead={retryDefaults} scope={scope} member={member} presentation="images" imageDefaults
   choicesAvailable={!!published.data?.modelPurposesEnabled} disabled={blocked||published.isError||checkingDefaults} onSaved={()=>refresh(true)}/>;
 const registeredChat=allowChatSelection&&<EnterpriseRegisteredChat scope={scope} sharedEnabled={published.data?.modelPurposesEnabled}
   member={member} disabled={blocked||published.isError} onSaved={()=>refresh(true)}/>;
 if(enterpriseSection==="history"&&configure)return <EnterpriseHistory scope={scope} current={published.data?.revision?.id} unconfirmed={!!context.error}/>;
 if(overviewWorkspace&&(configure||channels))return <div className={styles.stack}>
  {context.error&&!workspace&&<p role="alert">当前企业状态读取失败，请重新读取后继续。</p>}
  {configure&&<ModelServicesOverview imageDefaults={imageDefaults} workspace={{scope,member,
    textChoice:textChoiceEnabled&&<EnterpriseTextChoice publishedRevision={publishedRevision} retryRead={retryDefaults} inline workspace scope={scope} member={member}
     disabled={blocked||published.isError||checkingDefaults} onSaved={()=>refresh(true)}/>,
    plainChat:sharedConversation?<EnterpriseConversation scope={scope} disabled={blocked||route==="UNAVAILABLE"||published.isError||checkingDefaults}/>:allowChatSelection?<EnterpriseRegisteredChat inline sharedEnabled={published.data?.modelPurposesEnabled} scope={scope} member={member}
     disabled={blocked||published.isError||checkingDefaults} onSaved={()=>refresh(true)}/>:undefined,
    more:!blocked&&!published.isError&&!checkingDefaults&&<PurposeShortcut scope={scope}
     text={published.data?.modelPurposesEnabled} imageDefaults={imageDefaults} image={published.data?.imagePurposeChoiceEnabled} plainChat={allowChatSelection}/>,
    imageChoice:textChoiceEnabled?category=><EnterpriseImageDefaultAction scope={scope} category={category}
     disabled={blocked||published.fetchStatus!=="idle"} onSaved={()=>refresh(true)}/>:undefined,
   }}
   current={!context.error&&!published.isError&&!checkingDefaults?published.data:undefined}
   checking={checking||published.fetchStatus!=="idle"}
   chat={checking?"checking":context.error?"unknown":!context.aiWorkbenchAvailable?"closed":context.aiWorkbenchPlanningReadiness}
   credentials={channels} disabled={blocked}
   onSelectModel={()=>{}} onCredentials={()=>{}} onRefresh={()=>void refresh()}/>}
  {imageSettings}
   {channels&&<ProviderOverviewDirectory scope={scope} blocked={blocked}/>}
 </div>;

 const platformTextControls=(<PlatformChannelConfiguration workspace key="platform-channels" category={platformType==="search"?undefined:platformType} activeChannelId={activeChannelId} providerRoute={providerRoute} initialTextView={providerRoute||platformSection==="providers"?"channels":"models"} scope={scope} member={context.effectiveMemberId??""}
          organizations={context.organizations} disabled={blocked} onSaved={()=>refresh(true)}
          renderTextPrice={(target,onSaved,onClose,channelName)=><OfficialPriceEditor channelName={channelName} key={target?`${target.platformConnectionId}:${target.model}`:"price-status"}
            scope={scope} target={target} canPublish={canMaintain}
            disabled={blocked} unconfirmed={!!context.error} onSaved={onSaved} onClose={onClose}/>}/>);
 const platformText=platform&&workspace&&platformSection==="overview"?<PlatformServiceWorkspace scope={scope} member={member} disabled={blocked}>{platformTextControls}</PlatformServiceWorkspace>:platformTextControls;
 return <div className={styles.stack}>
   {(!workspace&&!dedicatedPurposes||navigation?.returnTo)&&!providerRoute&&<div className={styles.workspaceHeader}>
     {!workspace&&<p className={styles.scope}>{platform?"当前维护企业":"当前企业"} <strong>{name}</strong></p>}
     {navigation?.returnTo&&!context.error&&<Button asChild variant="outline"><Link href={navigation.returnTo} prefetch={false}>返回原业务页面</Link></Button>}
   </div>}
   {refreshState==="failed"&&<p role="status">本次已保存，当前状态暂时无法确认。</p>}
   {context.error&&!workspace&&<p role="alert">当前企业状态读取失败，请重新读取后继续。</p>}
   {configure&&(!enterpriseSection||dedicatedPurposes)&&<div ref={overview} tabIndex={-1} aria-label={dedicatedPurposes?undefined:"使用概览"}>
     <ModelServicesOverview imageDefaults={imageDefaults} compact={dedicatedPurposes} linkDefaults={workspace}
       defaultEditor={dedicatedPurposes&&workspace&&textChoiceEnabled?{scope,render:(category,card)=>
        category==="text"?<EnterpriseTextChoice inline workspace publishedRevision={publishedRevision} retryRead={retryDefaults} card={card} scope={scope} member={member}
         disabled={blocked||checkingDefaults} onSaved={()=>refresh(true)}/>:
        <EnterpriseImageDefaultAction scope={scope} card={card} category={category}
         disabled={blocked||published.fetchStatus!=="idle"} onSaved={()=>refresh(true)}/>}:undefined}
       current={!context.error&&!published.isError&&!checkingDefaults?published.data:undefined}
       checking={checking||published.fetchStatus!=="idle"}
       chat={checking?"checking":context.error?"unknown":!context.aiWorkbenchAvailable?"closed":context.aiWorkbenchPlanningReadiness}
       credentials={credentials||channels} platformPricesHref={canLinkToPlatform?platformModelPricesPath:undefined} disabled={blocked}
       onSelectModel={selected=>openSettings({area:"enterprise",category:selected},selected)}
       onCredentials={selected=>openSettings({area:"credentials",model:selected},selected.category)}
       onRefresh={()=>void refresh()}
     />
   </div>}
   {(!workspace||!!context.error)&&!dedicatedPurposes&&!providerRoute&&platformSection!=="providers"&&enterpriseSection!=="provider-models"&&<div className={styles.workspaceHeader} ref={areaHeading} tabIndex={-1} aria-label="配置区域">
     {!platformSection&&!enterpriseSection&&availableAreas.length > 1 && <div className={styles.tabs} role="group" aria-label="配置区域">
       {availableAreas.map(item => <Button key={item.id} variant="ghost" aria-pressed={area === item.id} disabled={blocked} onClick={() => setDestination({area:item.id})}>{item.label}</Button>)}
     </div>}
     {platform&&<p className={styles.scope}>适用范围：平台共用</p>}
     {configure&&(enterpriseSection?<Button asChild variant="ghost"><Link href={modelServicesPath} prefetch={false}>返回模型配置</Link></Button>:<Button variant="ghost" onClick={returnToOverview}>返回模型配置</Button>)}
     {context.error&&!configure&&<Button variant="outline" disabled={checking} onClick={()=>void refresh()}>重新读取状态</Button>}
   </div>}
   {(providerRoute||enterpriseSection==="provider-models")&&area==="enterprise"&&<div><Button type="button" variant="ghost" onClick={()=>openSettings({area:"credentials"})}>{providerRoute?"返回渠道详情":"返回提供方模型"}</Button></div>}
   {area==="enterprise"&&enterpriseSection==="images"&&imageSettings}
   {!dedicatedPurposes&&(area === "search" ? <SearchServiceSettings workspace={workspace} disabled={blocked} scope={scope} member={context.effectiveMemberId??""} configure={configure} owned={credentials&&channels} platform={platform} canWrite={canMaintain&&!blocked} otherSearchHref={otherSearchHref}/> : area === "enterprise" ? (textChoiceEnabled&&destination.category!=="multimodal"&&destination.category!=="image-generation"?<EnterpriseTextChoice workspace={workspace} publishedRevision={publishedRevision} retryRead={retryDefaults} canAdd={credentials&&channels} purposesEnabled={published.data?.modelPurposesEnabled} disabled={blocked||published.isError||checkingDefaults} scope={scope} member={context.effectiveMemberId??""} focusId={focusReference} onSaved={()=>refresh(true)}/>:<EnterpriseModelEditor key={JSON.stringify(visionOrigin)} visionOrigin={visionOrigin} workspace={workspace} canAdd={credentials&&channels} scope={scope} draftState={[draft,setDraft]} focusTarget={destination} imageOnly={textChoiceEnabled} disabled={blocked} unconfirmed={!!context.error} onSaved={()=>refresh(true)} onCredentials={credentials||channels?selected=>openSettings({area:"credentials",model:selected},selected.category):undefined} />)
     : area === "credentials" ? <ProviderSelectionAvailability value={hasDefaults?{text:textChoiceEnabled,revision:publishedRevision,purposes:!!published.data?.modelPurposesEnabled,checking:checkingDefaults||blocked,retry:retryDefaults}:undefined}>
       {workspace&&channels&&!blocked&&(!configure?
        <p>当前账号只能管理提供方，请有模型设置权限的管理员选择默认型号。</p>:
        published.isError?<p role="alert">未能读取企业默认设置，暂时无法选用型号。<Button variant="link" onClick={()=>void published.refetch()}>重新读取默认设置</Button></p>:null)}
       <ChannelCredentialsManager scope={scope} testMemberId={context.permissions.includes("workbench.ai.connection.test")?context.effectiveMemberId??undefined:undefined} focusModel={model} disabled={blocked} unconfirmed={!!context.error} onSaved={()=>refresh(true)}
       directoryOrganization={enterpriseSection==="providers"&&channels?name:undefined} providerRoute={providerRoute}
       searchHref={channels&&credentials&&searchAvailable.data&&!searchAvailable.isError?providerWorkspaceHref("enterprise",{step:"brave-search"}):undefined}
       activeChannelId={focusChannel??activeChannelId} canManageKeys={credentials} providerWorkspace={enterpriseSection==="provider-models"} manageChannelsMemberId={channels?context.effectiveMemberId??undefined:undefined}
       onSelectModel={configure&&published.data&&!published.isError&&!context.error?(connection,reference)=>{
        setFocusChannel(connection.connectionId);
        if(textChoiceEnabled){
         setFocusReference(reference.id);
         openSettings({area:"enterprise",category:"text"},"text");
         return;
        }
        const current=published.data?.revision;
        const revision=current?.id??"NONE";
        const selection=draft?.expectedRevision===revision?draft.selection:(current?.payload.sharedModels?.schemaVersion===1?categorySelection(current.payload.sharedModels):defaults);
        setDraft({expectedRevision:revision,selection:{...selection,text:reference,defaultChannel:connection.channel}});
        openSettings({area:"enterprise",category:"text"},"text");
       }:undefined} /></ProviderSelectionAvailability>
       : area==="platform-images"||area==="platform-multimodal"?<PlatformChannelConfiguration key={area} scope={scope} member={context.effectiveMemberId??""}
          imagePurpose={area==="platform-images"?"generation":"planning"} imageAccount={imageTarget?.connectionId} imageService={imageTarget?.service}
          imagePricesHref={workspace?withPlatformServiceType(platformModelPricesPath,platformType):undefined}
          imageProviderHref={workspace?withPlatformServiceType(providerWorkspaceHref("platform",{step:"list"}),platformType):undefined}
          disabled={blocked} onSaved={()=>refresh(true)}
          onManageImagePrices={!workspace?()=>openSettings({area:"platform-prices"}):undefined}/>
       : area==="platform-text"?platformText

       : <OfficialPriceEditor scope={scope} usageMember={workspace&&canMaintain?member:undefined} canPublish={canMaintain&&!blocked} disabled={blocked} unconfirmed={!!context.error} onSaved={()=>refresh(true)} />)}
   {area==="enterprise"&&(!enterpriseSection||enterpriseSection==="text")&&registeredChat}
   {dedicatedPurposes&&(published.isError&&!hasDefaults?<ConsoleState kind="error" title="暂时无法确认业务用途"><Button variant="outline" onClick={()=>void published.refetch()}>重新读取</Button></ConsoleState>:
    !published.data?<ConsoleState kind="loading" title="正在读取业务用途"/>:
    <EnterpriseModelPurposes publishedRevision={publishedRevision} retryRead={retryDefaults} key={JSON.stringify(originModel)} originModel={originModel} scope={scope} member={member} imageDefaults={imageDefaults} disabled={blocked||checkingDefaults} presentation="workspace"
     choicesAvailable={!!published.data.modelPurposesEnabled} conversationRoute={route} plainChat={registeredChatEnabled} onSaved={()=>refresh(true)}
     pictures={published.data.imagePurposeChoiceEnabled}/>)}
   {area==="enterprise"&&!enterpriseSection&&published.data?.modelPurposesEnabled&&hasDefaults&&<EnterpriseModelPurposes publishedRevision={publishedRevision} scope={scope} imageDefaults={imageDefaults}
     member={member} disabled={blocked||checkingDefaults} retryRead={retryDefaults} conversationRoute={route} plainChat={registeredChatEnabled} onSaved={()=>refresh(true)}/>}
   {area==="enterprise"&&!enterpriseSection&&published.data?.imagePurposeChoiceEnabled&&<EnterpriseImagePurposeChoices scope={scope}
     member={member} disabled={blocked} onSaved={()=>refresh(true)}/>}
   {!workspace && !dedicatedPurposes && !providerRoute && area !== "credentials" && area !== "search" && <details className={styles.help}>
     <summary>AI 点数如何结算</summary>
     <p>1 AI 点等于 ¥0.01。使用平台模型时，按实际记录的用量和适用的参考价与汇率结算。缺少可靠用量时，结算保留为待确认。企业自有渠道的费用由供应商结算。</p>
   </details>}
 </div>;
}
function usePublish(scope:ModelRouteScope,family:"enterprise"|"platform-prices",refresh:()=>Promise<unknown>){
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["model-route-pricing",family,"unified-v1"],pendingSchema,{storage:"session",maxLength:16384});
 const [busy,setBusy]=useState(false),[failure,setFailure]=useState<unknown>(),[receipt,setReceipt]=useState<RouteRevision|null>(null),active=useRef(true),running=useRef(false),controller=useRef<AbortController|null>(null);
 useEffect(()=>{active.current=true;return()=>{active.current=false;controller.current?.abort()}},[]);
 async function run(work:(signal:AbortSignal)=>Promise<void>){if(running.current)return;running.current=true;setBusy(true);setFailure(undefined);const abort=new AbortController();controller.current=abort;try{await work(abort.signal)}catch(error){if(active.current)setFailure(error)}finally{running.current=false;if(active.current)setBusy(false)}}
 async function publish(input:RouteInput|PriceInput){if(!pending.ready||pending.command||pending.error)return;await run(async signal=>{const intent={key:crypto.randomUUID(),input};pending.persist(intent);try{const result=await modelRouteRequest(scope,"/"+family+"/publish",routeReceipt,{method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":intent.key},body:JSON.stringify(input),signal});if(active.current){pending.clear(intent);setReceipt(result.receipt);await refresh()}}catch(error){if(active.current&&error instanceof ModelRouteError&&error.status<500&&error.code!=="OUTCOME_UNKNOWN")pending.clear(intent);throw error}})}
 function verifyReceipt(receipt:RouteRevision,intent:{key:string;input:RouteInput|PriceInput}){
  const platform=family==="platform-prices";
  if(receipt.key!==intent.key||receipt.actorId!==scope.userId||receipt.parent!==intent.input.expectedRevision||receipt.scope.organizationId!==(platform?"platform-ai-models":scope.organizationId)||receipt.scope.capability!==(platform?"ai.models.official-prices":"ai.models.enterprise"))throw new ModelRouteError("OUTCOME_UNKNOWN");
  const matches=platform?!!receipt.payload.platformPrices&&canonicalPriceFacts(receipt.payload.platformPrices)===canonicalPriceFacts(priceInput.parse(intent.input)):!!receipt.payload.sharedModels&&JSON.stringify(categorySelection(receipt.payload.sharedModels))===JSON.stringify(routeInput.parse(intent.input).selection);
  if(!matches)throw new ModelRouteError("OUTCOME_UNKNOWN");
 }
 async function verify(){const intent=pending.command;if(!intent)return;await run(async signal=>{const result=await modelRouteRequest(scope,"/"+family+"/receipts/"+encodeURIComponent(intent.key),routeReceipt,{signal});verifyReceipt(result.receipt,intent);if(active.current){pending.clear(intent);setReceipt(result.receipt);await refresh()}})}
 return {busy,failure,receipt,run,publish,verify,pending,active,locked:busy||!pending.ready||!!pending.command||pending.error};
}
function EnterpriseHistory({scope,current,unconfirmed}:{scope:ModelRouteScope;current?:string;unconfirmed:boolean}){
 const history=useQuery({queryKey:[...settingsKey(scope),"history","enterprise"],queryFn:({signal})=>readEnterpriseHistory(scope,signal),enabled:!unconfirmed,retry:false,gcTime:0,refetchOnWindowFocus:false});
 return <Card className={styles.panel}>
  <h2>已发布的企业模型配置</h2>
  {unconfirmed?<p role="alert">当前企业状态无法确认。</p>:history.isPending?<p role="status">正在读取变更记录…</p>:history.isError?
   <Button variant="outline" onClick={()=>void history.refetch()}>重新读取变更记录</Button>:history.data.revisions.length?
   <ul className={styles.historyList}>{history.data.revisions.map(row=><li key={row.id} className={styles.historyRow}><strong>{row.id}{current===row.id?" · 当前版本":""}</strong><time dateTime={row.publishedAt}>{new Date(row.publishedAt).toLocaleString("zh-CN")}</time></li>)}</ul>:
   <p>暂无发布记录。</p>}
 </Card>;
}

function PublishStatus({state,disabled=false}:{state:ReturnType<typeof usePublish>;disabled?:boolean}){return <>{state.failure?<p role="alert" className={styles.error}>{message(state.failure)}</p>:null}{state.pending.command||state.pending.error?<Card className={styles.panel}><h2>发布结果待核实</h2><p>请求编号：{state.pending.command?.key??"记录读取失败"}。请查询本次结果，确认后再提交其他修改。</p><Button disabled={disabled||state.busy||!state.pending.command} onClick={()=>void state.verify()}>查询本次发布结果</Button></Card>:null}{state.receipt?<Card className={styles.panel} role="status"><h2>发布回执</h2><p>{state.receipt.id} · {state.receipt.publishedAt}</p><p>这是本次发布结果，实际当前版本以重新读取为准。</p></Card>:null}</>}
function EnterpriseImageDefaultAction({scope,category,disabled,onSaved,card}:{
 card?:React.ReactNode;
 scope:ModelRouteScope;category:Exclude<typeof categories[number],"text">;disabled:boolean;onSaved:()=>Promise<void>;
}) {
 const [open,setOpen]=useState(false);
 const trigger=useRef<HTMLButtonElement>(null);
 const context=useWorkbenchContext();
 const title=category==="multimodal"?"更换默认图片理解模型":"更换默认商品图片模型";
 return <>{card?<button ref={trigger} type="button" disabled={disabled} className={styles.prototypeDefaultCard}
   aria-label={category==="multimodal"?"修改图片理解模型":"修改商品图片模型"} onClick={()=>setOpen(true)}>{card}</button>:
   <Button ref={trigger} variant="link" disabled={disabled} aria-label={title} onClick={()=>setOpen(true)}>更换</Button>}
  {open&&<AccountDialog title={title} returnFocusRef={trigger} onClose={()=>setOpen(false)}>
   {context.error&&<p role="alert">暂时无法确认当前企业。<Button variant="link" onClick={()=>void context.retry()}>重新核对</Button></p>}
   <EnterpriseModelEditor scope={scope} imageOnly workspace compactImage={category} disabled={disabled} onSaved={onSaved}/>
  </AccountDialog>}
 </>;
}

function linkedVision(models:ModelOption[],hint:ProviderModelHint){
 const eligible=models.filter(option=>option.source==="enterprise"&&option.model===hint.model&&option.sourceVersion===hint.version&&
  option.reference.version.startsWith("vision-v1-"+hint.connectionId+".media-")&&availableVisionQuote(option));
 return eligible.length===1?eligible[0]:undefined;
}

type ModelEditorProps = {
 visionOrigin?:ProviderModelHint;
 workspace?:boolean;
 canAdd?:boolean;
 scope:ModelRouteScope;
 draftState?:[RouteInput|null,(draft:RouteInput|null)=>void];
 focusTarget?:ModelDestination;
 imageOnly?:boolean;
 compactImage?:Exclude<typeof categories[number],"text">;
 disabled?:boolean;
 unconfirmed?:boolean;
 onSaved?:()=>Promise<void>;
 onCredentials?:(model:ModelOption)=>void;
};

export function EnterpriseModelEditor({scope,visionOrigin,draftState,focusTarget,imageOnly=false,compactImage,workspace=false,canAdd=false,disabled=false,unconfirmed=false,onSaved,onCredentials}:ModelEditorProps){
 const published=usePublishedModels(scope,!unconfirmed);
 const imageWorkspace=imageOnly&&workspace;
 const [editingImage,setEditingImage]=useState<ModelServiceCategory|undefined>(compactImage);
 const options=useQuery({queryKey:[...settingsKey(scope),"options"],queryFn:({signal})=>readWorkspace(scope,"/enterprise/options",routeOptions,{signal}),enabled:!unconfirmed,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const history=useQuery({queryKey:[...settingsKey(scope),"history","enterprise"],queryFn:({signal})=>readEnterpriseHistory(scope,signal),enabled:!unconfirmed&&!imageWorkspace,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const localDraft=useState<RouteInput|null>(null);
 const [draft,setDraft]=visionOrigin?localDraft:draftState??localDraft;
 const [launch,setLaunch]=useState<"resolved"|"missing">();
 const [preview,setPreview]=useState<{input:RouteInput;value:z.infer<typeof routePreview>;readAt:number;optionsAt:number}|null>(null);
 const state=usePublish(scope,"enterprise",async()=>{
  setDraft(null);
  setEditingImage(compactImage);
  setPreview(null);
  await (onSaved ? onSaved() : Promise.all([published.refetch(),options.refetch(),history.refetch()]));
 });
 const current=published.data?.revision,id=current?.id??"NONE",publishedChoice=current?.payload.sharedModels&&categorySelection(current.payload.sharedModels);
 const choice=draft?.selection??(imageOnly?{unitVersion:"ai-micropoint-v1" as const,...publishedChoice,schemaVersion:2 as const}:publishedChoice??defaults);
 const imageDefaults=published.data?.imageDefaultsEnabled===true;
 const editableCategories=categories.filter(category=>(!imageOnly||category!=="text")&&(!imageDefaults||category!=="image-generation"));
 const loading=published.isPending||options.isPending;
 const readFailed=published.isError||options.isError;
 const draftStale=!!draft&&draft.expectedRevision!==id;
 const offline=useModelOffline();
 const editingBlocked=disabled||offline||state.locked||draftStale||published.fetchStatus!=="idle"||options.fetchStatus!=="idle";
 const optionsData=options.data;
 // A provider link can seed a local draft once. Later reads must not overwrite edits or reapply a cancelled choice.
 if(visionOrigin&&imageWorkspace&&!launch&&!loading&&!readFailed&&!editingBlocked&&!unconfirmed&&optionsData&&published.data){
  const linked=linkedVision(optionsData.models,visionOrigin);
  setLaunch(linked?"resolved":"missing");
  if(linked&&!draft&&(!choice.multimodal||!sameReference(choice.multimodal,linked.reference))){
   localDraft[1]({expectedRevision:id,selection:{...choice,multimodal:linked.reference},visionQuote:linked.quote});
   setEditingImage("multimodal");
  }
 }
 function needsQuote(ref:RouteInput["selection"]["multimodal"]){
  return !!ref&&dynamicVision(ref)&&(!publishedChoice?.multimodal||!sameReference(ref,publishedChoice.multimodal));
 }
 function quoteFor(ref:ModelOption["reference"]){
  const matches=optionsData?.models.filter(m=>m.category==="multimodal"&&sameReference(m.reference,ref));
  return matches?.length===1?availableVisionQuote(matches[0]):undefined;
 }
 const vision=choice.multimodal;
 const quoteStale=!!vision&&needsQuote(vision)&&(!draft?.visionQuote||draft.visionQuote!==quoteFor(vision));
 const unavailableCategories=editableCategories.filter(category=>{
  const selected=choice[keyFor[category]];
  if(!selected)return !imageOnly;
  const previous=publishedChoice?.[keyFor[category]];
  if(imageOnly&&previous&&sameReference(previous,selected))return false;
  return !optionsData?.models.some(model=>model.category===category&&model.reference.id===selected.id&&model.reference.version===selected.version);
 });
 const validSelection=!quoteStale&&unavailableCategories.length===0&&(imageOnly?!!draft:!!choice.defaultChannel&&!!optionsData?.channels.includes(choice.defaultChannel));
 const conflict=!!draft?.visionQuote&&state.failure instanceof ModelRouteError&&state.failure.code==="CONFLICT";
 const currentPreview=!conflict&&!quoteStale&&!readFailed&&preview&&preview.readAt===published.dataUpdatedAt&&preview.optionsAt===options.dataUpdatedAt&&preview.input.expectedRevision===id?preview:null;
 function choose(selection:RouteInput["selection"]|null) {
  setPreview(null);
  if(!selection){setDraft(null);return}
  const ref=selection.multimodal;
  const visionQuote=ref&&needsQuote(ref)?vision&&sameReference(vision,ref)?draft?.visionQuote:quoteFor(ref):undefined;
  setDraft({expectedRevision:id,selection,...visionQuote?{visionQuote}:{}});
  if(launch==="missing")setLaunch("resolved");
 }
 function select(key:keyof typeof keyFor,value:string){
  const model=optionsData?.models.find(m=>m.category===key&&m.reference.id+"/"+m.reference.version===value);
  if(model)choose({...choice,[keyFor[key]]:model.reference});
 }
 async function validate(){
  if(loading||readFailed||editingBlocked||!validSelection||!published.data)return;
  const input=routeInput.parse({expectedRevision:id,selection:choice,visionQuote:needsQuote(vision)?draft?.visionQuote:undefined});
  setPreview(null);
  const readAt=published.dataUpdatedAt,optionsAt=options.dataUpdatedAt;
  await state.run(async signal=>{
   const value=await modelRouteRequest(scope,"/enterprise/validate",routePreview,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(input),signal});
   if(!matchesRoutePreview(input,value))throw new ModelRouteError("CONFLICT",409);
   if(input.visionQuote&&vision){
    const expected=optionsData?.models.find(m=>m.category==="multimodal"&&sameReference(m.reference,vision));
    const actual=value.preview.models.find(m=>m.category==="multimodal");
    if(!expected||!actual||expected.model!==actual.model||expected.channel!==actual.channel||expected.sourceVersion!==actual.sourceVersion)
     throw new ModelRouteError("CONFLICT",409);
   }
   if(state.active.current)setPreview({input,value,readAt,optionsAt});
  });
 }
 function reload() {
  setPreview(null);
  void Promise.all([published.refetch(),options.refetch()]);
 }
 const previewHeading = useRef<HTMLHeadingElement>(null);
 const linkedHeading=useRef<HTMLHeadingElement>(null);
 const linked=!!launch;
 useEffect(()=>{if(linked)linkedHeading.current?.focus()},[linked]);
 const sectionHeading=useRef<HTMLHeadingElement>(null);
 const fields=useRef<Partial<Record<ModelServiceCategory,HTMLSelectElement|null>>>({});
 const lastFocusedTarget=useRef<ModelDestination>(null);
 useEffect(() => { if (currentPreview) previewHeading.current?.focus(); }, [currentPreview]);
 useEffect(()=>{
  if(!focusTarget?.category||focusTarget===lastFocusedTarget.current||loading||disabled||imageWorkspace)return;
  lastFocusedTarget.current=focusTarget;
  const anchor=window.location.hash;
  if(anchor==="#"+defaultModelEditorId("multimodal")||anchor==="#"+defaultModelEditorId("image-generation"))return;
  (fields.current[focusTarget.category]??sectionHeading.current)?.focus();
 },[focusTarget,loading,disabled,imageWorkspace]);
 function renderModel(category:typeof categories[number]) {
  const candidates = optionsData?.models.filter(model => model.category === category)??[];
  const key = keyFor[category];
  const ref = choice[key];
  const selected = candidates.find(model => !!ref&&sameReference(model.reference,ref));
  const publishedRef = current?.payload.sharedModels?.[key];
  const publishedModel=published.data?.preview?.models.find(item=>item.category===category);
  const matchesPublished=!!ref&&!!publishedRef&&sameReference(ref,publishedRef);
  const preset=isVisionPreset(selected??(matchesPublished?publishedModel:undefined));
  const visibleCandidates=candidates.filter(model=>!isVisionPreset(model));
  const hasReady=visibleCandidates.some(model=>model.ready&&(category!=="multimodal"||!dynamicVision(model.reference)||!!availableVisionQuote(model)));
  const noVisionChoices="暂无可选的图片理解模型。请联系管理员核对平台是否已开放看图理解，或在企业自有提供方中测试支持看图的型号。";
  const presetNotice=<p>{missingVisionModel}。{hasReady?"请选择可用的图片理解模型。":noVisionChoices}</p>;
  const control=<label className={styles.field}>
    <strong>{modelLabels[category]}</strong>
    <select disabled={imageWorkspace&&editingBlocked} ref={element=>{fields.current[category]=element}} value={ref?ref.id+"/"+ref.version:""} onChange={event => select(category, event.target.value)}>
      {preset&&ref?<option disabled value={ref.id+"/"+ref.version}>系统预设（未生效）</option>:
       !selected&&<option value={ref?ref.id+"/"+ref.version:""}>{ref?ref.id+"（原版本当前不可用）":"尚未选择"}</option>}
      {(["platform","enterprise",undefined] as const).flatMap(source=>{
       const group=visibleCandidates.filter(model=>model.source===source);
       if(!group.length)return [];
       return [<optgroup key={source??"unknown"} label={source==="platform"?"平台已开放":serviceSourceLabel(source)}>{group.map(model => {
        const value = model.reference.id + "/" + model.reference.version;
        const sameName = candidates.some(other => other !== model && other.model === model.model && other.channel === model.channel);
        const currentLabel = publishedRef && sameReference(publishedRef, model.reference) ? "当前已发布 · " : "";
        const readiness = model.ready ? "模型配置符合条件" : reasonLabels[model.reason??""] ?? "尚未就绪，请核对账号或改选其他型号";
        const suffix = sameName ? `（${currentLabel}${readiness}）` : model.ready ? "" : "（尚未就绪）";
        const stopped=model.reason==="CHANNEL_DISABLED"||model.reason==="MODEL_BINDING_DISABLED"||
         category==="multimodal"&&dynamicVision(model.reference)&&!availableVisionQuote(model);
        const retain=!!publishedRef&&sameReference(publishedRef,model.reference);
        const duplicateChannel=!!model.channelName&&candidates.some(other=>other!==model&&other.model===model.model&&other.channelName===model.channelName);
        return <option key={value} value={value} disabled={stopped&&!retain}>{model.channelName?model.channelName+" · "+model.model:model.model+" · "+model.channel}{duplicateChannel?`（编号末尾 ${model.reference.id.slice(-8)}）`:""}{suffix}</option>;
       })}</optgroup>];
      })}
    </select>
  </label>;
  if(imageWorkspace&&category!=="text") {
   const changed=!!draft&&!!ref&&!matchesPublished;
   const editing=editingImage===category;
   const active=changed?selected:publishedModel??selected;
   const unconfigured=isVisionPreset(active);
   const showChoices=category==="multimodal"?hasReady:visibleCandidates.length>0;
   return <Card key={category} className={panel.card}>
    <section className={panel.setting} id={defaultModelEditorId(category)} aria-label={defaultsInfo[category].title}>
     <header>
      <div className={panel.identity}><CategoryIcon category={category}/><h2 ref={category==="multimodal"?linkedHeading:undefined} tabIndex={-1}>{category!=="multimodal"&&"企业默认 · "}{defaultsInfo[category].title}</h2></div>
      <StatePill ready={!changed&&active?.ready} attention={!active?.ready}>{changed?"待确认":active?.ready?"已配置":active&&!unconfigured?"待处理":"未配置"}</StatePill>
     </header>
     {unconfigured?presetNotice:active?<div className={panel.selected}>
       {!active.ready&&!changed&&<p>原配置</p>}
       <ModelName model={active}> · {serviceSourceLabel(active.source)} · {active.ready?businessFeeLabel(active):"暂不可用"}</ModelName>
       {!active.ready&&<p>{reasonLabels[active.reason??""]??"当前型号不可用，请重新选择。"}</p>}
      </div>:<p>{ref?"原型号暂时不可用。":"尚未选择模型。"}</p>}
     {category==="multimodal"&&<>
      {!showChoices&&!unconfigured&&<p>{noVisionChoices}</p>}
      {conflict&&<Button variant="outline" disabled={editingBlocked} onClick={reload}>重新读取图片理解配置</Button>}
      {launch==="missing"&&<p role="status">该账号的型号或核验状态已变化。请重新选择，或返回提供方核对测试结果和参考价。</p>}
      {quoteStale&&!draftStale&&<p role="alert">图片理解的报价或可用状态已变化，请取消更改后重新选择。</p>}
      <p>Chat 图片提问、分析商品图片和自有商品录入默认跟随此模型，已单独指定的业务不变。各业务仍受权限和费用上限限制。</p>
      {active?.source==="enterprise"&&<p>仅支持平台扣点的商品业务无法使用企业自有账号，请为这些业务选择平台模型。</p>}
     </>}
     {!compactImage&&<PurposeShortcut scope={scope} category={category} text={published.data?.modelPurposesEnabled} imageDefaults={imageDefaults} image={published.data?.imagePurposeChoiceEnabled}/>}
     {editing&&(category!=="multimodal"||showChoices)&&<div className={panel.subpanel}>{control}
      {selected&&!preset&&<p>{serviceSourceLabel(selected.source)} · {businessFeeLabel(selected)}</p>}
      {selected?.price&&<ModelReadiness model={selected} showModel={false}/>}
     </div>}
     {!compactImage&&<div className={styles.actions}>
      {showChoices&&<Button aria-expanded={editing} aria-label={(editing?"收起":"调整")+defaultsInfo[category].title}
       variant={editing?"outline":"default"} disabled={editingBlocked} onClick={()=>setEditingImage(editing?undefined:category)}>{editing?"收起选择":"调整选择"}</Button>}
      {category!=="multimodal"&&!showChoices&&<p>暂无可选模型，请联系平台管理员。</p>}
      {active?.reason==="CREDENTIAL_NOT_ADMITTED"&&onCredentials&&<Button asChild variant="outline"><Link href={providerWorkspaceHref("enterprise",{step:"list"})} prefetch={false}>查看提供方</Link></Button>}
     </div>}
    </section>
   </Card>;
  }
  return <div className={styles.modelCard} id={category==="text"?undefined:defaultModelEditorId(category)} key={category}>
    {(category!=="multimodal"||visibleCandidates.length>0||!preset&&!!ref)&&control}
    {preset?presetNotice:visibleCandidates.length===0?<p>{category==="multimodal"?noVisionChoices:"暂无可选模型，请联系系统维护人员。"}</p>:selected&&<ModelReadiness model={selected} showModel={false}/>}
   {selected?.reason==="CREDENTIAL_NOT_ADMITTED"&&(onCredentials?
    <Button variant="outline" size="sm" onClick={()=>onCredentials(selected)}>核对候选模型的渠道</Button>:
    <p>如需管理渠道，请联系本企业渠道管理员。</p>)}
  </div>;
 }
 return <>
 {!unconfirmed&&<>
   {imageWorkspace&&!loading&&!readFailed&&optionsData&&published.data?<div className={panel.stack}>
    {draftStale&&<div role="alert"><p>企业模型已更新，请核对当前版本后重新选择。</p><Button variant="outline" disabled={disabled||state.locked} onClick={()=>choose(null)}>放弃草稿并载入当前版本</Button></div>}
    {(!compactImage||compactImage==="multimodal")&&renderModel("multimodal")}
    {!imageDefaults&&(!compactImage||compactImage==="image-generation")&&renderModel("image-generation")}
    {compactImage&&<p>仅调整这一类企业默认模型。跟随该默认的业务会改变，已单独指定的用途不变。</p>}
    {draft&&<div className={panel.tools}>
     <Button disabled={!validSelection||editingBlocked} onClick={()=>void validate()}>检查并预览</Button>
     <Button variant="outline" disabled={state.locked} onClick={()=>choose(null)}>取消更改</Button>
     <span role="status">所选型号尚未保存。</span>
    </div>}
    {canAdd&&<Card className={panel.card}>
     <h2>使用企业自有图片渠道</h2>
     <div className={panel.tools}><Button asChild variant="outline"><Link href={providerWorkspaceHref("enterprise",{step:"list"})} prefetch={false}>管理图片渠道</Link></Button>
      <Button asChild variant="outline"><Link href={providerWorkspaceHref("enterprise",{step:"add"})} prefetch={false}>添加提供方</Link></Button></div>
    </Card>}
   </div>:<Card className={styles.panel}>
     <div className={styles.sectionHeader}>
       <div>
         <h2 ref={sectionHeading} tabIndex={-1}>{imageOnly?"图片模型配置":"企业共用模型"}</h2>
         <p>{imageDefaults?"在这里管理图片理解模型。":imageOnly?"管理当前的商品图片和图片理解模型。":"为企业成员选择文本、商品图片和图片理解模型。"}</p>
       </div>
       <Button variant="outline" disabled={disabled||state.busy} onClick={reload}>重新读取当前配置</Button>
     </div>
     {loading ? <p role="status">正在读取模型配置…</p>
       : readFailed||!optionsData||!published.data ? <p role="alert">{published.isError?"当前配置暂时无法确认。请重试，仍失败时联系系统维护人员。":"可选模型暂时无法读取，请重试。"}</p>
         : <>
           <p>当前版本：{current?.id ?? "暂无"} · {published.data.status === "READY" ? "已发布" : published.data.status === "UNCONFIGURED" ? "尚未发布" : "已发布，部分模型待处理"}</p>
           {draftStale&&<div role="alert"><p>企业模型已更新，请核对当前版本后重新选择。</p><Button variant="outline" disabled={disabled||state.locked} onClick={()=>choose(null)}>放弃草稿并载入当前版本</Button></div>}
           <fieldset disabled={editingBlocked} className={styles.form}>
             {!imageOnly&&<label className={`${styles.field} ${styles.channelField}`}>
               <strong>默认渠道</strong>
               <select value={choice.defaultChannel} onChange={event => choose({...choice, defaultChannel: event.target.value})}>
                 {!!choice.defaultChannel&&!optionsData.channels.includes(choice.defaultChannel)&&<option value={choice.defaultChannel}>{choice.defaultChannel}（当前不可用）</option>}
                 {optionsData.channels.map(channel => <option key={channel}>{channel}</option>)}
               </select>
             </label>}
             <div className={styles.modelGrid}>
               {editableCategories.map(renderModel)}
             </div>
             {!validSelection&&!imageOnly&&<p>请选择当前可用的默认渠道和三类候选型号，再检查并发布。</p>}
             <div className={styles.actions}><Button disabled={!validSelection} onClick={() => void validate()}>检查并预览</Button></div>
           </fieldset>
         </>}
   </Card>}
   {currentPreview && <Card className={styles.panel}>
     <h2 ref={previewHeading} tabIndex={-1}>确认企业模型配置</h2>
     <div className={styles.modelGrid}>
       {currentPreview.value.preview.models.filter(model=>editableCategories.includes(model.category)&&(!compactImage||model.category===compactImage)).map(model =>
        <div className={styles.modelCard} key={model.category}><ModelReadiness model={model} />
         {(compactImage||model.category==="multimodal"&&model.source)&&!isVisionPreset(model)&&<p>{serviceSourceLabel(model.source)} · {businessFeeLabel(model)}</p>}
        </div>)}
     </div>
     <p>{imageOnly?"确认保存本次图片模型配置。":"三类模型选择一并保存，使用时分别检查所选模型。"}发布配置不会发起模型调用或启用尚未就绪的功能。已有回执和待确认费用会保留。</p>
     {!currentPreview.value.preview.ready && <p>部分模型还需配置，请在对应业务页核对使用条件。</p>}
     <div className={styles.actions}>
       <Button disabled={editingBlocked||readFailed||!validSelection} onClick={() => void state.publish(currentPreview.input)}>{imageOnly?"确认保存图片模型":"确认发布三类模型"}</Button>
     </div>
   </Card>}
   {!imageWorkspace&&<History rows={history.isError?[]:history.data?.revisions??[]} current={id} select={row=>{if(!imageOnly&&row.payload.sharedModels?.schemaVersion===1)choose(categorySelection(row.payload.sharedModels))}} disabled={editingBlocked||readFailed||loading||imageOnly} loading={history.isPending} failed={history.isError} retry={()=>void history.refetch()}/>}
 </>}
 <PublishStatus state={state} disabled={disabled}/>
 </>;
}

function ModelReadiness({ model, showModel = true }: { model: ModelOption; showModel?: boolean }) {
 if(isVisionPreset(model))return <p>图片理解 · {missingVisionModel}</p>;
 return <div className={styles.summary}>
   {showModel && <h3>{modelLabels[model.category]}：{model.category==="multimodal"&&model.channelName&&model.channelName+" · "}{model.model}</h3>}
   <p data-ready={model.ready} className={styles.readiness}>{model.ready ? "模型配置符合条件" : reasonLabels[model.reason ?? ""] ?? "当前型号不可用，请重新读取状态或改选其他型号"}</p>
   {model.price ? <details className={styles.rateDetails}>
     <summary>参考价与汇率</summary>
     <RateSummary rates={model.price.rates} currency={model.price.currency} />
     <p>价目版本 {model.price.priceVersion}</p>
     <p>1 {model.price.currency} = {formatCurrencyMicros(model.price.cnyMicrosPerCurrencyUnit)} 元人民币 · 汇率版本 {model.price.fxVersion}</p>
   </details> : model.source==="enterprise"&&model.billingMode==="usage_only"?null:<p>暂无适用参考价或汇率。</p>}
 </div>;
}

const priceHistoryTime=new Intl.DateTimeFormat("zh-CN",{dateStyle:"medium",timeStyle:"medium",timeZone:"Asia/Shanghai"});

function priceHistoryLabels(rows:RouteRevision[]) {
 const atSecond=rows.map(row=>priceHistoryTime.format(new Date(row.publishedAt)));
 const precise=rows.map((row,index)=>{
  const label=atSecond[index];
  if(atSecond.indexOf(label)===atSecond.lastIndexOf(label)) return label;
  // The stored timestamp can be more precise than a JavaScript Date.
  const fraction=/\.(\d{1,9})(?:Z|[+-]\d{2}:\d{2})$/.exec(row.publishedAt)?.[1].replace(/0+$/,"");
  return fraction?`${label}.${fraction}`:label;
 });
 const ordinals=new Map<string,number>();
 return precise.map(label=>{
  if(precise.indexOf(label)===precise.lastIndexOf(label)) return label;
  const ordinal=(ordinals.get(label)??0)+1;
  ordinals.set(label,ordinal);
  return `${label} · 同一时刻第 ${ordinal} 条`;
 });
}

function History({ rows, current, select, disabled, loading, failed, retry, priceHistory }: {
 rows: RouteRevision[];
 current: string;
 select: (row: RouteRevision) => void;
 disabled: boolean;
 loading?: boolean;
 failed?: boolean;
 retry?: () => void;
 priceHistory?: { publishedAt?: string };
}) {
 const historyId=useId();
 const title=priceHistory?"发布历史":"最近版本";
 const timestamps=priceHistory?priceHistoryLabels(rows):[];
 const content=loading ? <p role="status">正在读取{title}…</p> : failed ? <div>
   <p>{title}暂时无法读取。</p>
   <Button variant="outline" disabled={disabled} onClick={retry}>重新读取{title}</Button>
  </div> : rows.length ? <>
   <p>{priceHistory
    ? "载入为草稿会用该版本的全部参考价和汇率替换编辑区内容。重新校验并确认发布后才生效。"
    : "采用历史版本会载入编辑区，并按当前条件重新检查。"}</p>
   <ul className={styles.historyList}>
    {rows.map((row,index) => <li className={styles.historyRow} key={row.id}>
     <div>
      {priceHistory
       ? <strong id={`${historyId}-${index}`}>
        <time dateTime={row.publishedAt}>{timestamps[index]}</time>{row.id === current ? " · 当前版本" : ""}
       </strong>
       : <>
        <strong>{row.id}{row.id === current ? " · 当前版本" : ""}</strong>
        <p><time dateTime={row.publishedAt}>{row.publishedAt}</time> · {row.actorId}</p>
       </>}
     </div>
     <Button variant="outline" disabled={disabled} onClick={() => select(row)}
      aria-describedby={priceHistory?`${historyId}-${index}`:undefined}>
      {priceHistory?"载入为草稿":"用此版本重新编辑"}
     </Button>
    </li>)}
   </ul>
  </> : <p>暂无发布版本。</p>;

 return <Card className={styles.panel}>
  {priceHistory ? <details className={styles.historyDisclosure}>
   <summary>
    <strong>{title}</strong>
    {priceHistory.publishedAt&&<span>当前版本发布于 <time dateTime={priceHistory.publishedAt}>
     {priceHistoryTime.format(new Date(priceHistory.publishedAt))}
    </time>（北京时间）</span>}
   </summary>
   <div className={styles.historyEntries}>{content}</div>
  </details> : <>
   <h2>{title}</h2>
   {content}
  </>}
 </Card>;
}
function RateSummary({rates,currency}:{rates:z.infer<typeof officialRates>;currency:string}){return <dl>{Object.entries(rates).filter(([,value])=>value>0).map(([key,value])=><div key={key}><dt>{rateLabels[key as keyof typeof rateLabels]}</dt><dd>{formatCurrencyMicros(value)} {currency}</dd></div>)}</dl>}
const priceTimeLabels={verifiedAt:"核验时间",effectiveFrom:"生效时间",effectiveUntil:"失效时间"} as const;
const automaticFXLabels=new Map(Object.entries({
 PREPARED:"准备就绪，等待启用",WAITING:"等待下一次周更新",CHECKING:"正在检查",SOURCE_UNAVAILABLE:"数据源不可用",
 NOT_READY:"暂不能更新，请检查汇率来源及配置",USD_CONFLICT:"人工美元汇率发生冲突，已停止自动发布并需核对",
 RETRYING:"版本冲突，正在重新检查",PUBLISHING:"正在发布",CHECKED:"上次检查完成",PUBLISHED:"上次已发布",
 UNKNOWN:"发布结果待核实",DRAINING:"正在停用",QUIESCED:"已停止自动发布",
}));
const currencyNames=new Intl.DisplayNames("zh-CN",{type:"currency"});
const rateTime=new Intl.DateTimeFormat("zh-CN",{dateStyle:"medium",timeStyle:"short",timeZone:"Asia/Shanghai"});

type PriceRow = PriceInput["prices"][number];

function PriceListAmounts({price}:{price:PriceRow}) {
 return <span className={styles.priceAmounts}>
  {compactReferenceRates(price).map(({key,label,amount})=><span key={key}>{label} · {amount}</span>)}
 </span>;
}

function currentExchangeRates(snapshot:Pick<PriceInput,"prices"|"fx">|undefined,at:number) {
 const usedCurrencies=new Map<string,Set<string>>();
 for(const price of snapshot?.prices??[]){
  if(price.currency==="CNY"||pricePeriod(price,at)!=="current")continue;
  const models=usedCurrencies.get(price.currency)??new Set<string>();
  models.add(price.model);
  usedCurrencies.set(price.currency,models);
 }
 return Array.from(usedCurrencies,([currency,models])=>{
  const rates=(snapshot?.fx??[]).filter(rate=>rate.currency===currency);
  return {currency,name:currencyNames.of(currency)??currency,models:[...models],
   current:currentExchangeRate(rates,currency,at),expired:rates.some(rate=>Date.parse(rate.effectiveUntil)<=at)};
 });
}

function localPriceTime(value:string) {
 const time=new Date(value);
 if(!Number.isFinite(time.getTime()))return "";
 return new Date(time.getTime()-time.getTimezoneOffset()*60000).toISOString().slice(0,19);
}

export function OfficialPriceEditor({scope,usageMember,canPublish:canMaintainPrice,disabled=false,unconfirmed=false,onSaved,target,onClose,channelName}:{
 scope:ModelRouteScope;canPublish:boolean;disabled?:boolean;unconfirmed?:boolean;onSaved?:()=>Promise<void>;
 usageMember?:string;target?:PlatformTextPriceTarget|null;onClose?:()=>void;channelName?:string;
}){
 const fullEditor=target===undefined;
 const automatic=useQuery({queryKey:["automatic-fx-status",scope],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices/automatic-fx",automaticFXStatus,{signal}),enabled:fullEditor,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const [fxStartState,setFxStartState]=useState<"ready"|"pending"|"unknown"|"started">("ready"),fxStartLock=useRef(false);
 async function startFX(){
  if(fxStartLock.current||!canPublish||fxStartState!=="ready"||automatic.data?.state!=="PREPARED")return;
  fxStartLock.current=true;setFxStartState("pending");
  try{const current=await modelRouteRequest(scope,"/platform-prices/automatic-fx",automaticFXStatus);if(current.state!=="PREPARED"){setFxStartState("unknown");await automatic.refetch();return}await modelRouteRequest(scope,"/platform-prices/automatic-fx/start",z.strictObject({state:z.literal("STARTED")}),{method:"POST",headers:{"Content-Type":"application/json"},body:"{}"});setFxStartState("started");await automatic.refetch()}catch{setFxStartState("unknown")}
 }
 const query=useQuery({queryKey:[...settingsKey(scope),"prices"],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices",routeCurrent,{signal}),enabled:target!==null&&!unconfirmed,retry:false,gcTime:0,refetchOnWindowFocus:false,refetchInterval:target!==null?60000:false});
 const canPublish=canMaintainPrice&&!disabled&&query.data?.platformPriceWriteAllowed!==false;
 const history=useQuery({queryKey:[...settingsKey(scope),"history","prices"],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices/history",routeHistory,{signal}),enabled:fullEditor&&!unconfirmed,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const [draft,setDraft]=useState<PriceInput|null>(null),[preview,setPreview]=useState<{input:PriceInput;value:z.infer<typeof pricePreview>}|null>(null),[fieldError,setFieldError]=useState("");
 const [showAllPrices,setShowAllPrices]=useState(false);
 const [priceDisclosure,setPriceDisclosure]=useState<{revision:string;indexes:number[]}>();
 const newPriceToFocus=useRef<number|null>(null);
 const state=usePublish(scope,"platform-prices",async()=>{
  setDraft(null);
  setPreview(null);
  setPriceDisclosure(undefined);
  await (onSaved ? onSaved() : Promise.all([query.refetch(),history.refetch()]));
 }),current=query.data?.revision,id=current?.id??"NONE",snapshot=current?.payload.platformPrices;
 const input=draft??{expectedRevision:id,prices:(snapshot?.prices??[]).map(withoutPublicationVersion),fx:(snapshot?.fx??[]).map(withoutPublicationVersion)};
 const draftStale=draft!==null&&draft.expectedRevision!==id;
 // A refreshed publication can replace the price at a given position.
 const expandedPrices=priceDisclosure?.revision===input.expectedRevision?priceDisclosure.indexes:[];
 function updateExpandedPrices(update:(indexes:number[])=>number[]) {
  const revision=input.expectedRevision;
  setPriceDisclosure(previous=>({
   revision,indexes:update(previous?.revision===revision?previous.indexes:[]),
  }));
 }
 const editingDisabled=state.locked||!canPublish||query.isError||query.isPending||draftStale;
 const hasChannelPrices=input.prices.some(price=>price.platformConnectionId);
 const registered=useQuery({
  queryKey:["model-services",scope,"platform-channels"],
  queryFn:({signal})=>readWorkspace(scope,"/platform-channels",platformChannelList,{signal}),
  enabled:fullEditor&&!unconfirmed&&(canPublish||hasChannelPrices),
  retry:false,gcTime:0,refetchOnWindowFocus:false,
 });
 const edit=(next:PriceInput)=>{setPreview(null);setDraft(next);setFieldError("")};
 async function validate(){
  if(state.locked||!canPublish||query.isError||!query.data||draftStale)return;
  const parsed=priceInput.safeParse(input);
  if(!parsed.success){
   const invalidPriceIndexes=parsed.error.issues.flatMap(({path})=>
    path[0]==="prices"&&typeof path[1]==="number"?[path[1]]:[]
   );
   if(fullEditor&&invalidPriceIndexes.length){
    updateExpandedPrices(previous=>Array.from(new Set([...previous,...invalidPriceIndexes])));
   }
   setFieldError("请补齐官网来源、核验及生效时间、币种、准确型号与价格。");
   return;
  }
  await state.run(async signal=>{
   const value=await modelRouteRequest(scope,"/platform-prices/validate",pricePreview,
    {method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(parsed.data),signal});
   if(state.active.current)setPreview({input:parsed.data,value});
  });
 }
 const interval={sourceUrl:"",verifiedAt:"",effectiveFrom:"",effectiveUntil:""},zeroRates={inputText:0,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:0,outputImage:0};
 const previewHeading = useRef<HTMLHeadingElement>(null);
 const scopedHeading=useRef<HTMLHeadingElement>(null);
 useEffect(() => { if (preview) previewHeading.current?.focus(); }, [preview]);
 useEffect(()=>{if(target?.model)scopedHeading.current?.focus()},[target?.model]);
 if(target===null)return <PublishStatus state={state} disabled={disabled}/>;
 if(target) {
  const targetPrice=draft?.prices.at(-1)??{...target,id:"",...interval,rates:zeroRates};
  const atCapacity=(snapshot?.prices.length??0)>=32;
  const fieldLocked=state.locked||!canPublish||unconfirmed||query.isError||!query.data||draftStale||atCapacity;
  function editTarget(patch:Partial<PriceInput["prices"][number]>) {
   if(fieldLocked)return;
   const currentRows=draft?draft.prices.slice(0,-1):input.prices;
   edit({...input,prices:[...currentRows,{...targetPrice,...patch,id:targetPrice.id||`text-${crypto.randomUUID()}`}]});
  }
  const confirmedPrice=preview?.value.snapshot.prices.find(row=>row.id===targetPrice.id);
  async function checkTargetPrice() {
   if(!draft||targetPrice.rates.inputText<=0||targetPrice.rates.outputText<=0) {
    setFieldError("请填写有效的输入和输出价格。");
    return;
   }
   await validate();
  }
  return <Card className={styles.panel}>
   <div className={styles.sectionHeader}><div><h2 tabIndex={-1} ref={scopedHeading}>补充参考价</h2><p>{target.model}{channelName&&" · "+channelName} · {target.currency}</p></div>
    <Button variant="outline" disabled={state.busy} onClick={onClose}>返回型号</Button>
   </div>
   {query.isError?<p role="alert">暂时无法读取当前参考价。</p>:null}
   {!query.isError&&query.isPending&&!unconfirmed?<p role="status">正在读取参考价…</p>:null}
   {atCapacity?<p role="alert">参考价目已达上限，请在「参考价格与汇率」核对已有价目。</p>:null}
   {draftStale||state.failure instanceof ModelRouteError&&state.failure.code==="CONFLICT"?<div className={styles.form}>
    <p role="alert">参考价或汇率有更新，请读取最新版本后重新核对。</p>
    <Button variant="outline" disabled={state.locked||disabled} onClick={()=>void state.run(async()=>{
     const current=await query.refetch({throwOnError:true});
     if(!state.active.current||!current.data)return;
     const latest=current.data.revision;
     if(!draft)return;
     edit({expectedRevision:latest?.id??"NONE",prices:[...(latest?.payload.platformPrices?.prices??[]).map(withoutPublicationVersion),targetPrice],
      fx:(latest?.payload.platformPrices?.fx??[]).map(withoutPublicationVersion)});
    })}>读取最新版本并保留输入</Button>
   </div>:query.isError&&<Button variant="outline" disabled={state.locked||disabled} onClick={()=>void query.refetch()}>重新读取参考价</Button>}
   <fieldset className={styles.form} disabled={fieldLocked}>
    <div className={styles.two}>
     <CurrencyField label={rateLabels.inputText} value={targetPrice.rates.inputText} change={inputText=>editTarget({rates:{...targetPrice.rates,inputText}})}/>
     <CurrencyField label={rateLabels.outputText} value={targetPrice.rates.outputText} change={outputText=>editTarget({rates:{...targetPrice.rates,outputText}})}/>
     {target.usageVersion==="openai-text-v1"&&<CurrencyField label={rateLabels.cachedInputText} value={targetPrice.rates.cachedInputText}
      change={cachedInputText=>editTarget({rates:{...targetPrice.rates,cachedInputText}})}/>}
    </div>
    <label className={styles.field}>参考价格来源<input value={targetPrice.sourceUrl} onChange={event=>editTarget({sourceUrl:event.target.value})}/></label>
    <div className={styles.grid}>{(Object.keys(priceTimeLabels) as Array<keyof typeof priceTimeLabels>).map(key=><label key={key} className={styles.field}>
     {priceTimeLabels[key]}<input type="datetime-local" step="1" value={localPriceTime(targetPrice[key])} onChange={event=>{
      const time=new Date(event.target.value);
      editTarget({[key]:Number.isFinite(time.getTime())?time.toISOString():""});
     }}/>
    </label>)}</div>
    <p>时间按此设备的时区（{Intl.DateTimeFormat().resolvedOptions().timeZone}）填写。</p>
    <Button onClick={()=>void checkTargetPrice()}>核对参考价</Button>
   </fieldset>
   {fieldError&&<p role="alert">{fieldError}</p>}
   {preview&&confirmedPrice&&<section className={styles.editorRecord} aria-label="参考价发布确认">
    <h3 ref={previewHeading} tabIndex={-1}>确认新参考价</h3>
    <strong>{confirmedPrice.model}{channelName&&" · "+channelName}</strong>
    <p>{confirmedPrice.sourceUrl} · {confirmedPrice.effectiveFrom} 至 {confirmedPrice.effectiveUntil}</p>
    <RateSummary rates={confirmedPrice.rates} currency={confirmedPrice.currency}/>
    <Button disabled={fieldLocked||preview.input.expectedRevision!==id} onClick={()=>void state.publish(preview.input)}>确认发布参考价</Button>
   </section>}
   <PublishStatus state={state} disabled={disabled}/>
  </Card>;
 }
 const currentRates=query.isSuccess?currentExchangeRates(snapshot,query.dataUpdatedAt):[];
 const exchangeRates=new Map(currentRates.map(rate=>[rate.currency,rate.current]));
 // A price ID can be reused in a separate effective period.
 const publishedPrices=new Map(snapshot?.prices.map(price=>[JSON.stringify(withoutPublicationVersion(price)),price]));
 const channelData=registered.isSuccess&&registered.data.organizationId===scope.organizationId?registered.data:undefined;
 const connections=channelData?.channels.map(row=>row.connection)??[];
 const priceRows=input.prices.map(price=>{
  const period=pricePeriod(price,query.dataUpdatedAt);
  const published=publishedPrices.get(JSON.stringify(price));
  const edited=!!draft&&!published;
  const needsRate=price.currency!=="CNY"&&query.isSuccess&&!exchangeRates.get(price.currency);
  const connection=connections.find(row=>row.connectionId===price.platformConnectionId);
  const name=modelChannelLabel(price.channel,connection?.registration?.name);
  const hasMatchingName=connections.some(other=>other.connectionId!==price.platformConnectionId&&
   modelChannelLabel(other.channel,other.registration?.name)===name);
  let channel=`${name} · 通用价目`;
  if(price.platformConnectionId){
   channel=connection?.registration?.name ? name : `${name} · 指定渠道`;
   if(connection?.registration?.name&&hasMatchingName){
    channel=`${name} · 渠道编号 ${connection.connectionId}`;
   }
  }
  const origin=published&&snapshot?.automatic?.find(a=>a.priceId===published.id&&a.priceVersion===published.version&&
    a.connectionId===published.platformConnectionId&&a.model===published.model);
  const tracking=origin&&(period==="expired"?"自动参考价已过期":!connection?"自动参考价，账号待核对":
   connection.revision!==origin.credentialRevision||!connection.enabled||!connection.keyPresent?"账号已变更或停用，自动参考价已失效":"自动跟随官方参考价");
  const managed=price.channel==="platform-bailian-text-setup-v1"||!!origin?.openAIProtocol||!!origin?.presetProtocol;
  return {price,period,edited,channel,tracking,managed,status:edited?"未发布修改":period==="scheduled"?"待生效":
    period==="expired"?"已过期":period==="unknown"?"生效时间待核对":needsRate?"缺少有效汇率":"生效中"};
 });
 const expiredPriceCount=priceRows.filter(row=>!row.edited&&row.period==="expired").length;
 const hasCurrentPrices=priceRows.some(row=>row.edited||row.period==="current");
 const usdRate=currentRates.find(rate=>rate.currency==="USD");
 const automaticStatus=automatic.isPending?"正在读取":automatic.isError?"未启用或状态未知":
  automaticFXLabels.get(automatic.data.state)??"尚无检查结果";
 const automaticConflict=automatic.data?.state==="USD_CONFLICT";
 const fxEdited=!!draft&&JSON.stringify(draft.fx)!==JSON.stringify((snapshot?.fx??[]).map(withoutPublicationVersion));
 return <>
 {!unconfirmed&&<>
 {usageMember&&!disabled&&(registered.isError?<p role="alert">读取测试账号失败。<Button variant="link" onClick={()=>void registered.refetch()}>重新读取账号</Button></p>
   :channelData?.canWrite&&<Card className={styles.panel}>
    <PlatformTestUsage scope={scope} member={usageMember} connections={channelData.channels}/>
   </Card>)}
 <Card className={styles.panel}>
   <div className={styles.sectionHeader}>
     <div><h2>模型参考价与人民币汇率</h2><p>参考价与汇率用于换算企业 AI 点数。已到期的参考配置需要更新。</p></div>
     <Button variant="outline" disabled={state.busy} onClick={()=>{void query.refetch();void automatic.refetch()}}>重新读取参考价与汇率</Button>
   </div>
   {query.isPending ? <p role="status">正在读取当前版本…</p> : query.isError ? <p role="alert">当前参考价格读取失败，暂不可发布。</p> : null}
   <section className={styles.notice} aria-label="当前参考汇率">
    <h3>当前参考汇率</h3>
    {query.isSuccess&&currentRates.length===0&&<p>暂无生效的外币价目。</p>}
    {currentRates.map(({currency,name,models,current:rate,expired})=><div className={styles.historyRow} key={currency}>
     {rate?<>
      <strong>1 {name} = {formatCurrencyMicros(rate.cnyMicrosPerCurrencyUnit)} 元人民币</strong>
      <p>有效至 <time dateTime={rate.effectiveUntil}>{rateTime.format(new Date(rate.effectiveUntil))}</time>（北京时间）</p>
     </>:<p role="alert">{name}{expired?"参考汇率已过期":"缺少生效的参考汇率"}。受影响价目 · {models.join("、")}</p>}
     {currency==="USD"&&!automaticConflict&&<p>自动更新 · {automaticStatus}</p>}
    </div>)}
    {automaticConflict&&<p role="alert">{automaticStatus}{usdRate&&`。相关价目 · ${usdRate.models.join("、")}`}</p>}
    {fxStartState==="pending"&&<p role="status">正在启用自动更新。</p>}
    {fxStartState==="unknown"&&<p role="alert">启用结果待核实，请勿重复启用。请先核对自动更新状态。</p>}
    {fxStartState==="started"&&<p role="status">已启动自动更新，正在读取状态。</p>}
   </section>
 <details className={styles.help}>
 <summary>管理汇率{fxEdited&&"（有未发布修改）"}</summary>
 <div className={styles.form}>
 <section className={styles.notice} aria-label="美元汇率自动更新">
  <div className={styles.sectionHeader}>
   <div><h3>美元汇率自动更新</h3><p>美元自动汇率每周更新一次，周内使用同一参考价。</p></div>
   {canPublish&&automatic.data?.state==="PREPARED"&&fxStartState==="ready"&&<Button onClick={()=>void startFX()}>启用每周自动更新</Button>}
  </div>
  {!usdRate&&!automaticConflict&&<p>自动更新 · {automaticStatus}</p>}
  {automatic.data?.checkedAt&&!automatic.data.checkedAt.startsWith("0001-")&&
   <p>最近检查 · <time dateTime={automatic.data.checkedAt}>{rateTime.format(new Date(automatic.data.checkedAt))}</time>（北京时间）</p>}
 </section>
 <fieldset disabled={editingDisabled} className={styles.form}>
 <section className={styles.editorGroup} aria-label="人民币汇率">
   <h3>人民币汇率</h3>
   {input.fx.length === 0 && <p>暂无人民币汇率。</p>}
   {input.fx.map((fx,index)=><section className={styles.editorRecord} key={index}><h4>{fx.currency || ("汇率 " + (index + 1))}</h4><div className={styles.grid}>{(["currency","rateDate","sourceUrl","verifiedAt","effectiveFrom","effectiveUntil"] as const).map(field=><label className={styles.field} key={field}><span>{{currency:"原币种（人民币价目无需汇率）",rateDate:"中间价日期 YYYY-MM-DD",sourceUrl:"外汇交易中心来源",verifiedAt:"核验时间（含时区）",effectiveFrom:"生效时间（含时区）",effectiveUntil:"失效时间（含时区）"}[field]}</span><input value={fx[field]} onChange={event=>edit({...input,fx:input.fx.map((f,i)=>i===index?{...f,[field]:event.target.value}:f)})}/></label>)}<CurrencyField label="1 单位原币兑人民币" value={fx.cnyMicrosPerCurrencyUnit} change={value=>edit({...input,fx:input.fx.map((f,i)=>i===index?{...f,cnyMicrosPerCurrencyUnit:value}:f)})}/></div><Button variant="ghost" onClick={()=>edit({...input,fx:input.fx.filter((_,i)=>i!==index)})}>删除此汇率</Button></section>)}
 <Button variant="outline" disabled={input.fx.length>=8} onClick={()=>edit({...input,fx:[...input.fx,{currency:"USD",rateDate:"",cnyMicrosPerCurrencyUnit:0,...interval}]})}>添加汇率</Button>
 </section>
 </fieldset>
 </div>
 </details>
   {!canPublish && <p>当前可以查看参考配置，发布需平台维护权限。</p>}
   {draftStale?<div role="alert"><p>草稿基于旧版本，当前价格或汇率已有变化。请先核对并载入当前版本。</p><Button variant="outline" disabled={state.locked} onClick={()=>{setDraft(null);setPreview(null);setFieldError("");setPriceDisclosure(undefined)}}>放弃草稿并载入当前版本</Button></div>:null}
 <section className={styles.editorGroup} aria-label="模型参考价">
  <div className={styles.sectionHeader}>
   <h3>模型参考价</h3>
   {(showAllPrices||priceRows.some(row=>row.period!=="current"&&!row.edited))&&
    <Button variant="outline" onClick={()=>setShowAllPrices(!showAllPrices)}>
     {showAllPrices?"只看当前价目":"查看全部价目"}
    </Button>}
  </div>
  {expiredPriceCount>0&&!showAllPrices&&<p>有 {expiredPriceCount} 条价目已过期</p>}
  {!hasCurrentPrices&&!showAllPrices&&query.isSuccess&&<p>{priceRows.length?"暂无生效价目。":"暂无模型参考价。"}</p>}
  <ul className={styles.priceList} key={input.expectedRevision}>
   {priceRows.map(({price,period,edited,channel,status,tracking,managed},index)=><li key={index} hidden={!showAllPrices&&!edited&&period!=="current"}>
    <details open={expandedPrices.includes(index)}>
     <summary className={styles.priceRow}
      ref={element=>{
       if (element&&newPriceToFocus.current===index) {
        newPriceToFocus.current=null;
        element.focus();
       }
      }}
      onClick={event=>{
       event.preventDefault();
       updateExpandedPrices(previous=>previous.includes(index)
        ? previous.filter(item=>item!==index)
        : [...previous,index]);
      }}>
      <span className={styles.priceTitle}>
       <strong>{price.model || ("参考价目 " + (index + 1))}</strong>
       <span>{channel}</span>
       {tracking&&<span>{tracking}</span>}
      </span>
      <PriceListAmounts price={price}/>
      <span className={styles.priceState}>
       {status}
       {!edited&&period!=="unknown"&&<time title="北京时间" dateTime={period==="scheduled"?price.effectiveFrom:price.effectiveUntil}>
        {period==="scheduled"?"生效于":period==="expired"?"过期于":"有效至"} {rateTime.format(new Date(period==="scheduled"?price.effectiveFrom:price.effectiveUntil))}
       </time>}
      </span>
     </summary>
     <fieldset disabled={editingDisabled||managed} className={`${styles.form} ${styles.priceDetails}`}>
      {managed?<p>此文字参考价由平台自动维护，不能手动修改。</p>:
       tracking&&canPublish&&<p>手动修改并发布这条价目后，将停止自动跟随。</p>}
      <div className={styles.grid}>{(["id","region","serviceType","channel","model","currency","usageVersion","sourceUrl","verifiedAt","effectiveFrom","effectiveUntil"] as const).map(field=><label className={styles.field} key={field}><span>{{id:"价目标识",region:"适用地区",serviceType:"服务类型",channel:"准确渠道",model:"准确模型版本",currency:"官网币种",usageVersion:"服务商的用量统计方式",sourceUrl:"参考价格来源",verifiedAt:"核验时间（含时区）",effectiveFrom:"生效时间（含时区）",effectiveUntil:"失效时间（含时区）"}[field]}</span><input value={price[field]} onChange={event=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,[field]:event.target.value}:p)})}/></label>)}<label className={styles.field}>模型厂商<select value={price.provider} onChange={event=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,provider:event.target.value as typeof p.provider}:p)})}>{publishedModelManufacturers.map(provider=><option key={provider}>{provider}</option>)}</select></label>
 {canPublish&&channelData&&<label className={styles.field}>仅用于指定平台渠道
   <select value={price.channel==="bailian-systemone"&&price.platformConnectionId?`bailian-choice:${price.platformConnectionId}`:price.channel==="bailian-product-vision"&&price.platformConnectionId?`bailian-vision:${price.platformConnectionId}`:price.channel==="grsai-gemini-product-vision"&&price.platformConnectionId?`grsai-vision:${price.platformConnectionId}`:price.platformConnectionId??""} onChange={event=>{
    const visionPrefix="grsai-vision:";
    const selection=event.target.value;
    const vision=selection.startsWith(visionPrefix);
    const bailianVisionPrefix="bailian-vision:";
    const bailianVision=selection.startsWith(bailianVisionPrefix);
    const bailianChoicePrefix="bailian-choice:";
    const bailianChoice=selection.startsWith(bailianChoicePrefix);
    const prefix=[visionPrefix,bailianVisionPrefix,bailianChoicePrefix].find(candidate=>selection.startsWith(candidate));
    const connectionId=prefix?selection.slice(prefix.length):selection;
    const channel=channelData.channels.find(item=>item.connection.connectionId===connectionId)?.connection;
    const officialText=channel?.registration?.template==="openai-responses-v1";
    const bailianText=channel?.registration?.template==="bailian-responses-v1";
    edit({...input,prices:input.prices.map((p,i)=>{
     if(i!==index)return p;
     if(!channel)return {...p,platformConnectionId:undefined};
     if(bailianChoice&&bailianText){
      return {...p,...interval,platformConnectionId:channel.connectionId,channel:"bailian-systemone",
       provider:"bailian",model:"decision-model",region:"cn-beijing",serviceType:"standard-sync",
       currency:"CNY",usageVersion:"bailian-systemone-input-v1",sourceUrl:"https://help.aliyun.com/zh/model-studio/decision-model-stable",
       image:undefined,rates:zeroRates};
     }
     if(bailianVision&&bailianText){
      return {...p,...interval,platformConnectionId:channel.connectionId,channel:"bailian-product-vision",
       provider:"qwen",model:"qwen3.8-flash",region:"cn-beijing",serviceType:"standard-sync",
       currency:"CNY",usageVersion:"openai-text-v1",sourceUrl:"https://help.aliyun.com/zh/model-studio/qwen3-8-flash",image:undefined,
       rates:{...zeroRates,inputText:800000,cachedInputText:100000,outputText:2700000}};
     }
     if(vision&&channel.registration?.template==="grsai-responses-v1"){
      return {...p,...interval,platformConnectionId:channel.connectionId,channel:"grsai-gemini-product-vision",
       provider:"grsai",model:"gemini-3.8-flash",region:"global",serviceType:"standard-sync",
       currency:"CNY",usageVersion:"reference-text-totals-v1",sourceUrl:"https://grsai.ai/models",image:undefined,
       rates:{...zeroRates,inputText:600000,outputText:3500000}};
     }
     if(channel.registration?.template==="platform-grsai-product-image-v1"){
      const same=p.platformConnectionId===channel.connectionId&&p.channel===channel.channel;
      return {...p,...(same?{}:{rates:zeroRates,...interval}),platformConnectionId:channel.connectionId,channel:channel.channel,
       provider:"grsai",model:"gpt-image-2.5-flare",region:"cn",serviceType:"image-async",usageVersion:"grsai-images-count-v1",
       currency:"CNY",sourceUrl:"https://grsai.ai/models",image:{width:1024,height:1024,quality:"auto"}};
     }
     const model=bailianText?"qwen4-max":officialText?"gpt-6.2-sol":channel.channel==="grsai-responses"?(p.channel===channel.channel?p.model:""):"gpt-5.4-mini-2026-03-17";
     const usageVersion=channel.channel==="openai-direct"&&!officialText?"openai-text-v1":"reference-text-totals-v1";
     const currency=bailianText?"CNY":officialText?"USD":p.currency;
     const region=bailianText?"cn-beijing":"global";
     const provider=bailianText?"qwen" as const:"openai" as const;
     const changedFixedPrice=(officialText||bailianText||p.channel==="bailian-responses"||p.channel==="bailian-systemone")&&(p.platformConnectionId!==channel.connectionId||p.model!==model||
      p.channel!==channel.channel||p.currency!==currency||p.usageVersion!==usageVersion||p.region!==region||p.provider!==provider);
     return {...p,...(changedFixedPrice?{rates:zeroRates,...interval,image:undefined}:{}),
      platformConnectionId:channel.connectionId,channel:channel.channel,provider,
      model,region,serviceType:"standard-sync",usageVersion,currency};
    })});
   }}><option value="">通用价目</option>{channelData.channels.filter(({connection})=>connection.channel!=="platform-bailian-text-setup-v1"||connection.connectionId===price.platformConnectionId).map(({connection})=><option value={connection.connectionId} key={connection.connectionId}>{connection.registration?.name}</option>)}
   {channelData.channels.filter(({connection})=>connection.registration?.template==="grsai-responses-v1").map(({connection})=><option value={`grsai-vision:${connection.connectionId}`} key={`grsai-vision:${connection.connectionId}`}>{connection.registration?.name} · 多图判断</option>)}
   {channelData.channels.filter(({connection})=>connection.registration?.template==="bailian-responses-v1").map(({connection})=><option value={`bailian-vision:${connection.connectionId}`} key={`bailian-vision:${connection.connectionId}`}>{connection.registration?.name} · 多图判断</option>)}
   {channelData.channels.filter(({connection})=>connection.registration?.template==="bailian-responses-v1").map(({connection})=><option value={`bailian-choice:${connection.connectionId}`} key={`bailian-choice:${connection.connectionId}`}>{connection.registration?.name} · 决策模型</option>)}</select>
 </label>}
 </div><label className={styles.checkbox}><span><input type="checkbox" checked={!!price.image} onChange={event=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,image:event.target.checked?{width:1024,height:1024,quality:"auto"}:undefined}:p)})}/>限定图片价格适用参数</span></label>{price.image?<div className={styles.grid}>{(["width","height","quality"] as const).map(field=><label className={styles.field} key={field}><span>{{width:"宽度（像素）",height:"高度（像素）",quality:"质量档"}[field]}</span><input value={price.image![field]} onChange={event=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,image:{...p.image!,[field]:field==="quality"?event.target.value:/^[1-9][0-9]{0,3}$/.test(event.target.value)?Number(event.target.value):0}}:p)})}/></label>)}</div>:null}{price.image&&price.usageVersion==="reference-images-totals-v1"?<ImageReferenceEstimate value={price.image.referenceEstimate} onChange={referenceEstimate=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,image:{...p.image!,referenceEstimate}}:p)})}/>:null}<div className={styles.two}>{Object.entries(rateLabels).map(([field,label])=><CurrencyField key={field} label={label+"（参考原币）"} value={price.rates[field as keyof typeof price.rates]??0} change={value=>edit({...input,prices:input.prices.map((p,i)=>i===index?{...p,rates:{...p.rates,[field]:value}}:p)})}/>)}</div><Button variant="ghost" onClick={()=>{
       updateExpandedPrices(previous=>previous.filter(item=>item!==index).map(item=>item>index?item-1:item));
       edit({...input,prices:input.prices.filter((_,i)=>i!==index)});
      }}>删除此价目</Button>
     </fieldset>
    </details>
   </li>)}
  </ul>
  <Button variant="outline" disabled={editingDisabled||input.prices.length>=32} onClick={()=>{
   newPriceToFocus.current=input.prices.length;
   updateExpandedPrices(previous=>[...previous,input.prices.length]);
   edit({...input,prices:[...input.prices,{id:"",region:"",serviceType:"standard-sync",provider:"openai",channel:"openai-direct",model:"",currency:"USD",usageVersion:"",rates:zeroRates,...interval}]});
  }}>添加参考价目</Button>
 </section>
 <div className={styles.actions}><Button disabled={editingDisabled} onClick={()=>void validate()}>校验参考价与汇率</Button></div>
 {fieldError?<p role="alert">{fieldError}</p>:null}</Card>
 {preview?<Card className={styles.panel}><h2 ref={previewHeading} tabIndex={-1}>确认发布参考价与汇率</h2>{preview.value.snapshot.prices.map((price,index)=><div key={index}><strong>{price.model} · {price.channel}</strong><p>{price.sourceUrl} · {price.effectiveFrom} 至 {price.effectiveUntil}</p><RateSummary rates={price.rates} currency={price.currency}/></div>)}{fxEdited&&<p>本次也会发布汇率修改。</p>}<p>新任务按适用参考价估算。已发送任务和待确认费用仍按提交时的价格处理。</p><Button disabled={state.locked||!canPublish||query.isError||preview.input.expectedRevision!==id} onClick={()=>void state.publish(preview.input)}>确认发布参考价与汇率</Button></Card>:null}
 <History rows={history.isError?[]:history.data?.revisions??[]} current={id}
  priceHistory={{publishedAt:query.isSuccess?current?.publishedAt:undefined}}
  disabled={state.locked||!canPublish||query.isError} loading={history.isPending} failed={history.isError}
  retry={()=>void history.refetch()} select={row=>{
   const value=row.payload.platformPrices;
   if(value){
    setPriceDisclosure(undefined);
    edit({expectedRevision:id,prices:value.prices.map(withoutPublicationVersion),fx:value.fx.map(withoutPublicationVersion)});
   }
  }}/>
 </>}
 <PublishStatus state={state} disabled={disabled}/>
 </>;
}
function CurrencyField({label,value,change}:{label:string;value:number;change:(value:number)=>void}){
 const [draft,setDraft]=useState<{text:string;value:number;invalid:boolean}|null>(null);
 // A history selection or a deleted sibling can replace the parent value while
 // React reuses this field. Never keep showing text for a different price fact.
 const matching=draft?.value===value,invalid=matching&&draft.invalid;
 return <label className={styles.field}><span>{label}</span><input inputMode="decimal" value={matching?draft.text:formatCurrencyMicros(value)} aria-invalid={invalid} onChange={event=>{const text=event.target.value;try{const next=parseCurrencyMicros(text);setDraft({text,value:next,invalid:false});change(next)}catch{setDraft({text,value:-1,invalid:true});change(-1)}}}/>{invalid?<small>须为非负金额，最多六位小数，且不超过准入上界。</small>:null}</label>
}
