import {z} from "zod";
import {abilitiesReply,abilityPriceQuery,isOwnedAbilityReply,matchesAbilityPrice,matchesPublication,publishAbility,recoveredAbilityPrice} from "../contracts/model-abilities";
import {miniInput,miniKey,miniReply,miniSearch} from "../contracts/platform-fixed-mini";
import {textTestInput,textTestReply,textTestSearch} from "../contracts/platform-text-test";
import {modelSettingsEndpoint,modelSettingsReply,parseSettingsTarget,saveModelSettingsDraft,sameSettings} from "../contracts/platform-model-settings-draft";
import {openAITextProbeEndpoint,parseOpenAIProbeReadModel,platformOpenAIProbeInput,platformOpenAIProbeReply} from "../contracts/platform-openai-text-probe";
import {openAIResponsesPrecheckReply,parseResponsesPrecheckTarget,sameResponsesPrecheckTarget} from "../contracts/platform-openai-responses-precheck";
import {platformTextModelId} from "../contracts/platform-model-channels";
import {publicSearchEndpoint} from "../contracts/web-search";
import {bailianSellingPointsGenerationVerificationReceipt,currentBailianSellingPointsGenerationVerification,matchesStoreRouteChoiceApprovalReceipt,
 publishStoreRouteChoiceApproval,selectionEndpoint,sellingPointsVerificationReference,sellingPointsVerificationVersionHeader,
 storeRouteChoiceApprovalPath,storeRouteChoiceApprovalReceipt,acquisitionTitleApprovalPath,acquisitionTitleApprovalReceipt,
 platformTextDirectoryInput,platformTextDirectoryReply,compatibleDirectoryReply,matchesAcquisitionTitleApprovalReceipt,publishAcquisitionTitleApproval,matchesRegisteredChatSelection,registeredChatReceipt,officialOpenAIModelDraftProfile,platformModelDraftReceipt,platformPublishReceipt,matchesPlatformRegisteredTextSettings,bailianPlainChatDraftProfile,platformBailianChatDraftReceipt,platformBailianDirectoryInput,platformBailianDirectoryReply,platformAccountNameInput,platformAccountNameReceipt,matchesPlatformAccountName,recoverTextPriceInput,recoveredTextPrice} from "../contracts/platform-model-channels";
import {automaticFXStatus,categorySelection} from "../contracts/model-route-pricing";
import {directoryConnectionID,providerInput,providerResult,isCredentialSetupTemplate,matchesPresetCreateResult,credentialConnections,credentialInput,credentialReceipt,matchesCredentialReceipt,modelQueryInput,modelQueryResult,matchesModelQuery} from "../contracts/channel-credentials";
import {withoutPublicationVersion,canonicalPriceFacts,routeFact,routeOptions,routeInput,priceInput,pricePreview,routeCurrent,routeReceipt,routePreview,routeHistory,routeCapabilities,type RouteRevision} from "../contracts/model-route-pricing";
import {readBoundedStrictJSON} from "../api/strict-json-response";
import {channelListResponseBytes,isChannelList,textDirectoryResponseBytes} from "../api/model-route-pricing";
import {parseCommercialReadFailure} from "../api/commercial";
import {hasTrustedSameOriginRecovery,hasTrustedSameOriginWrite} from "./same-origin-write";
import {WORKBENCH_COOKIE_NAME} from "./workbench-proxy";
import {hasEmptyBody} from "./members-proxy";
import {configuredAgentConfigurationOrigin} from "./agent-configuration-origin";
import {managedChannelRoute,enterpriseBailianDraftInput,enterpriseBailianDraftReceipt,createChannel} from "../contracts/managed-model-channels";
import {beijingBailianBase,enterpriseBailianCatalogTemplate,enterpriseBailianConnection,enterpriseBailianDirectoryInput,enterpriseBailianDirectoryReply} from "../contracts/enterprise-bailian-catalog";
export const routeFailure=(status:number,code:string)=>Response.json({code},{status,headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
export async function proxyModelRoutePricing(request:Request,token:string,userId:string):Promise<Response>{
 if(!token||!userId)return routeFailure(401,"AUTHENTICATION_REQUIRED");
 if(request.headers.get("X-Expected-User-ID")!==userId)return routeFailure(409,"IDENTITY_CONTEXT_CHANGED");
 const url=new URL(request.url),path=url.pathname.slice("/api/model-route-pricing".length),parts=path.slice(1).split("/"),family=parts[0],op=parts[1]??"current",credentials=family==="connections",write=request.method==="POST",publish=write&&(credentials?parts[2]==="commands":op==="publish"),platform=family==="platform-prices";
 const compatibleDirectory=write&&family==="managed-channels"&&parts.length===3&&directoryConnectionID.safeParse(op).success&&parts[2]==="compatible-model-directory";
 const textAccount=(family==="platform-channels"||family==="managed-channels")&&parts.length===3&&directoryConnectionID.safeParse(op).success;
 const readAbilities=request.method==="GET"&&textAccount&&parts[2]==="abilities";
 const recovery=readAbilities&&url.searchParams.size===4?abilityPriceQuery.safeParse(Object.fromEntries(url.searchParams)).data:undefined;
 const grantAbility=write&&family==="platform-channels"&&parts.length===4&&directoryConnectionID.safeParse(op).success&&parts[2]==="abilities"&&parts[3]==="publish";
 const abilityMember=readAbilities||grantAbility?request.headers.get("X-Expected-Member-ID"):null;
 if(readAbilities||grantAbility){
  if(readAbilities&&!hasTrustedSameOriginRecovery(request))return routeFailure(403,"FORBIDDEN");
  if(!routeFact.safeParse(abilityMember).success||(readAbilities?
   recovery?recovery.recover==="text"&&family!=="managed-channels":
   url.searchParams.size!==1||!platformTextModelId.safeParse(url.searchParams.get("model")).success:
   url.search!==""||!miniKey.safeParse(request.headers.get("Idempotency-Key")).success))return routeFailure(400,"INVALID");
 }
 const textDirectory=write&&textAccount&&parts[2]==="text-directory";
 const provider=textDirectory||compatibleDirectory||write&&["managed-channels","platform-channels"].includes(family)&&parts.length===3&&directoryConnectionID.safeParse(op).success&&["configuration-check","model-directory"].includes(parts[2]);
 const providerSchema=textDirectory?platformTextDirectoryReply:compatibleDirectory?compatibleDirectoryReply:providerResult;
 const providerRequest=textDirectory?platformTextDirectoryInput:providerInput;
 const platformBailianDirectory=write&&family==="platform-channels"&&parts.length===3&&directoryConnectionID.safeParse(op).success&&parts[2]==="bailian-model-directory";
 const enterpriseBailianDirectory=write&&family==="managed-channels"&&parts.length===3&&parts[2]==="bailian-model-directory"&&enterpriseBailianConnection.safeParse(op).success;
 const bailianDirectory=platformBailianDirectory||enterpriseBailianDirectory;
 const managed=family==="managed-channels"?managedChannelRoute(path,request.method):null;
 const flow=selectionEndpoint(parts,request.method);
 const settingsDraft=modelSettingsEndpoint(parts,request.method), settingsMember=settingsDraft&&!write?request.headers.get("X-Expected-Member-ID"):null;
 if(settingsDraft&&!write&&!routeFact.safeParse(settingsMember).success)return routeFailure(400,"INVALID");
 const settingsTarget=settingsDraft?.mode==="read"?parseSettingsTarget(url.searchParams):undefined;
 if(settingsDraft&&(settingsDraft.mode==="read"?!settingsTarget:url.search!==""))return routeFailure(400,"INVALID");
 const accountName=flow&&family==="platform-channels"&&parts[2]==="name";
 const recoverTextPrice=flow&&family==="platform-channels"&&parts[2]==="recover-text-price";
 const accountNameMember=accountName&&!write?request.headers.get("X-Expected-Member-ID"):null;
 if(accountName&&!write&&!routeFact.safeParse(accountNameMember).success)return routeFailure(400,"INVALID");
 const responsesPrecheck=request.method==="GET"&&family==="platform-channels"&&parts.length===3&&parts[2]==="openai-responses-precheck"&&directoryConnectionID.safeParse(op).success;
 const precheckTarget=responsesPrecheck?parseResponsesPrecheckTarget(url.searchParams):undefined,precheckMember=responsesPrecheck?request.headers.get("X-Expected-Member-ID"):null;
 if(responsesPrecheck&&(!precheckTarget||!routeFact.safeParse(precheckMember).success))return routeFailure(400,"INVALID");
 const textTest=textAccount&&parts[2]==="text-test";
 const diagnostic=textTest||textAccount&&family==="platform-channels"&&parts[2]==="openai-fixed-mini-diagnostic";
 const diagnosticInput=textTest?textTestInput:miniInput,diagnosticReply=textTest?textTestReply:miniReply;
 if(textTest&&family!=="managed-channels"&&url.searchParams.get("ability")==="commerce-action-v1")return routeFailure(400,"INVALID");
 const testMember=diagnostic||recoverTextPrice?request.headers.get("X-Expected-Member-ID"):null;
 if(textTest&&!write&&!hasTrustedSameOriginRecovery(request))return routeFailure(403,"FORBIDDEN");
 if(diagnostic&&(!routeFact.safeParse(testMember).success||(write?url.search!==""||!miniKey.safeParse(request.headers.get("Idempotency-Key")).success:
   request.method!=="GET"||!(textTest?textTestSearch:miniSearch)(url.searchParams))))return routeFailure(400,"INVALID");
 const openAIProbe=openAITextProbeEndpoint(parts,request.method);
 const openAIReceiptMember=openAIProbe?.receiptKey?request.headers.get("X-Expected-Member-ID"):null;
 if(openAIProbe?.receiptKey&&(url.search!==""||!routeFact.safeParse(openAIReceiptMember).success))return routeFailure(400,"INVALID");
 const purposeApproval="/"+family===storeRouteChoiceApprovalPath;
 const titleApproval="/"+family===acquisitionTitleApprovalPath;
 const publicSearch=publicSearchEndpoint(parts,request.method);
 const fxControl=platform&&write&&parts.length===3&&op==="automatic-fx"&&["start","prepare"].includes(parts[2]),uncertain=grantAbility||diagnostic&&write||settingsDraft?.mode==="save"||publish||fxControl||!!flow?.input||!!managed?.input||!!publicSearch?.input||!!openAIProbe?.write;
 const modelQuery=credentials&&write&&parts.length===3&&parts[2]==="model-query"&&routeFact.safeParse(parts[1]).success;
 let output:z.ZodType;
 if(recovery)output=recoveredAbilityPrice;
 else if(readAbilities||grantAbility)output=abilitiesReply;
 else if(diagnostic)output=diagnosticReply;
 else if(responsesPrecheck)output=openAIResponsesPrecheckReply;
 else if(settingsDraft)output=modelSettingsReply;
 else if(openAIProbe)output=platformOpenAIProbeReply;
 else if(provider)output=providerSchema;
 else if(bailianDirectory)output=enterpriseBailianDirectory?enterpriseBailianDirectoryReply:platformBailianDirectoryReply;
 else if(publicSearch)output=publicSearch.output;
 else if(flow)output=flow.nativeOutput??flow.output;
 else if(!path&&request.method==="GET")output=routeCapabilities;
 else if(managed)output=managed.output;
 else if(credentials){
  if(parts.length===1&&request.method==="GET")output=credentialConnections;
  else if(modelQuery)output=modelQueryResult;
  else if(parts.length===3&&parts[2]==="commands"&&routeFact.safeParse(parts[1]).success&&write)output=credentialReceipt;
  else if(parts.length===4&&parts[2]==="receipts"&&routeFact.safeParse(parts[1]).success&&routeFact.safeParse(parts[3]).success&&request.method==="GET")output=credentialReceipt;
  else return routeFailure(400,"INVALID");
 }
 else if(["enterprise","platform-prices"].includes(family)){
  if(parts.length===1&&request.method==="GET")output=routeCurrent;
  else if(platform&&parts.length===2&&op==="automatic-fx"&&request.method==="GET")output=automaticFXStatus;
  else if(fxControl)output=z.strictObject({state:z.literal(parts[2]==="start"?"STARTED":"PREPARED")});
  else if(parts.length===2&&request.method==="GET"&&op==="history")output=routeHistory;
  else if(parts.length===2&&request.method==="GET"&&op==="options"&&!platform)output=routeOptions;
  else if(parts.length===3&&op==="receipts"&&routeFact.safeParse(parts[2]).success&&request.method==="GET")output=routeReceipt;
  else if(parts.length===2&&write&&["validate","publish"].includes(op))output=publish?routeReceipt:platform?pricePreview:routePreview;
  else return routeFailure(400,"INVALID");
 }else return routeFailure(400,"INVALID");
 const sellerMode=flow&&"sellingPointsMode" in flow?flow.sellingPointsMode:undefined;
 const verificationVersion=request.headers.get(sellingPointsVerificationVersionHeader);
 if(verificationVersion!==null){
  if(sellerMode!=="project-selling-points-content"||verificationVersion!=="2")return routeFailure(400,"INVALID");
  output=write?bailianSellingPointsGenerationVerificationReceipt:currentBailianSellingPointsGenerationVerification;
 }
 const sellerRead=!!sellerMode&&request.method==="GET", requestedVerification=url.searchParams.get("verificationReference");
 // Only a validated recovery target carries both encoded model and version.
 const oversized=recovery?url.search.slice(1).length>1024:url.search.length>512;
 if(oversized||(credentials||managed||flow||publicSearch||provider||bailianDirectory)&&!sellerRead&&url.search!==""||request.url.endsWith("?")||request.headers.has("content-encoding"))return routeFailure(400,"INVALID");
 const openAIReadModel=openAIProbe&&!write?parseOpenAIProbeReadModel(url.searchParams):undefined;
 if(openAIProbe&&!openAIProbe.receiptKey&&(write?url.search!=="":!openAIReadModel))return routeFailure(400,"INVALID");
 for(const [k,v] of url.searchParams){
  if(readAbilities||diagnostic||settingsTarget||openAIReadModel||precheckTarget)continue;
  if(sellerRead){
   if(k!=="verificationReference"||url.searchParams.getAll(k).length!==1||!sellingPointsVerificationReference.safeParse(v).success)return routeFailure(400,"INVALID");
  }else if(op!=="history"||url.searchParams.getAll(k).length!==1||(k==="cursor"?!routeFact.safeParse(v).success:k==="limit"?!/^[1-9][0-9]?$/.test(v)||Number(v)>50:true))return routeFailure(400,"INVALID");
 }
 if(write&&!hasTrustedSameOriginWrite(request))return routeFailure(403,"FORBIDDEN");
 if((readAbilities||grantAbility||textTest||provider||bailianDirectory||modelQuery||write&&(diagnostic||settingsDraft||accountName||recoverTextPrice||openAIProbe||purposeApproval||titleApproval||publicSearch||sellerMode||family==="platform-channels"&&["bailian-verification","bailian-short-task-verification","bailian-product-planning-verification"].includes(parts[2])))&&/\bprefetch\b/i.test([request.headers.get("purpose"),request.headers.get("sec-purpose")].join(" ")))return routeFailure(403,"FORBIDDEN");
 const cookies=(request.headers.get("cookie")??"").split(";").map(v=>v.trim()).filter(v=>v.startsWith(WORKBENCH_COOKIE_NAME+"="));let org="";
 try{if(cookies.length===1)org=decodeURIComponent(cookies[0].slice(WORKBENCH_COOKIE_NAME.length+1))}catch{}
 if(!routeFact.safeParse(org).success||org!==request.headers.get("X-Expected-Organization-ID"))return routeFailure(409,"ORGANIZATION_CONTEXT_CHANGED");
 const controller=new AbortController(),abort=()=>controller.abort();request.signal.addEventListener("abort",abort,{once:true});if(request.signal.aborted)abort();let timer=setTimeout(abort,25000);let dispatched=false;
 try{
  const headers=new Headers({Accept:"application/json",Authorization:"Bearer "+token,"X-Requested-Organization-ID":org});let body:string|undefined;
  if(verificationVersion!==null)headers.set(sellingPointsVerificationVersionHeader,verificationVersion);
  if(abilityMember)headers.set("X-Expected-Member-ID",abilityMember);
  if(testMember)headers.set("X-Expected-Member-ID",testMember);
  if(precheckMember)headers.set("X-Expected-Member-ID",precheckMember);
  if(settingsMember)headers.set("X-Expected-Member-ID",settingsMember);
  if(openAIReceiptMember)headers.set("X-Expected-Member-ID",openAIReceiptMember);
  if(accountNameMember)headers.set("X-Expected-Member-ID",accountNameMember);
  if(write){
   const payload=await readBoundedStrictJSON(request as unknown as Response,provider||bailianDirectory?1024:16*1024,controller.signal),parsed=(grantAbility?publishAbility:diagnostic?diagnosticInput:settingsDraft?saveModelSettingsDraft:provider?providerRequest:bailianDirectory?(enterpriseBailianDirectory?enterpriseBailianDirectoryInput:platformBailianDirectoryInput):openAIProbe?platformOpenAIProbeInput:publicSearch?.input??flow?.input??managed?.input??(modelQuery?modelQueryInput:fxControl?z.strictObject({}):credentials?credentialInput:platform?priceInput:routeInput)).safeParse(payload);if(!parsed.success)return routeFailure(400,"INVALID");
   if((settingsDraft||recoverTextPrice)&&!z.uuidv4().safeParse(request.headers.get("Idempotency-Key")).success)return routeFailure(400,"INVALID");
   if(recoverTextPrice&&recoverTextPriceInput.parse(parsed.data).expectedMemberId!==testMember)return routeFailure(400,"INVALID");
   if(diagnostic&&diagnosticInput.parse(parsed.data).expectedMemberId!==testMember)return routeFailure(400,"INVALID");
   if(textTest&&family!=="managed-channels"&&"ability" in parsed.data&&parsed.data.ability==="commerce-action-v1")return routeFailure(400,"INVALID");
   if(textDirectory&&family!=="managed-channels"&&"ability" in parsed.data&&(parsed.data.ability==="commerce-action-v1"||parsed.data.ability==="commerce-action-v2"))return routeFailure(400,"INVALID");
   if(textTest&&"ability" in parsed.data&&(parsed.data.ability==="generation"||parsed.data.ability==="editing")){
    clearTimeout(timer);timer=setTimeout(abort,115000);
   }
   if(grantAbility&&publishAbility.parse(parsed.data).expectedMemberId!==abilityMember)return routeFailure(400,"INVALID");
   if(grantAbility||diagnostic||settingsDraft||publish||managed?.input||flow?.input||publicSearch?.input||openAIProbe?.write){const key=request.headers.get("Idempotency-Key");if(!routeFact.safeParse(key).success)return routeFailure(400,"INVALID");headers.set("Idempotency-Key",key!)}
   body=JSON.stringify(parsed.data);headers.set("Content-Type","application/json");
  }else if(!(await hasEmptyBody(request,controller.signal)))return routeFailure(400,"INVALID");
  const origin=configuredAgentConfigurationOrigin();if(!origin)return routeFailure(503,"UNAVAILABLE");controller.signal.throwIfAborted();dispatched=true;
  const response=await fetch(origin+(publicSearch?.path??"/api/v1/model-route-pricing"+path)+url.search,{method:request.method,headers,body,signal:controller.signal,cache:"no-store",redirect:"manual"});
  if(sellerRead&&!requestedVerification&&response.status===404)return routeFailure(404,"NOT_FOUND");

  const list=isChannelList(request.method,path);
  const payload=await readBoundedStrictJSON(response,textDirectory?textDirectoryResponseBytes(body,256*1024):bailianDirectory?16*1024:provider?256*1024:modelQuery?16*1024:list?channelListResponseBytes:512*1024,controller.signal);controller.signal.throwIfAborted();
  if(response.status!==200){
   // The shared Workbench middleware uses four fields, unlike this module's
   // {code} failures. Reuse its existing envelope and code/status validation;
   // never expose its diagnostic metadata or guess that an arbitrary 4xx is final.
   const middleware=parseCommercialReadFailure(payload,response.status);
   const parsed=z.strictObject({code:z.string().regex(/^[A-Z_]{1,80}$/)}).safeParse(payload);
   const statuses:Record<string,number>={FORBIDDEN:403,INVALID:400,NOT_FOUND:404,CONFLICT:409,NEEDS_CONFIGURATION:409,CHANNEL_LIMIT:409,SEARCH_LIMIT:429,UNAVAILABLE:503,OUTCOME_UNKNOWN:503};
   const searchOff=publicSearch&&!publicSearch.conversationId&&!publicSearch.receiptKey&&request.method==="GET"&&response.status===503&&parsed.success&&parsed.data.code==="SEARCH_NOT_ENABLED";
   const code=middleware?.code??(searchOff?"SEARCH_NOT_ENABLED":parsed.success&&statuses[parsed.data.code]===response.status?parsed.data.code:null);
   return routeFailure(response.status>=400&&response.status<600?response.status:502,uncertain&&(response.status>=500||!code)?"OUTCOME_UNKNOWN":code??"UNAVAILABLE")
  }
  const parsed=output.parse(payload) as Record<string,unknown>;
  if(recovery){
   const reply=recoveredAbilityPrice.parse(parsed);
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==abilityMember||reply.connectionId!==op||
    !matchesAbilityPrice(reply,recovery))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(readAbilities||grantAbility){
   const reply=abilitiesReply.parse(parsed);
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==abilityMember||reply.connectionId!==op||
    family==="managed-channels"&&!isOwnedAbilityReply(reply)||
    family==="platform-channels"&&(reply.textPricePending||reply.textRate)||
    (grantAbility?!matchesPublication(reply,publishAbility.parse(JSON.parse(body!))):reply.model!==url.searchParams.get("model")))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(precheckTarget){
   const reply=openAIResponsesPrecheckReply.parse(parsed);
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==precheckMember||
    reply.result.connectionId!==op||!sameResponsesPrecheckTarget(reply.result,precheckTarget))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(settingsDraft){
   const reply=modelSettingsReply.parse(parsed), sent=write?saveModelSettingsDraft.parse(JSON.parse(body!)):undefined,r=reply.result,t=sent??settingsTarget;
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==(sent?.expectedMemberId??settingsMember)||r.connectionId!==op||
     reply.requestKey!==(sent?(headers.get("Idempotency-Key")??undefined):settingsDraft.key)||
     t&&(r.model!==t.model||r.source!==t.source)||sent&&(r.revision===sent.expectedRevision||r.originVersion!==sent.originVersion||!sameSettings(r.settings,sent.settings)))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(diagnostic){
   const reply=diagnosticReply.parse(parsed),sent=body?diagnosticInput.parse(JSON.parse(body)):undefined,r=reply.result;
   const key=(sent?headers.get("Idempotency-Key"):url.searchParams.get("requestKey"))??undefined;
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==testMember||r.connectionId!==op||reply.requestKey!==key||
    family==="managed-channels"&&"enterprisePrice" in r||
    "nextModelVersion" in r&&(!sent||family!=="platform-channels"||!textTest)||
    !sent&&!!key&&r.reason==="already-verified"||
    ("ability" in r?r.ability:undefined)!==(sent&&"ability" in sent?sent.ability:url.searchParams.get("ability")??undefined)||
    r.model!==(sent?.model??url.searchParams.get("model"))||
    (key?r.status==="ready":r.status!=="ready"&&r.status!=="unavailable")||
    sent&&("miniProtocol" in r&&r.miniProtocol==="openai-platform-fixed-mini-chat-completions-v1"||sent.modelVersion!==r.modelVersion||sent.credentialRevision!==r.credentialRevision))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(openAIProbe){
   const reply=platformOpenAIProbeReply.parse(parsed), sent=body?platformOpenAIProbeInput.parse(JSON.parse(body)):undefined;
   if(reply.organizationId!==org||reply.actorId!==userId||reply.result.connectionId!==openAIProbe.connectionId||reply.result.purpose!==openAIProbe.purpose||reply.result.provider!==openAIProbe.provider||
    (sent?reply.memberId!==sent.expectedMemberId||reply.requestKey!==headers.get("Idempotency-Key")||reply.result.model!==sent.model||
      reply.result.credentialRevision!==sent.credentialRevision||reply.result.modelVersion!==sent.modelVersion:
      openAIProbe.receiptKey?reply.requestKey!==openAIProbe.receiptKey||reply.memberId!==openAIReceiptMember||!reply.result.originalReceipt||
        reply.result.status==="ready"||reply.result.status==="unavailable":
      reply.requestKey!==undefined||reply.result.model!==openAIReadModel))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(provider){
   const sent=providerRequest.parse(JSON.parse(body!)),reply=providerSchema.parse(parsed);
   if(textDirectory&&("page" in sent?sent.page:undefined)!==("page" in reply.result?reply.result.page:undefined))throw new Error();
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==sent.expectedMemberId||reply.expectedRevision!==sent.expectedRevision||reply.connectionId!==op||
    parts[2]==="configuration-check"&&!["configured","metadata-only","mismatch","disabled","missing-key"].includes(reply.result.status)||
    parts[2]==="model-directory"&&["configured","metadata-only"].includes(reply.result.status)||
    family!=="platform-channels"&&reply.result.status.startsWith("directory-"))throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(bailianDirectory){
   const sent=(enterpriseBailianDirectory?enterpriseBailianDirectoryInput:platformBailianDirectoryInput).parse(JSON.parse(body!)),reply=(enterpriseBailianDirectory?enterpriseBailianDirectoryReply:platformBailianDirectoryReply).parse(parsed);
   if(reply.organizationId!==org||reply.actorId!==userId||reply.memberId!==sent.expectedMemberId||
    reply.connectionId!==op||reply.expectedRevision!==sent.expectedRevision||reply.result.page!==sent.page)throw new Error();
   return Response.json(reply,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(publicSearch){
   if(parsed.organizationId!==org||parsed.actorId!==userId)throw new Error();
   if(body&&parsed.memberId!==JSON.parse(body).expectedMemberId)throw new Error();
   const expectedKey=write?headers.get("Idempotency-Key"):publicSearch.receiptKey;
   if(publicSearch.conversationId){
    if(parsed.conversationId!==publicSearch.conversationId)throw new Error();
    const result=parsed.result as {key?:string;receipt?:{key:string;query:string}};
    if(expectedKey&&(result.receipt?.key??result.key)!==expectedKey)throw new Error();
    if(body&&result.receipt?.query!==JSON.parse(body).query)throw new Error();
   }else if(expectedKey&&parsed.requestKey!==expectedKey)throw new Error();
   return Response.json(parsed,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(flow){
   if(parsed.organizationId!==org)throw new Error();
   const expectedKey=flow.input?headers.get("Idempotency-Key"):flow.receiptKey;
   if(expectedKey&&(parsed.requestKey!==expectedKey||parsed.actorId!==userId))throw new Error();
   if(body&&family==="enterprise"&&op==="registered-chat"&&parts[2]==="select"){
     const sent=JSON.parse(body), answer=registeredChatReceipt.parse(parsed);
     if(answer.memberId!==sent.expectedMemberId||!matchesRegisteredChatSelection(sent,answer.result))throw new Error();
    }
    if(body&&family==="platform-channels"&&op==="create"&&parts.length===2){
    const sent=JSON.parse(body);
    if(isCredentialSetupTemplate(sent.template)&&!matchesPresetCreateResult(parsed.result,sent))throw new Error();
   }
   const result=parsed.result as {connectionId?:string;mode?:string;verificationReference?:string}|undefined;
   if(flow.connectionId&&result?.connectionId!==flow.connectionId)throw new Error();
   if(recoverTextPrice&&body){
    const sent=recoverTextPriceInput.parse(JSON.parse(body)),reply=recoveredTextPrice.parse(parsed).result;
    if(sent.model!==reply.model||sent.modelVersion!==reply.modelVersion||sent.credentialRevision!==reply.credentialRevision)throw new Error();
   }
   if(accountName){
    const reply=platformAccountNameReceipt.parse(parsed);
    if(body?!matchesPlatformAccountName(platformAccountNameInput.parse(JSON.parse(body)),reply):reply.memberId!==accountNameMember)throw new Error();
   }
   if(body&&family==="platform-channels"&&parts.length===3&&parts[2]==="publish"){
    const sent=JSON.parse(body);
    if(sent.capabilityProfile===officialOpenAIModelDraftProfile){
     const draft=platformModelDraftReceipt.parse(parsed);
     if(draft.result.model!==sent.textModel.model)throw new Error();
    }else if(sent.capabilityProfile===bailianPlainChatDraftProfile){
     const draft=platformBailianChatDraftReceipt.parse(parsed);
     if(draft.result.model!==sent.textModel.model||draft.result.credentialRevision!==sent.expectedConnectionRevision)throw new Error();
    }else{
     const published=platformPublishReceipt.parse(parsed);
     if(("registeredText" in published)!==(sent.registeredText===true))throw new Error();
     const bailianEnterpriseText=!!sent.expectedConnectionRevision&&!sent.modelAction&&!sent.registeredText;
     if((sent.registeredText===true||bailianEnterpriseText)&&!matchesPlatformRegisteredTextSettings(published,{
      connectionId:sent.channel.connectionId,expectedConnectionRevision:sent.expectedConnectionRevision,...sent.textModel,
      ...(bailianEnterpriseText?{bailianEnterpriseText:true}:{}),
     }))throw new Error();
    }
   }
   if(sellerMode){
    const expectedReference=body?JSON.parse(body).verificationReference:requestedVerification;
    if(result?.mode!==sellerMode||(expectedReference&&result.verificationReference!==expectedReference))throw new Error();
   }
   if(purposeApproval&&body&&!matchesStoreRouteChoiceApprovalReceipt(
    storeRouteChoiceApprovalReceipt.parse(parsed),publishStoreRouteChoiceApproval.parse(JSON.parse(body)),
   ))throw new Error();
   if(titleApproval&&body&&!matchesAcquisitionTitleApprovalReceipt(
    acquisitionTitleApprovalReceipt.parse(parsed),publishAcquisitionTitleApproval.parse(JSON.parse(body)),
   ))throw new Error();
   if(body&&"reference" in parsed){
    const sent=JSON.parse(body);
    if(JSON.stringify(parsed.reference)!==JSON.stringify(sent.reference)||("purpose" in parsed&&parsed.purpose!==sent.purpose))throw new Error();
   }
   return Response.json(parsed,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(managed){
   if(parsed.organizationId!==org)throw new Error();
   if(managed.input||managed.receiptKey){
    if(parsed.actorId!==userId||parsed.requestKey!==(managed.input?headers.get("Idempotency-Key"):managed.receiptKey))throw new Error();
    if(managed.input&&parsed.memberId!==JSON.parse(body!).expectedMemberId)throw new Error();
    if(body&&op==="create"){
     const sent=JSON.parse(body).input;
     if(isCredentialSetupTemplate(sent.template)&&!matchesPresetCreateResult(parsed.result,sent))throw new Error();
    }
    if(op!=="create"&&(parsed.result as {connectionId:string}).connectionId!==op)throw new Error();
    if(managed.input===enterpriseBailianDraftInput){
     const sent=enterpriseBailianDraftInput.parse(JSON.parse(body!)),reply=enterpriseBailianDraftReceipt.parse(parsed);
     if(reply.result.model!==sent.model||reply.result.credentialRevision!==sent.expectedCredentialRevision)throw new Error();
    }
    if(managed.input===createChannel){
     const sent=createChannel.parse(JSON.parse(body!)).input;
     const result=parsed.result as {registration:{template:string;name:string};connection:{baseUrl:string}};
     if(sent.template===enterpriseBailianCatalogTemplate&&(result.registration.template!==sent.template||
      result.registration.name!==sent.name||result.connection.baseUrl!==beijingBailianBase(sent.workspace!)))throw new Error();
    }
   }
   return Response.json(parsed,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if(credentials){
   if(output===credentialConnections){if(credentialConnections.parse(parsed).organizationId!==org)throw new Error()}
   else if(modelQuery){
    const result=modelQueryResult.parse(parsed),input=modelQueryInput.parse(JSON.parse(body!));
    if(!matchesModelQuery(result,{userId,organizationId:org},decodeURIComponent(parts[1]),input))throw new Error();
   }
   else {
    const r=credentialReceipt.parse(parsed).receipt,input=publish?credentialInput.parse(JSON.parse(body!)):null;
    if(r.organizationId!==org||r.actorId!==userId||r.connectionId!==decodeURIComponent(parts[1])||r.requestKey!==(publish?headers.get("Idempotency-Key"):decodeURIComponent(parts[3])))throw new Error();
    if(input&&(!matchesCredentialReceipt(r,{key:headers.get("Idempotency-Key")!,organizationId:org,userId,connectionId:decodeURIComponent(parts[1]),expectedRevision:input.expectedRevision,action:input.action})||input.action==="set-key"&&input.account&&r.connection.account!==input.account))throw new Error();
   }
   return Response.json(parsed,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
  }
  if((output===routeCapabilities||output===routeOptions)&&parsed.organizationId!==org)throw new Error();
  const revisions:RouteRevision[]=output===routeHistory?routeHistory.parse(parsed).revisions:output===routeCurrent?[routeCurrent.parse(parsed).revision].filter((v):v is RouteRevision=>!!v):output===routeReceipt?[routeReceipt.parse(parsed).receipt]:[];
  for(const r of revisions){if(r.scope.organizationId!==(platform?"platform-ai-models":org)||r.scope.capability!==(platform?"ai.models.official-prices":"ai.models.enterprise")||!!r.payload.platformPrices!==platform)throw new Error()}
  if(output===routeReceipt){const r=routeReceipt.parse(parsed).receipt;if(r.payload.modelPurposeCommand||r.key!==(publish?headers.get("Idempotency-Key"):parts[2]))throw new Error();if(publish){const input=JSON.parse(body!);if(r.actorId!==userId||r.parent!==input.expectedRevision)throw new Error();if(!platform&&JSON.stringify(categorySelection(r.payload.sharedModels!))!==JSON.stringify(routeInput.parse(input).selection))throw new Error();if(platform){const actual=r.payload.platformPrices!;const prices=actual.prices.map(withoutPublicationVersion),fx=actual.fx.map(withoutPublicationVersion);const wanted=priceInput.parse(input);if(canonicalPriceFacts({prices,fx})!==canonicalPriceFacts(wanted))throw new Error()}}}
  if(output===routePreview){const input=routeInput.parse(JSON.parse(body!)),p=routePreview.parse(parsed);if(p.expectedRevision!==input.expectedRevision||JSON.stringify(p.selection)!==JSON.stringify(input.selection))throw new Error()}
  if(output===pricePreview){const result=pricePreview.parse(parsed),input=priceInput.parse(JSON.parse(body!));if(result.expectedRevision!==input.expectedRevision||canonicalPriceFacts(result.snapshot)!==canonicalPriceFacts(input))throw new Error()}
  return Response.json(parsed,{headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
 }catch{return routeFailure(controller.signal.aborted?504:dispatched?502:400,uncertain&&dispatched?"OUTCOME_UNKNOWN":dispatched?"UNAVAILABLE":"INVALID")}
 finally{clearTimeout(timer);request.signal.removeEventListener("abort",abort)}
}
