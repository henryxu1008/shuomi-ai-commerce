"use client";

import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import {Archive, ArrowUp, MoreHorizontal, ChartNoAxesCombined, History, Package, Pencil, RefreshCw, SquarePen, Star} from "lucide-react";
import Link from "next/link";
import {executionBillingText} from "../agents/execution-model-summary";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { Table } from "@/components/ui/table";
import { useRouter, useSearchParams } from "next/navigation";
import { useInfiniteQuery,useQuery,useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { ConsolePage, ConsoleState, ConsoleToolbar } from "../console/console-page";
import { ChatPublicSearch } from "./chat-public-search";
import { ModelServicesLink } from "../account/model-services-link";
import { ChatComposeWorkspace, ChatGreeting, ChatPromptExamples } from "./chat-introduction";
import { ChatVoiceInput } from "./chat-voice-input";
import {ChatHistoryImage,ChatImagePicker,imageQuestionFits,imageQuestionLengthNotice,useChatImageDraft} from "./chat-image-draft";
import { requestAIWorkbench, type AIScope, AIWorkbenchError } from "@/lib/api/ai-workbench";
import {GoalControls,GoalUsage} from "./chat-commerce-goal";
import { formatMicropoints } from "@/lib/contracts/ai-points";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import { WorkScopePicker, scopeLabel, scopeSelection } from "./work-scope-picker";
import { commerceLongReplyContent, aiChatSkillRevision, aiChatTurnBody, aiCreateBody, aiMessageBody, aiStoreChoice, aiStoreRouteBody, titleSkillSnapshotFits, type WorkScopeOption, type WorkScopeSelection, type AIConversation, type AIProposal, type ProductHistoryRange, type EstimatedUsage } from "@/lib/contracts/ai-workbench";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import {executionModeLabels,executionModeAdoptionText} from "../agents/execution-mode-settings";
import {ChatSkillAuthoring, ChatSkillDrawer, ChatSkillTurn, ContinueTextSkill, GeneralSkillAuthoring, TitleSkillDraftFields, type ChatSkillRevision, type SelectedTextSkill} from "./chat-skill-authoring";
import type {AISkillAuthoringChoice} from "@/lib/contracts/ai-workbench";
import {ChatProjectCreateCard,readProjectWorkScope,useChatProjectCreation,type ProjectSkill} from "./chat-project-actions";
import {ChatListingGoal,refreshReviewedListingGoals} from "./chat-listing-goal";
import {ProductGapCheck,readProductGaps,type GapField} from "./chat-product-gaps";
import {ChatTaskSelection,SavedProductTasks} from "./chat-task-selection";
import {pointCountHint} from "./point-count-hint";
import {ChatContextPicker} from "./chat-context-picker";
import {WorkbenchViewNav,workbenchViewPage} from "../console/workbench-view-nav";
import { ChatShopTitleReceipts } from "./chat-shop-title-receipts";
import {ChatStorePicker,chatStoreChoiceKey,type ChatStoreChoice,type ChatStoreState} from "./chat-store-picker";
import {CollectionPicker} from "../pod/collection-picker";
import {ChatListingPanel,type RevealChatListing} from "./chat-listing-panel";
import {ChatMessageListing, type AppliedListingCopy} from "./chat-message-listing";
import {sendProductNotes,notesError} from "./chat-product-notes";
import {useChatPhotoHandoff} from "./chat-photo-handoff";
import type {ReplyTarget} from "./chat-product-reply";
import {NativeOwnProductPreparation} from "./native-own-product-preparation";
import {ChatOwnProductIntake,type IntakeProduct,ChatOwnProductStart,ChatProductPhotos,useProductPhotos} from "./chat-own-product-intake";
import {routeAvailable,type ContentRevision} from "./content-return";
import {ChatTaskOrigin} from "./chat-task-origin";
import {VersionHistory,type RevisionSource} from "./chat-copy-versions";
import {CopyRestoreSlot} from "./chat-copy-restore";
import {ReviewDraftContext,useReviewDrafts} from "../task-center/review-draft";
import {ChatProposalReview,NaturalRevision,type ChatReviewAnchor} from "./chat-proposal-review";
import type {AppliedOwnCopy} from "../task-center/review-session";
import {aiTaskSelection,type AITaskSubject} from "@/lib/contracts/ai-workbench";
import {contentSelectionLabel,type ContentSelection} from "@/lib/contracts/content-selection";
import {useChatLibrarySkill,ChatLibrarySkillSelection} from "./chat-library-skill";
import { ChatProjectPlanning, projectPlanExamples, stageProjectPlanGeneration, useProjectPlanAvailability } from "./chat-project-planning";
import {textFailureMessage, textFailureReason} from "./text-failure-feedback";
import {ChatMessageActions} from "./chat-message-actions";
import {PlainReplyPreview,usePlainReplyPreview} from "./chat-plain-reply-preview";
import styles from "./chat-page.module.css";
function ReplyMarkdown({text}:{text:string}) {
  return <div className={styles.markdownReply}>
    <Markdown skipHtml remarkPlugins={[remarkGfm]} disallowedElements={["a","img","input"]} unwrapDisallowed
      components={{table: ({children}) => <Table>{children}</Table>}}>{text}</Markdown>
  </div>
}
function putVoiceText(input:HTMLTextAreaElement|null,text:string,onChange:(value:string)=>void) {
  if(!input)return;
  const cursor=input.selectionEnd;
  input.setRangeText(text,cursor,cursor,"end");
  // Update the controlled input from the native text insertion.
  input.value=input.value;
  onChange(input.value);
}
function libraryReturn(path:string,search:{toString:()=>string}){const q=new URLSearchParams(search.toString());for(const k of [...q.keys()])if(!["projectId","storeId","operationId","projectTask","recheckStore"].includes(k))q.delete(k);return path+(q.size?"?"+q.toString():"");}

const conversationLists = {
  recent: { title: "最近会话", description: "查找最近使用的会话，接着完成之前的工作。" },
  saved: { title: "收藏会话", description: "查阅你收藏的会话，快速回到常用讨论。" },
  archived: { title: "归档会话", description: "查阅已归档的会话，也可以打开会话详情恢复。" },
};

type ChatMode = "new" | keyof typeof conversationLists;

function ChatViewNavigation({mode, operationId, ordinary=false}: {mode:ChatMode|"detail";operationId?:string|null;ordinary?:boolean}) {
  const query = operationId && isAcquisitionUUID(operationId) ? "?operationId=" + encodeURIComponent(operationId) : "";
  const icons = {new:SquarePen, recent:History, saved:Star, archived:Archive};
  const views = [
    ["new", "新建会话"],
    ["recent", mode === "detail" && !ordinary ? "返回最近会话" : conversationLists.recent.title],
    ["saved", conversationLists.saved.title],
    ["archived", conversationLists.archived.title],
  ] as const;
  const visibleViews = mode === "detail" && !ordinary ? views.slice(0, 2) : views;
  const className = mode === "new" || mode === "detail" ? styles.viewNavigation : styles.collectionNavigation;
  return <WorkbenchViewNav className={className} label="会话视图">
    {visibleViews.map(([view, label]) => {
      const Icon = icons[view];
      return <Link key={view} title={label} aria-label={label} href={`/workbench/ai/chat/${view}${query}`} prefetch={false}
      aria-current={mode === view ? "page" : undefined}>{(mode==="detail"||mode==="new")&&<Icon aria-hidden="true" size={16}/> }
        <span>{mode==="detail"&&view==="recent"?"最近会话":label}</span></Link>;
    })}
  </WorkbenchViewNav>;
}
type MessageBody = ReturnType<typeof aiMessageBody.parse> | ReturnType<typeof aiStoreRouteBody.parse> | ReturnType<typeof aiChatTurnBody.parse>;
function goalRequest(body:MessageBody) {
  return "plainReply" in body && Boolean(body.commerceGoalApproval||body.commerceGoalRouteRevision);
}
type PendingMessage = { key: string; body: MessageBody; route?: "message"|"store-route"|"chat-turn"; goalMember?:string; receiptMember?:string; draftId?: string; draftSlot?: "handoff" | "resolved"; owner?: AIScope; conversationId?: string };

function requiresMessageReceipt(body: MessageBody) {
  return "textSkill" in body || "useRecentProjectHistory" in body || "recentProductHistory" in body;
}

function messageReceiptScope(body: MessageBody) {
  if ("textSkill" in body) return `原文字技能 ${body.textSkill.id}，版本 ${body.textSkill.version}。`;
  const history = "recentProductHistory" in body && body.recentProductHistory;
  const range = history ? history.startSequence === history.sourceSequence ? "仅本次输入" :
    `第 ${history.startSequence} 至 ${history.sourceSequence - 1} 条消息及本次输入` : "本项目的最近完整对话及本次输入";
  const product = "taskSelection" in body && body.taskSelection.subject;
  const subject = product && product.kind === "own_product" ? `商品 ${product.id}，版本 ${product.catalogVersion}。` : "";
  return `原请求选择使用${range}。${subject}`;
}
type LocalDraft = { id:string; text:string; goalReviewMember?:string; reviewGoalOnOpen?:true; submitted?:true; plainNotSent?:true; clarifySkillPurpose?:true; skillRevision?:ChatSkillRevision };
function readLocalDraft(raw:string | null): LocalDraft | null {
  if(raw===null)return null;
  const value:unknown=JSON.parse(raw);
  if(!value || typeof value!=="object" || !("id" in value) || typeof value.id!=="string" || !isAcquisitionUUID(value.id) || !("text" in value) || typeof value.text!=="string") throw new Error("invalid draft");
  return {
    id:value.id,text:value.text,
    ...("goalReviewMember" in value&&typeof value.goalReviewMember==="string"?{goalReviewMember:value.goalReviewMember}:{}),
    ...("reviewGoalOnOpen" in value&&value.reviewGoalOnOpen===true?{reviewGoalOnOpen:true as const}:{}),
    ...("submitted" in value && value.submitted===true?{submitted:true as const}:{}),
    ...("plainNotSent" in value && value.plainNotSent===true?{plainNotSent:true as const}:{}),
    ...("clarifySkillPurpose" in value&&value.clarifySkillPurpose===true?{clarifySkillPurpose:true as const}:{}),
    ...("skillRevision" in value ? {skillRevision:aiChatSkillRevision.parse(value.skillRevision)} : {}),
  };
}
type ConfirmationReceipt = { key: string; taskId?: string; pending?:true; pointsRejected?:true; member?:string; digest?:string };
const pendingMessageLegacyKey = (scope: AIScope, id: string) => `ai-workbench:pending-message:${scope.userId}:${scope.organizationId}:${id}`;
const pendingMessageStorageKey = (scope: AIScope, id: string) => `ai-workbench:pending-message-v2:${JSON.stringify([scope.userId,scope.organizationId,id])}`;
type PendingCreate = {key:string; member?:string; generalTextDraft?:true; goalReviewMember?:string; firstPlain?:{key:string;member:string;configuredSend?:true;requireCommerceRoute?:true}; imageDraft?:string; imageMember?:string; planGeneration?:{key:string;member:string}; turnKey?:string; choiceIntent?:true; creatorOnly?:true; body: {scopeSelection:WorkScopeSelection; scopeConfirmation:string} | {favorite?:boolean}; draft?:string; context?:string; conversationId?:string; owner?:AIScope; storeChoice?:ChatStoreChoice; projectTask?:true; authoring?:Pick<AISkillAuthoringChoice,"version"|"digest">};
function firstPlainOf(value:PendingCreate,member:string|undefined,body:ReturnType<typeof aiCreateBody.safeParse>,source:string,expected:string) {
  const first=value.firstPlain;
  if(first===undefined)return undefined;
  if(!first||(first.configuredSend!==undefined&&first.configuredSend!==true)||(first.requireCommerceRoute!==undefined&&(first.requireCommerceRoute!==true||first.configuredSend!==true))||!isAcquisitionUUID(first.key)||first.key===value.key||!member||first.member!==member||source!==expected||
    value.context!=="general"||value.turnKey||value.choiceIntent||value.creatorOnly||value.imageDraft||value.imageMember||
    value.planGeneration||value.projectTask||value.authoring||value.storeChoice?.kind==="store"||
    !body.success||!("scopeSelection" in body.data)||body.data.scopeSelection.kind!=="general"||
    !aiMessageBody.safeParse({content:value.draft,plainReply:"chat-plain-reply-v2"}).success)throw new Error("invalid pending first message");
  return {key:first.key,member:first.member,configuredSend:first.configuredSend,requireCommerceRoute:first.requireCommerceRoute};
}
const pendingCreateStorageKey = (scope: AIScope) => `ai-workbench:pending-create:${scope.userId}:${scope.organizationId}`;
const pendingComposeStorageKey = (scope: AIScope) => `ai-workbench:pending-create-v2:${JSON.stringify([scope.userId,scope.organizationId])}`;
const composeDraftKey = (scope: AIScope, context: string) => `ai-workbench:compose:${JSON.stringify([scope.userId,scope.organizationId,context])}`;
// General-only text must never share the old product/image compose slot.
const generalTextDraftContext = "general-text";
function clearPendingComposeDraft(scope:AIScope,record:PendingCreate) {
  if(typeof record.draft!=="string"||!record.context||record.generalTextDraft!==undefined&&
    (record.generalTextDraft!==true||record.context!=="general"))return;
  const key=composeDraftKey(scope,record.generalTextDraft?generalTextDraftContext:record.context);
  if(sessionStorage.getItem(key)===record.draft)sessionStorage.removeItem(key);
}
function stageProjectDraft(scope:AIScope,projectId:string,draft:string) {
  if (!draft.trim()) return true;
  const target = composeDraftKey(scope,"project:"+projectId);
  const existing = sessionStorage.getItem(target);
  if (existing?.trim() && existing !== draft) return false;
  sessionStorage.setItem(target,draft);
  return true;
}
const conversationDraftKey = (scope: AIScope, id: string) => `ai-workbench:conversation-draft:${JSON.stringify([scope.userId,scope.organizationId,id])}`;
const resolvedDraftKey = (scope: AIScope, id: string) => `ai-workbench:resolved-draft:${JSON.stringify([scope.userId,scope.organizationId,id])}`;
const confirmStorageKey = (scope: AIScope, id: string) => `ai-workbench:confirm:${scope.userId}:${scope.organizationId}:${id}`;
const stateText: Record<string, string> = {
  OUTCOME_UNKNOWN: "结果暂无法确认，请重试以核实之前的操作。",
  PROJECT_STEP_NOT_AVAILABLE: "请返回项目查看当前步骤和执行状态。",
  PROJECT_EXECUTION_STOPPED: "项目已停止，这个方案无法继续执行。",
  PROPOSAL_STALE: "商品或会话已变化，请刷新并重新提出方案。",
  KNOWLEDGE_CONTEXT_TOO_LARGE: "所选知识与本次任务资料超出可处理的范围。请移除或更换知识库后重新提交需求。",
  CONTENT_INPUT_TOO_LARGE: "这件商品的规格资料超出本次内容生成可处理的范围。请改选资料较少的商品后再试。",
  CONTENT_EVIDENCE_TOO_LARGE: "这件商品的资料太多，暂时无法读取并生成内容。请改选资料较少的商品后再试。",
  CONTENT_QUOTE_LIMIT: "本次任务超过当前单次上限。请减少本次要处理的范围后重试。",
  CONTENT_POINTS_INSUFFICIENT: "企业可用点数或成员额度不足。补足额度后可重新提交。",
  REVISION_MISMATCH: "会话内容已变化，请刷新后重试当前编辑。",
  DEPENDENCY_UNAVAILABLE: "服务暂不可用，请稍后重试。",
  FORBIDDEN: "当前企业或权限已变化，请重新加载。",
  CONVERSATION_ARCHIVED: "该会话已归档，不能继续发送消息。",
  TEXT_SKILL_INPUT_LIMIT: "技能规则和这段文字合计超过了当前模型的输入上限。请缩短文字或分段发送，原文已保留。",
  PLAIN_REPLY_UNAVAILABLE: "这条消息尚未发送。请检查企业的模型连接，输入的文字已保留。",
  TEXT_SKILL_UNAVAILABLE: "该技能已不可用，请重新选择。输入的文字已保留。",
};
const revisionTooLong = "技能草稿太长。请缩短正文或 Python 代码后再让 Chat 修改。需求已保留。";
function errorText(error: unknown) {
  if (error instanceof AIWorkbenchError) {
    const gap = error.sellingPointEvidenceGap;
    if (gap) return `已有 ${gap.available} 条有依据的卖点，还缺 ${gap.missing} 条。${gap.question}`;
    return stateText[error.code] ?? "请求未完成，请稍后重试。";
  }
  return "请求暂不可用，请稍后重试。";
}

const photoInterrupted="图片或资料的提交结果待核实。请在原商品卡查看进度，再处理未完成的上传。未自动重发。";
const intakeTooLarge="商品资料已保留，未提交整理。请在原卡片精简文字或减少图片后再试。";
function rejectedAnalysis(error:unknown){
 return error instanceof AIWorkbenchError&&error.code==="INVALID_REQUEST"&&error.commandAccepted===false;
}
const manualPhotoNotice="当前企业未开放智能整理。已将商品照片留在本条录入中，请核对后手动上传。文字保留在输入框，资料截图未上传。";

export function ChatPage({ mode, conversationId, productReviewAvailable = false, shopifyImagesAvailable = false }: { mode: ChatMode | "detail"; conversationId?: string; productReviewAvailable?: boolean; shopifyImagesAvailable?:boolean }) {
  const context = useWorkbenchContext();
  const list = mode === "new" || mode === "detail" ? undefined : conversationLists[mode];
  const route = findConsoleRoute(list ? `/workbench/ai/chat/${mode}` : "/workbench/ai/chat");
  const scope = context.user && context.effectiveOrganization && !context.selectionRequired && !context.isSwitching && !context.error && !context.blockingError
    ? { userId: context.user.id, organizationId: context.effectiveOrganization.id } : null;
  const canUse = context.effectiveOrganization?.capabilities?.["workbench.chat.use"] === true;
  const planningReadiness = context.aiWorkbenchPlanningReadiness;
  const titleReadiness = context.aiWorkbenchTitleReadiness;
  const canPlan = canUse && planningReadiness === "AVAILABLE";
  const authorizationKey = `${context.effectiveMemberId ?? ""}:${context.aiWorkbenchGeneralComposeAvailable===true&&context.aiWorkbenchExecutionKind!=="product.content.localize"?"general:":""}${context.aiWorkbenchExecutionKind}:${context.aiWorkbenchExecutionReadiness}:${JSON.stringify([context.roles, context.permissions])}:${canUse}:${planningReadiness}:${context.aiWorkbenchStoreRouteReadiness ?? "UNAVAILABLE"}:${context.aiWorkbenchChatIntentReadiness ?? "UNAVAILABLE"}:${context.aiWorkbenchChatTurnsReady??false}:${titleReadiness}`;
  return <ConsolePage
    layout={list ? "overview" : undefined}
    className={list ? undefined : `console-chat ${workbenchViewPage} ${styles.chatPage}`}
    title={list?.title ?? "硕米Chat"}
    breadcrumbs={route?.trail}
    description={list?.description ?? "发起新会话、继续历史工作、收藏重要讨论。"}>
    {!scope ? <ConsoleState kind={context.isSwitching || context.isLoading ? "loading" : "unavailable"} title="企业上下文不可用">请先选择可访问的企业并登录。</ConsoleState> :
      !context.aiWorkbenchAvailable ? <ConsoleState kind="unavailable" title="暂未启用">当前应用未启用硕米 Chat 与业务任务。</ConsoleState> :
      <ScopedChat key={`${scope.userId}:${scope.organizationId}:${authorizationKey}`} scope={scope} authorizationKey={authorizationKey} canUse={canUse} canPlan={canPlan} planningReadiness={planningReadiness} titleReadiness={titleReadiness} mode={mode} conversationId={conversationId} productReviewAvailable={productReviewAvailable} shopifyImagesAvailable={shopifyImagesAvailable} />}
  </ConsolePage>;
}

function ScopedChat({ scope, authorizationKey, canUse, canPlan, planningReadiness, titleReadiness, mode, conversationId, productReviewAvailable, shopifyImagesAvailable }: { scope: AIScope; authorizationKey: string; canUse: boolean; canPlan: boolean; planningReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; titleReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; mode: ChatMode | "detail"; conversationId?: string; productReviewAvailable: boolean; shopifyImagesAvailable:boolean }) {
  if (mode === "detail" && conversationId) return <ConversationDetail key={conversationId} scope={scope} authorizationKey={authorizationKey} canUse={canUse} canPlan={canPlan} planningReadiness={planningReadiness} titleReadiness={titleReadiness} id={conversationId} productReviewAvailable={productReviewAvailable} shopifyImagesAvailable={shopifyImagesAvailable} />;
  return <ChatCollection scope={scope} authorizationKey={authorizationKey} canUse={canUse} canPlan={canPlan} planningReadiness={planningReadiness} mode={mode === "detail" ? "new" : mode} />;
}

function planningStatus(readiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE", researchAvailable = false) {
  if (readiness !== "AVAILABLE" && researchAvailable) return "当前可使用项目中心和市场研究。经营任务仍需可用模型及相应授权，暂不会调用模型；可先整理资料或查看模型配置。";
  return readiness === "NEEDS_CONFIGURATION" ? "暂时无法发送。请核对企业默认文本模型和对应业务的模型设置。你仍可管理会话。" : "当前企业的任务规划尚未开放；可管理会话，模型发送待配置。";
}

function ChatCollection({ scope, authorizationKey, canUse, canPlan, planningReadiness, mode }: { scope: AIScope; authorizationKey: string; canUse: boolean; canPlan: boolean; planningReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; mode: ChatMode }) {
  const router = useRouter();
  const context = useWorkbenchContext();
  const search = useSearchParams();
  const library=useChatLibrarySkill(scope,libraryReturn("/workbench/ai/chat/new",search),authorizationKey);
  const selectedOperationId = search.get("operationId");
  const contentCompose = context.aiWorkbenchExecutionKind === "product.content.localize";
  const retainedCommercePreferred = context.aiWorkbenchCommerceRouteState === "SELECTED" || context.aiWorkbenchCommerceRouteState === "UNAVAILABLE";
  const projectId = search.get("projectId"), storeId = search.get("storeId");
  // General text composition is independent of the product Agent. Keep the
  // older fixed-scope/product entry points restricted to their own contracts.
  const generalOnly = !contentCompose && context.aiWorkbenchGeneralComposeAvailable===true &&
    !projectId && !storeId && !selectedOperationId && search.get("prepareShortDescriptionPilot")!=="1";
  const directCompose = contentCompose || generalOnly;
  const fixedScopeEnabled = generalOnly || context.aiWorkbenchExecutionKind !== "product.title.optimize";
  const invalidContext = Boolean(projectId && storeId) || Boolean((projectId || storeId) && !directCompose);
  const scopeContext = projectId ? `project:${projectId}` : storeId ? `store:${storeId}` : "general";
  const draftKey = composeDraftKey(scope, generalOnly ? generalTextDraftContext : scopeContext);
  const prepareDescriptionPilot = mode === "new" && contentCompose && scopeContext === "general" && search.get("prepareShortDescriptionPilot") === "1";
  const composeImages=useChatImageDraft(scope,context.effectiveMemberId??"","new:"+scopeContext,mode==="new"&&canUse&&contentCompose&&scopeContext==="general",authorizationKey);
  const projectEntry = Boolean(projectId && search.get("projectTask") === "1");
  const projectAvailable = context.projectCenterAvailable;
  const canCreateProject = projectAvailable && context.permissions.includes("workbench.project.manage");
  const planAvailability = useProjectPlanAvailability(scope, authorizationKey, mode === "new" && canUse && canCreateProject && contentCompose && !prepareDescriptionPilot && scopeContext === "general" && !selectedOperationId && !!context.effectiveMemberId);
  const [planMode, setPlanMode] = useState(false);
  const canExecuteProject = projectAvailable && contentCompose && canPlan && context.aiWorkbenchExecutionReadiness === "AVAILABLE" && context.permissions.includes("workbench.project.read");
  const [skillOverride,setSkill] = useState<ProjectSkill>();
  const skill = skillOverride ?? (projectEntry ? "project-task" : "");
  const projectLaunch = projectEntry && skill==="project-task";
  const recheckStore = projectLaunch && search.get("recheckStore") === "1";
  const creation = useChatProjectCreation(scope,"new:"+scopeContext,Boolean(canCreateProject));
  const projectSaveLocked = creation.busy || Boolean(creation.pending);
  const [targetProject,setTargetProject] = useState<WorkScopeOption>();
  const [compose, setCompose] = useState("");
  const [selectedStoreState,setStoreState]=useState<ChatStoreState>({choice:undefined,ready:false});
  // A general-only entry neither selects a store nor needs the old picker.
  const storeState:ChatStoreState=generalOnly?{choice:undefined,ready:true}:selectedStoreState;
  const composeInput = useRef<HTMLTextAreaElement>(null);
  const ordinaryStart = useRef<HTMLButtonElement>(null);
  const [voiceActive, setVoiceActive] = useState(false);
  const [draftReady, setDraftReady] = useState("");
  const [draftError, setDraftError] = useState("");
  const scopePreview = useQuery({queryKey:["ai-compose-scope",scope.userId,scope.organizationId,authorizationKey,scopeContext],enabled:mode === "new" && directCompose && !invalidContext,
    queryFn:({signal}) => {const query = new URLSearchParams(projectId ? {kind:"project",projectId} : storeId ? {kind:"store",storeId} : {kind:"general"}); return requestAIWorkbench({route:"scope-options",method:"GET",path:`chat/conversations/scopes?${query}`,scope,signal});},retry:false,staleTime:0,refetchOnWindowFocus:false});
  const candidateScope = scopePreview.data?.options.length === 1 && !scopePreview.data.incomplete ? scopePreview.data.options[0] : undefined;
  const resolvedScope = candidateScope && (projectId ? candidateScope.scope.kind === "project" && candidateScope.scope.projectId === projectId : storeId ? candidateScope.scope.kind === "store" && candidateScope.scope.storeId === storeId : candidateScope.scope.kind === "general") ? candidateScope : undefined;
  const [createIntent, setCreateIntent] = useState<PendingCreate>();
  const retainedCreate = useRef<string|null>(null);
  const [checkedCreate, setCheckedCreate] = useState<PendingCreate>();
  const resumeCreate = !!createIntent && checkedCreate === createIntent;
  const sendingFirst = !!(createIntent?.firstPlain || createIntent?.turnKey);
  const recoveryLabel = !resumeCreate ? "核对原创建请求" :
    createIntent.planGeneration ? createIntent.conversationId ? "继续生成原项目计划" : "继续创建并生成原项目计划" :
    !sendingFirst ? "继续创建原会话" : createIntent.conversationId ? "继续发送原消息" : "继续创建并发送原消息";
  const legacyCreate = Boolean(createIntent && (createIntent.context === undefined || createIntent.draft === undefined));
  // Preserve an old task record if the product-specific owner was removed;
  // the general entry cannot resume it as a different kind of request.
  const incompatibleGeneralPending = generalOnly && !!createIntent && Boolean(
    createIntent.imageDraft || createIntent.planGeneration || createIntent.turnKey || createIntent.projectTask ||
    createIntent.authoring || createIntent.creatorOnly || createIntent.storeChoice?.kind==="store" ||
    createIntent.context && createIntent.context!=="general" ||
    "scopeSelection" in createIntent.body && createIntent.body.scopeSelection.kind!=="general");
  const [pendingChecked, setPendingChecked] = useState("");
  const [pendingError, setPendingError] = useState("");
  const [selectedScope, setSelectedScope] = useState<WorkScopeOption>();
  const [scopeGeneration, setScopeGeneration] = useState(0);
  const [creating, setCreating] = useState(false);
  const [checkingCreate,setCheckingCreate] = useState(false);
  const [creatorSelected,setCreatorSelected]=useState(false);
  const [error, setError] = useState("");
  const [titleFilter, setTitleFilter] = useState("");
  const isCollection = mode === "recent" || mode === "saved" || mode === "archived";
  const abort = useRef<AbortController | null>(null);
  const createStorageKey = prepareDescriptionPilot ? pendingComposeStorageKey(scope) + ":short-description-pilot"
    : directCompose ? pendingComposeStorageKey(scope) : pendingCreateStorageKey(scope);
  const [activeCreateKey,setActiveCreateKey] = useState(createStorageKey);
  const {send:sendFirst,finish:finishFirst,text:firstReplyText,previewRef:firstPreviewRef} = usePlainReplyPreview(mode==="new" && canUse && directCompose && scopeContext==="general" && !prepareDescriptionPilot
    ? JSON.stringify([scope.userId,scope.organizationId,authorizationKey,createStorageKey,search.toString()]) : null);
  useEffect(() => {
    let active = true;
    queueMicrotask(() => { if (active) { try { const rawNew = sessionStorage.getItem(createStorageKey); const oldKey=pendingCreateStorageKey(scope); const rawOld=directCompose && !prepareDescriptionPilot ? sessionStorage.getItem(oldKey) : null; if(rawNew!==null && rawOld!==null)throw new Error("multiple pending records");if(rawOld!==null && (scope.userId.includes(":") || scope.organizationId.includes(":")))throw new Error("ambiguous pending identity");const raw=rawOld ?? rawNew;const source=rawOld!==null?oldKey:createStorageKey;setActiveCreateKey(source);retainedCreate.current=raw;if(raw === null)setCreateIntent(undefined);if(raw !== null) { const value = JSON.parse(raw) as PendingCreate; if(value.member!==undefined&&(!context.effectiveMemberId||value.member!==context.effectiveMemberId))throw Error("different create member"); const body = aiCreateBody.safeParse(value.body); const firstPlain=firstPlainOf(value,context.effectiveMemberId??undefined,body,source,createStorageKey); if(value.generalTextDraft!==undefined&&(value.generalTextDraft!==true||source!==pendingComposeStorageKey(scope)||value.context!=="general"||!body.success||!("scopeSelection" in body.data)||body.data.scopeSelection.kind!=="general"||value.turnKey||value.choiceIntent||value.creatorOnly||value.imageDraft||value.imageMember||value.planGeneration||value.projectTask||value.authoring||value.storeChoice!==undefined||value.owner?.userId!==scope.userId||value.owner?.organizationId!==scope.organizationId||typeof value.draft!=="string"))throw Error("invalid general text draft"); if(value.goalReviewMember!==undefined&&(!context.effectiveMemberId||value.goalReviewMember!==context.effectiveMemberId||firstPlain||value.turnKey||value.planGeneration||value.projectTask||value.imageDraft||value.creatorOnly||value.authoring||value.storeChoice?.kind==="store"||value.context!=="general"||source!==createStorageKey||!body.success||!("scopeSelection" in body.data)||body.data.scopeSelection.kind!=="general"))throw Error("invalid pending task draft"); if (prepareDescriptionPilot && (value.firstPlain !== undefined || value.planGeneration !== undefined || value.draft !== undefined || value.context !== undefined || value.turnKey !== undefined || value.imageDraft !== undefined || value.authoring !== undefined || value.projectTask !== undefined || !body.success || !("scopeSelection" in body.data) || body.data.scopeSelection.kind !== "general")) throw new Error("invalid pilot conversation"); if (value.planGeneration !== undefined && (!value.planGeneration || !isAcquisitionUUID(value.planGeneration.key) || value.planGeneration.key === value.key || value.planGeneration.member !== context.effectiveMemberId || value.context !== "general" || !body.success || !("scopeSelection" in body.data) || body.data.scopeSelection.kind !== "general" || value.imageDraft || value.turnKey || value.creatorOnly || value.projectTask || value.authoring || value.storeChoice || typeof value.draft !== "string" || !value.draft.trim() || new TextEncoder().encode(value.draft).length > 8192)) throw new Error("invalid pending project plan"); if (value.choiceIntent !== undefined && (value.choiceIntent !== true || !value.turnKey || value.creatorOnly || value.authoring || value.imageDraft || value.projectTask || value.planGeneration || value.context !== "general" || !body.success || !("scopeSelection" in body.data) || body.data.scopeSelection?.kind !== "general")) throw new Error("invalid pending intent"); if (!isAcquisitionUUID(value.key) || value.imageDraft!==undefined&&(!isAcquisitionUUID(value.imageDraft)||!value.imageMember||value.imageMember!==context.effectiveMemberId||value.context!=="general"||value.turnKey!==undefined||value.projectTask||value.creatorOnly||value.authoring) || value.creatorOnly!==undefined&&(value.creatorOnly!==true||!value.turnKey||value.authoring!==undefined) || value.turnKey!==undefined && (!isAcquisitionUUID(value.turnKey)||value.turnKey===value.key||typeof value.draft!=="string"||!value.draft.trim()||value.projectTask===true) || !body.success || (value.draft === undefined) !== (value.context === undefined) || value.draft !== undefined && typeof value.draft !== "string" || value.context !== undefined && typeof value.context !== "string" || value.conversationId !== undefined && !isAcquisitionUUID(value.conversationId) || value.storeChoice !== undefined && !aiStoreChoice.safeParse(value.storeChoice).success || value.authoring !== undefined && (!Number.isSafeInteger(value.authoring?.version) || value.authoring.version < 1 || !/^[a-f0-9]{64}$/.test(value.authoring.digest)) || value.projectTask !== undefined && (value.projectTask !== true || !("scopeSelection" in body.data) || body.data.scopeSelection?.kind !== "project") || directCompose && source===createStorageKey && (value.owner?.userId!==scope.userId || value.owner?.organizationId!==scope.organizationId)) throw new Error("invalid pending create"); setCreateIntent({key:value.key,member:value.member,generalTextDraft:value.generalTextDraft,firstPlain,goalReviewMember:value.goalReviewMember,imageDraft:value.imageDraft,imageMember:value.imageMember,planGeneration:value.planGeneration,turnKey:value.turnKey,choiceIntent:value.choiceIntent,creatorOnly:value.creatorOnly, body:body.data,draft:value.draft,context:value.context,conversationId:value.conversationId,owner:value.owner,storeChoice:value.storeChoice,projectTask:value.projectTask,authoring:value.authoring}); } setPendingError(""); } catch { setPendingError("原创建请求记录不可读取或身份无法确认，不能开始新请求；请保留记录并联系管理员。"); } setPendingChecked(createStorageKey); } });
    return () => { active = false; };
  }, [createStorageKey,directCompose,prepareDescriptionPilot,scope.userId,scope.organizationId,context.effectiveMemberId]);
  useEffect(() => { let active=true; queueMicrotask(()=>{ if(!active || !directCompose)return; try { setCompose(sessionStorage.getItem(draftKey) ?? ""); setDraftError(""); } catch { setDraftError("当前浏览器无法保存草稿，请检查浏览器存储设置。"); } setDraftReady(draftKey); }); return ()=>{active=false}; },[draftKey,directCompose]);
  useEffect(() => () => abort.current?.abort(), []);
  const conversations = useInfiniteQuery({ queryKey: ["ai-chat", scope.userId, scope.organizationId, authorizationKey, "list", mode], initialPageParam: "", enabled: isCollection,
    queryFn: ({ signal, pageParam }) => requestAIWorkbench({ route: "conversation-list", method: "GET", path: `chat/conversations?limit=50${mode === "saved" ? "&saved=true" : mode === "archived" ? "&archived=true" : ""}${pageParam ? `&after=${pageParam}` : ""}`, scope, signal }),
    getNextPageParam: page => page.next || undefined,
    retry: false, staleTime: 0, refetchOnWindowFocus: false });
  const visible = useMemo(() => {
    const seen = new Set<string>();
    return (conversations.data?.pages.flatMap(page => page.conversations) ?? []).filter(item => {
      if (seen.has(item.ID) || item.Archived !== (mode === "archived") || (mode === "saved" && !item.Favorite)) return false;
      seen.add(item.ID);
      return true;
    });
  }, [conversations.data, mode]);
  const matching = visible.filter(item => (item.Title || "未命名会话").toLocaleLowerCase().includes(titleFilter.trim().toLocaleLowerCase()));
  function updateCompose(value: string) {
    setCompose(value);
    try { sessionStorage.setItem(draftKey, value); setDraftError(""); }
    catch { setDraftError("当前浏览器无法保存草稿，请检查浏览器存储设置。"); }
  }
  function insertVoiceText(text:string) {putVoiceText(composeInput.current,text,updateCompose);}
  function continueInProject() {
    const id = targetProject?.scope.projectId;
    if (!id || !isAcquisitionUUID(id) || !canExecuteProject || draftReady!==draftKey || pendingChecked!==createStorageKey || pendingError || createIntent || projectSaveLocked || draftError) return;
    try {
      if (!stageProjectDraft(scope,id,compose)) {
        setError("该项目已有未发送的需求，两份草稿均已保留。");
        return;
      }
      if (storeState.choice?.kind === "store" && storeState.ready && storeState.choice.storeId === targetProject.scope.storeId) {
        const storeKey = chatStoreChoiceKey(scope,"new:project:"+id);
        if (sessionStorage.getItem(storeKey) === null) sessionStorage.setItem(storeKey,JSON.stringify(storeState.choice));
      }
      router.push("/workbench/ai/chat/new?projectId="+encodeURIComponent(id)+"&projectTask=1");
    } catch {
      setError("草稿无法带入，请检查浏览器存储后重试。");
    }
  }
  const planningProject = !prepareDescriptionPilot && (planMode || Boolean(createIntent?.planGeneration));

  const photoHandoff=useChatPhotoHandoff();
  const productPhotos=useProductPhotos();
  const hasProductPhotos=productPhotos.files.length>0;
  const offerProductStart=contentCompose&&canUse&&scopeContext==="general"&&!prepareDescriptionPilot&&!planningProject&&
    !selectedOperationId&&!skill&&!creatorSelected&&!library.launch&&!library.error&&!composeImages.pictures.length&&
    !composeImages.pending&&!createIntent&&context.permissions.includes("workbench.collection.read");
  const canStagePhotos=!!photoHandoff&&!!context.effectiveMemberId&&context.permissions.includes("workbench.collection.manage")&&
    (offerProductStart||hasProductPhotos);
  const photoDisabled=creating||!!createIntent||!offerProductStart||projectSaveLocked||composeImages.recoveryBlocked||
    composeImages.busy||composeImages.unsaved||pendingChecked!==createStorageKey||!!pendingError;
  const productPaste=canStagePhotos&&(hasProductPhotos||composeImages.unavailable);
  const questionPaste=!planningProject&&!hasProductPhotos&&composeImages.available&&!creating&&!createIntent;
  const visibleSkill = projectSaveLocked || creation.projectId ? "create-project" : skill;
  const ordinaryEntry=mode==="new"&&directCompose&&scopeContext==="general"&&!planningProject&&!selectedOperationId&&
    !visibleSkill&&!creatorSelected&&!library.launch&&!prepareDescriptionPilot;
  const explicitStore = context.aiWorkbenchStoreChoiceSelected && storeState.choice?.kind === "store" && !creatorSelected;
  const canTurn = !generalOnly && context.aiWorkbenchChatTurnsReady && context.aiWorkbenchChatIntentReadiness==="AVAILABLE";
  const startTurn = !explicitStore && !planningProject && !projectLaunch && canTurn;
  const storeDraft = ordinaryEntry && storeState.choice?.kind==="store" && !startTurn && !createIntent && !hasProductPhotos && !composeImages.pictures.length;
  const startLabel = storeDraft ? "进入对话，保留草稿" : "开始对话";
  const recoveringEmpty=!!createIntent&&createIntent.context==="general"&&typeof createIntent.draft==="string"&&!createIntent.draft.trim()&&!createIntent.turnKey&&
    !createIntent.imageDraft&&!createIntent.authoring&&!createIntent.projectTask&&!createIntent.planGeneration;
  async function create(textAuthoring?:AISkillAuthoringChoice,productStart=false,organize=false,resume=false) {
    if(resume&&!resumeCreate)return;
    const checking=!!createIntent&&!resume;
    if(resume&&createIntent?.planGeneration&&(!canCreateProject||!planAvailability.data?.available||planAvailability.isError)){
      setError("暂不能生成项目计划，已保留原需求。");return;
    }
    if(incompatibleGeneralPending || generalOnly && (textAuthoring || productStart))return;
    if(organize&&(abort.current||!hasProductPhotos||!productStart||createIntent||!context.effectiveMemberId||notesError(productPhotos.files,compose,productPhotos.references)))return;
    if(productStart&&(!offerProductStart||textAuthoring))return;
    if(hasProductPhotos&&(!canStagePhotos||(!createIntent&&!productStart)||createIntent?.turnKey||createIntent?.imageDraft||
      createIntent?.authoring||createIntent?.planGeneration||createIntent?.projectTask||composeImages.pictures.length))return;
    if(!prepareDescriptionPilot&&(library.launch||library.error)&&!createIntent){setError("请前往所选技能的处理页确认，或取消选择后发送聊天需求。");return;}
    if(!canUse||creating||abort.current||!prepareDescriptionPilot&&(projectSaveLocked||composeImages.recoveryBlocked||composeImages.busy||composeImages.unsaved||createIntent?.imageDraft&&createIntent.imageMember!==context.effectiveMemberId))return;
    if(directCompose&&(pendingChecked!==createStorageKey||pendingError||!prepareDescriptionPilot&&(voiceActive||!createIntent&&!recheckStore&&!planningProject&&!storeState.ready)))return;
    if(planningProject && !createIntent && (!planAvailability.data?.available || !context.effectiveMemberId || scopeContext!=="general" || selectedOperationId || creatorSelected || textAuthoring || composeImages.pictures.length || visibleSkill))return;
    const text=createIntent?.draft??compose;
    if(directCompose&&!prepareDescriptionPilot&&!legacyCreate&&(invalidContext||draftReady!==draftKey||draftError||!projectLaunch&&!createIntent?.projectTask&&createIntent?.authoring?.version!==3&&!productStart&&!recoveringEmpty&&!text.trim()||new TextEncoder().encode(text).length>8192||createIntent&&createIntent.context!==scopeContext))return;
    const selected=directCompose?resolvedScope:selectedScope;
    if(fixedScopeEnabled&&!createIntent&&!selected)return;
    const imageDraft=prepareDescriptionPilot ? undefined : createIntent?.imageDraft??(composeImages.pictures.length?composeImages.pointer:undefined);
    if(!createIntent&&imageDraft&&(creatorSelected||textAuthoring||selected && selected.scope.kind!=="general"||storeState.choice?.kind==="store")){
      setError("请取消所选技能或店铺，再发送图片提问。");return;
    }
    if(!createIntent&&imageDraft&&!composeImages.available){setError("当前企业的看图模型暂不可用，图片和需求已保留。");return;}
    const preferRetainedPlain = retainedCommercePreferred && contentCompose && !prepareDescriptionPilot &&
      selected?.scope.kind==="general" && scopeContext==="general" && !projectLaunch && !planningProject &&
      !productStart && !selectedOperationId && !storeId && !recheckStore && !textAuthoring && !creatorSelected &&
      !visibleSkill && !imageDraft && !hasProductPhotos && !explicitStore && storeState.choice?.kind!=="store";
    const choiceIntent = Boolean(!preferRetainedPlain&&!generalOnly&&context.aiWorkbenchStoreChoiceSelected && selected?.scope.kind === "general" && !creatorSelected && !textAuthoring && !imageDraft && !planningProject && !projectLaunch && !explicitStore);
    if(!prepareDescriptionPilot&&creatorSelected&&!createIntent&&(!canTurn||projectLaunch)&&!textAuthoring){setError("当前企业暂不能在 Chat 中调用技能，请稍后再试。");return;}
    // A separate message key is granted only by an explicit, ordinary text send.
    // Create-only records (including older pending drafts) never acquire one later.
    const firstPlainMember=!prepareDescriptionPilot&&directCompose&&selected?.scope.kind==="general"&&scopeContext==="general"&&
      !projectLaunch&&!planningProject&&!productStart&&!selectedOperationId&&!storeId&&!recheckStore&&!textAuthoring&&!creatorSelected&&
      !visibleSkill&&!imageDraft&&!hasProductPhotos&&!explicitStore&&storeState.choice?.kind!=="store"&&!choiceIntent&&(!canTurn||preferRetainedPlain)
      ?context.effectiveMemberId:undefined;
    const intent:PendingCreate=createIntent??{key:crypto.randomUUID(),member:context.effectiveMemberId??undefined,body:selected?{scopeSelection:scopeSelection(selected),scopeConfirmation:selected.confirmation}:{},...(prepareDescriptionPilot ? {owner:scope} : directCompose?{draft:compose,context:scopeContext,owner:scope,...(generalOnly?{generalTextDraft:true as const}:{}),...(firstPlainMember?{firstPlain:{key:crypto.randomUUID(),member:firstPlainMember,configuredSend:true as const,...(preferRetainedPlain&&{requireCommerceRoute:true as const})}}:{}),...(planningProject && context.effectiveMemberId ? {planGeneration:{key:crypto.randomUUID(),member:context.effectiveMemberId}} : {}),
      ...(projectLaunch?{projectTask:true as const}:{}),...(!planningProject&&!recheckStore&&storeState.choice?{storeChoice:storeState.choice}:{}),...(productStart?{}:imageDraft?{imageDraft,imageMember:context.effectiveMemberId}:choiceIntent?{turnKey:crypto.randomUUID(),choiceIntent:true as const}:!firstPlainMember&&startTurn&&!textAuthoring?{turnKey:crypto.randomUUID()}:{}),...(textAuthoring?{authoring:{version:textAuthoring.version,digest:textAuthoring.digest}}:creatorSelected?{creatorOnly:true as const}:{})}:{})};
    setCheckedCreate(undefined);setCreateIntent(intent);setCreating(true);setError("");
    const controller=new AbortController();abort.current=controller;
    let recorded=false;
    try{
      const assertCurrent=()=>{
        controller.signal.throwIfAborted();
        if(sessionStorage.getItem(activeCreateKey)!==retainedCreate.current)throw new Error("create changed");
      };
      const save=(current:PendingCreate)=>{
        const raw=JSON.stringify(current);
        sessionStorage.setItem(activeCreateKey,raw);
        retainedCreate.current=raw;
        setCreateIntent(current);
      };
      if(!createIntent)retainedCreate.current=null;
      assertCurrent();
      if(!createIntent)save(intent);
      recorded=true;
      setCheckingCreate(checking);
      const member=intent.member??intent.firstPlain?.member??intent.planGeneration?.member??intent.imageMember;
      if(intent.turnKey&&!member||member&&member!==context.effectiveMemberId){
        setError("无法核实原请求的成员身份，已保留原请求。");return;
      }
      const created=intent.conversationId&&!checking ? undefined : await requestAIWorkbench({
        route:"conversation-create",method:"POST",path:"chat/conversations",scope,key:intent.key,
        body:checking?{...intent.body,receiptOnly:true}:intent.body,expectedMember:member,signal:controller.signal});
      assertCurrent();
      if(created?.conversation===null){
        if(checking&&!intent.conversationId&&created.receiptOnly===true&&created.replay===false){
          setCheckedCreate(intent);return;
        }
        throw new Error("missing original");
      }
      const chat=intent.conversationId??created?.conversation.ID;
      if(!chat||created&&(
          created.conversation.ID!==chat||created.conversation.Scope.OrganizationID!==scope.organizationId||
          created.conversation.Scope.ActorID!==scope.userId||created.conversation.Archived||checking&&created.replay!==true)){
        setError("无法确认原会话的归属或状态，已保留原请求。");return;
      }
      if(controller.signal.aborted)return;
      const bound={...intent,conversationId:chat};
      save(bound);
      if(!prepareDescriptionPilot&&directCompose&&typeof intent.draft==="string"){
        const target=conversationDraftKey(scope,chat),existing=readLocalDraft(sessionStorage.getItem(target));
        if(existing&&(existing.id!==intent.key||!existing.submitted&&existing.text!==intent.draft)){setError("会话中已有不同的未发送内容，请先打开原会话核对。");return;}
        if(intent.firstPlain||intent.turnKey){
          const pending=sessionStorage.getItem(pendingMessageStorageKey(scope,chat));
          if(sessionStorage.getItem(pendingMessageLegacyKey(scope,chat))!==null)throw new Error("another message exists");
          if(existing?.submitted){
            clearPendingComposeDraft(scope,intent);sessionStorage.removeItem(activeCreateKey);
            router.push("/workbench/ai/chat/"+chat);return;
          }
          // A creation receipt cannot authorize an initial dispatch. If a
          // message already owns recovery, hand it back to the detail view.
          if(checking&&!pending){setCheckedCreate(bound);return;}
        }
        if(intent.goalReviewMember){
          // A previously prepared task draft is not a send. Preserve it for
          // the original member; never translate it into a model request.
          if(!existing)sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:intent.draft,goalReviewMember:intent.goalReviewMember,reviewGoalOnOpen:true}));
          clearPendingComposeDraft(scope,intent);
          sessionStorage.removeItem(activeCreateKey);setCreateIntent(undefined);
          router.push("/workbench/ai/chat/"+chat);return;
        }
        if(intent.planGeneration) {
          // A staged generation runs on opening the planning page.
          if(checking){setCheckedCreate(bound);return;}
          stageProjectPlanGeneration(scope,intent.planGeneration.member,chat,intent.planGeneration.key,intent.draft);
          clearPendingComposeDraft(scope,intent);
          sessionStorage.removeItem(activeCreateKey);
          setCreateIntent(undefined);
        } else if(!existing)sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:intent.draft,...(intent.generalTextDraft&&intent.firstPlain?.configuredSend&&{goalReviewMember:intent.firstPlain.member})}));
        if(intent.storeChoice){const storeKey=chatStoreChoiceKey(scope,"conversation:"+chat),previous=sessionStorage.getItem(storeKey),serialized=JSON.stringify(intent.storeChoice);if(previous&&previous!==serialized)throw new Error("store choice changed");sessionStorage.setItem(storeKey,serialized);}
        if(organize&&hasProductPhotos&&context.effectiveMemberId&&!createIntent&&created?.replay===false){
          const signal=controller.signal;
          const current=await requestAIWorkbench({route:"conversation-read",method:"GET",path:"chat/conversations/"+chat+"?limit=50",scope,signal});
          signal.throwIfAborted();
          if(current.conversation.ID!==chat||current.scopeUnavailable||!current.ownProductIntakeAvailable||current.conversation.Archived||
             current.conversation.businessScope?.kind!=="general"||current.conversation.businessScope.trialQuoteOnly||
             current.messages.length||current.before)throw Error();
          const stage=(manualMessage?:string,notice?:string)=>photoHandoff?.stage({conversation:chat,request:intent.key,manualMessage,notice,
            authorization:JSON.stringify([scope.userId,scope.organizationId,authorizationKey]),files:productPhotos.files});
          let progress="",opened="";

          try{
            const reply=await sendProductNotes({scope,member:context.effectiveMemberId,conversation:chat,signal,files:productPhotos.files,
              references:productPhotos.references,notes:intent.draft,onProgress:stage=>{progress=stage},
              onOpened:message=>{opened=message},onManual:message=>stage(message,manualPhotoNotice)});
            if(reply)photoHandoff?.stage({conversation:chat,request:intent.key,reply,files:[],
              authorization:JSON.stringify([scope.userId,scope.organizationId,authorizationKey])});
          }catch(cause){
            if(signal.aborted)return;
            if(progress==="synced"&&rejectedAnalysis(cause)){
              photoHandoff?.stage({conversation:chat,request:intent.key,notice:intakeTooLarge,files:[],
                authorization:JSON.stringify([scope.userId,scope.organizationId,authorizationKey])});
            }else if(progress!=="synced"){
              const notice=cause instanceof Error&&cause.message==="duplicate"?"有重复的照片，请移除后再发送。":photoInterrupted;
              stage(progress==="uploading"||progress==="syncing"?opened:undefined,notice);
            }
          }
          if(signal.aborted)return;
          const local=readLocalDraft(sessionStorage.getItem(target));
          if(local?.id===intent.key&&local.text===intent.draft&&progress==="synced")
            sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:"",submitted:true}));
          router.push("/workbench/ai/chat/"+chat);
          return;
        }
        if(intent.imageDraft){
          composeImages.handoff(chat,intent.imageDraft);
          clearPendingComposeDraft(scope,intent);
          sessionStorage.removeItem(activeCreateKey);
          setCreateIntent(undefined);
        }
        if(intent.firstPlain){
          const first=intent.firstPlain;
          const slot=pendingMessageStorageKey(scope,chat);
          const pending=sessionStorage.getItem(slot);
          if(sessionStorage.getItem(pendingMessageLegacyKey(scope,chat))!==null)throw new Error("another message exists");
          if(pending){
            const old=JSON.parse(pending) as PendingMessage,checked=aiMessageBody.safeParse(old.body);
            if(!checked.success||!("plainReply" in checked.data)||checked.data.content!==intent.draft||old.key!==first.key||
              old.route!=="message"||old.owner?.userId!==scope.userId||old.owner?.organizationId!==scope.organizationId||
              old.conversationId!==chat||old.draftId!==intent.key||old.draftSlot!=="handoff"||
              (goalRequest(checked.data)&&(!first.configuredSend||old.goalMember!==first.member)))throw new Error("another message exists");
          }
          const finishCreate=()=>{
            clearPendingComposeDraft(scope,intent);
            sessionStorage.removeItem(activeCreateKey);
          };
          if(pending){
            // The original send may already have reached the server. Recovery
            // belongs to the detail view: first read, never automatic re-POST.
            finishCreate();router.push("/workbench/ai/chat/"+chat);return;
          }
          const draftBeforeRead=sessionStorage.getItem(target);
          const fresh=await requestAIWorkbench({route:"conversation-read",method:"GET",path:"chat/conversations/"+chat+"?limit=50"+(first.configuredSend?"&prepare=send":""),scope,signal:controller.signal});
          assertCurrent();
          if(sessionStorage.getItem(target)!==draftBeforeRead||sessionStorage.getItem(slot)!==null||sessionStorage.getItem(pendingMessageLegacyKey(scope,chat))!==null)throw new Error("message changed");
          const current=fresh.conversation;
          if(first.member!==context.effectiveMemberId||current.ID!==chat||current.Scope.OrganizationID!==scope.organizationId||
            current.Scope.ActorID!==scope.userId||fresh.scopeUnavailable||current.Archived||current.businessScope?.kind!=="general"||
            current.businessScope.trialQuoteOnly||fresh.contentVerificationConfirmationOnly){
            setError("无法确认新会话的归属。原文已保留，尚未发送。");return;
          }
          const routeRevision=first.configuredSend?fresh.commerceGoalOffer?.routeRevision:undefined;
          if(fresh.messages.length||fresh.before||current.NextSequence!==1||(!routeRevision&&(first.requireCommerceRoute||fresh.plainReplyAvailable!==true))){
            if(!existing?.submitted)sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:intent.draft,plainNotSent:true,...((intent.generalTextDraft||first.requireCommerceRoute)&&first.configuredSend&&{goalReviewMember:first.member})}));
            finishCreate();router.push("/workbench/ai/chat/"+chat);return;
          }
          const body=aiMessageBody.parse({content:intent.draft,plainReply:"chat-plain-reply-v2",...(routeRevision&&{commerceGoalRouteRevision:routeRevision})});
          const message:PendingMessage={key:first.key,body,route:"message",receiptMember:first.member,owner:scope,conversationId:chat,draftId:intent.key,draftSlot:"handoff",
            ...(routeRevision&&{goalMember:first.member})};
          // Commit the recovery record before starting the one allowed POST.
          sessionStorage.setItem(slot,JSON.stringify(message));
          finishCreate();
          try{
            const sent=!routeRevision&&fresh.plainReplyStreamingAvailable===true
              ? await sendFirst(scope,chat,first.key,body.content,controller,first.member)
              : await requestAIWorkbench({route:"message",method:"POST",path:`chat/conversations/${chat}/messages`,scope,key:first.key,body,expectedMember:first.member,signal:controller.signal});
            controller.signal.throwIfAborted();
            if(!("scopeUnavailable" in sent && sent.scopeUnavailable)&&sent.state==="COMPLETE"&&sent.plainReply==="chat-plain-reply-v2"&&sent.userMessageId&&sent.assistantMessageId){
              sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:"",submitted:true}));
              sessionStorage.removeItem(slot);
            }
          }catch(cause){if(controller.signal.aborted)return;
            if(routeRevision&&cause instanceof AIWorkbenchError&&cause.messageAccepted===false){
              sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:intent.draft,plainNotSent:true,goalReviewMember:first.member}));
              sessionStorage.removeItem(slot);
            }
            /* Otherwise the detail can verify the original receipt; do not send again here. */
          }
          finally{
            finishFirst(controller);
            // Navigation can keep this composer mounted. The pending message
            // already belongs to the original conversation, including its key.
            if(controller.signal.aborted && abort.current===controller){
              setCreating(false);
              setCreateIntent(current=>current?.key===intent.key?undefined:current);
              setCompose(current=>current===intent.draft?"":current);
            }
          }
          if(!controller.signal.aborted)router.push("/workbench/ai/chat/"+chat);
          return;
        }
        // Only the explicit send that persisted a separate turn key authorizes
        // inference. An older create-only receipt never gains model consent.
        if(intent.turnKey){
          const body=aiChatTurnBody.parse({content:intent.draft,...(intent.creatorOnly?{creatorOnly:true}:{}),...(intent.authoring?{skill:intent.authoring}:{})});
          const message:PendingMessage={key:intent.turnKey,body,route:intent.choiceIntent?"store-route":"chat-turn",receiptMember:member,owner:scope,conversationId:chat,draftId:intent.key,draftSlot:"handoff"};
          const slot=pendingMessageStorageKey(scope,chat),pendingRaw=sessionStorage.getItem(slot);
          if(pendingRaw!==null){
            if(pendingRaw!==JSON.stringify(message))throw new Error("another message exists");
            clearPendingComposeDraft(scope,intent);
            sessionStorage.removeItem(activeCreateKey);
            router.push("/workbench/ai/chat/"+chat);return;
          }
          if(resume){
            const draftBeforeRead=sessionStorage.getItem(target);
            const fresh=await requestAIWorkbench({route:"conversation-read",method:"GET",path:"chat/conversations/"+chat+"?limit=50",scope,signal:controller.signal});
            assertCurrent();
            if(sessionStorage.getItem(target)!==draftBeforeRead||sessionStorage.getItem(slot)!==null||sessionStorage.getItem(pendingMessageLegacyKey(scope,chat))!==null)throw new Error("message changed");
            const current=fresh.conversation;
            if(current.ID!==chat||current.Scope.OrganizationID!==scope.organizationId||current.Scope.ActorID!==scope.userId||
              fresh.scopeUnavailable||current.Archived||current.businessScope?.trialQuoteOnly||fresh.contentVerificationConfirmationOnly||
              !("scopeSelection" in intent.body)||current.businessScope?.kind!==intent.body.scopeSelection.kind||
              fresh.messages.length||fresh.before||current.NextSequence!==1||
              (intent.choiceIntent?!context.aiWorkbenchStoreChoiceSelected:!canTurn)){
              setError("会话内容或可用能力已变化，请打开原会话核对。");return;
            }
          }
          sessionStorage.setItem(slot,JSON.stringify(message));
          const result = intent.choiceIntent
            ? await requestAIWorkbench({route:"store-route",method:"POST",path:`chat/conversations/${chat}/intent`,scope,key:message.key,body:{content:body.content},expectedMember:member,signal:controller.signal})
            : await requestAIWorkbench({route:"chat-turn-submit",method:"POST",path:`chat/conversations/${chat}/turns`,scope,key:message.key,body,expectedMember:member,signal:controller.signal});
          if(controller.signal.aborted)return;
          assertCurrent();
          if(sessionStorage.getItem(slot)!==JSON.stringify(message))throw new Error("message changed");
          if (result.state === "COMPLETE" || result.state === "FAILED" || result.state === "NOT_STARTED" ||
              result.state === "FAILED_BEFORE_DISPATCH" || result.state === "PLANNER_INVALID_OUTPUT" || result.state === "ROUTING_RESULT_LOST") {
            sessionStorage.removeItem(slot);
            const clarify = intent.creatorOnly && result.state==="COMPLETE" && "kind" in result && result.kind==="CLARIFY";
            sessionStorage.setItem(target,JSON.stringify({id:intent.key,text:result.state==="COMPLETE"&&!clarify?"":intent.draft,submitted:true,...(clarify?{clarifySkillPurpose:true}:{})}));
          }
          clearPendingComposeDraft(scope,intent);
          sessionStorage.removeItem(activeCreateKey);setCreateIntent(undefined);
        }
      }else{sessionStorage.removeItem(activeCreateKey);setCreateIntent(undefined);}
      if(hasProductPhotos&&intent.context==="general"){
        photoHandoff?.stage({conversation:chat,request:intent.key,authorization:JSON.stringify([scope.userId,scope.organizationId,authorizationKey]),files:productPhotos.files});
      }
      router.push("/workbench/ai/chat/"+chat+(intent.planGeneration?"?projectPlan=1":intent.authoring?.version===3?`?skillAuthoring=1&skillVersion=3&skillDigest=${intent.authoring.digest}`:intent.projectTask?"?projectTask=1":selectedOperationId&&isAcquisitionUUID(selectedOperationId)?"?operationId="+encodeURIComponent(selectedOperationId):""));
    }catch(cause){if(!controller.signal.aborted){
      if(!recorded){if(!createIntent)setCreateIntent(undefined);setDraftError("无法保存待恢复的请求和需求，请检查浏览器存储设置。");return;}
      if(!createIntent&&cause instanceof AIWorkbenchError&&cause.conversationAccepted===false&&["NOT_FOUND","PROPOSAL_STALE"].includes(cause.code)){
        try{sessionStorage.removeItem(activeCreateKey);setCreateIntent(undefined);setSelectedScope(undefined);setScopeGeneration(v=>v+1);if(directCompose)void scopePreview.refetch();}catch{setDraftError("无法更新恢复记录，请检查浏览器存储。");}
        setError("原范围已变化或不可读，请重新选择工作范围。");
      }else setError(cause instanceof AIWorkbenchError?errorText(cause):"原请求和需求已保留，请检查浏览器存储并重试原请求。");
    }}finally{if(!controller.signal.aborted){setCreating(false);setCheckingCreate(false);}abort.current=null;}
  }
  const changeSkill = (next:ProjectSkill) => {setSkill(next);creation.reset();};
  const authoringControls = canUse && !generalOnly ? <>
    <ChatSkillDrawer scope={scope} authorizationKey={authorizationKey} disabled={hasProductPhotos||creating || Boolean(createIntent) || projectSaveLocked} onSelect={directCompose&&!projectLaunch?()=>{library.choose();setCreatorSelected(true);requestAnimationFrame(()=>composeInput.current?.focus());}:undefined} onSelectLibrary={v=>{setCreatorSelected(false);library.choose(v);}} />
    {library.launch && <ChatLibrarySkillSelection launch={library.launch} authorizationKey={authorizationKey} disabled={creating||Boolean(createIntent)} onClear={()=>library.choose()}/>}
    {library.error&&<p role="alert">{library.error}</p>}
    {creatorSelected && <div className={styles.selectedSkill}>
      <span>创建技能</span>
      {!projectLaunch && !createIntent && !creating && compose.trim() && context.aiWorkbenchChatIntentReadiness!=="AVAILABLE" &&
        <ContinueTextSkill scope={scope} authorizationKey={authorizationKey} onContinue={choice=>void create(choice)}/>}
      <Button type="button" variant="ghost" disabled={creating || Boolean(createIntent)} onClick={()=>setCreatorSelected(false)}>取消选择</Button>
    </div>}
  </> : canUse&&generalOnly&&(library.launch||library.error) ? <div className={styles.selectedSkill}>
    <p role="status">原商品技能选择仍保留，通用文字入口不会执行它。请明确取消选择后继续。</p>
    {library.error&&<p role="alert">{library.error}</p>}
    <Button type="button" variant="ghost" disabled={creating||Boolean(createIntent)} onClick={()=>{library.choose();setError("");}}>取消原技能选择</Button>
  </div> : null;
  const projectCard = visibleSkill === "create-project" && canCreateProject
    ? <ChatProjectCreateCard creation={creation} store={storeState} canCreate={canCreateProject} disabled={creating||Boolean(createIntent)} onClose={()=>changeSkill("")}/>
    : visibleSkill === "project-task" && !projectEntry ? <Card className="grid gap-3 p-4">
      <h2>执行项目任务</h2>
      <WorkScopePicker scope={scope} authorizationKey={authorizationKey} projectConversation initialKind="project" selected={targetProject} onSelect={setTargetProject} disabled={creating||Boolean(createIntent)||!canExecuteProject}/>
      <div className={styles.toolbar}>
        <Button type="button" onClick={continueInProject} disabled={!targetProject||Boolean(createIntent)||!canExecuteProject||draftReady!==draftKey}>在所选项目的对话中继续</Button>
        {error && targetProject?.scope.projectId && isAcquisitionUUID(targetProject.scope.projectId) ? <Button asChild variant="ghost"><Link href={"/workbench/ai/chat/new?projectId="+encodeURIComponent(targetProject.scope.projectId)+"&projectTask=1"}>查看该项目已有草稿</Link></Button> : null}
      </div>
    </Card> : null;
  const viewNavigation = <ChatViewNavigation mode={mode} operationId={selectedOperationId} />;
  const firstText = firstReplyText();
  if (firstText && createIntent?.firstPlain) return <div className={styles.detail} data-docked>
    <div className={styles.detailHeader}>{viewNavigation}</div>
    <div className={styles.timeline} data-chat-timeline>
      <div className={styles.messages} role="log" aria-label="会话消息">
        <Card className={styles.userMessage}><p className="m-0 whitespace-pre-wrap break-words">{createIntent.draft}</p></Card>
        <PlainReplyPreview text={firstText} ref={firstPreviewRef}/>
      </div>
    </div>
  </div>;
  const cannotOrganizeNew=photoDisabled||voiceActive||invalidContext||!resolvedScope||draftReady!==draftKey||!!draftError||
    !storeState.ready||!!notesError(productPhotos.files,compose,productPhotos.references);
  const startProductButton = offerProductStart&&<Button type="button" className={hasProductPhotos?styles.enterWithPhotos:undefined} variant={hasProductPhotos?"default":"outline"}
    disabled={creating||voiceActive||invalidContext||projectSaveLocked||!resolvedScope||draftReady!==draftKey||!!draftError||pendingChecked!==createStorageKey||!!pendingError||
      !storeState.ready||composeImages.recoveryBlocked||composeImages.busy||composeImages.unsaved||new TextEncoder().encode(compose).length>8192}
    title={hasProductPhotos?"保留文字和图片，进入会话后再添加商品":"先创建会话，保留文字，再选择商品资料"}
    onClick={()=>void create(undefined,true)}>{hasProductPhotos?"带图进入会话":<><Package aria-hidden/>进入会话选择商品</>}</Button>;
  const workModes = (planAvailability.data?.available || planningProject) && directCompose ?
    <div className={styles.workModes} role="group" aria-label="工作方式">
      <Button type="button" variant="outline" disabled={creating || !!createIntent} aria-pressed={!planningProject} onClick={()=>setPlanMode(false)}>创建会话</Button>
      <Button type="button" variant="outline" disabled={creating||!!createIntent||!planAvailability.data?.available||voiceActive||hasProductPhotos||!!visibleSkill||creatorSelected||!!library.launch||composeImages.pictures.length>0}
        aria-pressed={planningProject} onClick={()=>{setPlanMode(true);composeInput.current?.focus();}}>发起项目</Button>
    </div> : undefined;
  if (prepareDescriptionPilot) return <>
    {viewNavigation}
    <Card className="space-y-3 p-4">
      <h2>准备千问试用会话</h2>
      <p>创建会话免费。创建后，将会话链接交给管理员开通本次试用。</p>
      {scopePreview.isError && <p role="status">工作范围暂不可用，请刷新后重试。</p>}
      {pendingError && <p role="alert">{pendingError}</p>}
      {error && <p role="alert">{error}</p>}
      {canUse && <Button disabled={creating || pendingChecked !== createStorageKey || !!pendingError ||
        (!createIntent && !resolvedScope)} onClick={() => void create(undefined,false,false,resumeCreate)}>
        {creating ? "正在创建…" : createIntent ? recoveryLabel : "创建空会话"}
      </Button>}
    </Card>
  </>;
  return <>
    {mode !== "new" && viewNavigation}
    {canUse && !canPlan && !ordinaryEntry ? <ConsoleState kind="unavailable" title="规划暂不可用"><p>{planningStatus(planningReadiness, !!context.marketResearchAvailable && !!context.projectCenterAvailable && context.permissions.includes("workbench.project.read") && context.permissions.includes("workbench.collection.read"))}</p><ModelServicesLink category="text"/></ConsoleState> : null}
    {mode === "new" ? <ChatComposeWorkspace userId={scope.userId} directCompose={directCompose} canUse={canUse}
        navigation={viewNavigation} workModes={workModes} workModeLabel={projectLaunch ? "执行项目任务" : undefined}
        examples={planningProject ? projectPlanExamples.map(item=>({...item,prompt:item.requirement})) : undefined}
        onExample={canUse && directCompose && !hasProductPhotos && !creating && !createIntent && !projectSaveLocked && !projectLaunch && !visibleSkill && !creatorSelected && !library.launch && !voiceActive && (!compose.trim() || planningProject) && draftReady === draftKey ? prompt=>{updateCompose(prompt);composeInput.current?.focus();} : undefined}
        createAction={canUse ? directCompose ? <>
        <label className={styles.composeLabel}><span className={styles.visuallyHidden}>{planningProject?"项目需求":"需求"}</span><Textarea ref={composeInput} rows={4}
          onKeyDown={event=>{
            if(hasProductPhotos&&event.key==="Enter"&&!event.shiftKey&&!event.nativeEvent.isComposing&&event.keyCode!==229&&!cannotOrganizeNew){
              event.preventDefault();void create(undefined,true,true);
            } else if(ordinaryEntry&&!hasProductPhotos&&!composeImages.pictures.length&&!createIntent&&event.key==="Enter"&&!event.shiftKey&&!event.nativeEvent.isComposing&&event.keyCode!==229){
              event.preventDefault();if(!event.repeat)ordinaryStart.current?.click();
            }
          }} value={pendingError || pendingChecked!==createStorageKey ? "" : createIntent?.draft ?? compose}
          onPaste={questionPaste?composeImages.paste:event=>{
            if(event.clipboardData.files.length){event.preventDefault();if(productPaste&&!photoDisabled)productPhotos.addReferences(event.clipboardData.files)}
          }}
          onDrop={questionPaste?composeImages.drop:event=>{
            if(event.dataTransfer.files.length){event.preventDefault();if(productPaste&&!photoDisabled)productPhotos.addReferences(event.dataTransfer.files)}
          }}
          onDragOver={event=>{if(event.dataTransfer.types.includes("Files"))event.preventDefault()}} disabled={!!pendingError || pendingChecked!==createStorageKey || creating || !!createIntent || draftReady !== draftKey} onChange={event=>updateCompose(event.target.value)} placeholder={hasProductPhotos?"写下已有的商品资料，发送后我来整理":planningProject?"描述项目目标和你想完成的阶段成果":creatorSelected?"描述你想创建的技能":"向硕米提问，或描述你想完成的任务"} /></label>
        {generalOnly&&<p className="text-xs text-muted-foreground">通用文字草稿与原商品、图片草稿分开保存。</p>}
        {generalOnly&&<p className="text-xs text-muted-foreground">只发送本次输入的文字；未经授权的项目和商品资料不会发送给模型。</p>}
        {projectId || storeId ? <p>工作背景：{createIntent ? "原请求待核对" : resolvedScope ? scopeLabel(resolvedScope) : "正在核对或无法读取"}</p> : null}
        {invalidContext ? <p role="status">当前工作背景无效，无法创建会话。</p> : null}
        {scopePreview.isError || scopePreview.isSuccess && !resolvedScope ? <p role="status">工作背景暂不可用。<Button variant="outline" onClick={()=>void scopePreview.refetch()}>重新读取</Button></p> : null}
        {incompatibleGeneralPending ? <p role="status">原商品或项目请求已保留，当前入口无法继续该请求。</p> : legacyCreate ? <p role="status">有此前尚未确认的创建请求，请先核对原请求。</p> : createIntent && createIntent.context !== scopeContext ? <p role="status">有尚未确认的创建请求，请回到原入口继续核对。</p> : null}
        {draftError ? <p role="status">{draftError}</p> : null}
        {pendingError ? <p role="status">{pendingError}</p> : null}
        {resumeCreate && <p role="status">{createIntent.conversationId ? "已核对原会话。":"未查到原会话，继续将沿用原请求编号。"}
          {createIntent.planGeneration?"继续将使用上方需求生成计划，可能调用模型并产生费用。":sendingFirst?"继续将发送上方原消息，可能调用模型并产生费用。":null}</p>}
        {new TextEncoder().encode(createIntent?.draft ?? compose).length > 8192 ? <p role="status">需求不能超过 8192 字节。</p> : null}
        <div className={styles.composeFooter} data-photos={hasProductPhotos||undefined}>
          {!planningProject && (!recheckStore || authoringControls) ? <div className={styles.contextControls}>
            {canStagePhotos&&<ChatProductPhotos photos={productPhotos} disabled={photoDisabled} notes={compose} manual={startProductButton}/>}
            {!generalOnly && !recheckStore ? <ChatStorePicker scope={scope} authorizationKey={authorizationKey} context={"new:"+scopeContext} disabled={creating||!!createIntent||projectSaveLocked} baseStoreName={projectEntry?undefined:resolvedScope?.scope.storeId?resolvedScope.storeName:undefined} onChange={setStoreState}/> : null}
            {authoringControls}
            {!hasProductPhotos&&startProductButton}
          </div> : null}
          {!generalOnly && !planningProject && <ChatImagePicker label={canStagePhotos?"看图提问":undefined} draft={composeImages} disabled={hasProductPhotos||creating||!!createIntent||composeImages.busy||scopeContext!=="general"}/>}
          {!planningProject && <div className={styles.voiceControl}><ChatVoiceInput identity={JSON.stringify([scope.userId,scope.organizationId,scopeContext])} disabled={creating || !!createIntent || draftReady !== draftKey || invalidContext} onText={insertVoiceText} onActiveChange={setVoiceActive} /></div>}
          {hasProductPhotos&&!createIntent&&<Button type="button" disabled={cannotOrganizeNew} aria-label="发送并整理商品" title="发送并整理商品" className={styles.send} onClick={()=>void create(undefined,true,true)}><ArrowUp aria-hidden/></Button>}
          {hasProductPhotos&&creating&&<p role="status">正在接收图片和资料，请稍候…</p>}
          {canUse && (!hasProductPhotos||createIntent) && (visibleSkill === "" || projectEntry && visibleSkill === "project-task" || createIntent) ? <Button ref={ordinaryStart} onClick={()=>void create(undefined,false,false,resumeCreate)}
            className={!creating&&!createIntent&&!planningProject&&!projectLaunch&&!storeDraft?styles.send:undefined}
            title={!creating&&!createIntent&&!planningProject&&!projectLaunch?startLabel:undefined}
            aria-label={creating ? checkingCreate?"正在核对":createIntent?.firstPlain?"正在发送首条消息":"正在创建" : createIntent ? recoveryLabel : planningProject ? "生成项目计划" : projectLaunch ? "开启项目会话" : startLabel}
            disabled={incompatibleGeneralPending||creatorSelected&&!createIntent&&(context.aiWorkbenchChatIntentReadiness!=="AVAILABLE"||projectLaunch) || Boolean(library.launch||library.error)&&!createIntent || voiceActive || creating || composeImages.recoveryBlocked || composeImages.busy || composeImages.unsaved || projectSaveLocked || projectLaunch&&!createIntent&&!canExecuteProject || !createIntent && !recheckStore && !planningProject && !storeState.ready || planningProject && !createIntent && !planAvailability.data?.available || pendingChecked !== createStorageKey || !!pendingError || (!legacyCreate && (invalidContext || draftReady !== draftKey || !!draftError || !projectLaunch&&!createIntent?.projectTask&&!createIntent?.authoring&&!recoveringEmpty&&!(createIntent?.draft ?? compose).trim() || new TextEncoder().encode(createIntent?.draft ?? compose).length > 8192 || !!createIntent && createIntent.context !== scopeContext || !resolvedScope && !createIntent))}>
            {creating ? checkingCreate?"正在核对…":createIntent?.firstPlain?"正在发送首条消息…":"正在创建…" : createIntent ? recoveryLabel : planningProject ? "生成项目计划" : projectLaunch ? "开启项目会话" : storeDraft ? startLabel : <ArrowUp aria-hidden/>}
          </Button> : null}
        </div>
        {storeDraft && !creating && <p className="text-xs text-muted-foreground">已选店铺。进入对话后，请核对草稿再点发送。</p>}
        {projectLaunch && !createIntent ? <p>{recheckStore?"开启会话后，请重新选择本次任务店铺。":"核对项目和关联店铺后开启会话。进入后再选择商品并生成方案。"}</p> : null}
        {projectCard}
      </> : <>
        {projectAvailable || authoringControls ? <div className={styles.contextControls}>{projectAvailable && <ChatStorePicker scope={scope} authorizationKey={authorizationKey} context={"new:"+scopeContext} disabled={creating||!!createIntent||projectSaveLocked} onChange={setStoreState}/>} {authoringControls}</div> : null}
        {projectCard}
        {canUse && (visibleSkill === "" || createIntent) ? <>{fixedScopeEnabled ? <WorkScopePicker key={scopeGeneration} scope={scope} authorizationKey={authorizationKey} disabled={creating || !!createIntent} selected={selectedScope} onSelect={setSelectedScope} /> : null}<Button onClick={()=>void create(undefined,false,false,resumeCreate)} disabled={creating || fixedScopeEnabled && !selectedScope && !createIntent}>{creating ? "正在创建…" : createIntent ? recoveryLabel : "新建会话"}</Button></> : null}
      </> : <>
        <p>当前企业仅可查看已有会话。</p>
        {canCreateProject && visibleSkill === "create-project" ? projectCard : null}
      </>} /> :
      <ConsoleToolbar><div className={styles.collectionToolbar}><label className={styles.searchField}>筛选已加载的会话标题<Input type="search" value={titleFilter} onChange={event => setTitleFilter(event.target.value)} placeholder="输入会话标题" aria-describedby="chat-filter-scope" /></label>
      {titleFilter ? <Button variant="ghost" onClick={() => setTitleFilter("")}>清空筛选</Button> : null}
      <Button variant="outline" onClick={() => void conversations.refetch()}>刷新</Button></div><p id="chat-filter-scope" className={styles.filterNote}>仅筛选已加载的标题；可加载更早会话继续查找。</p></ConsoleToolbar>}
    {error ? <ConsoleState kind="error" title="操作未完成">{error}</ConsoleState> : null}
    {isCollection ? conversations.isPending ? <ConsoleState kind="loading" title="正在读取会话" /> : conversations.isError && !conversations.data ? <ConsoleState kind="error" title="会话读取失败">{errorText(conversations.error)} <Button variant="outline" onClick={() => void conversations.refetch()}>重试</Button></ConsoleState> :
      <section className={styles.list} aria-label="会话列表">
        {conversations.isError ? <ConsoleState kind="error" title="部分会话读取失败">{errorText(conversations.error)} <Button variant="outline" onClick={() => void (conversations.isFetchNextPageError ? conversations.fetchNextPage() : conversations.refetch())}>重试</Button></ConsoleState> : null}
        {visible.length ? matching.length ? <Card className={styles.conversationRows}>{matching.map(item => <ConversationLink key={item.ID} item={item} />)}</Card> : <ConsoleState kind="empty" title="已加载的会话中没有匹配标题">清空筛选或加载更早会话继续查找。</ConsoleState> : <ConsoleState kind="empty" title={mode === "saved" ? "暂无收藏会话" : mode === "archived" ? "暂无归档会话" : "暂无会话"}>{mode === "archived" ? "已归档会话会出现在这里，可打开详情恢复。" : "新建会话后，会保存到当前账号。"}</ConsoleState>}
        {conversations.hasNextPage ? <Button variant="outline" disabled={conversations.isFetchingNextPage} onClick={() => void conversations.fetchNextPage()}>加载更早会话</Button> : null}
        {mode === "saved" ? <p className={styles.filterNote}>取消收藏仅移出本列表，原始会话仍保留；归档会话可在归档列表查看。</p> : null}</section> : null}
  </>;
}

function ConversationLink({ item }: { item: AIConversation }) {
  return <Link className={styles.conversationLink} href={`/workbench/ai/chat/${item.ID}`} prefetch={false}>
    <span className={styles.conversationText}><strong>{item.Title || "未命名会话"}</strong><small>{item.Archived ? "已归档" : "继续查看会话"}{item.Favorite ? " · 收藏" : ""}</small></span><time dateTime={item.UpdatedAt}>{new Date(item.UpdatedAt).toLocaleString("zh-CN")}</time><span className={styles.openConversation}>打开 →</span>
  </Link>;
}

function combinedCopyCountFields(fields: ContentSelection) {
  return fields.targetLanguage === "en-US" && fields.description && fields.sellingPoints && !fields.title && !fields.seoKeywords;
}

function ConversationDetail({ scope, authorizationKey, canUse, canPlan, planningReadiness, titleReadiness, id, productReviewAvailable, shopifyImagesAvailable }: { scope: AIScope; authorizationKey: string; canUse: boolean; canPlan: boolean; planningReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; titleReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; id: string; productReviewAvailable: boolean; shopifyImagesAvailable:boolean }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const search = useSearchParams();
  const [operationId, setOperationId] = useState(search.get("operationId") ?? "");
  const [checkingProduct,setCheckingProduct]=useState(false);
  const [selectedProductName, setSelectedProductName] = useState("");
  const execution=useWorkbenchContext();
  const [skillOverride,setSkill] = useState<ProjectSkill>();
  const skill = skillOverride ?? (search.get("projectTask")==="1" ? "project-task" : "");
  const [targetProject,setTargetProject] = useState<WorkScopeOption>();
  const [supersededProposal,setSupersededProposal] = useState("");
  const contentTasks=execution.aiWorkbenchExecutionKind==="product.content.localize";
  const generalCompose=execution.aiWorkbenchGeneralComposeAvailable===true && !execution.aiWorkbenchExecutionKind;
  const retainedCommerceMode = execution.aiWorkbenchCommerceRouteState!==undefined;
  const retainedCommercePreferred = execution.aiWorkbenchCommerceRouteState==="SELECTED" || execution.aiWorkbenchCommerceRouteState==="UNAVAILABLE";
  const projectAvailable = execution.projectCenterAvailable;
  const canCreateProject = projectAvailable && execution.permissions.includes("workbench.project.manage");
  const creation = useChatProjectCreation(scope,"conversation:"+id,Boolean(canCreateProject));
  const projectSaveLocked = creation.busy || Boolean(creation.pending);
  const visibleSkill = projectSaveLocked || creation.projectId ? "create-project" : skill;
  const projectTask = visibleSkill === "project-task" && Boolean(projectAvailable);
  const canRoute=canUse && execution.aiWorkbenchStoreRouteReadiness==="AVAILABLE";
  const [subject,setSubject]=useState<AITaskSubject|null>(null);
  const [conversationStore,setConversationStore]=useState<ChatStoreState>({choice:undefined,ready:false});
  const [parameters,setParameters]=useState<ContentSelection>({targetLanguage:"en-US",description:true});
  const [sellingPointsCount, setSellingPointsCount] = useState("");
  const [pointHint, setPointHint] = useState<{
    text: string; count: string; member?: string; subject: AITaskSubject; fields: ContentSelection;
  }>();
  const [combinedCount, setCombinedCount] = useState<{
    count: string; suggestedFor?: string; expired?: boolean; member?: string; subject: AITaskSubject; fields: ContentSelection;
  }>();
  const [platform, setPlatform] = useState<"shein" | "temu" | "amazon">("shein");
  const [content, setContent] = useState("");
  const library=useChatLibrarySkill(scope,libraryReturn("/workbench/ai/chat/"+id,search),authorizationKey);
  const [textSkill, setTextSkill] = useState<SelectedTextSkill>();
  const textSkillInput = useRef<HTMLTextAreaElement>(null);
  const [creatorSelected,setCreatorSelected]=useState(false);
  const [clarifySkillPurpose,setClarifySkillPurpose]=useState(false);
  const [revisionContext,setRevisionContext]=useState<ChatSkillRevision>();
  const [hasRecoveredRevision,setHasRecoveredRevision]=useState(false);
  const composerInput=useRef<HTMLTextAreaElement>(null);
  // Intent is per message, not a preference: scoped details remount on member/conversation changes.
  const [showAuthoring, setShowAuthoring] = useState<boolean | undefined>(() =>
    search.get("skillAuthoring") === "1" && search.get("skillVersion") !== "3" ? true : undefined);
  const [generalAuthoring, setGeneralAuthoring] = useState<{
    open: boolean;
    editorId: number;
    choice?: AISkillAuthoringChoice;
    requirement?: string;
  } | undefined>(() => search.get("skillAuthoring") === "1" && search.get("skillVersion") === "3" ? {open:true,editorId:0} : undefined);
  const showGeneralAuthoring = generalAuthoring?.open === true;
  const [draftSaveError, setDraftSaveError] = useState("");
  const [draftHydrated, setDraftHydrated] = useState(false);
  const [draftRetry, setDraftRetry] = useState(0);
  const [deferredDraft, setDeferredDraft] = useState<LocalDraft | null>(null);
  const activeDraft = useRef<{id:string;slot:"handoff"|"resolved"} | null>(null);
  const [editingTitle, setEditingTitle] = useState(false);
  const [titleDraft, setTitleDraft] = useState("");
  const [knowledgeBaseId, setKnowledgeBaseId] = useState("");
  const [contextExpanded, setContextExpanded] = useState(false);
  const [contextReady, setContextReady] = useState(true);
  const [templateId, setTemplateId] = useState("");
  const [templateRevision, setTemplateRevision] = useState("");
  const [pendingMessage, setPendingMessage] = useState<PendingMessage | null>(null);

  const [planningUsage, setPlanningUsage] = useState<EstimatedUsage>();

  const [recentHistoryAvailable, setRecentHistoryAvailable] = useState(false);
  const [productHistoryPreview, setProductHistoryPreview] = useState<{conversationId:string; range:ProductHistoryRange}>();
  const [messageChecked,setMessageChecked] = useState("");
  const [messageRecoveryError,setMessageRecoveryError] = useState("");
  const [lastConfirmedTask,setLastConfirmedTask] = useState<{proposalId:string;taskId:string}>();
  const revealListing=useRef<RevealChatListing|null>(null);
  const [changedProduct,setChangedProduct]=useState<{itemId:string}>();
  const [gapItem,setGapItem]=useState("");
  const [gapRefresh,setGapRefresh]=useState(0);
  function recheckGapOrigin(goal?:string){
    setGapRefresh(n=>n+1);
    if(goal)void queryClient.invalidateQueries({queryKey:["listing-goal",scope.userId,scope.organizationId,authorizationKey,id,goal]});
  }
  const gapRead=useRef<AbortController|null>(null);
  useLayoutEffect(()=>()=>gapRead.current?.abort(),[authorizationKey,id,scope.userId,scope.organizationId]);
  const [intakeSuggestion,setIntakeSuggestion]=useState<{subject:AITaskSubject;prompt:string;gapField?:GapField;listingGoalMessageId?:string;revision?:ContentRevision;recoveredScope?:string}>();
  const selectionSequence=useRef(0);
  const sentProduct=useRef<{proposalId:string;subject:AITaskSubject;sequence:number} | null>(null);
  const checkProduct=useCallback((checking:boolean)=>{
    if(checking)selectionSequence.current++;
    setCheckingProduct(checking);
  },[]);
  const [listing,setListing] = useState<{title:string;publishedItemId?:string}>();
  const listingHeading=listing?.title;
  // ScopedChat and ConversationDetail already key this state by identity and conversation.
  // Opening another message must not unmount an editor or interrupt a pending submission.
  type ListingOrigin={draftOnlyGoal?:true;intakeProduct?:IntakeProduct;appliedCopy?:AppliedListingCopy;pickedProduct?:{id:string;title:string}};
  const [openedListings,setOpenedListings]=useState(()=>new Map<string,ListingOrigin>());
  function openMessageListing(message:string,intakeProduct?:ListingOrigin["intakeProduct"],appliedCopy?:AppliedListingCopy,pickedProduct?:ListingOrigin["pickedProduct"]){
    setOpenedListings(current=>current.has(message)?current:new Map(current).set(message,{intakeProduct,appliedCopy,pickedProduct}));
  }
  function closeMessageListing(message:string){
    setOpenedListings(current=>{const next=new Map(current);next.delete(message);return next;});
  }
  const [confirmReceipts, setConfirmReceipts] = useState<Record<string, ConfirmationReceipt>>({});
  const [missingConfirmation,setMissingConfirmation]=useState<ConfirmationReceipt>();
  const retainedConfirmations=useRef<string|null>(null);
  const [pending, setPending] = useState(false);
  const [confirmingContent, setConfirmingContent] = useState<string>();
  const [lockedReview, setLockedReview] = useState<ChatReviewAnchor>();
  const [lockedRestore,setLockedRestore]=useState<{id:string;hint:string}>();
  const reviewLocked = Boolean(lockedReview||lockedRestore);
  const setReviewLocked = useCallback((anchor: ChatReviewAnchor, locked: boolean) => {
    setLockedReview(current => locked ? anchor : current?.taskId === anchor.taskId ? undefined : current);
  }, []);
  const [error, setError] = useState("");
  const overviewKey = `ai-workbench:store-overview:${JSON.stringify([scope.userId,scope.organizationId,id])}`;
  const [pendingOverview,setPendingOverview]=useState<string|null>(null);
  const [overviewReady,setOverviewReady]=useState(false);
  const [overviewBusy,setOverviewBusy]=useState(false);
  useEffect(()=>{let active=true;queueMicrotask(()=>{if(!active)return;try{const key=sessionStorage.getItem(overviewKey);if(key!==null&&!isAcquisitionUUID(key))throw new Error("invalid original key");setPendingOverview(key);setOverviewReady(true)}catch{setError("原店铺查询记录不可读取，请检查浏览器存储。");setOverviewReady(false)}});return()=>{active=false}},[overviewKey]);
  const messageStorageKey = pendingMessageStorageKey(scope, id);
  const [activeMessageKey,setActiveMessageKey] = useState(messageStorageKey);
  const retainedReceipt = useRef<string | null>(null);
  const confirmationStorageKey = confirmStorageKey(scope, id);
  const [historyProjectionFresh,setHistoryProjectionFresh]=useState(false);
  const focusGeneration=useRef(0);
  const verifiedGeneration=useRef(-1);
  const pageRevalidation=useRef(false);
  const detail = useInfiniteQuery({ queryKey: ["ai-chat", scope.userId, scope.organizationId, authorizationKey, id], initialPageParam: "",
    queryFn: async ({ signal, pageParam }) => {const generation=focusGeneration.current;const result=await requestAIWorkbench({ route: "conversation-read", method: "GET", path: `chat/conversations/${id}?limit=50${pageParam ? `&before=${pageParam}` : ""}`, scope, signal });
      const returned=result.conversation;
      if(returned.ID!==id||returned.Scope.OrganizationID!==scope.organizationId||returned.Scope.ActorID!==scope.userId)throw new AIWorkbenchError("NOT_FOUND");
      if(!signal.aborted)verifiedGeneration.current=generation;
      return result;
    },
    getNextPageParam: page => page.before || undefined,
    retry: false, staleTime: 0, refetchOnWindowFocus: false });
  const reviewDrafts = useReviewDrafts(detail.error instanceof AIWorkbenchError &&
    ["FORBIDDEN","PERMISSION_DENIED","AUTHENTICATION_REQUIRED","UNAUTHORIZED","NOT_FOUND","IDENTITY_CONTEXT_CHANGED",
      "ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_SUSPENDED",
      "ORGANIZATION_SELECTION_REQUIRED"].includes(detail.error.code));
  const refetchDetail=detail.refetch;
  useEffect(()=>{if(detail.isSuccess&&!detail.isFetching&&!detail.isError&&!pageRevalidation.current&&verifiedGeneration.current===focusGeneration.current)setHistoryProjectionFresh(true)},[detail.isSuccess,detail.isFetching,detail.isError,detail.dataUpdatedAt]);
  useEffect(()=>{
    const hide=()=>{focusGeneration.current++;setHistoryProjectionFresh(false)};
    const restore=()=>{const generation=++focusGeneration.current;setHistoryProjectionFresh(false);void (async()=>{await queryClient.cancelQueries({queryKey:["ai-chat",scope.userId,scope.organizationId,authorizationKey,id],exact:true});if(generation!==focusGeneration.current)return;const result=await refetchDetail();if(generation===focusGeneration.current && verifiedGeneration.current===generation && result.isSuccess)setHistoryProjectionFresh(true)})();};
    window.addEventListener("blur",hide);window.addEventListener("focus",restore);
    return()=>{focusGeneration.current++;window.removeEventListener("blur",hide);window.removeEventListener("focus",restore)};
  },[refetchDetail,queryClient,scope.userId,scope.organizationId,authorizationKey,id]);
  const newest = detail.data?.pages[0];
  const latestFailure = historyProjectionFresh && !detail.isFetching && !detail.isError ? newest?.latestFailure : undefined;
  const verificationQuote = historyProjectionFresh && !detail.isFetching && !detail.isError ? newest?.contentVerificationQuote : undefined;
  const pilotOffer = contentTasks && !projectTask ? newest?.shortDescriptionPilot : undefined;
  const pilotSelection = aiTaskSelection.safeParse({subject, capability: "product.content.localize", parameters});
  const canSendPilot = Boolean(pilotOffer && pilotSelection.success && subject?.kind === "own_product" &&
    parameters.description && !parameters.title && !parameters.sellingPoints && !parameters.seoKeywords &&
    !templateId && !knowledgeBaseId && conversationStore.choice?.kind !== "store" &&
    !textSkill && !creatorSelected && !revisionContext && !library.launch && !library.error);
  const current = newest?.conversation;
  const conversationProblem = detail.isPending ? <ConsoleState kind="loading" title="正在读取会话" /> :
    detail.isError || !current ? <ConsoleState kind="error" title="会话不可用">{errorText(detail.error)} <Button variant="outline" onClick={() => void detail.refetch()}>重试</Button></ConsoleState> :
    newest?.scopeUnavailable ? <ConsoleState kind="unavailable" title="工作范围暂不可读"><Button variant="outline" onClick={() => void detail.refetch()}>重新读取</Button></ConsoleState> :
    messageRecoveryError ? <ConsoleState kind="error" title="消息恢复不可用">{messageRecoveryError}</ConsoleState> : null;
  const canDisplayConversation = !conversationProblem;
  const directPurposes = newest?.directProductContentPurposes ?? [];
  const directContentAvailable = canUse && contentTasks && directPurposes.length > 0;
  function directAvailableFor(fields: Partial<ContentSelection>) {
    const count = [fields.title, fields.description, fields.sellingPoints, fields.seoKeywords].filter(Boolean).length;
    if (!directContentAvailable || !count) return false;
    return directPurposes.includes(count > 1 ? "product.content.combined" :
      fields.title ? "product.content.title" : fields.description ? "product.content.description" :
      fields.sellingPoints ? "product.content.selling_points" : "product.content.seo_keywords");
  }
  const canExecuteProject = projectAvailable && contentTasks && execution.permissions.includes("workbench.project.read") &&
    (directContentAvailable || canPlan && execution.aiWorkbenchExecutionReadiness === "AVAILABLE");
  const explicitOwnContent = directAvailableFor(parameters) && subject?.kind === "own_product" &&
    (current?.businessScope?.kind === "general" || projectTask) &&
    !templateId && !knowledgeBaseId;
  const explicitContentWithoutSellingPoints = explicitOwnContent && !parameters.sellingPoints &&
    (parameters.title || parameters.description || parameters.seoKeywords);
  const titleOnly = parameters.title && !parameters.description && !parameters.seoKeywords && !parameters.sellingPoints;
  const nativeSellingPointsAvailable = canUse && contentTasks && newest?.nativeSellingPointsAvailable === true &&
    current?.businessScope?.kind === "general" && conversationStore.choice?.kind !== "store";
  const nativeSellingPoints = nativeSellingPointsAvailable && subject?.kind === "own_product" &&
    !templateId && !knowledgeBaseId && !parameters.title && !parameters.description && !parameters.seoKeywords;
  const nativeDescriptionAvailable = canUse && contentTasks && newest?.nativeDescriptionAvailable === true &&
    current?.businessScope?.kind === "general" && conversationStore.choice?.kind !== "store";
  const nativeDescription = nativeDescriptionAvailable && subject?.kind === "own_product" && parameters.description &&
    !parameters.title && !parameters.sellingPoints && !parameters.seoKeywords && !templateId && !knowledgeBaseId;
  const nativeAcquisitionTitleAvailable = canUse && contentTasks && newest?.nativeAcquisitionTitleAvailable === true &&
    current?.businessScope?.kind === "general" && conversationStore.choice?.kind !== "store";
  const nativeAcquisitionTitle = nativeAcquisitionTitleAvailable && subject?.kind === "acquisition" && titleOnly &&
    parameters.targetLanguage === "en-US" && !templateId && !knowledgeBaseId;
  const skillAuthoringSelected = creatorSelected || Boolean(revisionContext);
  const canSpecifySellingPoints = !skillAuthoringSelected && !textSkill &&
    (explicitOwnContent || nativeSellingPoints) && parameters.sellingPoints;
  const gapField=gapItem&&subject?.id===gapItem&&intakeSuggestion?.subject===subject?intakeSuggestion.gapField:undefined;
  const requiresSellingPointsCount = (nativeSellingPoints || gapField==="sellingPoints") && canSpecifySellingPoints;
  const conversationImages=useChatImageDraft(scope,execution.effectiveMemberId??"","conversation:"+id,
    canUse&&current?.businessScope?.kind==="general"&&!current.Archived&&!projectTask,authorizationKey);
  const canChatTurn=canUse&&Boolean(current?.businessScope)&&execution.aiWorkbenchChatTurnsReady&&(execution.aiWorkbenchChatIntentReadiness==="AVAILABLE"||!!revisionContext);
  const [plainDraftNotSent,setPlainDraftNotSent]=useState(false);
  const [detailVoiceActive,setDetailVoiceActive]=useState(false);
  const draftHandoff = useRef(false);
  const userEdited = useRef(false);
  useEffect(()=>{let active=true;queueMicrotask(()=>{if(!active || !newest || newest.scopeUnavailable || draftHandoff.current || messageChecked!==messageStorageKey || messageRecoveryError)return;try{const local=readLocalDraft(sessionStorage.getItem(conversationDraftKey(scope,id)));const saved=local?.goalReviewMember&&local.goalReviewMember!==execution.effectiveMemberId?null:local;const storedResolved=readLocalDraft(sessionStorage.getItem(resolvedDraftKey(scope,id)));const resolved=storedResolved?.goalReviewMember&&storedResolved.goalReviewMember!==execution.effectiveMemberId?null:storedResolved;const pendingRaw=sessionStorage.getItem(pendingComposeStorageKey(scope));if(saved && pendingRaw){const pending=JSON.parse(pendingRaw) as PendingCreate;if(pending.owner?.userId===scope.userId && pending.owner?.organizationId===scope.organizationId && pending.conversationId===id && pending.key===saved.id){sessionStorage.removeItem(pendingComposeStorageKey(scope));clearPendingComposeDraft(scope,pending);}}const messageRaw=sessionStorage.getItem(activeMessageKey);if(messageRaw){const message=JSON.parse(messageRaw) as PendingMessage;if(saved && message.draftId!==saved.id)setDeferredDraft(saved);if(message.draftId && message.draftSlot)activeDraft.current={id:message.draftId,slot:message.draftSlot};}else if(resolved){activeDraft.current={id:resolved.id,slot:"resolved"};if(saved)setDeferredDraft(saved);if(!userEdited.current){setContent(resolved.text);setClarifySkillPurpose(!!resolved.clarifySkillPurpose);setCreatorSelected(!!resolved.clarifySkillPurpose);setRevisionContext(resolved.skillRevision);setHasRecoveredRevision(Boolean(resolved.skillRevision));}}else if(saved){activeDraft.current={id:saved.id,slot:"handoff"};setPlainDraftNotSent(saved.plainNotSent===true);if(saved.plainNotSent&&saved.goalReviewMember)setError("首条消息未被受理，原需求已保留。请核对模型及可用额度后再发送。");if(!userEdited.current){setContent(saved.text);setClarifySkillPurpose(!!saved.clarifySkillPurpose);setCreatorSelected(!!saved.clarifySkillPurpose);setRevisionContext(saved.skillRevision);setHasRecoveredRevision(Boolean(saved.skillRevision));}}draftHandoff.current=true;setDraftHydrated(true);setDraftSaveError("");}catch{setDraftSaveError("本地草稿不可读取，请保留记录并检查浏览器存储。");}});return()=>{active=false};},[newest,messageStorageKey,messageChecked,messageRecoveryError,activeMessageKey,scope,id,draftRetry,execution.effectiveMemberId]);
  const messages = detail.data?.pages.slice().reverse().flatMap(page => page.messages) ?? [];
  const messageListingAvailable = Boolean(newest?.messageListingAvailable && execution.effectiveMemberId &&
    !execution.error && !execution.isSwitching && execution.permissions.includes("workbench.supply.read"));
  const intakeAvailable = Boolean(newest?.ownProductIntakeAvailable && execution.effectiveMemberId &&
    !execution.error && !execution.isSwitching && execution.permissions.includes("workbench.collection.read"));
  const canSaveIntake = intakeAvailable && canUse && !current?.Archived && execution.permissions.includes("workbench.collection.manage");
  const photos=useProductPhotos();
  const photosBusy=canSaveIntake&&(photos.files.length>0||photos.opening);
  const photoLocked=!!pendingMessage||!!conversationImages.pending||!!conversationImages.pictures.length||conversationImages.busy||conversationImages.recoveryBlocked;
  const photoHandoff=useChatPhotoHandoff();
  const [photoNotice,setPhotoNotice]=useState("");
  const [processingCard,setProcessingCard]=useState("");
  const [productReply,setProductReply]=useState<ReplyTarget>();
  const [replySlot,setReplySlot]=useState<HTMLDivElement|null>(null);
  const restorePhotos=photos.restore,setPhotoTarget=photos.setTarget;
  useEffect(()=>{
    if(!photoHandoff||!canDisplayConversation||!historyProjectionFresh||detail.isFetching||!draftHydrated||
      conversationImages.recoveryBlocked||conversationImages.busy)return;
    let active=true;
    queueMicrotask(()=>{
      if(!active)return;
      const draft=activeDraft.current;
      const batch=photoHandoff.take(id,JSON.stringify([scope.userId,scope.organizationId,authorizationKey]),draft?.slot==="handoff"?draft.id:undefined);
      if(batch===undefined)return;
      if(batch?.reply){
        if(canSaveIntake&&!photoLocked&&!photosBusy&&!projectTask)setProductReply(batch.reply);
        return;
      }
      if(!canSaveIntake||current?.businessScope?.kind!=="general"||current.businessScope.trialQuoteOnly||projectTask){
        setPhotoNotice("当前会话未开放商品录入，所选图片没有上传。");
      }else if(!batch||photoLocked||photosBusy){
        setPhotoNotice("未能将图片与当前草稿匹配，图片没有上传。请核对草稿后重新选择。");
      }else{
        restorePhotos(batch.files);
        if(batch.manualMessage)setPhotoTarget(batch.manualMessage);
        if(batch.notice)setPhotoNotice(batch.notice);
      }
    });
    return ()=>{active=false};
  },[photoHandoff,canDisplayConversation,historyProjectionFresh,detail.isFetching,draftHydrated,conversationImages.recoveryBlocked,
    conversationImages.busy,id,scope.userId,scope.organizationId,authorizationKey,canSaveIntake,current,projectTask,photoLocked,photosBusy,restorePhotos,setPhotoTarget]);
  const productInput=canSaveIntake&&!projectTask&&(photosBusy||conversationImages.unavailable);
  const canAddPhotos=productInput&&!photoLocked&&!photos.opening&&!photos.target;
  const privateInput=conversationImages.available&&!pendingMessage&&!conversationImages.pending&&!photosBusy;
  const listingVisible = newest?.listingAvailable && current?.businessScope?.kind==="general" &&
    execution.effectiveMemberId && !execution.error && !execution.isSwitching && execution.permissions.includes("workbench.supply.read");
  const inListing = listingVisible && !!listingHeading;
  const listingManage = canUse && !current?.Archived && execution.permissions.includes("workbench.supply.manage");
  const canWorkOnProducts = canSaveIntake || (messageListingAvailable || listingVisible) && listingManage;
  const listingSubmit = canUse && !current?.Archived && execution.permissions.includes("workbench.listing.submit");
  function matchesAdoptedDescription(message: (typeof messages)[number], adopted: AppliedListingCopy) {
    if (!("description" in adopted)) return false;
    const choice=message.listingAdopted;
    return choice?.itemId===adopted.itemId && choice.taskId===adopted.taskId && choice.proposalId===adopted.proposalId &&
      choice.reviewId===adopted.reviewId && choice.publicationId===adopted.publicationId && choice.productVersion===adopted.version;
  }
  function renderListingAction(anchor: ChatReviewAnchor, sourceMessageId: string, adopted: AppliedOwnCopy) {
    if (!messageListingAvailable || reviewLocked || detail.isError) return null;
    const description = "description" in adopted;
    if (description && (!historyProjectionFresh || detail.isFetching)) return null;
    const sources = messages.filter(message => {
      if (message.Author !== "USER" || message.ConversationID !== id) return false;
      const choice = description ? message.listingAdopted : message.listingTitle;
      return choice?.taskId === anchor.taskId && choice.proposalId === anchor.proposalId;
    });
    const source = sources[0];
    const choice = description ? source?.listingAdopted : source?.listingTitle;
    if (sources.length !== 1 || source.ID !== sourceMessageId || openedListings.has(source.ID) || choice?.itemId !== adopted.itemId ||
      (!source.listingBound && (!listingManage || source.kind === "OWN_PRODUCT_INTAKE"))) return null;
    if (description && !matchesAdoptedDescription(source, {...choice,...adopted})) return null;
    const appliedCopy = {...choice, ...adopted};
    return <Button type="button" onClick={() => openMessageListing(source.ID,undefined,description && source.listingBound ? undefined : appliedCopy)}>
      {source.listingBound ? "查看原消息的刊登" : "继续核对刊登"}
    </Button>;
  }
  const latestUser = newest?.messages.filter(m => m.Author === "USER" && m.kind!=="OWN_PRODUCT_INTAKE").at(-1)?.Sequence ?? 0;
  const activeProposal = newest?.proposals.find(p => p.sourceSequence === latestUser);
  const verificationConfirmationOnly = newest?.contentVerificationConfirmationOnly === true;
  const isPrivateConfirmation = (proposalId: string) => verificationConfirmationOnly || detail.data?.pages.some(page =>
    page.proposals.some(p => p.id === proposalId && Boolean(p.contentVerificationState)));
  const canOpenProductReview = canDisplayConversation && productReviewAvailable && current?.businessScope?.kind === "general" &&
    Boolean(execution.effectiveMemberId) && execution.permissions.includes("workbench.task.read");
  // The conversation read owns this join. Never infer a message from title text or recency.
  const proposalSource = activeProposal && (activeProposal.detailsAvailable || (canOpenProductReview && activeProposal.confirmedTaskId)) &&
    !isPrivateConfirmation(activeProposal.id) &&
    newest?.proposals.filter(proposal=>proposal.sourceSequence===activeProposal.sourceSequence).length===1
    ? messages.filter(message=>message.Sequence===activeProposal.sourceSequence)
    : [];
  const proposalSourceMessageId = proposalSource.length===1 && proposalSource[0].Author==="USER" &&
    proposalSource[0].ConversationID===id ? proposalSource[0].ID : undefined;
  const reviewAnchors = new Map<string, ChatReviewAnchor[]>();
  if (canOpenProductReview && !verificationConfirmationOnly) {
    const byProposal = new Map<string, string>();
    const byTask = new Map<string, string>();
    const byReview = new Map<string, string>();
    const ambiguous = new Set<string>();
    function claim(owners: Map<string, string>, key: string, message: string) {
      const previous = owners.get(key);
      if (previous) {
        ambiguous.add(previous);
        ambiguous.add(message);
      }
      owners.set(key, message);
    }
    const submitAllowed = canUse && execution.permissions.includes("workbench.agent.use") && execution.permissions.includes("local_agent.write");
    for (const page of detail.data?.pages ?? []) {
      if (page.scopeUnavailable || page.conversation.ID !== id) continue;
      const assistantIds = new Set(page.messages.filter(message => message.Author==="ASSISTANT" && message.ConversationID===id).map(message=>message.ID));
      const links = [
        ...(page.contentReviewLinks??[]).map(link=>({...link,submission:false,progress:false})),
        ...(page.contentSubmissionLinks??[]).map(link=>({...link,reviewId:undefined,submission:true,progress:false})),
        ...(page.contentProgressLinks??[]).map(link=>({...link,reviewId:undefined,submission:false,progress:true})),
      ];
      for (const {assistantMessageId:messageId, proposalId, taskId, reviewId, submission, progress, summary} of links) {
        if (!assistantIds.has(messageId)) continue;
        claim(byProposal, proposalId, messageId);
        claim(byTask, taskId, messageId);
        if (reviewId) claim(byReview, reviewId, messageId);
        const group = reviewAnchors.get(messageId) ?? [];
        group.push({messageId, proposalId, taskId, reviewId, submission, progress, summary});
        reviewAnchors.set(messageId, group);
        if (group.length > 2 || group.length>1 && group.some(entry=>!entry.reviewId) || submission&&!submitAllowed) ambiguous.add(messageId);
      }
    }
    for (const message of ambiguous) reviewAnchors.delete(message);
    // The current confirmation is not proof of a content review. Preserve the
    // separate title task entry only when no assistant link claims its identity.
    if (activeProposal?.kind === "product.title.optimize" && activeProposal.confirmedTaskId && proposalSourceMessageId &&
      !byProposal.has(activeProposal.id) && !byTask.has(activeProposal.confirmedTaskId)) {
      reviewAnchors.set(proposalSourceMessageId, [{messageId:proposalSourceMessageId, proposalId:activeProposal.id, taskId:activeProposal.confirmedTaskId}]);
    }
  }
  const latestRunning = newest?.contentProgressLinks?.filter(link=>link.summary.state==="RUNNING" &&
    reviewAnchors.get(link.assistantMessageId)?.some(item=>item.progress && item.taskId===link.taskId)).at(-1)?.taskId;
  const lockedReviewProjected = lockedReview && reviewAnchors.get(lockedReview.messageId)?.some(anchor =>
    anchor.taskId === lockedReview.taskId && anchor.proposalId === lockedReview.proposalId && anchor.reviewId === lockedReview.reviewId);
  if (lockedReview && !lockedReviewProjected) {
    for (const [messageId, anchors] of reviewAnchors) {
      reviewAnchors.set(messageId, anchors.filter(anchor => anchor.taskId !== lockedReview.taskId));
    }
    reviewAnchors.set(lockedReview.messageId, [lockedReview]);
  }
  function renderRevision(rowId:string,item?:(typeof messages)[number]){
    const held=lockedRestore?.id===rowId;
    const hint=item?.Author==="USER"&&canOpenProductReview&&canReadProducts?item.revisionHint:undefined;
    if(!hint&&!held)return null;
    const offer=item&&item===revisionMessage&&hint?<NaturalRevision
      key={JSON.stringify([item.ID,authorizationKey,revisionSources.map(s=>s.anchor.taskId),historyComplete])}
      scope={scope} access={authorizationKey} conversation={id} hint={hint}
      sources={revisionSources} pending={pendingSources} unread={!!detail.hasNextPage} complete={!!historyComplete} beginSelection={beginSelection}
      onSelect={choice=>selectRevision(choice) && updateConversationDraft(item.Content)}/>:null;
    const restoreHint=held?lockedRestore.hint:hint;
    if(!restoreHint||(!restoreHint.startsWith("previous")&&restoreHint!=="clarify"))return offer;
    return <CopyRestoreSlot key={JSON.stringify([id,authorizationKey,rowId,restoreHint])}
      scope={scope} conversation={id} messageId={rowId} hint={restoreHint}
      anchors={reviewAnchors} locked={!!lockedReview||!!lockedRestore&&!held}
      fresh={historyProjectionFresh&&!detail.isFetching&&!detail.isError&&hint===restoreHint}
      historyReadAt={detail.dataUpdatedAt} archived={!!current?.Archived}
      onLocked={locked=>setLockedRestore(current=>locked?{id:rowId,hint:restoreHint}:current?.id===rowId?undefined:current)}
      refresh={refetchDetail}>{offer}</CopyRestoreSlot>;
  }
  const messageRows: { id: string; item?: (typeof messages)[number]; reviews?: ChatReviewAnchor[]; listingOrigin?:ListingOrigin }[] =
    canDisplayConversation ? messages.map(item => ({id:item.ID,item,reviews:reviewAnchors.get(item.ID),listingOrigin:messageListingAvailable?openedListings.get(item.ID):undefined})) : [];
  if(lockedRestore&&!messageRows.some(row=>row.id===lockedRestore.id))messageRows.unshift({id:lockedRestore.id});
  if (lockedReview && !messageRows.some(row=>row.id===lockedReview.messageId)) {
    messageRows.unshift({id:lockedReview.messageId,reviews:[lockedReview]});
  }
  const pendingConfirmationId = projectAvailable ? Object.keys(confirmReceipts).find(proposalId =>
    confirmReceipts[proposalId]?.pending && !isPrivateConfirmation(proposalId) &&
    (proposalId !== activeProposal?.id || !activeProposal.confirmedTaskId)) : undefined;
  const activeReceipt = activeProposal ? confirmReceipts[activeProposal.id] : undefined;
  const activeConfirmationPending = Boolean(activeProposal && !isPrivateConfirmation(activeProposal.id) &&
    !activeProposal.confirmedTaskId && activeReceipt && !activeReceipt.taskId && !activeReceipt.pointsRejected);
  const awaitingConfirm = Boolean(pendingConfirmationId || activeConfirmationPending);
  const checkingConfirmation=activeConfirmationPending && (projectAvailable || activeReceipt?.pending===true);
  const memberMatches=(receipt?:ConfirmationReceipt)=>!receipt?.member||receipt.member===execution.effectiveMemberId;
  const taskProjectId = targetProject?.scope.projectId ?? current?.businessScope?.projectId;
  const projectPreview = useQuery({
    queryKey:["chat-project-check",scope.userId,scope.organizationId,authorizationKey,taskProjectId],
    enabled:projectTask && Boolean(taskProjectId) && Boolean(canExecuteProject),
    queryFn:({signal})=>readProjectWorkScope(scope,taskProjectId!,signal),
    retry:false,staleTime:0,refetchOnWindowFocus:true,
  });
  const preview = projectPreview.data;
  const currentScope = current?.businessScope;
  const matchesProject = Boolean(preview && currentScope?.kind==="project" && !current?.Archived
    && currentScope.projectId === preview.scope.projectId && currentScope.storeId === preview.scope.storeId);
  const reboundProject = Boolean(preview && currentScope?.projectId === preview.scope.projectId && currentScope?.storeId !== preview.scope.storeId);
  const selectedTaskStore = conversationStore.choice?.kind === "store" ? conversationStore.choice.storeId : undefined;
  const pendingTextSkill = pendingMessage && "textSkill" in pendingMessage.body ? pendingMessage.body.textSkill : undefined;
  const usingTextSkill = Boolean(pendingTextSkill || textSkill);
  const canChooseTextSkill = canUse && currentScope?.kind === "general" && !current?.Archived && !projectTask &&
    !selectedTaskStore && !subject && !operationId && !awaitingConfirm && !pendingMessage && !projectSaveLocked && draftHydrated;
  const canStartSkillAuthoring = Boolean(currentScope) && !projectTask;
  function closeTitleAuthoring() {
    setShowAuthoring(shown => shown === undefined ? undefined : false);
  }
  function openTextAuthoring(choice?:AISkillAuthoringChoice, requirement?:string) {
    if (pending || pendingMessage || current?.Archived || !canUse || !canStartSkillAuthoring) return;
    if (!selectSkillRevision(undefined)) return;
    library.choose();
    clearSkillPurposeHint();
    setTextSkill(undefined);
    setCreatorSelected(false);
    closeTitleAuthoring();
    setGeneralAuthoring(editor => requirement === undefined && editor ? {...editor,open:true} : {
      open:true, editorId:(editor?.editorId ?? 0) + 1, choice, requirement:requirement ?? "",
    });
  }
  function chooseTextSkill(selection: SelectedTextSkill, fromSave = false) {
    if (!canChooseTextSkill || pending) return;
    if (!selectSkillRevision(undefined)) return;
    library.choose();
    clearSkillPurposeHint();
    setTextSkill(selection);
    setCreatorSelected(false);
    setGeneralAuthoring(undefined);
    closeTitleAuthoring();
    setError("");
    if (fromSave && !userEdited.current && search.get("skillAuthoring") === "1") updateConversationDraft("");
    requestAnimationFrame(() => textSkillInput.current?.focus());
  }
  const projectStoreReady = conversationStore.ready && selectedTaskStore === preview?.scope.storeId;
  const canGenerateProject = canExecuteProject && matchesProject && !projectPreview.isFetching && !projectPreview.isError && projectStoreReady;
  const proposalMatchesProject = activeProposal?.businessScope?.scope.kind === "project"
    && activeProposal.businessScope.scope.projectId === preview?.scope.projectId
    && activeProposal.businessScope.scope.storeId === preview?.scope.storeId
    && activeProposal.selectedStoreId === selectedTaskStore;
  const hasUnsentDraft = Boolean(content.trim());
  const canConfirmProject = canGenerateProject && proposalMatchesProject && draftHydrated && !hasUnsentDraft;
  function invalidateProposal(keepProductHistoryPreview = false) {
    setPointHint(undefined);
    setRecentHistoryAvailable(false);
    if (!keepProductHistoryPreview) setProductHistoryPreview(undefined);
    if (projectTask && activeProposal && !awaitingConfirm && !activeProposal.confirmedTaskId) setSupersededProposal(activeProposal.id);
  }
  function clearSkillPurposeHint() {
    if (!clarifySkillPurpose) return;
    setClarifySkillPurpose(false);
    const draft = activeDraft.current;
    if (!draft) return;
    try {
      const key = draft.slot === "handoff" ? conversationDraftKey(scope,id) : resolvedDraftKey(scope,id);
      const stored = readLocalDraft(sessionStorage.getItem(key));
      if (stored?.id === draft.id && stored.clarifySkillPurpose) {
        sessionStorage.setItem(key, JSON.stringify({...stored,clarifySkillPurpose:undefined}));
      }
    } catch {
      setDraftSaveError("无法更新保留的需求，请检查浏览器存储。");
    }
  }
  function selectSkillRevision(revision:ChatSkillRevision|undefined) {
    if (hasRecoveredRevision) {
      if(revision && !aiChatSkillRevision.safeParse(revision).success) {
        setDraftSaveError("请缩短过长的技能字段，再继续编辑。");
        return false;
      }
      try {
        const active=activeDraft.current;
        if(!active)throw new Error("draft missing");
        const key=active.slot==="handoff"?conversationDraftKey(scope,id):resolvedDraftKey(scope,id);
        const stored=readLocalDraft(sessionStorage.getItem(key));
        if(stored?.id!==active.id)throw new Error("draft changed");
        sessionStorage.setItem(key,JSON.stringify({...stored,skillRevision:revision}));
        setDraftSaveError("");
      } catch {
        setDraftSaveError("无法更新保留的技能草稿，请检查浏览器存储。");
        return false;
      }
      if (!revision) setHasRecoveredRevision(false);
    }
    setRecentHistoryAvailable(false);
    setRevisionContext(revision);
    return true;
  }
  function updateConversationDraft(text:string,persist=false) {
    // A text-only native conversation can retain a draft even before any
    // model is ready. Keep it in the original resolved slot and pin the
    // current member (the historical goalReviewMember field is ownership,
    // never consent). Do not share this permission with pending image input.
    const generalMember=(generalCompose||retainedCommercePreferred)&&plainInput&&!conversationImages.pending&&!conversationImages.pictures.length
      ?execution.effectiveMemberId??undefined:undefined;
    invalidateProposal(true);
    userEdited.current = true;
    setContent(text);
    try {
      if (activeDraft.current) {
        const key = activeDraft.current.slot === "handoff" ? conversationDraftKey(scope,id) : resolvedDraftKey(scope,id);
        const currentDraft = readLocalDraft(sessionStorage.getItem(key));
        if (currentDraft?.id !== activeDraft.current.id || currentDraft.goalReviewMember&&currentDraft.goalReviewMember!==execution.effectiveMemberId) throw new Error("draft changed");
        sessionStorage.setItem(key,JSON.stringify({id:currentDraft.id,text,skillRevision:currentDraft.skillRevision,plainNotSent:currentDraft.plainNotSent,goalReviewMember:currentDraft.goalReviewMember??generalMember}));
      } else if ((projectAvailable||persist||generalMember) && text) {
        const key = resolvedDraftKey(scope,id);
        if (sessionStorage.getItem(key) !== null) throw new Error("draft changed");
        const draft = {id:crypto.randomUUID(),text,...(generalMember&&{goalReviewMember:generalMember})};
        sessionStorage.setItem(key,JSON.stringify(draft));
        activeDraft.current = {id:draft.id,slot:"resolved"};
      }
      setDraftSaveError("");
      return true;
    } catch {
      setDraftSaveError("需求未能保存到本地，刷新会丢失修改；请检查浏览器存储。");
      return false;
    }
  }
  function continueProject() {
    if (!preview || !taskProjectId || !isAcquisitionUUID(taskProjectId) || projectPreview.isFetching || projectPreview.isError
      || !canExecuteProject || pending || pendingMessage || awaitingConfirm || projectSaveLocked || !draftHydrated || draftSaveError) return;
    try {
      if (content.trim() && !activeDraft.current) {
        const key = resolvedDraftKey(scope,id);
        const previous = readLocalDraft(sessionStorage.getItem(key));
        if (previous && previous.text !== content) throw new Error("existing draft");
        const draft = previous ?? {id:crypto.randomUUID(),text:content};
        sessionStorage.setItem(key,JSON.stringify(draft));
        activeDraft.current = {id:draft.id,slot:"resolved"};
      }
      let unsent = content;
      if (activeDraft.current) {
        const key = activeDraft.current.slot === "handoff" ? conversationDraftKey(scope,id) : resolvedDraftKey(scope,id);
        const stored = readLocalDraft(sessionStorage.getItem(key));
        if (stored?.id !== activeDraft.current.id) throw new Error("draft changed");
        if (stored.submitted) unsent = "";
      }
      if (!stageProjectDraft(scope,taskProjectId,unsent)) {
        setError("该项目的新对话已有需求，两份草稿均已保留。");
        return;
      }
      router.push("/workbench/ai/chat/new?projectId="+encodeURIComponent(taskProjectId)+"&projectTask=1"+(reboundProject?"&recheckStore=1":""));
    } catch {
      setError("草稿无法带入，请检查浏览器存储后重试。");
    }
  }
  const abort = useRef<AbortController | null>(null);
  useEffect(() => {
    let active = true;
    queueMicrotask(() => { if (!active) return;
      try {
      const currentSaved = sessionStorage.getItem(messageStorageKey),legacyKey=pendingMessageLegacyKey(scope,id),legacySaved=sessionStorage.getItem(legacyKey);
      if(currentSaved!==null && legacySaved!==null)throw new Error("multiple pending messages");
      if(legacySaved!==null && (scope.userId.includes(":") || scope.organizationId.includes(":")))throw new Error("ambiguous pending identity");
      const saved=legacySaved ?? currentSaved,source=legacySaved!==null?legacyKey:messageStorageKey;
      retainedReceipt.current = saved;
      setActiveMessageKey(source);
      if (saved===null) {setMessageRecoveryError("");setMessageChecked(messageStorageKey);return;}
      const value: unknown = JSON.parse(saved);
      if (!value || typeof value !== "object" || !("key" in value) || typeof value.key !== "string" || !isAcquisitionUUID(value.key) || !("body" in value)) throw new Error("invalid pending message");
      if(source===messageStorageKey && (!("owner" in value) || !value.owner || typeof value.owner!=="object" || !("userId" in value.owner) || value.owner.userId!==scope.userId || !("organizationId" in value.owner) || value.owner.organizationId!==scope.organizationId || !("conversationId" in value) || value.conversationId!==id)) throw new Error("invalid pending owner");
      const route = "route" in value && value.route === "chat-turn" ? "chat-turn" : "route" in value && value.route === "store-route" ? "store-route" : "message";
      if ("route" in value && value.route !== "chat-turn" && value.route !== "store-route" && value.route !== "message") throw new Error("invalid route");
      let body = value.body;
      let retiredFee = false;
      if (route === "message" && body !== null && typeof body === "object" && "estimateConfirmation" in body) {
        retiredFee = true;
        const {estimateConfirmation: _retiredSignature, ...draft} = body;
        body = draft;
      }
      const checked = route === "chat-turn" ? aiChatTurnBody.safeParse(body) : route === "store-route" ? aiStoreRouteBody.safeParse(body) : aiMessageBody.safeParse(body);
      if (!checked.success) throw new Error("invalid pending body");
      if(goalRequest(checked.data)&&(!execution.effectiveMemberId||!("goalMember" in value)||value.goalMember!==execution.effectiveMemberId))throw new Error("different task member");
      const receiptMember = "receiptMember" in value ? value.receiptMember : undefined;
      if (receiptMember !== undefined && (!execution.effectiveMemberId || receiptMember !== execution.effectiveMemberId))
        throw new Error("different message member");
      const draftId="draftId" in value && typeof value.draftId === "string" && isAcquisitionUUID(value.draftId) ? value.draftId : undefined;
      const draftSlot="draftSlot" in value && (value.draftSlot === "handoff" || value.draftSlot === "resolved") ? value.draftSlot : undefined;
      if (("draftId" in value || "draftSlot" in value) && (!draftId || !draftSlot)) throw new Error("invalid draft identity");
      if (retiredFee) {
        if (!preserveMessageInput({key:value.key, body:checked.data, route, draftId, draftSlot})) throw new Error("cannot retain the original draft");
        sessionStorage.removeItem(source);
        setActiveMessageKey(messageStorageKey);
        setPendingMessage(null);
        setError("原费用确认已失效，需求已保留。请先核对会话里的已有结果，再决定是否重新发送。");
      } else {
        setPendingMessage({ key: value.key, body: checked.data, route, draftId, draftSlot, receiptMember: typeof receiptMember === "string" ? receiptMember : undefined });
      }
      setContent(checked.data.content);
      if(route === "message") { const normal=aiMessageBody.parse(body);
        if (!("textSkill" in normal) && !("plainReply" in normal)) {
          if ("taskSelection" in normal) {
            setSubject(normal.taskSelection.subject);
            // A recovered request may only replay the saved key and body.
            // Never reinterpret its count as a new whole-list instruction.
            if("revisionTaskId" in normal&&normal.revisionTaskId){
              const recoveredScope=normal.requestedSellingPointPosition?`第 ${normal.requestedSellingPointPosition} 条卖点`:contentSelectionLabel(normal.taskSelection.parameters);
              setIntakeSuggestion({subject:normal.taskSelection.subject,prompt:"",recoveredScope});
            }
            setSelectedProductName("");
            const {subject: savedSubject, parameters: savedFields} = normal.taskSelection;
            const savedCount = "requestedSellingPointsCount" in normal ? String(normal.requestedSellingPointsCount ?? "") : "";
            setParameters(savedFields);
            const savedCombinedCount = savedCount && savedSubject.kind === "own_product" &&
                combinedCopyCountFields(savedFields) &&
                !("revisionTaskId" in normal && normal.revisionTaskId);
            // Retry the original body and key while pending. Only the
            // original combination may later ask for a new count.
            setCombinedCount(savedCombinedCount ? {count:savedCount,subject:savedSubject,fields:savedFields,expired:true} : undefined);
            setSellingPointsCount(savedCombinedCount ? "" : savedCount);
          } else {
            setOperationId(normal.operationId);
            setSelectedProductName("");
            setPlatform(normal.targetPlatform);
          }
          const context = "shortDescriptionPilot" in normal ? undefined : normal;
          setTemplateId(context?.templateId ?? "");setTemplateRevision(context?.templateRevision ?? "");setKnowledgeBaseId(context?.knowledgeBaseId ?? "");if(context?.templateId || context?.templateRevision || context?.knowledgeBaseId)setContextExpanded(true);
        }
      }
      setMessageRecoveryError("");setMessageChecked(messageStorageKey);
      } catch { setMessageRecoveryError("原消息恢复记录不可读取或身份无法确认，请保留记录并联系管理员。");setMessageChecked(messageStorageKey); }
    });
    return () => { active = false; };
  }, [messageStorageKey,scope.userId,scope.organizationId,execution.effectiveMemberId,id]);
  useEffect(() => {
    let active = true;
    queueMicrotask(() => { if (!active) return;
      try {
      const raw = sessionStorage.getItem(confirmationStorageKey);
      retainedConfirmations.current=raw;
      if (!raw) return;
      const values: unknown = JSON.parse(raw);
      if (!values || typeof values !== "object" || Array.isArray(values)) return;
      const safe: Record<string, ConfirmationReceipt> = {};
      for (const [proposalId, receipt] of Object.entries(values).slice(-50)) {
        if (!isAcquisitionUUID(proposalId) || !receipt || typeof receipt !== "object" || !("key" in receipt) ||
          typeof receipt.key !== "string" || !isAcquisitionUUID(receipt.key)) continue;
        // Browser storage only recovers an unfinished operation key. A saved
        // task ID is not the owner's durable confirmation receipt.
        safe[proposalId] = { key: receipt.key,
          ...("member" in receipt && typeof receipt.member==="string" && {member:receipt.member}),
          ...("digest" in receipt && typeof receipt.digest==="string" && {digest:receipt.digest}),
          ...("pending" in receipt && receipt.pending===true ? {pending:true}
          : "pointsRejected" in receipt && receipt.pointsRejected===true ? {pointsRejected:true} : {}) };
      }
      setConfirmReceipts(safe);
      } catch { /* a missing browser store cannot authorize an operation */ }
    });
    return () => { active = false; };
  }, [confirmationStorageKey]);
  useEffect(() => () => abort.current?.abort(), []);
  async function explicitStoreOverview(){
    if(!overviewReady||overviewBusy||reviewLocked)return;
    const key=pendingOverview ?? crypto.randomUUID();
    try{sessionStorage.setItem(overviewKey,key)}catch{setError("无法保存店铺查询恢复记录，请检查浏览器存储。");return}
    setPendingOverview(key);setOverviewBusy(true);setError("");
    try{await requestAIWorkbench({route:"store-overview",method:"POST",path:`chat/conversations/${id}/store-overview`,scope,key,body:{status:"ALL_NON_DELETED"}});sessionStorage.removeItem(overviewKey);setPendingOverview(null);await detail.refetch()}
    catch(cause){setError(errorText(cause))}finally{setOverviewBusy(false)}
  }
  async function loadEarlierMessages(){
    const generation=++focusGeneration.current;pageRevalidation.current=true;setHistoryProjectionFresh(false);
    const older=await detail.fetchNextPage();
    if(older.isError || generation!==focusGeneration.current){pageRevalidation.current=false;return}
    const checked=await detail.refetch();
    pageRevalidation.current=false;
    if(checked.isSuccess && generation===focusGeneration.current && verifiedGeneration.current===generation)setHistoryProjectionFresh(true);
  }
  function preserveMessageInput(saved:PendingMessage,submitted=false,clarify=false,skillRevision?:ChatSkillRevision): boolean {
    try {
      if(saved.draftId && saved.draftSlot){const key=saved.draftSlot==="handoff"?conversationDraftKey(scope,id):resolvedDraftKey(scope,id),existing=readLocalDraft(sessionStorage.getItem(key));if(existing && existing.id===saved.draftId && existing.text===saved.body.content&&(!existing.goalReviewMember||existing.goalReviewMember===execution.effectiveMemberId)){if(submitted||skillRevision)sessionStorage.setItem(key,JSON.stringify({id:existing.id,text:existing.text,submitted:submitted?true:undefined,clarifySkillPurpose:clarify?true:undefined,skillRevision:skillRevision??existing.skillRevision,goalReviewMember:existing.goalReviewMember}));activeDraft.current={id:existing.id,slot:saved.draftSlot};return true;}}
      const key=resolvedDraftKey(scope,id),existing=readLocalDraft(sessionStorage.getItem(key));
      if(existing && (existing.id!==saved.key || existing.text!==saved.body.content||existing.goalReviewMember&&existing.goalReviewMember!==execution.effectiveMemberId))return false;
      sessionStorage.setItem(key,JSON.stringify({id:saved.key,text:saved.body.content,submitted:submitted?true:undefined,clarifySkillPurpose:clarify?true:undefined,skillRevision,...(goalRequest(saved.body)&&saved.goalMember&&{goalReviewMember:saved.goalMember})}));activeDraft.current={id:saved.key,slot:"resolved"};return true;
    }catch{return false;}
  }
  const imageDraftLocked=conversationImages.recoveryBlocked||conversationImages.busy||conversationImages.unsaved;
  const imageQuestionTooLong=conversationImages.pictures.length>0&&!conversationImages.pending&&Boolean(content.trim())&&!imageQuestionFits(content);
  const imageSendLocked=imageDraftLocked||!draftHydrated||messageChecked!==messageStorageKey||Boolean(messageRecoveryError)||Boolean(draftSaveError)&&!conversationImages.pending||projectSaveLocked||awaitingConfirm;
  const offerRecentHistory = recentHistoryAvailable && !pendingMessage && current?.businessScope?.kind === "project";
  const productHistoryOffer = !pendingMessage && productHistoryPreview?.conversationId === id ? productHistoryPreview.range : undefined;
  const productHistoryFirstMessage = productHistoryOffer && messages.find(item => item.Sequence === productHistoryOffer.startSequence);
  const productHistoryOnlyCurrent = productHistoryOffer && productHistoryOffer.startSequence === productHistoryOffer.sourceSequence;
  const canConfirmProductHistory = productHistoryOnlyCurrent || Boolean(productHistoryFirstMessage);
  const pendingRecentHistory = pendingMessage && ("useRecentProjectHistory" in pendingMessage.body || "recentProductHistory" in pendingMessage.body);
  const pendingPlain = Boolean(pendingMessage && "plainReply" in pendingMessage.body);
  const [plainReceiptMissing, setPlainReceiptMissing] = useState<string>();
  const awaitingReceipt = pendingMessage && requiresMessageReceipt(pendingMessage.body);
  const [checkedMessage, setCheckedMessage] = useState<{request: PendingMessage; action: "retry" | "continue"}>();
  const canCheckMessage = canUse && !!execution.effectiveMemberId && !execution.isSwitching && !execution.error &&
    !newest?.scopeUnavailable && !current?.Archived && !detail.isError && !messageRecoveryError &&
    (!pendingMessage?.receiptMember || pendingMessage.receiptMember === execution.effectiveMemberId);
  const imageActionLocked=imageSendLocked||!canCheckMessage||detail.isFetching;
  const canRetryMessage = awaitingReceipt && canCheckMessage && !detail.isFetching && checkedMessage?.request === pendingMessage;
  const continueMessage = canRetryMessage && checkedMessage?.action === "continue";
  const plainAvailable = canUse && !retainedCommercePreferred && newest?.plainReplyAvailable === true && current?.businessScope?.kind === "general" &&
    !current.Archived && !current.businessScope.trialQuoteOnly && !verificationConfirmationOnly;
  const goalOffer=canUse&&!current?.Archived&&!verificationConfirmationOnly?newest?.commerceGoalOffer:undefined;
  const goalUnavailable=canUse&&newest?.commerceGoalUnavailable===true&&!current?.Archived;
  const goalFresh=historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable&&
    verifiedGeneration.current===focusGeneration.current&&!!execution.effectiveMemberId&&!execution.isSwitching&&!execution.error;
  const previewAvailable = plainAvailable && canDisplayConversation && !detail.isError && newest?.plainReplyStreamingAvailable===true;
  const replyPreview = usePlainReplyPreview(previewAvailable ? JSON.stringify([scope.userId,scope.organizationId,authorizationKey,id]) : null,id);
  const replyPreviewText=replyPreview.text(assistantId=>messages.some(item=>item.ID===assistantId&&item.Author==="ASSISTANT"));
  const canRetryOriginalPlain = plainAvailable && pendingMessage && "plainReply" in pendingMessage.body &&
    !goalRequest(pendingMessage.body) && pendingMessage.body.plainReply === "chat-plain-reply-v2" && pendingMessage.key === plainReceiptMissing;
  // Explicit image questions (including recovery of the original key) never
  // depend on the current text purpose or an unsent ordinary text handoff.
  const activeImageQuestion=!pendingMessage&&Boolean(conversationImages.pictures.length||conversationImages.pending);
  const retainedOrdinaryDraft=plainDraftNotSent&&canUse&&!activeImageQuestion&&!plainAvailable&&!goalOffer&&!goalUnavailable&&!pendingMessage&&
    current?.businessScope?.kind==="general"&&!current.Archived&&!current.businessScope.trialQuoteOnly&&!verificationConfirmationOnly&&
    !subject&&!operationId&&!projectTask&&!creatorSelected&&!visibleSkill&&!textSkill&&!library.launch;
  const plainInput = canUse && !current?.Archived && !verificationConfirmationOnly && (plainAvailable||!!goalOffer||goalUnavailable||retainedOrdinaryDraft||(generalCompose||retainedCommercePreferred)&&current?.businessScope?.kind==="general") && !activeImageQuestion && !pendingMessage && !subject && !operationId && !visibleSkill &&
    !(retainedCommerceMode&&(conversationStore.choice?.kind==="store"||revisionContext)) &&
    !usingTextSkill && !skillAuthoringSelected && !showAuthoring && !showGeneralAuthoring && !library.launch && !library.error &&
    !templateId && !templateRevision && !knowledgeBaseId && !inListing && !awaitingConfirm && !checkingProduct &&
    !(activeProposal && !activeProposal.confirmedTaskId) && !productHistoryOffer && !offerRecentHistory &&
    !photosBusy && !photoLocked && !imageDraftLocked && !reviewLocked;
  const routeRevision=plainInput?goalOffer?.routeRevision:undefined;
  const prepareGoal=plainInput&&(generalCompose||retainedCommerceMode)&&goalFresh&&!plainAvailable&&
    (!!routeRevision||goalUnavailable&&newest?.commerceGoalNeedsModelRefresh===true);
  const blockedGoal=plainInput&&(!routeRevision&&!plainAvailable&&!prepareGoal||!!routeRevision&&!goalFresh);
  const canSendChatTurn = !plainInput && !pendingMessage && canChatTurn &&
    (skillAuthoringSelected || !subject && (contentTasks || !isAcquisitionUUID(operationId)));
  const intakeCopy=subject && intakeSuggestion?.subject===subject&&!projectTask&&!skillAuthoringSelected&&!usingTextSkill&&
    !templateId&&!knowledgeBaseId&&!parameters.sellingPoints&&!parameters.seoKeywords&&
    (titleOnly||parameters.description&&!parameters.title);
  const subjectRequired = !plainInput && !pendingMessage && !canSendChatTurn &&
    (!subject && current?.businessScope?.kind === "general" && (contentTasks || !isAcquisitionUUID(operationId))
      ? !canRoute
      : contentTasks ? !aiTaskSelection.safeParse({subject, capability: "product.content.localize", parameters}).success
        : !isAcquisitionUUID(operationId));
  const messageContextUnavailable = !plainInput && !pendingMessage && !canSendChatTurn &&
    (!contextReady || contentTasks && (!conversationStore.ready || conversationStore.choice?.kind === "store" && !subject));
  const plannedContentAvailable=canPlan&&execution.aiWorkbenchExecutionReadiness==="AVAILABLE";
  const returnRoutes={planned:plannedContentAvailable,direct:directAvailableFor,
    nativeDescription:nativeDescriptionAvailable,nativePoints:nativeSellingPointsAvailable};
  // Refocusing the tab can refresh the available routes after the product
  // was restored. Keep a pending retry's original payload untouched.
  const restored = intakeSuggestion?.subject===subject ? intakeSuggestion?.revision : undefined;
  const scopedRevision=restored?.revisionTaskId?restored:undefined;
  const recoveredScope=intakeSuggestion?.subject===subject?intakeSuggestion?.recoveredScope:undefined;
  const returnUnavailable = !pendingMessage && ( !!recoveredScope || !!scopedRevision &&
    (scopedRevision.parameters!==parameters||!!templateId||!!knowledgeBaseId||conversationStore.choice?.kind==="store"||
    !!productHistoryOffer||offerRecentHistory||skillAuthoringSelected||!!textSkill||!!library.launch||
    !!scopedRevision.sellingPointsCount&&Number(sellingPointsCount)!==scopedRevision.sellingPointsCount) || restored?.parameters===parameters && !!restored &&
    (!routeAvailable(restored,returnRoutes) || !!restored.sellingPointsCount && !canSpecifySellingPoints));
  // Recognize the original field selection even when its authority is lost.
  // The optional count must not disappear from the send guard with its input.
  const combinedProduct = subject?.kind === "own_product" && current?.businessScope?.kind === "general" && !restored && !recoveredScope;
  const combinedSelection = combinedProduct && combinedCopyCountFields(parameters);
  const countEligible = combinedSelection && canSpecifySellingPoints && explicitOwnContent && !!execution.effectiveMemberId &&
    !execution.error && !execution.isSwitching && execution.permissions.includes("workbench.collection.read") &&
    canDisplayConversation && current?.ID === id && !current.Archived && !current.businessScope?.trialQuoteOnly &&
    !verificationConfirmationOnly && !newest?.contentVerificationQuote && !activeProposal?.contentVerificationState &&
    conversationStore.choice?.kind !== "store" && !productHistoryOffer && !offerRecentHistory && !library.launch && !library.error &&
    !photoLocked && !photos.opening && !photos.files.length && !photos.target && !photoNotice && !productReply && !imageDraftLocked;
  const countChecked = historyProjectionFresh && !detail.isFetching && !detail.isError && !checkingProduct &&
    draftHydrated && messageChecked === messageStorageKey;
  const confirmedCount = !pendingMessage && combinedSelection && combinedCount && combinedCount.subject === subject;
  const selectionChanged = combinedCount && (combinedCount.subject !== subject || combinedCount.fields !== parameters ||
    combinedCount.member !== execution.effectiveMemberId);
  const countInvalidated = !pendingMessage && combinedCount &&
    (combinedCount.expired || selectionChanged || !detail.isFetching && !countEligible);
  if (countInvalidated && combinedCount && !combinedCount.expired) {
    setCombinedCount({...combinedCount, expired: true});
  }
  const countExpired = confirmedCount && countInvalidated;
  const countBlocked = confirmedCount && (countExpired || !countChecked);
  const canSuggestCount = countEligible && countChecked && !pendingMessage;
  const hint = canSuggestCount && (!confirmedCount || countExpired)
    ? pointHint?.text === content && pointHint.subject === subject && pointHint.fields === parameters &&
      pointHint.member === execution.effectiveMemberId ? pointHint.count : countExpired ? pointCountHint(content) : undefined
    : undefined;
  const chosenCount = pendingMessage && "requestedSellingPointsCount" in pendingMessage.body
    ? String(pendingMessage.body.requestedSellingPointsCount ?? "")
    : combinedSelection ? confirmedCount && !countExpired ? combinedCount.count : "" : sellingPointsCount;
  const invalidSellingPoints = Boolean(canSpecifySellingPoints && chosenCount &&
    (!/^[1-9][0-9]*$/.test(chosenCount) || !Number.isSafeInteger(Number(chosenCount))));
  function changeSellingPointsCount(count: string, suggestedFor?: string) {
    if (combinedSelection && (!countEligible || !countChecked || !subject || pendingMessage)) return;
    selectionSequence.current++;
    invalidateProposal();
    if (combinedSelection && subject) {
      setSellingPointsCount("");
      setCombinedCount(count ? {count,suggestedFor,member:execution.effectiveMemberId,subject,fields:parameters} : undefined);
    } else {
      setSellingPointsCount(count);
    }
  }
  const directCount = canSpecifySellingPoints && Boolean(chosenCount) && !invalidSellingPoints;
  const projectOrCreationBlocksSend = !pendingMessage &&
    (projectTask && !canGenerateProject || projectAvailable && (awaitingConfirm || visibleSkill === "create-project"));
  const incompatibleReferences=!pendingMessage&&contentTasks&&Boolean(templateId||knowledgeBaseId)&&
    (!subject||skillAuthoringSelected||!!textSkill||!!library.launch);
  const messageSendDisabled = blockedGoal || Boolean(awaitingReceipt && !canCheckMessage) || Boolean(gapItem&&!pendingMessage&&!gapField) || countBlocked || detailVoiceActive || retainedOrdinaryDraft || returnUnavailable || incompatibleReferences || photosBusy || reviewLocked || skillAuthoringSelected && !pendingMessage && !canChatTurn ||
    Boolean(library.launch || library.error) && !pendingMessage || pending || imageDraftLocked || projectSaveLocked ||
    projectOrCreationBlocksSend || !draftHydrated || messageChecked !== messageStorageKey || Boolean(messageRecoveryError) ||
    Boolean(draftSaveError) && !pendingMessage || messageContextUnavailable || subjectRequired || !content.trim() ||
    Boolean(templateId) !== Boolean(templateRevision) || Boolean(productHistoryOffer && !canConfirmProductHistory) ||
    !pendingMessage && requiresSellingPointsCount && !directCount;
  const requiresPlanning = !scopedRevision && !pendingMessage && !canPlan && Boolean(subject) && !canSendChatTurn && !directCount && !((nativeAcquisitionTitle || nativeDescription) && !offerRecentHistory && !productHistoryOffer);
  const showDirectContentAction = !scopedRevision && Boolean((explicitContentWithoutSellingPoints || nativeDescription) && !pendingMessage && !offerRecentHistory &&
    !productHistoryOffer && !creatorSelected && !revisionContext && !conversationImages.pending && !conversationImages.pictures.length);

  async function send(useDescriptionPilot = false, useRecentProjectHistory = false, confirmedProductHistory?: ProductHistoryRange, prepareContentDirectly = false, retryOriginalMessage = false, continueOriginalImage = false) {
    if(continueOriginalImage&&(!activeImageQuestion||!conversationImages.canContinue))return;
    let goalRevision=!pendingMessage&&plainInput?routeRevision:undefined;
    if(abort.current||!activeImageQuestion&&!pendingMessage&&plainInput&&blockedGoal)return;
    if (detailVoiceActive||!activeImageQuestion&&retainedOrdinaryDraft||retryOriginalMessage && !canRetryOriginalPlain && !canRetryMessage || awaitingReceipt && !canCheckMessage) return;
    if (reviewLocked||photosBusy||incompatibleReferences||returnUnavailable||countBlocked||confirmedCount && verifiedGeneration.current!==focusGeneration.current) return;
    if (!pendingMessage && requiresSellingPointsCount && !directCount) {
      setError("请填写大于 0 的整数作为卖点条数。");
      return;
    }
    const originalMessage = pendingMessage;
    if(!originalMessage&&gapItem&&(!gapField||gapRead.current||!canChooseSaved||newest?.scopeUnavailable||!canReadProducts))return;
    if(!originalMessage&&scopedRevision){
      if(useDescriptionPilot||useRecentProjectHistory||confirmedProductHistory)return;
      prepareContentDirectly=!scopedRevision.parameters.sellingPoints;
    }
    if (prepareContentDirectly && !explicitContentWithoutSellingPoints && !nativeDescription) return;
    if (!useDescriptionPilot && requiresPlanning && !prepareContentDirectly) return;
    if(imageDraftLocked || useRecentProjectHistory && !offerRecentHistory || confirmedProductHistory && (confirmedProductHistory !== productHistoryOffer || !canConfirmProductHistory))return;
    if(!originalMessage&&(conversationImages.pictures.length||conversationImages.pending)){
      if(pending||imageActionLocked||!current||current.Archived||projectTask)return;
      if(!conversationImages.pending&&(library.launch||library.error||creatorSelected||revisionContext||textSkill||subject||templateId||knowledgeBaseId||conversationStore.choice?.kind==="store")){
        setError("请取消已选的技能、商品或店铺，再发送图片提问。");return;
      }
      if(!conversationImages.pending&&!conversationImages.available){setError("当前企业的看图模型暂不可用，图片和需求已保留。");return;}
      if(!conversationImages.pending&&(!content.trim()||imageQuestionTooLong))return;
      const controller=new AbortController();
      abort.current=controller;
      setPending(true);setError("");
      try{
        const result=await conversationImages.send(id,content,controller.signal,text=>updateConversationDraft(text,true),continueOriginalImage);
        if(!controller.signal.aborted){
          if(result?.state==="COMPLETE")updateConversationDraft("");
          await detail.refetch();
        }
      }finally{if(!controller.signal.aborted)setPending(false);abort.current=null;}
      return;
    }
    if((library.launch||library.error)&&!originalMessage){setError("请前往所选技能的处理页确认，或取消选择后发送聊天需求。");return;}
    if (pending || projectSaveLocked || !originalMessage && (projectTask && !canGenerateProject || awaitingConfirm && projectAvailable)) return;
    if(messageChecked!==messageStorageKey || messageRecoveryError || !draftHydrated || draftSaveError && !originalMessage)return;
    if (!originalMessage && skillAuthoringSelected && !canChatTurn) {setError("暂时无法提交技能需求，输入已保留。");return;}
    if (!originalMessage && revisionContext && !titleSkillSnapshotFits(revisionContext.revision.snapshot)) {
      setError(revisionTooLong);
      return;
    }
    if(!originalMessage && textSkill && !canChooseTextSkill) { setError("请先取消所选的商品或店铺，再发送文字任务。");return; }
    if (useDescriptionPilot && !originalMessage && (!canSendPilot || !pilotOffer || !pilotSelection.success)) {
      setError("请先选择一件已保存的自有商品和目标语言，且只勾选商品描述。"); return;
    }
    const pilotDraft = useDescriptionPilot && !originalMessage && pilotOffer && pilotSelection.success
      ? {key: pilotOffer.commandKey, body: {content, taskSelection: pilotSelection.data, shortDescriptionPilot: true as const}}
      : undefined;
    const plain = pendingPlain || plainInput && !pilotDraft && !useRecentProjectHistory && !confirmedProductHistory && !prepareContentDirectly;
    if(prepareGoal&&plain&&!originalMessage){
      // Only a fresh user send can prepare the exact configured route. Do not
      // change recovery records or use this query for history/receipt reads.
      if(messageSendDisabled||!content.trim()||!current)return;
      const controller = new AbortController();
      const generation = focusGeneration.current, sequence = selectionSequence.current;
      const originalDraft = activeDraft.current;
      abort.current = controller;setPending(true);setError("");
      try{
        const detail = await requestAIWorkbench({route:"conversation-read",method:"GET",path:"chat/conversations/"+id+"?limit=50&prepare=send",scope,signal:controller.signal});
        if(controller.signal.aborted)return;
        const stored = originalDraft && readLocalDraft(sessionStorage.getItem(originalDraft.slot==="handoff"?conversationDraftKey(scope,id):resolvedDraftKey(scope,id)));
        if(generation!==focusGeneration.current||sequence!==selectionSequence.current||composerInput.current?.value!==content||
          originalDraft!==activeDraft.current||originalDraft&&(!stored||stored.id!==originalDraft.id||stored.text!==content)||
          sessionStorage.getItem(messageStorageKey)!==null||sessionStorage.getItem(pendingMessageLegacyKey(scope,id))!==null||
          detail.conversation.ID!==id||detail.conversation.Scope.OrganizationID!==scope.organizationId||
          detail.conversation.Scope.ActorID!==scope.userId||detail.conversation.NextSequence!==current.NextSequence||
          detail.scopeUnavailable||detail.conversation.Archived||detail.conversation.businessScope?.kind!=="general"||
          detail.conversation.businessScope.trialQuoteOnly||detail.contentVerificationConfirmationOnly||
          !detail.commerceGoalOffer?.routeRevision||goalRevision&&detail.commerceGoalOffer.routeRevision!==goalRevision){
          setError("暂时无法确认模型或会话。原文已保留，尚未发送；请刷新页面后重试，如仍不可用请检查模型设置。");return;
        }
        goalRevision=detail.commerceGoalOffer.routeRevision;
      }catch{if(!controller.signal.aborted)setError("暂时无法核对模型资料，原文已保留，尚未发送。");return;}
      finally{if(!controller.signal.aborted)setPending(false);if(abort.current===controller)abort.current=null;}
    }
    if(goalRevision&&!plain||plain&&!originalMessage&&!goalRevision&&!plainAvailable)return;
    const choiceOwnsPlainChat = execution.aiWorkbenchStoreChoiceSelected && current?.businessScope?.kind === "general" && !subject && !creatorSelected && !revisionContext && !textSkill;
    const useChatTurn=originalMessage?.route==="chat-turn"||!choiceOwnsPlainChat&&!pilotDraft&&!textSkill&&canSendChatTurn;
    if(!plain&&!pilotDraft&&!textSkill&&!useChatTurn&&!originalMessage && contentTasks && (!conversationStore.ready || conversationStore.choice?.kind==="store" && !subject)) { setError("当前尚不支持直接查询所选店铺，请先选择商品任务。");return; }
    const intentRoute = !plain&&!pilotDraft&&!useChatTurn&&(originalMessage?.route === "store-route" || !originalMessage && !textSkill && current?.businessScope?.kind === "general" && !subject && (contentTasks || !isAcquisitionUUID(operationId)));
    if (!originalMessage && !pilotDraft && !useRecentProjectHistory && !confirmedProductHistory && invalidSellingPoints) {
      setError("请填写大于 0 的整数作为卖点条数。");
      return;
    }
    const exactContent = !useRecentProjectHistory && !confirmedProductHistory
      ? prepareContentDirectly ? {prepareProductContent: true as const}
        : canSpecifySellingPoints && chosenCount ? {requestedSellingPointsCount: Number(chosenCount)} : {}
      : {};
    const draft = originalMessage ?? pilotDraft ?? { key: crypto.randomUUID(), body: plain ? {content,plainReply:"chat-plain-reply-v2" as const,...(goalRevision&&{commerceGoalRouteRevision:goalRevision})} : textSkill ? {content,textSkill:{id:textSkill.id,version:textSkill.version,digest:textSkill.digest}} : useChatTurn ? {content,...(revisionContext??(creatorSelected?{creatorOnly:true}:{}))} : intentRoute ? {content} : {
      content, ...(contentTasks?{taskSelection:{subject,capability:"product.content.localize",parameters},budgetVersion:"responses-authorized-budget-v1",...exactContent,...(gapField&&{completeMissing:true,...(intakeSuggestion?.listingGoalMessageId&&{listingGoalMessageId:intakeSuggestion.listingGoalMessageId})}),
        ...(scopedRevision?{revisionTaskId:scopedRevision.revisionTaskId,requestedSellingPointPosition:scopedRevision.sellingPointPosition}:{})}:{operationId,targetPlatform:platform}),
      ...(knowledgeBaseId ? { knowledgeBaseId } : {}), ...(templateId ? { templateId, templateRevision } : {}), ...(contentTasks&&conversationStore.choice?{storeChoice:intakeCopy||gapField?{kind:"none" as const}:conversationStore.choice}:{}),
      ...(useRecentProjectHistory ? {useRecentProjectHistory:true} : {}),
      ...(confirmedProductHistory ? {recentProductHistory:confirmedProductHistory} : {}),
    } };
    const checked = useChatTurn ? aiChatTurnBody.safeParse(draft.body) : intentRoute ? aiStoreRouteBody.safeParse(draft.body) : aiMessageBody.safeParse(draft.body);
    if (!checked.success) { setError(plain || usingTextSkill ? "请填写要处理的文字。文字过长时，可分段发送。" : "请选择有效商品、语言和字段，填写需求及模板修订号。"); return; }
    if(!originalMessage&&gapField&&subject){
      // Recheck before creating a new operation. Never mutate a retained retry body or key.
      if(!("taskSelection" in checked.data)||!availableGapFields[gapField]||useDescriptionPilot||useRecentProjectHistory||confirmedProductHistory||parameters.targetLanguage!=="en-US"||
        !parameters[gapField]||Object.entries(parameters).some(([k,v])=>k!=="targetLanguage"&&k!==gapField&&v)||
        (gapField==="sellingPoints"&&(!canSpecifySellingPoints||!directCount||!("requestedSellingPointsCount" in checked.data))))return;
      const controller=new AbortController(),sequence=selectionSequence.current,generation=focusGeneration.current;
      gapRead.current=controller;setPending(true);
      try{
        const current=await readProductGaps(scope,gapItem,id,controller.signal);
        if(controller.signal.aborted||selectionSequence.current!==sequence||generation!==focusGeneration.current||verifiedGeneration.current!==generation)return;
        if(current.workState!=="clear"){
          clearGapChoice();recheckGapOrigin(intakeSuggestion?.listingGoalMessageId);setError(current.workState==="outstanding"?"这版商品已有待处理的方案，本次未发送。请先到原消息完成审核。":"无法核实原方案或审核状态，本次未发送。请先核对原消息。");return;
        }
        if(current.subject.catalogVersion!==subject.catalogVersion||current.subject.publicationId!==subject.publicationId||current.present[gapField]){
          clearGapChoice();recheckGapOrigin(intakeSuggestion?.listingGoalMessageId);setError("商品资料已变化，本次未发送。请按新版本重新选择缺项。");return;
        }
      }catch{
        if(!controller.signal.aborted){clearGapChoice();recheckGapOrigin(intakeSuggestion?.listingGoalMessageId);setError("无法核实当前缺项，本次未发送。");}
        return;
      }finally{gapRead.current=null;if(!controller.signal.aborted)setPending(false);}
    }
    const saved:PendingMessage = { key: draft.key, body: checked.data, ...(goalRequest(checked.data)?{goalMember:execution.effectiveMemberId??undefined}:{}),
      ...(requiresMessageReceipt(checked.data) || originalMessage?.receiptMember ? {receiptMember: execution.effectiveMemberId ?? undefined} : {}),
      route:useChatTurn?"chat-turn":intentRoute?"store-route":"message", owner:scope, conversationId:id, ...(originalMessage?.draftId ? {draftId:originalMessage.draftId,draftSlot:originalMessage.draftSlot} : !originalMessage && activeDraft.current ? {draftId:activeDraft.current.id,draftSlot:activeDraft.current.slot} : {}) };
    if (!plain && !usingTextSkill) setConversationStore({choice:undefined,ready:false});
    setRecentHistoryAvailable(false);
    setProductHistoryPreview(undefined);
    setPending(true); setError("");
    setCheckedMessage(undefined);
    const verifyRecord = () => {
      if (!requiresMessageReceipt(saved.body)) return true;
      try {
        if (retainedReceipt.current && retainedReceipt.current === sessionStorage.getItem(activeMessageKey)) return true;
      } catch { /* Preserve the original request when storage cannot be checked. */ }
      setError("原请求记录已变化或无法读取，请重新打开会话后核对。");
      return false;
    };
    try {
      if (awaitingReceipt && !verifyRecord()) { setPending(false); return; }
      if (!pendingPlain && !awaitingReceipt) {
        const encoded = JSON.stringify(saved);
        sessionStorage.setItem(activeMessageKey, encoded);
        retainedReceipt.current = encoded;
        setPendingMessage(saved);
      }
    } catch { setPending(false);setDraftSaveError("无法保存消息恢复记录，请检查浏览器存储后重试。");return; }
    // Neither a missing receipt nor a ready command proves the model has
    // not run. Only an explicit action can submit the original key and body.
    const readOriginalPlain = pendingPlain && !retryOriginalMessage;
    const readReceipt = awaitingReceipt && !retryOriginalMessage;
    if (pendingPlain) setPlainReceiptMissing(undefined);
    const controller = new AbortController(); abort.current = controller;
    try {
      const result = readReceipt
        ? { receiptOnly: true, ...await requestAIWorkbench({route:"message-receipt",method:"POST",path:`chat/conversations/${id}/messages/receipt`,scope,key:saved.key,signal:controller.signal,body:saved.body}) }
        : readOriginalPlain
        ? await requestAIWorkbench({route:"plain-reply-read",method:"GET",path:`chat/conversations/${id}/plain-replies/${saved.key}`,scope,signal:controller.signal})
        : plain && !goalRevision && !pendingPlain && plainInput && previewAvailable
          ? await replyPreview.send(scope,id,saved.key,saved.body.content,controller)
        : useChatTurn ? await requestAIWorkbench({route:"chat-turn-submit",method:"POST",path:`chat/conversations/${id}/turns`,scope,key:saved.key,expectedMember:saved.receiptMember,signal:controller.signal,body:saved.body}) : intentRoute ? await requestAIWorkbench({route:"store-route",method:"POST",path:`chat/conversations/${id}/intent`,scope,key:saved.key,expectedMember:saved.receiptMember,signal:controller.signal,body:saved.body}) : await requestAIWorkbench({ route: "message", method: "POST", path: `chat/conversations/${id}/messages`, scope, key: saved.key, expectedMember: saved.receiptMember, signal: controller.signal, body: saved.body });
      if (controller.signal.aborted || !verifyRecord()) return;
      if ("receiptOnly" in result && originalMessage) {
        if (result.state === null) {
          setCheckedMessage({request: originalMessage, action: "retry"});
          setError("暂未查到原消息回执。原请求仍可能被受理，重新提交可能调用模型并产生费用。");
          return;
        }
        if (result.state === "READY_TO_DISPATCH") setCheckedMessage({request: originalMessage, action: "continue"});
      }
      if ("scopeUnavailable" in result && result.scopeUnavailable) { setError("工作范围暂不可读。请核对当前权限。"); await detail.refetch(); return; }
      if(plain && (!("plainReply" in result) || !("plainReply" in saved.body) || result.plainReply!==saved.body.plainReply || !result.userMessageId ||
          result.state==="COMPLETE" && !result.assistantMessageId)) {
        setError("还无法确认这条消息的回复。请核对原消息。");
        return;
      }
      setPlanningUsage("estimatedUsage" in result ? result.estimatedUsage : undefined);
      if ((plain || usingTextSkill || "useRecentProjectHistory" in saved.body || "recentProductHistory" in saved.body) && result.state === "PLANNER_UNKNOWN") {
        setError("本次结果未能确认。可以核对原消息，核对不会重新发送。");
        await detail.refetch();
        return;
      }
      const clarify = "creatorOnly" in saved.body && saved.body.creatorOnly && result.state==="COMPLETE" && "kind" in result && result.kind==="CLARIFY";
      if (result.state === "FAILED" || result.state === "NOT_STARTED" || result.state === "COMPLETE" || result.state === "ROUTING_RESULT_LOST" || result.state === "FAILED_BEFORE_DISPATCH" || result.state === "PLANNER_INVALID_OUTPUT" || result.state === "PLANNER_UNKNOWN") {
        if((result.state!=="COMPLETE" || clarify) && !preserveMessageInput(saved,true,clarify)){setDraftSaveError("无法保存原需求，请勿刷新，检查浏览器存储后重试。");return;}
        if(result.state==="COMPLETE" && !clarify && saved.draftId && saved.draftSlot){try{const key=saved.draftSlot==="handoff"?conversationDraftKey(scope,id):resolvedDraftKey(scope,id),retained=readLocalDraft(sessionStorage.getItem(key));if(retained && retained.id===saved.draftId && retained.text===saved.body.content){sessionStorage.removeItem(key);activeDraft.current=null;}}catch{setDraftSaveError("无法完成草稿清理，请保留原消息并检查浏览器存储。");return;}}
        try { sessionStorage.removeItem(activeMessageKey); } catch { setDraftSaveError("无法更新消息恢复记录，请检查浏览器存储后重试。");return; }
        setPendingMessage(null);setActiveMessageKey(messageStorageKey);
        if (result.state === "COMPLETE") {
          setCreatorSelected(!!clarify);setRevisionContext(undefined);setHasRecoveredRevision(false);setTextSkill(undefined);setClarifySkillPurpose(!!clarify);
          setPointHint(undefined);
          setCombinedCount(undefined);
          if (!clarify) setContent("");
          if(gapField){setIntakeSuggestion(undefined);if(intakeSuggestion?.listingGoalMessageId)setGapItem("");recheckGapOrigin(intakeSuggestion?.listingGoalMessageId);}
          sentProduct.current=subject?.kind==="own_product" && "taskSelection" in saved.body &&
            "proposalId" in result && result.proposalId
            ? {proposalId:result.proposalId,subject,sequence:selectionSequence.current} : null;
        }
      }
      if(result.state==="PROCESSING"||result.state==="UNKNOWN")setError("原请求的结果尚未确认，请重试同一消息核实。");
      if(result.state==="FAILED"||result.state==="NOT_STARTED")setError("本次未能生成草稿，原需求已保留。请核对技能后再试。");
      const failureFeedback = "failureFeedback" in result ? result.failureFeedback : undefined;
      const failureMessage = failureFeedback ? textFailureReason(failureFeedback.reason, false) : "";
      if (failureMessage) {
        setError(failureMessage);
      } else {
        if (result.state === "FAILED_BEFORE_DISPATCH") setError(goalRequest(saved.body) ? "本次任务未能完成，原需求已保留。" : plain ? "这条消息未发送，请检查当前企业的模型连接。" : usingTextSkill ? "文字任务未发送。请核对技能是否启用、当前企业的模型是否可用。输入已保留。" : intentRoute?"请求尚未发送到模型。请检查当前企业的模型配置；原额度状态由账本继续核对，需求已保留。":"规划尚未发送到模型。请检查当前企业的模型配置或联系管理员；修复后可用保留的需求发送新消息。");
        if (result.state === "PLANNER_INVALID_OUTPUT") {
          if ("shortDescriptionPilot" in saved.body && saved.body.shortDescriptionPilot) {
            setError("这次千问试写未能生成可确认的方案，已按实际用量扣点。原需求已保留。需要再试千问时，请联系管理员。");
          } else {
            setError(goalRequest(saved.body) ? "这次没有得到可用的经营回复，原需求已保留。" : plain || usingTextSkill ? "本次回复格式有误，输入已保留。此操作已计入 AI 用量。" : "这次未能生成可确认的方案。原需求已保留，可查看用量明细。");
          }
        }
        if (result.state === "PLANNER_UNKNOWN") setError("模型结果无法确认；本轮不会自动重发。请刷新查看状态。");
      }
      if (result.state === "ROUTING_RESULT_LOST") setError("识别结果未在期限内保存；已保留原需求，不会自动再次识别。");
      if (result.state === "READY_TO_DISPATCH") setError(plain || requiresMessageReceipt(saved.body) ? "正在等待回复，稍后可核对原消息。" : "本次请求仍在处理，请重试查看结果。");
      if(useChatTurn)await queryClient.invalidateQueries({queryKey:["chat-turn",scope.userId,scope.organizationId]});
      const refreshed = await detail.refetch();
      if (failureMessage && "userMessageId" in result && result.userMessageId && refreshed.data?.pages[0]?.latestFailure?.messageId === result.userMessageId) {
        setError(current => current === failureMessage ? "" : current);
      }
    } catch (cause) { if (!controller.signal.aborted) {
      if (!verifyRecord()) return;
      if (readReceipt) { setError("暂时无法核对原消息，请检查当前权限后重试。核对不会重新发送。"); return; }
      if (readOriginalPlain && cause instanceof AIWorkbenchError && cause.code === "NOT_FOUND") {
        if(goalRequest(saved.body)){
          setError("尚未查到本次任务的回执。只会继续核对原消息，不会重新发送或扣点。");return;
        }
        setPlainReceiptMissing(saved.key);
        setError("暂未查到原消息的回执。原文已保留，可以重新提交原消息；若原消息已提交，系统只会返回原回执。");
        return;
      }

      if(cause instanceof AIWorkbenchError&&cause.messageAccepted===false&&(plain || ["INVALID_REQUEST","PROPOSAL_STALE","PROJECT_STEP_NOT_AVAILABLE","TEXT_SKILL_UNAVAILABLE","TEXT_SKILL_INPUT_LIMIT","PROJECT_RECENT_HISTORY_AVAILABLE","PRODUCT_RECENT_HISTORY_AVAILABLE","INPUT_TOO_LARGE","CONTENT_INPUT_TOO_LARGE","CONTENT_EVIDENCE_TOO_LARGE","CONTENT_POINTS_INSUFFICIENT","CONTENT_QUOTE_LIMIT","CONFIRMED_SELLING_POINT_EVIDENCE_MISSING","KNOWLEDGE_CONTEXT_TOO_LARGE"].includes(cause.code))){
        const revision = "revision" in saved.body && saved.body.revision && saved.body.skill ? {skill:saved.body.skill,revision:saved.body.revision} : undefined;
        if(!preserveMessageInput(saved,false,false,revision)){setDraftSaveError("无法保存原需求，请勿刷新，检查浏览器存储后重试。");return;}
        try{sessionStorage.removeItem(activeMessageKey)}catch{setDraftSaveError("无法更新消息恢复记录，请检查浏览器存储后重试。");return;}
        setPendingMessage(null);setActiveMessageKey(messageStorageKey);
        if(revision){setRevisionContext(revision);setHasRecoveredRevision(true);setCreatorSelected(false);}
        if(goalRequest(saved.body)){
          await detail.refetch();setError(cause.code==="CONTENT_POINTS_INSUFFICIENT"?"本次可用额度不足，尚未开始。补足额度后可重新发送。":"本次任务未受理。请核对当前模型及可用额度，原需求已保留。");return;
        }
        if (cause.code==="TEXT_SKILL_UNAVAILABLE") setTextSkill(undefined);
        if (projectTask && (cause.code==="PROPOSAL_STALE" || cause.code==="PROJECT_STEP_NOT_AVAILABLE")) void projectPreview.refetch();
        if (cause.code === "PRODUCT_RECENT_HISTORY_AVAILABLE" && cause.recentProductHistory) {
          setProductHistoryPreview({conversationId:id, range:cause.recentProductHistory});
          return;
        }
        if (cause.code === "PROJECT_RECENT_HISTORY_AVAILABLE") {
          setRecentHistoryAvailable(true);
          return;
        }
        if(cause.code==="INPUT_TOO_LARGE"){
          const ordinaryProduct = !projectTask && "taskSelection" in saved.body && saved.body.taskSelection.subject.kind === "own_product" &&
            !("shortDescriptionPilot" in saved.body && saved.body.shortDescriptionPilot);
          setError(ordinaryProduct
            ? "这次的对话和商品资料超过可处理的长度。原文已保留，可以缩短本次需求，或新建会话后重新选择商品、语言和字段。如果仍超长，请改选资料较少的商品。"
            : "这次的对话和商品资料超过可处理的长度。原文已保留，可以缩短本次需求后再试。");
          return;
        }
        if(revision && !titleSkillSnapshotFits(revision.revision.snapshot)){setError(revisionTooLong);return;}
      }
      setError(plain && !(cause instanceof AIWorkbenchError && cause.messageAccepted===false)
        ? "还无法确认回复。请核对原消息，系统不会自动重发。" : errorText(cause));
    } }
    finally { replyPreview.finish(controller);setPending(false); abort.current = null; }
  }
  const canContinueConfirmation=checkingConfirmation && !!activeReceipt && missingConfirmation===activeReceipt &&
    !!execution.effectiveMemberId && activeReceipt.member===execution.effectiveMemberId &&
    !!activeProposal && activeReceipt.digest===activeProposal.digest && !!proposalSourceMessageId &&
    !!activeProposal.modelId && !!activeProposal.providerId && !!activeProposal.executionMode && !!activeProposal.modeRevision &&
    !!(activeProposal.kind==="product.content.localize"?activeProposal.taskSelection:activeProposal.operationId&&activeProposal.targetPlatform) &&
    canUse && !current?.Archived && !newest?.scopeUnavailable && !detail.isError && !detail.isFetching &&
    supersededProposal!==activeProposal.id && visibleSkill!=="create-project" && (!projectTask||canConfirmProject);
  function persistConfirmations(records:Record<string,ConfirmationReceipt>){
    const raw=JSON.stringify(records);
    sessionStorage.setItem(confirmationStorageKey,raw);
    retainedConfirmations.current=raw;
  }
  async function confirm(proposalId:string, action:"check"|"submit"|"continue") {
    if (!canUse||isPrivateConfirmation(proposalId)) return;
    const checking=action==="check";
    const previous = confirmReceipts[proposalId];
    if (pending || abort.current || projectSaveLocked || pendingConfirmationId && pendingConfirmationId!==proposalId ||
        !memberMatches(previous) || checking&&!previous || action==="submit"&&checkingConfirmation ||
        action==="continue"&&(!canContinueConfirmation||activeProposal?.id!==proposalId) ||
        !previous && (supersededProposal===proposalId || projectTask && !canConfirmProject)) return;
    const key = previous?.key || crypto.randomUUID();
    const receipts = checking ? confirmReceipts : { ...confirmReceipts, [proposalId]: {key,
      member:execution.effectiveMemberId??undefined,digest:activeProposal?.digest,...(projectAvailable?{pending:true as const}:{})} };
    setMissingConfirmation(undefined);
    const stillCurrent=()=>sessionStorage.getItem(confirmationStorageKey)===retainedConfirmations.current;
    try {
      if(!stillCurrent()){setError("原确认记录已变化，请重新打开会话核对。");return;}
      if(!checking)persistConfirmations(receipts);
    }
    catch {
      if (projectAvailable||checking||previous?.pending) {
        setError("无法保存原确认请求，请检查浏览器存储。任务尚未提交。");
        return;
      }
    }
    setConfirmReceipts(receipts);
    const inline = canOpenProductReview && !projectTask && !current?.businessScope?.trialQuoteOnly &&
      activeProposal?.id===proposalId && !activeProposal.shortDescriptionPilot &&
      activeProposal.kind==="product.content.localize" && activeProposal.taskSelection?.subject.kind==="own_product" &&
      !activeProposal.taskSelection.parameters.seoKeywords && !current?.businessScope?.storeId && !activeProposal.selectedStoreName;
    setPending(true); setError(""); const controller = new AbortController(); abort.current = controller;
    // Confirmation can execute synchronously. Look once for an actual task
    // while awaiting its receipt, without sending another confirmation.
    if(inline&&!checking)setConfirmingContent(proposalId);
    const check=inline&&!checking?window.setTimeout(()=>{if(!controller.signal.aborted)void detail.refetch()},2500):undefined;
    try {
      const path=`chat/conversations/${id}/proposals/${proposalId}/confirm`;
      const request={method:"POST" as const,scope,key,expectedMember:execution.effectiveMemberId??undefined,signal:controller.signal};
      const receipt=checking
        ? await requestAIWorkbench({...request,route:"confirm-receipt",path:path+"/receipt"})
        : await requestAIWorkbench({...request,route:"confirm",path});
      if (controller.signal.aborted) return;
      if(!stillCurrent()){setError("原确认记录已变化，请重新打开会话核对。");return;}
      if(receipt.task===null){
        // The task receipt proves only absence. Re-read the visible proposal
        // and its current permissions before offering an explicit submission.
        if(checking&&activeProposal?.id===proposalId){
          const fresh=await detail.refetch();
          if(controller.signal.aborted)return;
          if(fresh.isError||!stillCurrent()){
            setError("无法核实当前方案，请重新打开会话核对。");return;
          }
        }
        if(checking)setMissingConfirmation(previous);
        return;
      }
      if(checking&&(receipt.task.conversationId!==id||receipt.task.proposalId!==proposalId)){
        setError("无法核实原任务的归属，请保留记录并重新打开会话。");return;
      }
      const completed = { ...receipts, [proposalId]: { key, taskId: receipt.task.id } };
      setConfirmReceipts(completed);
      try { persistConfirmations(completed); } catch { /* receipt remains in the Workbench owner */ }
      if (projectTask) {setLastConfirmedTask({proposalId,taskId:receipt.task.id});await detail.refetch();}
      else if(inline && receipt.task.proposalId===proposalId && receipt.task.conversationId===id)await detail.refetch();
      else router.push("/workbench/ai/tasks/"+receipt.task.id);
    } catch (cause) { if (!controller.signal.aborted) {

      if(checking){setError(errorText(cause));return;}
      if (cause instanceof AIWorkbenchError && cause.code === "CONTENT_POINTS_INSUFFICIENT") {
        const rejected = {...receipts, [proposalId]: {key, pointsRejected:true as const}};
        setConfirmReceipts(rejected);
        try { persistConfirmations(rejected); }
        catch { /* the same key is retained in this open conversation */ }
        setError(cause.requiredMicropoints === undefined ? errorText(cause) : `启动生成需预留 ${formatMicropoints(cause.requiredMicropoints)} AI 点。补足额度后，可确认原方案。`);
        return;
      }
      if (cause instanceof AIWorkbenchError && (cause.code === "KNOWLEDGE_CONTEXT_TOO_LARGE" ||
          (projectAvailable && ["PROPOSAL_STALE","CONVERSATION_ARCHIVED","CONTENT_INPUT_TOO_LARGE","CONTENT_EVIDENCE_TOO_LARGE","CONTENT_QUOTE_LIMIT"].includes(cause.code)))) {
        const next = {...receipts};
        delete next[proposalId];
        try {
          persistConfirmations(next);
          setConfirmReceipts(next);
          setSupersededProposal(proposalId);
          if (projectTask) void projectPreview.refetch();
        } catch {
          setError("无法更新原确认请求，请检查浏览器存储。");
          return;
        }
      }
      setError(errorText(cause));
    } }
    finally { window.clearTimeout(check); setConfirmingContent(undefined); setPending(false); abort.current = null; }
  }
  async function change(property: { title?: string; favorite?: boolean; archived?: boolean }) {
    if (!current) return; setPending(true); setError("");
    try { await requestAIWorkbench({ route: "conversation-metadata", method: "PATCH", path: `chat/conversations/${id}`,
      scope, revision: current.MetadataRevision, body: property }); await detail.refetch(); setEditingTitle(false); }
    catch (cause) { setError(errorText(cause)); }
    finally { setPending(false); }
  }

  if (conversationProblem && !reviewLocked) return conversationProblem;
  const planDetails = canDisplayConversation && current && activeProposal ? <ProposalCard confirming={confirmingContent===activeProposal.id} proposal={activeProposal} canUse={canUse} titleReadiness={titleReadiness}
      disabled={pending || projectSaveLocked || !memberMatches(activeReceipt) || Boolean(pendingConfirmationId && pendingConfirmationId!==activeProposal.id) ||
        !activeConfirmationPending && (current.Archived || supersededProposal===activeProposal.id ||
          projectAvailable && (visibleSkill==="create-project" || projectTask && !canConfirmProject))}
      recovering={checkingConfirmation} projectTask={projectTask}
      missing={!!missingConfirmation&&missingConfirmation===activeReceipt}
      onContinue={canContinueConfirmation?()=>void confirm(activeProposal.id,"continue"):undefined}
      confirmedTaskId={activeProposal.confirmedTaskId ?? (activeProposal.contentVerificationState ? undefined : confirmReceipts[activeProposal.id]?.taskId)}
      inlineTitleAction={!!proposalSourceMessageId&&activeProposal.kind==="product.content.localize"&&activeProposal.taskSelection?.subject.kind==="own_product"&&activeProposal.taskSelection.parameters.title===true}
      onConfirm={() => void confirm(activeProposal.id,checkingConfirmation?"check":"submit")} /> : null;
  const hasInlineResult=activeProposal?.confirmedTaskId && proposalSourceMessageId &&
    Array.from(reviewAnchors.values()).some(group=>group.some(entry=>entry.summary &&
      entry.proposalId===activeProposal.id && entry.taskId===activeProposal.confirmedTaskId));
  const canManuallyBind=(m:(typeof messages)[number])=>m.listingManualAllowed===true&&!m.listingAdopted&&!m.listingTitle&&m.Author==="USER"&&
    m.ConversationID===id&&(!m.kind||m.kind==="TEXT")&&!m.listingBound&&historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable;
  const activeProposalCard=hasInlineResult
    ? <details key={activeProposal.id} className={styles.confirmedPlan}>
        <summary>查看已确认的执行方案</summary>{planDetails}
      </details>
    : planDetails;
  const docked=canDisplayConversation&&current?.businessScope?.kind==="general"&&!current.Archived&&!current.businessScope.trialQuoteOnly&&
    canUse&&(contentTasks||generalCompose&&!subject&&!operationId)&&(canPlan||plainAvailable||goalOffer||goalUnavailable||(generalCompose||retainedCommercePreferred)&&current?.businessScope?.kind==="general"||pendingPlain||retainedOrdinaryDraft)&&!projectTask&&!showAuthoring&&!showGeneralAuthoring&&!usingTextSkill;
  const resourcesLocked=pending||Boolean(pendingMessage)||projectAvailable&&awaitingConfirm;
  const canReadProducts=execution.permissions.includes("workbench.collection.read");
  const canReadResearchListingStores=execution.permissions.includes("workbench.store.read");
  const canReadTemplates=execution.permissions.includes("workbench.agent.read")||execution.permissions.includes("workbench.agent.configure");
  const canReadKnowledge=execution.permissions.includes("workbench.knowledge.read");
  const hasContentRoute=!!(canPlan||directContentAvailable||nativeSellingPointsAvailable||nativeDescriptionAvailable||nativeAcquisitionTitleAvailable||pilotOffer);
  const canInspectWithoutModel=canReadProducts&&canUse&&current?.businessScope?.kind==="general"&&!current.businessScope.trialQuoteOnly&&!projectTask;
  const taskSelection=contentTasks&&(hasContentRoute||canInspectWithoutModel)?
    <ChatTaskSelection checkOnly={!hasContentRoute} authorizationKey={authorizationKey} scope={scope} subject={subject} parameters={parameters} compactSummary={projectTask} onChecking={docked?checkProduct:undefined} summaryName={docked?selectedProductName:undefined} onSubject={selectSubject} onParameters={value=>{
       setGapItem("");
       selectionSequence.current++;
       invalidateProposal();
       if (combinedProduct && (combinedCopyCountFields(parameters) || combinedCopyCountFields(value))) setSellingPointsCount("");
       setParameters(value);
     }} disabled={!!scopedRevision||!!recoveredScope||pending||Boolean(pendingMessage)||projectAvailable&&awaitingConfirm}/>:null;
  const renderPicker=(resources?:React.ComponentProps<typeof ChatSkillDrawer>["resources"])=><ChatSkillDrawer resources={resources} scope={scope} authorizationKey={authorizationKey}
        disabled={photosBusy||pending||Boolean(pendingMessage)||conversationImages.recoveryBlocked||Boolean(conversationImages.pending)||awaitingConfirm}
        onSelect={canStartSkillAuthoring ? ()=>{if(!selectSkillRevision(undefined))return;library.choose();setTextSkill(undefined);setCreatorSelected(true);clearSkillPurposeHint();closeTitleAuthoring();setGeneralAuthoring(undefined);requestAnimationFrame(()=>composerInput.current?.focus());} : undefined}
        onSelectLibrary={v=>{if(!selectSkillRevision(undefined))return;setTextSkill(undefined);setGeneralAuthoring(undefined);closeTitleAuthoring();clearSkillPurposeHint();setCreatorSelected(false);library.choose(v);}}
        onUseTextSkill={canChooseTextSkill ? chooseTextSkill : undefined}
        onResume={()=>{setGeneralAuthoring(undefined);setShowAuthoring(true);}}
        onResumeText={canStartSkillAuthoring ? openTextAuthoring : undefined}/>;
  const skillPicker=renderPicker();
  const modelUsageNotice="模型规划不会直接修改商品。";
  const renderResources=(fields:React.ReactNode)=>renderPicker({
    checking:checkingProduct,
    data:<>
      {canReadProducts?taskSelection:<p>需要查看商品的权限才能从我的数据选择商品。</p>}
      <p className="text-xs text-muted-foreground">{modelUsageNotice}</p>
    </>,
    knowledge:<>
      <p>模板和知识库仅用于所选商品的内容任务。</p>
      {!canReadTemplates&&<p>当前没有查看模板的权限。</p>}
      {!canReadKnowledge&&<p>当前没有查看知识库的权限。</p>}
      {(canReadTemplates||canReadKnowledge)&&(subject||knowledgeBaseId||templateId?fields:<p>请先在「我的数据」选择商品。</p>)}
    </>,
    skillConflict:!!(templateId||knowledgeBaseId),
    onKnowledgeOpen:()=>{if(subject&&(canReadKnowledge||canReadTemplates))setContextExpanded(true)},
  });
  const welcome=docked&&!replyPreviewText&&!messageRows.length&&!detail.hasNextPage&&!inListing&&!activeProposal&&!editingTitle&&!error;
  const canChooseSaved=canUse&&contentTasks&&current?.businessScope?.kind==="general"&&!current.Archived&&!current.businessScope.trialQuoteOnly&&
    !projectTask&&!resourcesLocked&&!photoLocked&&!photosBusy&&!reviewLocked&&!checkingProduct&&!skillAuthoringSelected&&!textSkill&&
    !library.launch&&!templateId&&!knowledgeBaseId&&draftHydrated&&!draftSaveError&&!messageRecoveryError&&
    historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!verificationConfirmationOnly;
  const showWelcomeExamples = welcome && canReadProducts && canChooseSaved && !content.trim() && !deferredDraft;
  const canChooseContentRoute=plannedContentAvailable||directContentAvailable||nativeDescriptionAvailable||nativeSellingPointsAvailable;
  const canPrepareTitle=plannedContentAvailable||directAvailableFor({title:true});
  const canPrepareDescription=nativeDescriptionAvailable||plannedContentAvailable||directAvailableFor({description:true});
  const availableGapFields={title:canPrepareTitle,description:canPrepareDescription,sellingPoints:nativeSellingPointsAvailable||directAvailableFor({sellingPoints:true})};
  // Remember the previous suggested text so choosing another field replaces only an untouched suggestion.
  function clearGapChoice(){setIntakeSuggestion(choice=>choice?.gapField?{...choice,gapField:undefined}:choice);}
  function beginGapCheck(itemId:string,title=selectedProductName){
    selectionSequence.current++;setGapItem(itemId);setSelectedProductName(title);clearGapChoice();
    requestAnimationFrame(()=>document.getElementById("chat-product-gap-check")?.focus());
  }
  const goalSource=(m:(typeof messages)[number])=>(!!newest?.listingGoalAvailable||!!current?.Archived&&!!m.listingGoalSelected)&&m.Author==="USER"&&m.ConversationID===id&&
    (!m.kind||m.kind==="TEXT")&&!m.imageCount&&!m.textSkillVersion&&!m.listingTitle&&!m.listingAdopted&&
    (!!m.listingGoalSelected||m.listingSuggested&&m.listingManualAllowed||(m.listingResearchSuggested||m.listingSavedOwn)&&canReadResearchListingStores&&canReadProducts&&historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable);
  // Never attach the newest visible task by proximity: follow the exact child
  // source, its one proposal, and its independently projected task/review.
  const goalHistory=new Map(messages.filter(m=>m.ConversationID===id&&m.Author==="USER").map(m=>{
    const proposals=detail.data?.pages.filter(p=>!p.scopeUnavailable&&p.conversation.ID===id).flatMap(p=>p.proposals.filter(v=>v.sourceSequence===m.Sequence))??[];
    const links=proposals.length===1?Array.from(reviewAnchors.values()).flat().filter(a=>a.proposalId===proposals[0].id&&a.taskId===proposals[0].confirmedTaskId):[];
    const link=links.length===1?links[0]:undefined;
    return [m.ID,{sequence:m.Sequence,target:link?.messageId??m.ID,review:!!link?.reviewId}] as const;
  }));
  const canRestoreRevision=canChooseSaved&&canReadProducts&&canChooseContentRoute&&
    conversationStore.ready&&conversationStore.choice?.kind!=="store"&&!awaitingConfirm&&
    !library.error&&!imageDraftLocked&&!inListing&&!productHistoryOffer&&!offerRecentHistory;
  const suggestedMessage=plainInput && canOpenProductReview && canRestoreRevision && !content && !deferredDraft &&
    !revisionContext && !editingTitle && !conversationImages.pending && !conversationImages.pictures.length &&
    execution.permissions.includes("workbench.chat.use") ? messages.filter(m=>m.Author==="USER").at(-1) : undefined;
  const revisionMessage=suggestedMessage?.revisionHint && suggestedMessage.ConversationID===id && !suggestedMessage.listingBound &&
    !suggestedMessage.listingSuggested && (!suggestedMessage.kind||suggestedMessage.kind==="TEXT") &&
    !suggestedMessage.imageCount && suggestedMessage.Content.trim() ? suggestedMessage : undefined;
  const pendingSources:RevisionSource[]=[];
  const versionSources:RevisionSource[]=canOpenProductReview&&canReadProducts&&historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!reviewLocked?messages.flatMap(message=>{
    const links=reviewAnchors.get(message.ID);
    if(message.Author!=="ASSISTANT" || message.ordinaryReply || message.ConversationID!==id ||
      links?.length!==1 || !links[0].reviewId)return [];
    const anchor=links[0], summary=anchor.summary;
    if(!summary || !("reviewState" in summary))return [];
    if(summary.reviewState==="pending"&&summary.state==="WAITING_CONFIRMATION"&&summary.sellingPointPosition&&
      revisionMessage&&message.Sequence<revisionMessage.Sequence){
      pendingSources.push({anchor,sequence:message.Sequence,label:"第 "+message.Sequence+" 条消息 · 第 "+summary.sellingPointPosition+" 条卖点"});
    }
    if(summary.reviewState!=="applied" || summary.state!=="COMPLETED")return [];
    const excerpt=summary.title??summary.description??summary.revisedSellingPoint??summary.firstSellingPoint;
    const change=summary.versionChange;
    const version=change?"版本 "+change.after.catalogVersion+" · ":"";
    return [{anchor,sequence:message.Sequence,change,label:"第 "+message.Sequence+" 条消息 · "+version+(excerpt??"商品文案").slice(0,48)}];
  }):[];
  const versionByMessage=new Map(versionSources.map(source=>[source.anchor.messageId,source]));
  const revisionSources=revisionMessage?versionSources.filter(source=>source.sequence<revisionMessage.Sequence):[];
  // A missing review link can mean that a product was hidden or a read failed.
  // Only verified ordinary replies are known to contain no business result.
  const historyComplete=revisionMessage && !detail.hasNextPage &&
    detail.data?.pages.every(page=>!page.scopeUnavailable && page.conversation.ID===id) &&
    messages.every(m=>{
      if(m.Author!=="ASSISTANT" || m.Sequence>=revisionMessage.Sequence || m.ordinaryReply ||
        m.kind==="STORE_OVERVIEW_REF" || m.kind==="AGENT_SKILL_REF")return true;
      const links=reviewAnchors.get(m.ID);
      return links?.length===1 && !!links[0].summary;
    });
  function selectRevision(choice:ContentRevision) {
    if(choice.revisionTaskId){
      const native=choice.field==="description"&&nativeDescriptionAvailable||choice.field==="sellingPoints"&&nativeSellingPointsAvailable;
      choice={...choice,route:native?"native":"direct"};
    }
    if(!canRestoreRevision||!routeAvailable(choice,returnRoutes)||
      subject&&(subject.kind!==choice.subject.kind||subject.id!==choice.subject.id))return false;
    invalidateProposal();
    setSubject(choice.subject);
    setSelectedProductName(choice.revisionTaskId?"只改"+choice.label:choice.applied?"已采用"+choice.label+"的商品":"");
    setParameters(choice.parameters);
    setSellingPointsCount(String(choice.sellingPointsCount??""));
    setIntakeSuggestion({subject:choice.subject,prompt:"",revision:choice});
    composerInput.current?.focus();
    return true;
  }
  function selectSubject(value:AITaskSubject|null,name?:string){
    setGapItem("");
    selectionSequence.current++;
    invalidateProposal();
    setCombinedCount(undefined);
    setSubject(value);
    setSelectedProductName(name||"");
  }
  function beginSelection(){
    const choice=++selectionSequence.current;
    return ()=>selectionSequence.current===choice;
  }
  function prepareSavedProduct(value:AITaskSubject,field:GapField,title="",gap=false,listingGoalMessageId?:string){
    if(!gap)setGapItem("");
    else setSellingPointsCount("");
    invalidateProposal();
    setSubject(value);
    setSelectedProductName(title);
    setParameters({targetLanguage:"en-US",[field]:true});
    const prompt=gap?`请用英文补齐这件商品的${field==="title"?"标题":field==="description"?"描述":"卖点"}，只使用已核实的商品资料。`:field==="title"
      ?"请根据这件商品的已确认资料优化英文标题，保留已核实的规格和材质。"
      :"请根据这件商品的已确认资料优化英文描述，不添加未经核实的卖点。";
    if(!content.trim()||content===intakeSuggestion?.prompt)updateConversationDraft(prompt);
    setIntakeSuggestion({subject:value,prompt,...(gap&&{gapField:field,listingGoalMessageId})});
    if(gap&&field==="sellingPoints")requestAnimationFrame(()=>document.getElementById("chat-selling-point-count")?.focus());
    else composerInput.current?.focus();
  }
  const canReplyProduct=docked&&canSaveIntake&&!pending&&!pendingMessage&&!reviewLocked&&!subject&&!photosBusy&&
    !imageDraftLocked&&!content.trim()&&!projectTask&&!usingTextSkill&&!showGeneralAuthoring;
  const replying=canReplyProduct&&productReply&&messages.some(v=>v.ID===productReply.message&&v.kind==="OWN_PRODUCT_INTAKE");
  const listingShortcut=docked&&listingVisible&&listingManage;
  const photoShortcut=canSaveIntake&&photosBusy&&!photos.target;
  const organizePhotos=docked&&photoShortcut;
  const organizeLocked=photoLocked||pending||reviewLocked||photos.opening||!draftHydrated||!!draftSaveError||
    messageChecked!==messageStorageKey||!!messageRecoveryError||!!notesError(photos.files,content,photos.references)||!historyProjectionFresh;
  async function organizeProduct(){
    if(!organizePhotos||organizeLocked||newest?.scopeUnavailable||abort.current||!execution.effectiveMemberId)return;
    const controller=new AbortController();
    abort.current=controller;
    setPending(true);setPhotoNotice("正在核对商品图和资料…");
    let progress="",opened="",manual=false;
    try{
      const reply=await sendProductNotes({files:photos.files,references:photos.references,notes:content,scope,member:execution.effectiveMemberId,conversation:id,signal:controller.signal,
        onOpened:message=>{opened=message;setProcessingCard(message)},
        onManual:message=>{manual=true;photos.setTarget(message)},
        onProgress:stage=>{
          progress=stage;
          if(stage==="uploading")setPhotoNotice("正在上传商品图片…");
          if(stage==="synced")setPhotoNotice("正在核对整理结果…");
        }});
      if(!controller.signal.aborted&&reply)setProductReply(reply);
      if(!controller.signal.aborted)setPhotoNotice(manual?manualPhotoNotice:progress==="recovered"?"已找回上一次的商品卡，未上传本次照片。":"");
    }catch(e){
      if(controller.signal.aborted)return;
      if(progress==="uploading"||progress==="syncing")photos.setTarget(opened);
      setPhotoNotice(progress==="synced"&&rejectedAnalysis(e)?intakeTooLarge:progress?photoInterrupted:e instanceof Error&&e.message==="duplicate"?
        "有重复的照片，请移除重复图片。":"暂时无法核对商品录入，请先查看原会话。");
    }finally{
      if(!controller.signal.aborted){
        if(progress==="synced"){photos.clear();updateConversationDraft("")}
        if(progress)await detail.refetch();
        if(!controller.signal.aborted){setProcessingCard("");setPending(false)}
      }
      if(abort.current===controller)abort.current=null;
    }
  }
  const showIntakeShortcut=canSaveIntake&&(!docked||photoShortcut);
  const overview=canUse&&!current?.Archived&&current?.businessScope?.kind==="general"&&!current.businessScope.trialQuoteOnly?{
    label:overviewBusy?"正在读取店铺概况…":pendingOverview?"核对原店铺查询":"查看全部可见店铺概况",
    disabled:!overviewReady||overviewBusy||reviewLocked,
    onSelect:()=>void explicitStoreOverview(),
  }:undefined;
  function openListing(){
    revealListing.current?.();
  }
  const shortcuts=current&&canDisplayConversation&&(showIntakeShortcut||!docked&&overview) ? <>
    {showIntakeShortcut?<ChatOwnProductStart key={JSON.stringify([authorizationKey,id])}
      photos={photos} disabled={photoLocked||pending||reviewLocked} scope={scope} member={execution.effectiveMemberId!} conversation={id} onOpened={()=>{void detail.refetch();}}/>:null}
    {!docked&&overview ? <Button variant="outline" disabled={overview.disabled} aria-label={overview.label} onClick={overview.onSelect}><ChartNoAxesCombined aria-hidden/>{overview.label==="查看全部可见店铺概况"?"店铺概况":overview.label}</Button> : null}
  </> : null;
  const readTitles = Boolean(newest?.shopTitleReceiptsAvailable && current?.businessScope?.kind==="general" &&
    canReadProducts && execution.effectiveMemberId && !projectTask && !pendingMessage &&
    ["workbench.chat.read","workbench.task.read","workbench.store.read"].every(permission=>execution.permissions.includes(permission)));
  const controls=current && canDisplayConversation && (canUse || projectAvailable && canCreateProject || readTitles) && !current.Archived && !current.businessScope?.trialQuoteOnly ? <div className={styles.contextControls}>
      {canSaveIntake&&<ChatProductPhotos photos={photos} notes={docked?content:undefined} manual={docked?shortcuts:null} disabled={photoLocked||pending||reviewLocked} onOpened={()=>{void detail.refetch()}}/>}
      {(projectAvailable || contentTasks || readTitles) && !pendingMessage ? <ChatStorePicker scope={scope} authorizationKey={authorizationKey} context={"conversation:"+id}
        onListing={listingVisible&&listingManage&&!projectTask&&!inListing?openListing:undefined} overview={docked?overview:undefined}
        disabled={pending||projectSaveLocked||awaitingConfirm||usingTextSkill} baseStoreName={!projectTask&&current.businessScope?.storeId?"原会话店铺":undefined}
        onChange={setConversationStore} onUserChange={invalidateProposal}/> : null}
      {readTitles && conversationStore.ready && conversationStore.shopify && conversationStore.choice?.kind==="store" &&
        <ChatShopTitleReceipts key={JSON.stringify([scope.userId,scope.organizationId,authorizationKey,id,conversationStore.choice])}
          scope={scope} member={execution.effectiveMemberId!} anchor={id}
          shop={conversationStore.name||"当前店铺"} choice={conversationStore.choice}/>}

      {canUse&&(!docked||generalCompose?skillPicker:<ChatContextPicker canReadTemplates={canReadTemplates} canReadKnowledge={canReadKnowledge} scope={scope} authorizationKey={authorizationKey} agentId={contentTasks?"product.content.agent":"product.title.agent"} target={contentTasks?"product":platform} enabled={contextExpanded||Boolean(templateId)||Boolean(knowledgeBaseId)} disabled={pending||Boolean(pendingMessage)} templateId={templateId} templateRevision={templateRevision} knowledgeBaseId={knowledgeBaseId} onTemplate={(id,revision)=>{invalidateProposal();setTemplateId(id);setTemplateRevision(revision)}} onKnowledge={value=>{invalidateProposal();setKnowledgeBaseId(value);}} onReady={setContextReady}
        render={(fields,template,knowledge)=><>
          {renderResources(fields)}
          {subject&&<Button type="button" size="sm" variant="secondary" className={styles.chip} disabled={resourcesLocked} onClick={()=>selectSubject(null)} title="移除商品">
           <span className="truncate">{selectedProductName||(subject.kind==="own_product"?"自有商品":"采集商品")} · 版本 {subject.catalogVersion} · {contentSelectionLabel(parameters)}</span> ×
          </Button>}
          {templateId&&<Button type="button" size="sm" variant="secondary" className={styles.chip} disabled={resourcesLocked} onClick={()=>{invalidateProposal();setTemplateId("");setTemplateRevision("")}} title="移除模板">{template||"模板待核对"} ×</Button>}
          {knowledgeBaseId&&<Button type="button" size="sm" variant="secondary" className={styles.chip} disabled={resourcesLocked} onClick={()=>{invalidateProposal();setKnowledgeBaseId("")}} title="移除知识库">{knowledge||"知识库待核对"} ×</Button>}
          {skillAuthoringSelected&&!!subject&&<p role="status">当前正在编辑技能，商品资料不会随技能需求发送。</p>}
          {(templateId||knowledgeBaseId)&&(incompatibleReferences||!contextReady)&&<p role="status">{incompatibleReferences?"模板和知识库仅用于商品任务，请选择商品或移除引用。":"请重新核对模板和知识库。"}</p>}
        </>}/>)}      {(!docked||generalCompose)&&shortcuts}
    </div> : null;
  const plannedIntake=!scopedRevision&&plannedContentAvailable&&intakeCopy&&
    !showDirectContentAction&&!pendingMessage&&!productHistoryOffer&&!offerRecentHistory&&!skillAuthoringSelected&&!usingTextSkill;
  const messageReceiptSummary = awaitingReceipt && pendingMessage &&
    <p style={{overflowWrap:"anywhere"}}>{messageReceiptScope(pendingMessage.body)}核对只查看原消息状态，不会重新发送。
      {continueMessage && "原消息已受理，结果尚未确认。继续处理可能首次调用模型并产生费用。"}</p>;
  const simpleSend=!plannedIntake&&docked&&!pending&&!pendingMessage&&!conversationImages.pending&&!productHistoryOffer&&!offerRecentHistory;
  const baseMessageSend=<Button className={simpleSend?styles.send:undefined} title={simpleSend?"发送消息":undefined} disabled={messageSendDisabled || requiresPlanning} onClick={() => void send(false, offerRecentHistory, productHistoryOffer)}>{pending ? "处理中…" : pendingPlain || pendingRecentHistory ? "核对原消息" : pendingMessage ? "重试同一消息" : productHistoryOffer ? "确认使用这段对话" : offerRecentHistory ? "用最近对话继续" : projectTask ? "生成方案" : plannedIntake ? "生成文案方案" : simpleSend?<><span className={styles.visuallyHidden}>发送消息</span><ArrowUp aria-hidden/></>:"发送消息"}</Button>;
  const retryOriginalMessage=(canRetryOriginalPlain || canRetryMessage)&&<Button type="button" variant="outline" disabled={messageSendDisabled}
          onClick={() => void send(false, false, undefined, false, true)}>{continueMessage ? "继续处理原消息" : "重新提交原消息"}</Button>;
  const scopeKind=current?.businessScope?.kind;
  const ordinaryView=(plainAvailable||goalOffer||goalUnavailable||(generalCompose||retainedCommercePreferred)&&current?.businessScope?.kind==="general"||pendingPlain||retainedOrdinaryDraft)&&!projectTask&&!subject&&!operationId&&!usingTextSkill;
  const scopedContextLabel=scopeKind==="project"?"项目工作范围":scopeKind==="store"?"店铺工作范围":null;
  return <div className={styles.detail} data-chat-conversation={id} data-welcome={welcome||undefined} data-authoring={showAuthoring || undefined} data-docked={docked||undefined} data-ordinary={ordinaryView||undefined}>
    {canDisplayConversation && current && <div className={styles.detailHeader}>
    <ChatViewNavigation mode="detail" ordinary={ordinaryView}/>
    <Card className={styles.conversationHeader}><div className={styles.conversationIdentity}>
      <h2>{current.Title || (inListing ? listingHeading : "未命名会话")}</h2>
      {(current.Favorite||current.Archived||scopedContextLabel)&&<div className={styles.tags}>
        {current.Favorite?<Badge variant="neutral">已收藏</Badge>:null}
        {current.Archived?<Badge variant="neutral">已归档</Badge>:null}
        {scopedContextLabel?<span>{scopedContextLabel}</span>:null}
      </div>}
    </div><div className={styles.toolbar}>
      {canUse && !editingTitle ? <Button variant="outline" disabled={pending} onClick={() => { setTitleDraft(current.Title); setEditingTitle(true); }} title="修改标题">{docked&&<Pencil aria-hidden/>}<span>修改标题</span></Button> : null}
      {canUse ? <Button variant="outline" disabled={pending} onClick={() => void change({ favorite: !current.Favorite })} title={current.Favorite ? "取消收藏" : "收藏"}>{docked&&<Star aria-hidden fill={current.Favorite?"currentColor":"none"}/>}<span>{current.Favorite ? "取消收藏" : "收藏"}</span></Button> : null}
      {canUse ? <Button variant="outline" disabled={pending} onClick={() => void change({ archived: !current.Archived })} title={current.Archived ? "恢复会话" : "归档"}>{docked&&<Archive aria-hidden/>}<span>{current.Archived ? "恢复会话" : "归档"}</span></Button> : null}
      <Button variant="outline" disabled={reviewLocked} onClick={() => void detail.refetch()} title="刷新">{docked&&<RefreshCw aria-hidden/>}<span>刷新</span></Button></div></Card>
    </div>}
    <div className={styles.timeline} data-chat-timeline>
    {canDisplayConversation && current ? <>
    {canUse && editingTitle ? <Card className={styles.titleEditor}><label>会话标题 <Input value={titleDraft} disabled={pending} onChange={event => setTitleDraft(event.target.value)} /></label><div className={styles.toolbar}>
      <Button disabled={pending || new TextEncoder().encode(titleDraft).length > 256} onClick={() => void change({ title: titleDraft })}>保存标题</Button>
      <Button variant="outline" disabled={pending} onClick={() => setEditingTitle(false)}>取消</Button>
      {new TextEncoder().encode(titleDraft).length > 256 ? <span>标题不能超过 256 字节。</span> : null}</div></Card> : null}
    {current.businessScope?.kind === "general" && execution.projectCenterAvailable && execution.effectiveMemberId &&
      <ChatProjectPlanning scope={scope} authorizationKey={authorizationKey} member={execution.effectiveMemberId}
        conversation={id} requested={search.get("projectPlan")==="1"} qwenTrialOnly={search.get("qwenProjectPlan")==="1"}
        canManage={canUse && !current.Archived && execution.permissions.includes("workbench.project.manage")}/>}
    {generalAuthoring && canUse && execution.effectiveMemberId && !current.Archived && draftHydrated && <div hidden={!generalAuthoring.open}>
      <GeneralSkillAuthoring key={generalAuthoring.editorId} scope={scope} memberId={execution.effectiveMemberId} authorizationKey={authorizationKey} conversation={id} selected={generalAuthoring.choice} expectedVersion={search.get("skillVersion")} expectedDigest={search.get("skillDigest")}
        initialRequirement={generalAuthoring.requirement ?? (search.get("skillAuthoring")==="1" ? content : "")} onClose={()=>setGeneralAuthoring(editor=>editor && {...editor,open:false})} onUseTextSkill={canChooseTextSkill ? chosen=>chooseTextSkill(chosen,true) : undefined} />
    </div>}
    {showAuthoring !== undefined && execution.effectiveMemberId && <div hidden={!showAuthoring}>
      <ChatSkillAuthoring scope={scope} authorizationKey={authorizationKey} conversation={id} readOnly={!canUse||current.Archived} onClose={closeTitleAuthoring}/>
    </div>}
    {listingVisible &&
      <ChatListingPanel changedProduct={changedProduct}
        onRecheckOpened={messageListingAvailable&&listingManage ? message=>{
          openMessageListing(message);
          void detail.refetch();
        } : undefined} imagesAvailable={shopifyImagesAvailable&&execution.permissions.includes("listingkit.image_agent.read")&&execution.permissions.includes("listingkit.image_agent.write")} externalTrigger={!!listingShortcut} reveal={revealListing} onListingChange={setListing} key={JSON.stringify(["listing",scope,authorizationKey,id])} scope={scope} conversationId={id} authorizationKey={authorizationKey} enabled={!current.Archived&&canUse}
        titleTasks={detail.data?.pages.flatMap(page=>page.proposals.flatMap(proposal=>proposal.confirmedTaskId && proposal.taskSelection?.subject.kind==="own_product" &&
          proposal.taskSelection.parameters.title && !proposal.taskSelection.parameters.description && !proposal.taskSelection.parameters.sellingPoints && !proposal.taskSelection.parameters.seoKeywords
          ? [{id:proposal.confirmedTaskId,itemId:proposal.taskSelection.subject.id}] : []))??[]}
        beginSelection={beginSelection} onPrepareTitle={canChooseSaved&&canPrepareTitle?value=>prepareSavedProduct(value,"title"):undefined}/>}
    {verificationQuote ? <Card className={styles.messagePanel}>
      <h2>单次生成费用预览</h2>
      <p>预计 {verificationQuote.estimatedMicropoints / 1_000_000} AI 点，最高 {verificationQuote.maximumMicropoints / 1_000_000} AI 点。</p>
      <p>当前仅供核对，尚未发送或预留点数。</p>
    </Card> : null}
    <ChatTaskOrigin scope={scope} authorizationKey={authorizationKey} conversation={id}
      revision={{
        access:JSON.stringify([execution.effectiveMemberId,execution.roles,execution.permissions]),
        ready:!canChooseContentRoute||!!current?.Archived||!!draftSaveError||draftHydrated&&conversationStore.ready,
        // Navigation precedes any explicit product choice in this conversation.
        isInitialSelection:()=>selectionSequence.current===0,
        onSelect:canRestoreRevision&&!subject?selectRevision:undefined,
      }}
      search={search.toString()} canRead={historyProjectionFresh && !detail.isFetching && !detail.isError && !newest?.scopeUnavailable}/>
    </> : conversationProblem}
    {(!inListing || messageRows.length>0 || detail.hasNextPage) && <Card id="product-history-messages" className={styles.messagePanel}><h2>会话消息</h2><div className={styles.messages} role="region" aria-label="会话消息">{messageRows.length ? messageRows.map(({id:rowId,item,reviews,listingOrigin}) => <Card key={rowId} ref={item?.Author==="ASSISTANT"?replyPreview.messageRef:undefined} data-chat-assistant-id={item?.Author==="ASSISTANT"?rowId:undefined} data-chat-message-id={rowId} id={productHistoryFirstMessage?.ID === rowId ? "product-history-start" : undefined} className={listingOrigin?`${styles.intakeMessage} ${styles.listingMessage}`:item?.kind==="OWN_PRODUCT_INTAKE"?styles.intakeMessage:item?.Author === "USER" ? styles.userMessage : `${styles.assistantMessage} ${item?.kind==="AGENT_SKILL_REF"?styles.skillMessage:""}`}>
      {item ? intakeAvailable&&item.kind==="OWN_PRODUCT_INTAKE"?null:<><small>{item.Author === "USER" ? "我" : "硕米"} · {new Date(item.CreatedAt).toLocaleString("zh-CN")}{item.textSkillVersion ? ` · 使用文字技能 v${item.textSkillVersion}` : ""}
        {messageListingAvailable && !listingOrigin && listingManage && !item.listingSuggested && !item.listingGoalSelected && canManuallyBind(item) &&
          <DropdownMenu.Root>
            <DropdownMenu.Trigger type="button" aria-label="消息操作" className={styles.messageOptions}><MoreHorizontal aria-hidden size={16}/></DropdownMenu.Trigger>
            <DropdownMenu.Portal>
              <DropdownMenu.Content align="end" sideOffset={4} className={styles.messageMenu}>
                <DropdownMenu.Item onSelect={()=>openMessageListing(item.ID)}>从这条消息开始刊登</DropdownMenu.Item>
              </DropdownMenu.Content>
            </DropdownMenu.Portal>
          </DropdownMenu.Root>}
      </small>{item.kind==="COMMERCE_GOAL_REF" ? historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable&&item.commerceGoal
        ? <>{item.commerceGoal.markdown?<ReplyMarkdown text={item.commerceGoal.text}/>:<p>{item.commerceGoal.text}</p>}{item.commerceGoal.ownPreparation&&execution.effectiveMemberId&&<NativeOwnProductPreparation
          key={JSON.stringify([authorizationKey,id,item.ID])} scope={scope} member={execution.effectiveMemberId} conversation={id} message={item.ID}
          canSave={canUse&&!current?.Archived&&execution.permissions.includes("workbench.collection.manage")} initial={item.commerceGoal.ownPreparation} onSaved={()=>{void detail.refetch();}}/>}
          {item.commerceGoal.draftSourceMessageId&&messageListingAvailable&&newest?.listingGoalAvailable&&listingManage&&canReadProducts&&canReadResearchListingStores&&
          <Button size="sm" variant="outline" onClick={()=>{
            const source=item.commerceGoal!.draftSourceMessageId!;
            const original=document.querySelector('[data-chat-message-id="'+source+'"]');
            if(original)original.scrollIntoView({block:"center"});
            else if(detail.hasNextPage)void loadEarlierMessages();
          }}>{item.commerceGoal.ownPreparation?.state==="saved"?"继续准备这件商品的 Shopify 草稿":messages.some(m=>m.ID===item.commerceGoal?.draftSourceMessageId)?"继续：选择本轮自有商品":"加载原经营请求，继续选择自有商品"}</Button>}</> : <p>{item.Content===commerceLongReplyContent?(historyProjectionFresh&&!detail.isFetching?"当前无法查看此回复内容。":"正在核对此回复内容。"):historyProjectionFresh&&!detail.isFetching?"当前无法查看这条回复引用的资料。":"正在核对这条回复引用的资料…"}</p>
        : item.kind!=="AGENT_SKILL_REF" ? item.Author==="ASSISTANT" && (item.kind===undefined || item.kind==="TEXT") ? <ReplyMarkdown text={item.Content}/> : <p>{item.Content}</p>:null}</> : <p>{canDisplayConversation ?
        "原消息已移出当前页，可在这里核实原审核。" : "会话可读后，可以继续核实原审核。"}</p>}
      {item?.commerceGoalUsage&&goalFresh&&<GoalUsage usage={item.commerceGoalUsage}/>}
      <ReviewDraftContext.Provider value={reviewDrafts}>
      {renderRevision(rowId,item)}
      {versionByMessage.get(rowId)?.change && <VersionHistory scope={scope} access={authorizationKey} conversation={id}
        key={JSON.stringify([rowId,authorizationKey,versionByMessage.get(rowId)?.anchor.taskId])}
        source={versionByMessage.get(rowId)!} sources={versionSources}/>}
      {proposalSourceMessageId === rowId ? activeProposalCard : null}
      {reviews?.map((review, index) => <ChatProposalReview key={review.taskId} scope={scope}
        authorizationKey={authorizationKey} conversationId={id} anchor={review}
        field={reviews.length === 2 ? (index === 0 ? "sellingPoints" : "description") : undefined}
        locked={lockedReview?.taskId===review.taskId} onChanged={(product,state,applied)=>{
          setChangedProduct(product);
          refreshReviewedListingGoals(queryClient,scope,authorizationKey,id,product.itemId,state);
          if((state==="applied"||state==="rejected")&&gapItem===product.itemId)setGapRefresh(n=>n+1);
          const sent=sentProduct.current;
          if(applied && sent && sent.proposalId===review.proposalId && sent.subject===subject &&
            sent.sequence===selectionSequence.current && applied.subject.kind==="own_product" &&
            subject.id===applied.subject.id && subject.catalogVersion===applied.subject.catalogVersion &&
            subject.publicationId===applied.subject.publicationId && plainAvailable && !content && !pending &&
            !pendingMessage && !deferredDraft && !selectedTaskStore && !templateId && !knowledgeBaseId && !library.launch &&
            !photoLocked && !imageDraftLocked && !textSkill && !skillAuthoringSelected){
            sentProduct.current=null;
            selectSubject(null);
            if(gapItem===product.itemId)setGapItem(product.itemId);
            setIntakeSuggestion(undefined);
            setSellingPointsCount("");
          }
        }} onLocked={setReviewLocked}
        refreshHistory={refetchDetail} beginSelection={beginSelection}
        watchProgress={review.taskId===latestRunning && !reviewLocked && !pending && !current?.Archived}
        onSelect={canRestoreRevision&&execution.permissions.includes("workbench.chat.use")?selectRevision:undefined}
        renderListingAction={renderListingAction}
        recheckingHistory={!canDisplayConversation || !historyProjectionFresh || detail.isFetching || Boolean(lockedReview && lockedReview.taskId!==review.taskId)}
        outsidePage={!item || Boolean(lockedReview && lockedReview.taskId===review.taskId && !lockedReviewProjected)}
        historyReadAt={detail.dataUpdatedAt} />)}
      </ReviewDraftContext.Provider>
      {latestFailure && latestFailure.messageId === item?.ID && <p role="status">{textFailureMessage(latestFailure.feedback, false)}</p>}
      {item && Boolean(item.imageCount)&&<div className="flex flex-wrap gap-2" aria-label="消息图片">
        {Array.from({length:item.imageCount??0},(_,index)=><ChatHistoryImage key={index} scope={scope} conversation={id} message={item.ID} index={index}/>)}
      </div>}
      {item?.kind==="AGENT_SKILL_REF"&&item.turnKey?<ChatSkillTurn scope={scope} authorizationKey={authorizationKey} conversation={id} turnKey={item.turnKey} readOnly={!canUse||Boolean(current?.Archived)} onRecover={pendingMessage?.route==="chat-turn"&&pendingMessage.key===item.turnKey?send:undefined} onRevise={revision=>{if(pending||pendingMessage||!selectSkillRevision(revision))return;library.choose();setTextSkill(undefined);clearSkillPurposeHint();setCreatorSelected(false);composerInput.current?.focus();}}/>:null}
      {intakeAvailable && item?.kind==="OWN_PRODUCT_INTAKE"?processingCard===item.ID?<p role="status">正在整理本次商品资料…</p>:<ChatOwnProductIntake
        key={JSON.stringify([authorizationKey,id,item.ID])} scope={scope} member={execution.effectiveMemberId!} conversation={id} message={item.ID} canSave={canSaveIntake} staged={photos.staged(item.ID)}
        replySlot={canReplyProduct?{target:productReply,slot:replySlot,select:setProductReply,
          advance:({message,request},next)=>setProductReply(old=>old?.message===message&&old.request===request?
            next?{message,request:next}:undefined:old),
          close:()=>setProductReply(old=>old?.message===item.ID?undefined:old)}:undefined}
        canSubmit={!!(listingSubmit&&messageListingAvailable)}
        suggestedStoreId={conversationStore.choice?.kind==="store"?conversationStore.choice.storeId:undefined}
        publishedItemId={listingVisible?listing?.publishedItemId:undefined}
        savedActions={canChooseSaved&&!item.listingBound&&(canReadProducts||canPrepareTitle||canPrepareDescription)?product=>
          <SavedProductTasks beginSelection={beginSelection} key={JSON.stringify([product.id,subject,canPrepareTitle,canPrepareDescription])}
            scope={scope} itemId={product.id} titleAvailable={canPrepareTitle} descriptionAvailable={canPrepareDescription}
            onCheck={canReadProducts?()=>beginGapCheck(product.id,product.title??""):undefined}
            onChoose={(value,field)=>prepareSavedProduct(value,field,product.title)}/>:undefined}
        onListing={listingOrigin?undefined:listingManage&&!item.listingBound&&listingVisible&&!pending&&!pendingMessage&&!reviewLocked&&(!(projectAvailable||contentTasks)||conversationStore.ready)?
          product=>messageListingAvailable&&changedProduct?.itemId!==product.id?openMessageListing(item.ID,product):revealListing.current?.({itemId:product.id,storeId:conversationStore.choice?.kind==="store"?conversationStore.choice.storeId:undefined}):
          messageListingAvailable&&listingManage&&!item.listingBound&&!listingVisible?product=>openMessageListing(item.ID,product):undefined}
      />:null}
      {listingOrigin&&item?<ChatMessageListing
        key={JSON.stringify(["message-listing",authorizationKey,id,rowId,listingOrigin.appliedCopy?.version])}
        scope={scope} conversation={id} message={rowId} authorizationKey={authorizationKey}
        memberId={execution.effectiveMemberId!}
        canManage={listingManage} canSubmit={listingSubmit} canPrepareInChat={!!listingVisible&&!inListing}
        archivedGoal={!!current?.Archived&&!!(item.listingGoalSelected||listingOrigin.draftOnlyGoal)} draftOnlyGoal={!!(item.listingGoalSelected||listingOrigin.draftOnlyGoal)} title={item.listingTitle} appliedCopy={listingOrigin.appliedCopy}
        adoptedEligible={!listingOrigin.appliedCopy || !("description" in listingOrigin.appliedCopy) ||
          Boolean(historyProjectionFresh && !detail.isError && !detail.isFetching && matchesAdoptedDescription(item,listingOrigin.appliedCopy))}
        intakeProduct={listingOrigin.intakeProduct} pickedProduct={listingOrigin.pickedProduct} manualAllowed={canManuallyBind(item)}
        imagesAvailable={shopifyImagesAvailable&&execution.permissions.includes("listingkit.image_agent.read")&&execution.permissions.includes("listingkit.image_agent.write")}
        onCurrentVersion={listingVisible&&!pending&&!pendingMessage&&!reviewLocked&&listingManage?(itemId,storeId)=>{
          closeMessageListing(rowId);
          revealListing.current?.({itemId,storeId});
        }:undefined}
        suggestedStoreId={listingOrigin.intakeProduct?.reviewed?listingOrigin.intakeProduct.storeId:
          listingOrigin.intakeProduct&&conversationStore.choice?.kind==="store"?conversationStore.choice.storeId:undefined}
        onClose={()=>closeMessageListing(rowId)} onChanged={()=>{void detail.refetch();}}
      />:null}
      {messageListingAvailable && item && !item.listingBound && !listingOrigin && goalSource(item) && <ChatListingGoal
        scope={scope} access={authorizationKey} conversation={id} message={rowId}
        selectedInHistory={!!item.listingGoalSelected} archived={!!current?.Archived} research={!!item.listingResearchSuggested} fixedOwn={item.listingSavedOwn?{id:item.listingSavedOwn.itemId,title:item.listingSavedOwn.title}:undefined} available={availableGapFields} canChoose={!!(listingManage&&canReadProducts&&(canManuallyBind(item)||(item.listingResearchSuggested||item.listingSavedOwn)&&canReadResearchListingStores&&historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable))}
        canBind={!!(listingManage&&listingSubmit&&canReadProducts&&historyProjectionFresh&&!detail.isError&&!detail.isFetching&&!newest?.scopeUnavailable)} canFill={!!(canChooseSaved&&canReadProducts&&!content.trim()&&!awaitingConfirm)}
        imageRead={execution.permissions.includes("listingkit.image_agent.read")&&execution.permissions.includes("workbench.supply.read")}
        imageWrite={!!(listingManage&&canReadProducts&&historyProjectionFresh&&!detail.isError&&!detail.isFetching&&!newest?.scopeUnavailable&&execution.permissions.includes("listingkit.image_agent.write"))}
        visibleMessages={goalHistory}
        onChoose={(product,field)=>{selectionSequence.current++;setGapItem(product.id);prepareSavedProduct(product,field,"",true,rowId);}}
        onManual={listingManage&&canManuallyBind(item)?()=>openMessageListing(rowId):undefined}
        onReadHistory={()=>{void detail.refetch();}} onBound={()=>{setOpenedListings(previous=>new Map(previous).set(rowId,{draftOnlyGoal:true}));void detail.refetch();}}/>}
      {messageListingAvailable && !listingOrigin && item?.Author==="USER" && (item.listingBound || !item.listingGoalSelected && !goalSource(item) && listingManage && item.listingSuggested && canManuallyBind(item)) ?
        <Button size="sm" variant="outline" onClick={()=>openMessageListing(item.ID)}>
          {item.listingBound?(item.kind==="OWN_PRODUCT_INTAKE"?"查看原刊登记录":"查看刊登"):"核对刊登"}
        </Button> : null}
      {item?.kind === "STORE_OVERVIEW_REF" ? !historyProjectionFresh || detail.isFetching || detail.isError ? <p>正在重新核对店铺权限…</p> : item.currentStoreOverview ? <div><p>全部可见店铺：当前可查看 {item.currentStoreOverview.total} 家店铺。</p><p>平台：{Object.entries(item.currentStoreOverview.platforms).map(([name,count])=>`${name} ${count} 家`).join("、") || "暂无"}。</p><p>状态：启用 {item.currentStoreOverview.statuses.active ?? 0} 家、停用 {item.currentStoreOverview.statuses.disabled ?? 0} 家、删除中 {item.currentStoreOverview.statuses.deleting ?? 0} 家。</p><p>经营类型未确认：{item.currentStoreOverview.operatingTypeUnknown} 家。读取开始时间：{new Date(item.currentStoreOverview.readStartedAt).toLocaleString("zh-CN")}</p><Link href="/workbench/stores">前往店铺中心</Link></div> : <p>当前无权查看或店铺数据暂不可用。</p> : null}</Card>) : inListing || replyPreviewText ? null : docked ? <ChatGreeting>
        <span className={styles.visuallyHidden}>开始讨论</span>
        {(subject||!canSaveIntake)&&<p>{subject?"已选择商品，描述一下你想完成的任务。":canReadProducts?"从资源中选择商品，或直接描述你的需求。":"直接描述问题或工作目标。"}</p>}
      </ChatGreeting> : <ConsoleState kind="empty" title="开始讨论">先选定已有商品，再描述任务目标。</ConsoleState>}
      {replyPreviewText?<PlainReplyPreview text={replyPreviewText} ref={replyPreview.previewRef}/>:null}
      {canDisplayConversation && detail.hasNextPage ? <Button variant="outline" disabled={detail.isFetching} onClick={() => void loadEarlierMessages()}>{detail.isFetchingNextPage ? "正在加载…" : "加载更早消息"}</Button> : null}</div></Card>}
    {canDisplayConversation && current && <>
    {current.businessScope?.kind === "project" && current.businessScope.projectId && execution.projectCenterAvailable && execution.permissions.includes("workbench.project.read") && <Button asChild variant="outline"><Link href={`/workbench/ai/projects/${encodeURIComponent(current.businessScope.projectId)}`} prefetch={false}>返回项目</Link></Button>}
    {current.businessScope && current.businessScope.kind !== "general" ? <p>查看当前企业所有可见店铺，请进入通用业务会话。<Link href="/workbench/ai/chat/new">新建通用会话</Link></p> : null}
    {!proposalSourceMessageId ? activeProposalCard : null}
    {planningUsage ? <details><summary>查看方案用量详情</summary>
      <p>本次方案已记录 {planningUsage.tokens.toLocaleString("zh-CN")} Token 用量。</p>
      <p>已扣除 {formatMicropoints(planningUsage.chargedMicropoints)} AI 点。</p></details> : null}

    {projectTask && activeProposal && !activeProposal.confirmedTaskId && !awaitingConfirm && draftHydrated && hasUnsentDraft ? <p role="status">有新的需求草稿，请先生成新方案。</p> : null}
    {lastConfirmedTask && lastConfirmedTask.proposalId!==activeProposal?.id ? <Card className="space-y-3 p-4">
      <h2>任务已提交</h2>
      <Button asChild variant="outline"><Link href={"/workbench/ai/tasks/"+lastConfirmedTask.taskId}>查看任务</Link></Button>
    </Card> : null}
    {canUse && checkingConfirmation && !memberMatches(activeReceipt) && <p role="status">请使用原成员身份核对这次确认。</p>}
    {canUse && !current.businessScope?.trialQuoteOnly && pendingConfirmationId && pendingConfirmationId!==activeProposal?.id ? <ConsoleState kind="unavailable" title="原任务提交待核实">
      {!memberMatches(confirmReceipts[pendingConfirmationId])&&<p>请使用原成员身份核对这次确认。</p>}
      {missingConfirmation===confirmReceipts[pendingConfirmationId]&&<p>暂未查到原任务，请重新打开会话查看原方案。核对不会启动任务。</p>}
      <Button type="button" variant="outline" disabled={pending||!memberMatches(confirmReceipts[pendingConfirmationId])} onClick={()=>void confirm(pendingConfirmationId,"check")}>核对原确认请求</Button>
    </ConsoleState> : null}
    </>}
    </div>
    <div className={styles.dock}>
    {canDisplayConversation && current && <>
    {photoNotice&&<p role="status">{photoNotice}</p>}
    {current.businessScope?.kind==="general"&&!current.Archived&&!current.businessScope.trialQuoteOnly&&!projectTask&&
      !execution.error&&!execution.isSwitching&&execution.effectiveMemberId&&canReadProducts&&canUse&&contentTasks&&
      historyProjectionFresh&&!detail.isFetching&&!detail.isError&&!newest?.scopeUnavailable&&
      !scopedRevision&&!recoveredScope&&(!gapItem?subject?.kind==="own_product"&&canChooseSaved&&
        <Button type="button" variant="outline" onClick={()=>beginGapCheck(subject.id)}>检查并补齐商品资料</Button>:
        intakeSuggestion?.listingGoalMessageId?<p role="status">正在为原刊登消息补齐商品资料。<Button type="button" size="sm" variant="ghost" disabled={resourcesLocked} onClick={()=>{selectSubject(null);if(content===intakeSuggestion.prompt)updateConversationDraft("");setIntakeSuggestion(undefined);}}>取消补齐</Button></p>:
        <ProductGapCheck key={gapItem} scope={scope} access={authorizationKey} itemId={gapItem} conversation={id} refresh={gapRefresh}
          available={availableGapFields}
          locked={!canChooseSaved}
          listing={historyProjectionFresh&&!detail.isFetching&&!detail.isError&&listingManage&&(messageListingAvailable||listingVisible)?{
            messages:messageListingAvailable?messages.filter(m=>canManuallyBind(m)&&!openedListings.has(m.ID)&&!m.imageCount&&!m.textSkillVersion)
              .map(m=>({id:m.ID,label:`第 ${m.Sequence} 条 · ${m.Content.slice(0,48)}`})) : [],
            onOpen:message=>{openMessageListing(message,undefined,undefined,{id:gapItem,title:selectedProductName||"当前商品"});requestAnimationFrame(()=>document.querySelector(`[data-chat-message-id="${message}"]`)?.scrollIntoView?.({block:"center"}));},
            onManual:listingVisible?()=>revealListing.current?.({itemId:gapItem}):undefined,
          }:undefined}
          onChoose={(latest,field)=>{selectionSequence.current++;prepareSavedProduct(latest,field,selectedProductName,true)}}
          onClose={()=>{selectSubject(null);if(intakeSuggestion?.gapField&&content===intakeSuggestion.prompt)updateConversationDraft("");setIntakeSuggestion(undefined);}}
        />)}
    {!docked&&controls}
    {library.launch&&<ChatLibrarySkillSelection launch={library.launch} authorizationKey={authorizationKey} disabled={pending||Boolean(pendingMessage)||awaitingConfirm} onClear={()=>library.choose()}/>}
    {library.error&&<p role="alert">{library.error}</p>}
    {creatorSelected||revisionContext?<div className={styles.selectedSkill}><span>{revisionContext?"修改当前技能草稿":"创建技能"}</span><Button variant="ghost" disabled={pending||!!pendingMessage} onClick={()=>{if(!selectSkillRevision(undefined))return;setCreatorSelected(false);clearSkillPurposeHint();}}>取消选择</Button></div>:null}
    {hasRecoveredRevision&&revisionContext&&!current.Archived&&canUse&&<details>
      <summary>编辑保留的技能草稿</summary>
      <TitleSkillDraftFields draft={revisionContext.revision.snapshot} editable disabled={pending||Boolean(pendingMessage)} onChange={snapshot=>selectSkillRevision({...revisionContext,revision:{...revisionContext.revision,snapshot}})}/>
    </details>}
    {projectAvailable && visibleSkill==="create-project" && canCreateProject ? <ChatProjectCreateCard creation={creation} store={conversationStore} canCreate={canCreateProject} disabled={pending||Boolean(pendingMessage)||awaitingConfirm} onClose={()=>{setSkill("");creation.reset();}}/> : null}
    {projectTask ? <Card className="grid gap-3 p-4">
      <h2>执行项目任务</h2>
      {canExecuteProject ? <WorkScopePicker scope={scope} authorizationKey={authorizationKey} projectConversation initialKind="project" selected={targetProject ?? preview} onSelect={value=>{invalidateProposal();setTargetProject(value);}} disabled={pending||Boolean(pendingMessage)||awaitingConfirm}/> : <p role="status">当前无法发起商品内容任务，请检查项目权限或模型配置。</p>}
      {preview && !projectPreview.isError ? <div>
        <p>项目：{preview.projectName||"已选项目"}</p>
        <p>项目关联店铺：{preview.storeName||"未关联店铺"}</p>
        <p>本次任务店铺：{conversationStore.name||"未选择"}</p>
      </div> : null}
      {projectPreview.isError ? <div><p role="status">项目范围暂不可用，请重新核对。</p><Button variant="outline" onClick={()=>void projectPreview.refetch()}>重新核对项目</Button></div> : null}
      {preview && !projectPreview.isError && !matchesProject ? <div className={styles.toolbar}>
        {reboundProject ? <p role="status">项目关联店铺已变更，请在新对话中继续。</p> : null}
        <Button type="button" onClick={continueProject} disabled={pending||Boolean(pendingMessage)||awaitingConfirm||projectPreview.isFetching||!draftHydrated||Boolean(draftSaveError)}>{reboundProject?"在新对话中继续":"在所选项目的对话中继续"}</Button>
        {error && taskProjectId && isAcquisitionUUID(taskProjectId) && !pendingMessage && !awaitingConfirm ? <Button asChild variant="ghost"><Link href={"/workbench/ai/chat/new?projectId="+encodeURIComponent(taskProjectId)+"&projectTask=1"+(reboundProject?"&recheckStore=1":"")}>查看该项目已有草稿</Link></Button> : null}
      </div> : null}
      {matchesProject && !projectStoreReady ? <p role="status">{preview?.scope.storeId?"请选择并核对该项目关联的店铺。":"该项目未关联店铺，请取消本次选店后继续。"}</p> : null}
    </Card> : null}
    {clarifySkillPurpose && content.trim() && !pendingMessage && !current.Archived && canUse && <p role="status">请说明要创建的技能用途，例如为商品标题保留品牌和型号。原需求已保留。</p>}
    {canStartSkillAuthoring && creatorSelected && (clarifySkillPurpose || !canChatTurn) && canUse && !current.Archived && !pending && !pendingMessage && content.trim() &&
      <ContinueTextSkill scope={scope} authorizationKey={authorizationKey} onContinue={choice=>openTextAuthoring(choice,content)}/>}
    {error ? <ConsoleState kind="error" title="操作状态">{error} <Button variant="outline" onClick={() => void detail.refetch()}>刷新状态</Button></ConsoleState> : null}
    {current.businessScope?.kind === "general" && !current.businessScope.trialQuoteOnly && execution.effectiveMemberId && !execution.error && !execution.isSwitching && <ChatPublicSearch key={JSON.stringify([scope, authorizationKey, id])} scope={scope} id={id} member={execution.effectiveMemberId} canUse={canUse && !current.Archived} />}
    {!current.businessScope?.trialQuoteOnly && !current.Archived && canUse && usingTextSkill ? <Card className={styles.composer}>
      <h2>{textSkill?.name || "使用个人文字技能"}</h2>
      {messageReceiptSummary}
      <label className={styles.promptLabel}>要处理的文字<Textarea ref={textSkillInput} rows={5} value={pendingMessage?.body.content ?? content} disabled={Boolean(pendingMessage) || pending || !draftHydrated} onChange={event=>updateConversationDraft(event.target.value)} /></label>
      {draftSaveError && <p role="status">{draftSaveError}</p>}
      <div className={styles.toolbar}>
        <Button disabled={reviewLocked || pending || imageDraftLocked || !draftHydrated || messageChecked!==messageStorageKey || Boolean(awaitingReceipt && !canCheckMessage) || Boolean(draftSaveError) && !pendingMessage || !pendingMessage && (!canChooseTextSkill || !content.trim())} onClick={()=>void send()}>{pending ? "处理中…" : pendingMessage ? "核对原消息" : "发送消息"}</Button>
        {retryOriginalMessage}
        {!pendingMessage && <Button type="button" variant="ghost" onClick={()=>setTextSkill(undefined)}>取消选用</Button>}
      </div>
    </Card> : null}
    {replying?<Card data-input className={styles.composer}>
      <div ref={setReplySlot} className="min-w-0 empty:hidden"/>
      <Button size="sm" variant="ghost" className="w-fit" onClick={()=>setProductReply(undefined)}>返回普通聊天</Button>
    </Card>:current.businessScope?.trialQuoteOnly || !current.Archived && canUse && (usingTextSkill || showGeneralAuthoring) ? null : !current.Archived && canUse && (plainAvailable || goalOffer || goalUnavailable || (generalCompose||retainedCommercePreferred)&&current.businessScope?.kind==="general" || retainedOrdinaryDraft || conversationImages.available || conversationImages.recoveryBlocked || conversationImages.pictures.length>0 || canPlan || directContentAvailable || nativeSellingPointsAvailable || nativeDescriptionAvailable || nativeAcquisitionTitleAvailable || pilotOffer || pendingMessage || creatorSelected || canChatTurn || canRoute && current.businessScope?.kind === "general") ? <Card data-input={docked||undefined} className={styles.composer}><h2>{ordinaryView||(conversationImages.available||canRoute) && current.businessScope?.kind === "general" && !subject?"向硕米提问":contentTasks?"讨论内容任务":"讨论标题建议"}</h2><p>{ordinaryView?"描述你的问题或经营目标。":contentTasks?"选择商品和要生成的内容，确认方案后开始生成。":"选择原标题任务对象，确认方案后启动标题 Agent。"}</p>
      {!plainAvailable&&!docked&&contentTasks&&!pendingMessage&&conversationStore.choice?.kind==="store"&&!subject?<p>暂不支持直接查询所选店铺；选择商品后可继续商品任务。</p>:null}
      {!docked&&taskSelection}
      {recoveredScope&&<div className="flex flex-wrap items-center gap-2 text-sm">
        <span role="status">原请求只改{recoveredScope}。{pendingMessage?"重试将核实原请求。":"如需继续修改，请从原商品建议重新选择。"}</span>
        {!pendingMessage&&<Button type="button" variant="ghost" disabled={resourcesLocked} onClick={()=>selectSubject(null)}>取消续改</Button>}
      </div>}
      {returnUnavailable&&!recoveredScope&&<p role="alert">原来的生成方式已不可用。草稿已保留，请重新选择商品和要修改的内容。</p>}
      {!docked&&subject&&subject===intakeSuggestion?.subject&&selectedProductName&&
        <p role="status">{selectedProductName} · 版本 {subject.catalogVersion} · {contentSelectionLabel(parameters)}</p>}
      {scopedRevision&&<div className="flex flex-wrap items-center gap-2 text-sm">
        <span>只改{scopedRevision.label}，其他内容保持原样。</span>
        <Button type="button" variant="ghost" disabled={resourcesLocked} onClick={()=>selectSubject(null)}>取消续改</Button>
      </div>}
      {countExpired && <div className={styles.contextControls}>
        <p role="alert">可用的文案功能已变化，请重新确认卖点条数或调整所选字段。</p>
        <Button type="button" variant="ghost" onClick={()=>setCombinedCount(undefined)}>不指定条数</Button>
      </div>}
      {canSpecifySellingPoints ? (
        <div className={styles.contextControls}>
        <label className={styles.promptLabel}>
          {scopedRevision ? "卖点条数（沿用已采用版本）" : requiresSellingPointsCount ? "卖点条数（必填）" : "卖点条数（选填）"}
          <Input id="chat-selling-point-count" type="text" inputMode="numeric" required={requiresSellingPointsCount}
            placeholder={requiresSellingPointsCount ? "填写大于 0 的整数" : undefined}
            value={chosenCount} disabled={!!scopedRevision || !!recoveredScope || pending || Boolean(pendingMessage) || projectAvailable && awaitingConfirm ||
              combinedSelection && (!countEligible || !countChecked)}
            onChange={event => changeSellingPointsCount(event.target.value)} />
        </label>
        {hint && <Button type="button" variant="outline" disabled={pending || awaitingConfirm}
          onClick={() => changeSellingPointsCount(hint, content)}>填入 {hint} 条卖点</Button>}
        </div>
      ) : null}
      {!contentTasks&&canPlan?<div className={styles.formGrid}><fieldset disabled={pending||Boolean(pendingMessage)}><legend>选择商品</legend><CollectionPicker authorizationKey={authorizationKey} scope={scope} kind="product" disabled={pending||Boolean(pendingMessage)} isEligible={item=>item.source.kind==="acquisition"&&isAcquisitionUUID(item.source.operationId??"")} emptyMessage="当前页没有可用于标题任务的采集商品。" onSelect={item=>{setOperationId(item.source.operationId??"");setSelectedProductName(item.title||"未命名商品")}}/>{operationId?<p>已选择：{selectedProductName||"已保存商品"}</p>:<p>请选择已保存的采集商品。</p>}</fieldset>
        <label>目标平台<Select disabled={Boolean(pendingMessage)} value={platform} onChange={e => setPlatform(e.target.value as typeof platform)}><option value="shein">SHEIN</option><option value="temu">Temu</option><option value="amazon">Amazon</option></Select></label></div>:null}
      <label className={styles.promptLabel}><span className={docked?styles.visuallyHidden:undefined}>需求</span><Textarea ref={composerInput}
        onKeyDown={event=>{
          if(organizePhotos&&event.key==="Enter"&&!event.shiftKey&&!event.nativeEvent.isComposing&&event.keyCode!==229&&!organizeLocked){
            event.preventDefault();void organizeProduct();return;
          }
          if(plainInput && event.key==="Enter" && !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode!==229){
            event.preventDefault();
            if(!messageSendDisabled&&!event.repeat)void send();
          }
        }} disabled={organizePhotos&&pending||Boolean(pendingMessage)||Boolean(conversationImages.pending)||conversationImages.recoveryBlocked||conversationImages.busy||!draftHydrated||projectAvailable&&awaitingConfirm} rows={docked&&!welcome?1:4} value={conversationImages.pending?.content??content}
        onPaste={privateInput?conversationImages.paste:event=>{
          if(event.clipboardData.files.length){event.preventDefault();if(canAddPhotos&&docked&&!pending)photos.addReferences(event.clipboardData.files)}
        }}
        onDrop={privateInput?conversationImages.drop:event=>{
          if(event.dataTransfer.files.length){event.preventDefault();if(canAddPhotos&&docked&&!pending)photos.addReferences(event.dataTransfer.files)}
        }}
        onDragOver={event=>{if(event.dataTransfer.types.includes("Files"))event.preventDefault()}} onChange={event => {
          const text = event.target.value;
          updateConversationDraft(text);
          if (combinedCount?.suggestedFor !== undefined && !countExpired && combinedCount.suggestedFor !== text) {
            setCombinedCount(undefined);
          }
          if (canSuggestCount && subject) {
            const count = pointCountHint(text);
            if (count) setPointHint({text,count,member:execution.effectiveMemberId,subject,fields:parameters});
          }
        }} placeholder={organizePhotos?"写下已有的商品资料，发送后我来整理":docked&&!subject?subjectRequired&&canReadProducts?"从「资源与能力」选择商品后，描述你的需求":"向硕米提问，或描述你想完成的任务":contentTasks?"例如：请根据已保存资料，将描述和卖点整理成英文。":"例如：请优化这个商品的标题，突出已有证据支持的卖点。"} /></label>{draftSaveError ? <p role="status">{draftSaveError}</p> : null}
      {!docked&&<details className={styles.optionalContext} open={contextExpanded} onToggle={event => setContextExpanded(event.currentTarget.open)}><summary>模板与知识库（可选）</summary>
        <ChatContextPicker scope={scope} authorizationKey={authorizationKey} agentId={contentTasks?"product.content.agent":"product.title.agent"} target={contentTasks?"product":platform} enabled={contextExpanded||Boolean(templateId)||Boolean(knowledgeBaseId)} disabled={pending||Boolean(pendingMessage)} templateId={templateId} templateRevision={templateRevision} knowledgeBaseId={knowledgeBaseId} onTemplate={(id,revision)=>{invalidateProposal();setTemplateId(id);setTemplateRevision(revision)}} onKnowledge={value=>{invalidateProposal();setKnowledgeBaseId(value);}} onReady={setContextReady}/></details>}
      {offerRecentHistory ? <p role="status">你可以只用最近的对话继续规划。较早的消息仍可查看。</p> : null}
      {productHistoryOffer ? <div className="grid gap-2">
        <p role="status">
          {productHistoryOnlyCurrent ? "这次只使用当前填写的需求。" : productHistoryFirstMessage ?
            <>这次只使用选中消息之后的对话，包含该条消息。<Link href="#product-history-start">查看本次使用的第一条消息</Link>。</> :
            <>请先在<Link href="#product-history-messages">会话消息</Link>中加载更早消息，查看本次使用的起点。</>}
          确认前，请把仍适用的限制补到本次需求。
        </p>
        <Button type="button" variant="outline" className="justify-self-start" disabled={pending} onClick={() => {
          setProductHistoryPreview(undefined);
          setError("");
          composerInput.current?.focus();
        }}>改用完整对话</Button>
      </div> : null}
      <GoalControls plainInput={plainInput} plainAvailable={plainAvailable} goalOffer={goalOffer} goalUnavailable={goalUnavailable} goalNeedsModelRefresh={goalUnavailable&&newest?.commerceGoalNeedsModelRefresh===true}
        goalFresh={goalFresh} goalCanPrepare={prepareGoal}/>
      {pendingRecentHistory ? messageReceiptSummary : pendingMessage && !(pendingPlain && pending) ? <p>{pendingPlain ? "核对只会查看上次的回复，不会再次发送。" : "上次消息结果待确认，暂时不能修改；重试时系统会先核实，尚未开始的请求可能在准备就绪后发送。"}</p> : null}
      {retainedOrdinaryDraft&&<div><p role="status">首条消息还没发出。文字已保留，可以继续编辑；模型可用后再发送。</p><ModelServicesLink category="text"/></div>}
      {!retainedOrdinaryDraft&&docked&&subjectRequired&&!subject&&content.trim()&&!photosBusy&&!conversationImages.pictures.length&&!conversationImages.pending&&
        <p role="status">{canReadProducts?"请先从「资源与能力」选择商品，再发送需求。":"需要查看商品的权限才能选择商品并发送需求。"}</p>}
      {imageQuestionTooLong&&<p role="status">{imageQuestionLengthNotice}</p>}
      <div className={styles.toolbar}>
      {docked&&controls}
      <ChatImagePicker label={canSaveIntake?"看图提问":undefined} draft={conversationImages} disabled={photosBusy||pending||Boolean(pendingMessage)||Boolean(conversationImages.pending)}/>
      {docked&&(plainInput||retainedOrdinaryDraft)&&!pendingMessage&&!organizePhotos&&<div className={styles.voiceControl}>
       <ChatVoiceInput identity={JSON.stringify([scope.userId,scope.organizationId,authorizationKey,id])}
        disabled={!execution.effectiveMemberId||!!execution.error||execution.isSwitching||pending||!draftHydrated||imageDraftLocked||photosBusy||reviewLocked}
        onText={text=>putVoiceText(composerInput.current,text,value=>updateConversationDraft(value,true))} onActiveChange={setDetailVoiceActive}/>
      </div>}
      {organizePhotos?<Button disabled={organizeLocked} className={styles.send} title="发送并整理商品" aria-label="发送并整理商品" onClick={()=>void organizeProduct()}><ArrowUp aria-hidden/></Button>:
       (conversationImages.pictures.length>0||conversationImages.pending)&&!pendingMessage?
        <>
          <Button className={simpleSend?styles.send:undefined} title={simpleSend?"发送消息":undefined} disabled={reviewLocked||pending||imageActionLocked||(!conversationImages.pending&&(!content.trim()||imageQuestionTooLong||!conversationImages.available))} onClick={()=>void send()}>{pending?"处理中…":conversationImages.pending?"核实原图片提问":simpleSend?<><span className={styles.visuallyHidden}>发送消息</span><ArrowUp aria-hidden/></>:"发送消息"}</Button>
          {conversationImages.canContinue&&<>
            <p role="status">继续会沿用原问题和原图，可能补传图片、首次调用模型并产生费用。</p>
            <Button disabled={reviewLocked||pending||imageActionLocked} onClick={()=>void send(false,false,undefined,false,false,true)}>继续处理原图片提问</Button>
          </>}
        </>:
        pendingPlain || pendingRecentHistory?<ChatMessageActions kind="pending" available={canUse}>{baseMessageSend}{retryOriginalMessage}</ChatMessageActions>:baseMessageSend}
        {organizePhotos&&retryOriginalMessage}
        {intakeCopy&&!pendingMessage&&(selectedTaskStore||plannedIntake)&&<p className="text-sm text-muted-foreground">
          {selectedTaskStore?"所选店铺仅用于刊登。":""}
          {plannedIntake?"使用当前模型规划文案，确认方案后再生成。":""}
        </p>}
        {showDirectContentAction ? (
          <Button type="button" variant="outline" disabled={messageSendDisabled}
            onClick={() => void send(false, false, undefined, true)}>{titleOnly ? "直接准备标题方案" : "直接准备内容方案"}</Button>
        ) : null}
        {!scopedRevision && pilotOffer && !pendingMessage && !conversationImages.pictures.length && !conversationImages.pending ? <>
          <Button variant="outline" disabled={photosBusy||reviewLocked || !canSendPilot || pending || !draftHydrated || !content.trim() || messageChecked !== messageStorageKey || Boolean(messageRecoveryError || draftSaveError)}
            onClick={() => void send(true)}>用千问试写短描述</Button>
          <span>选择一件自有商品并仅勾选商品描述。规划和生成合计最多预留 {pilotOffer.maximumMicropoints / 1_000_000} AI 点，按实际用量结算。</span>
        </> : null}
        </div>
        {!docked&&<span className={styles.billing}>{modelUsageNotice}</span>}</Card> : current.Archived ? <ConsoleState kind="unavailable" title="会话已归档">已保存的任务仍可从任务中心查看。</ConsoleState> :
      <>{inListing && canUse && !current.Archived ? null : <ConsoleState kind="unavailable" title={canWorkOnProducts ? "智能对话暂不可用" : "只读会话"}><p>{canWorkOnProducts ? canSaveIntake ? "仍可在本会话添加自有商品，填写资料并保存。" : "仍可在本会话核对商品刊登资料。" : canUse ? planningStatus(planningReadiness, !!execution.marketResearchAvailable && !!projectAvailable && execution.permissions.includes("workbench.project.read") && execution.permissions.includes("workbench.collection.read")) : "当前企业没有发送或确认权限，可查看已有对话和提案。"}</p>{canUse&&!canPlan&&<ModelServicesLink category="text"/>}</ConsoleState>}{content ? <label className={styles.promptLabel}>保留的需求<Textarea rows={4} value={content} readOnly /></label> : null}</>}
    {showWelcomeExamples&&<ChatPromptExamples onExample={prompt=>{
      updateConversationDraft(prompt);
      composerInput.current?.focus();
    }}/>}
    {!draftHydrated && draftSaveError ? <Button type="button" variant="outline" onClick={()=>setDraftRetry(value=>value+1)}>重新读取草稿</Button> : null}
    {deferredDraft ? <Card className={styles.composer}><h2>另有保留的需求</h2><p>{deferredDraft.text}</p><Button type="button" variant="outline" disabled={pending || !!pendingMessage || hasRecoveredRevision || !!content.trim() || !canUse || !canPlan && !(canRoute && current.businessScope?.kind === "general")} onClick={()=>{try{const existing=readLocalDraft(sessionStorage.getItem(conversationDraftKey(scope,id)));if(!existing || existing.id!==deferredDraft.id)throw new Error("draft changed");const prior=activeDraft.current;if(prior?.slot==="resolved"){const old=readLocalDraft(sessionStorage.getItem(resolvedDraftKey(scope,id)));if(old?.id===prior.id && old.text==="")sessionStorage.removeItem(resolvedDraftKey(scope,id));}activeDraft.current={id:existing.id,slot:"handoff"};setContent(existing.text);setClarifySkillPurpose(!!existing.clarifySkillPurpose);setCreatorSelected(!!existing.clarifySkillPurpose);setRevisionContext(existing.skillRevision);setHasRecoveredRevision(Boolean(existing.skillRevision));setDeferredDraft(null);}catch{setDraftSaveError("无法读取保留的需求，请检查浏览器存储。");}}}>使用保留的需求</Button></Card> : null}
    </>}
    </div>
  </div>;
}

function ProposalCard({ confirming, proposal, canUse, titleReadiness, disabled, confirmedTaskId, recovering, missing, onContinue, projectTask, inlineTitleAction, onConfirm }: { confirming:boolean; proposal: AIProposal; canUse: boolean; titleReadiness: "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE"; disabled: boolean; confirmedTaskId?: string; recovering?:boolean; missing?:boolean; onContinue?:()=>void; projectTask?:boolean; inlineTitleAction?:boolean; onConfirm: () => void }) {
  const execution=useWorkbenchContext();
  const content=proposal.kind==="product.content.localize";
  const readiness=proposal.shortDescriptionPilot?"AVAILABLE":content?(execution.aiWorkbenchExecutionKind===proposal.kind?execution.aiWorkbenchExecutionReadiness:"UNAVAILABLE"):titleReadiness;
  const ready=content?proposal.executionProfileReady:proposal.titleProfileReady;
  const trialState = proposal.contentVerificationState;
  const titleUnavailable = proposal.modeUnavailableReason === "TITLE_GENERATION_UNAVAILABLE" ||
    proposal.modeUnavailableReason === "PLANNING_FORMAT_RETIRED";
  const goalPreviewLength = 80;
  const requirements = proposal.userRequirements;
  const sellingPointsGoal = proposal.sellingPointsCount === undefined ? [] : Array.from(requirements?.join("\n") ?? proposal.goalSummary);
  const goalText = requirements?.map((requirement, index) => <p key={index}>{requirement}</p>) ?? <p>{proposal.goalSummary}</p>;
  return <Card className={styles.proposal}><div className={styles.proposalHead}><span>{confirmedTaskId?projectTask?"任务已提交":"已确认的执行方案":"待确认的执行方案"}</span><strong>{content?"商品内容建议":"标题建议"}</strong></div>
    {sellingPointsGoal.length > goalPreviewLength ? <details className={styles.goalDetails}>
      <summary>
        <span className={styles.goalPreview}>{sellingPointsGoal.slice(0, goalPreviewLength).join("").trimEnd()}…</span>
        <span>{requirements ? "查看完整要求" : "查看完整规划"}</span>
      </summary>
      {goalText}
    </details> : requirements ? <div className={styles.goalDetails}>{goalText}</div> : goalText}
    <dl><dt>企业</dt><dd>当前企业</dd>{proposal.businessScope ? <><dt>工作范围</dt><dd>{scopeLabel(proposal.businessScope)}</dd></> : null}{proposal.selectedStoreName!==undefined?<><dt>本次店铺</dt><dd>{proposal.selectedStoreName||"未选择"}</dd></>:null}<dt>商品</dt><dd>{!proposal.detailsAvailable ? "当前无权查看" : proposal.taskSelection?.subject.kind==="own_product" ? <Link href={`/workbench/data/mine/own/${proposal.taskSelection.subject.id}`}>查看所选商品</Link> : proposal.operationId ? <Link href={`/workbench/supply/acquisition/operation/${proposal.operationId}`}>查看所选商品</Link> : "已选择商品"}</dd>
      {content?<>{!projectTask?<><dt>任务对象</dt><dd>{proposal.taskSelection?`${proposal.taskSelection.subject.kind==="own_product"?"自有商品":"源商品"} · 版本 ${proposal.taskSelection.subject.catalogVersion}`:"不可用"}</dd></>:null}<dt>语言与字段</dt><dd>{proposal.taskSelection?contentSelectionLabel(proposal.taskSelection.parameters):"不可用"}</dd></>:<><dt>目标平台</dt><dd>{proposal.targetPlatform ?? "不可用"}</dd></>}<dt>模板</dt><dd>{proposal.templateId ? "已选择" : "未选择"}</dd>
      <dt>知识库</dt><dd>{proposal.knowledgeBaseId ? "已选择" : "未选择"}</dd>
      {proposal.detailsAvailable && proposal.modelId ? <>
        <dt>执行模型</dt><dd className="break-all"><bdi>{proposal.providerId ? `${proposal.providerId} / ` : ""}{proposal.modelId}</bdi></dd>
        {!trialState && <><dt>费用归属</dt><dd>{executionBillingText(proposal.usageOnly ? "usage_only" : "platform_points")}</dd></>}
      </> : null}
      {proposal.sellingPointPosition!==undefined&&<><dt>修改范围</dt><dd>只改第 {proposal.sellingPointPosition} 条卖点，其他内容保持原样。</dd></>}
      {proposal.sellingPointsCount !== undefined && <><dt>卖点条数</dt><dd>{proposal.sellingPointsCount} 条卖点</dd></>}
      {(trialState==="quote_only"||trialState==="one_shot_ready")&&proposal.estimatedMicropoints&&proposal.maximumMicropoints?<><dt>历史预计费用</dt><dd>{formatMicropoints(proposal.estimatedMicropoints)} AI 点</dd><dt>历史费用上限</dt><dd>{formatMicropoints(proposal.maximumMicropoints)} AI 点</dd></>:null}
      {proposal.detailsAvailable&&trialState!=="quote_only"&&trialState!=="one_shot_ready"&&
        (proposal.estimatedMicropoints&&proposal.maximumMicropoints||projectTask&&!proposal.usageOnly&&!proposal.maximumMicropoints&&proposal.maximumCostMicros!==undefined&&proposal.currency&&/^[A-Z]{3}$/.test(proposal.currency))?<><dt>执行详情</dt><dd><details><summary>查看执行详情</summary><dl>
          {proposal.estimatedMicropoints&&proposal.maximumMicropoints?<><dt>预计费用</dt><dd>{formatMicropoints(proposal.estimatedMicropoints)} AI 点</dd><dt>最高扣费</dt><dd>{formatMicropoints(proposal.maximumMicropoints)} AI 点</dd></>:null}
          {projectTask&&!proposal.usageOnly&&!proposal.maximumMicropoints&&proposal.maximumCostMicros!==undefined&&proposal.currency&&/^[A-Z]{3}$/.test(proposal.currency)?
            <><dt>任务费用上限</dt><dd>{new Intl.NumberFormat("zh-CN",{style:"currency",currency:proposal.currency,maximumFractionDigits:6}).format(proposal.maximumCostMicros/1_000_000)}</dd></>:null}
        </dl></details></dd></>:null}
      <dt>执行权限</dt><dd>{proposal.executionMode?`${executionModeLabels[proposal.executionMode]} · 版本 ${proposal.modeRevision}`:confirmedTaskId?"未提供权限记录":"权限模式不可用，请重新提出方案"}</dd><dt>结果处理</dt><dd>{proposal.executionMode?executionModeAdoptionText[proposal.executionMode]:confirmedTaskId?"查看原任务的处理记录":"原提案仍可查看，暂不能执行"}</dd></dl>
    {!confirmedTaskId && canUse && proposal.detailsAvailable && trialState ? <p>{({
      ready: "本次试用已核对，等待确认执行。",
      unavailable: "本次试用暂不能执行，已有方案仍可查看。",
      quote_only: "原试用记录可查看。如需生成，请从正常入口发起。",
      one_shot_ready: "原试用记录可查看。如需生成，请从正常入口发起。"
    })[trialState]}</p> : null}
    {!confirmedTaskId && canUse && proposal.detailsAvailable && !trialState && !titleUnavailable && readiness !== "AVAILABLE" ? <p>执行模型需要配置；当前方案暂不能确认。</p> : null}
    {!confirmedTaskId && canUse && proposal.detailsAvailable && !trialState && !titleUnavailable && readiness === "AVAILABLE" && !ready ? <p>提案的执行配置已变化，请重新提出方案。</p> : null}
    {!confirmedTaskId && canUse && proposal.detailsAvailable && !trialState && !proposal.executionAuthorized ? <p>{
      proposal.modeUnavailableReason === "EXECUTION_LIMITS_CHANGED" ? "任务执行上限已变化，请重新提出方案。" :
      proposal.modeUnavailableReason === "TITLE_GENERATION_UNAVAILABLE" ? "当前企业暂时无法生成标题，原方案仍可查看。" :
      proposal.modeUnavailableReason === "PLANNING_FORMAT_RETIRED" ? "此方案已停用。请在会话中重新提交标题需求。" :
      "需要当前企业的执行权限，已有方案仍可查看。"
    }</p> : null}
    {confirming && !confirmedTaskId ? <p role="status">正在确认任务…</p> : null}
    {confirmedTaskId ? inlineTitleAction?<ChatMessageActions kind="task" available={execution.permissions.includes("workbench.task.read")}>
      <Button asChild><Link href={`/workbench/ai/tasks/${confirmedTaskId}`} prefetch={false}>{projectTask?"查看任务":"查看已确认任务"}</Link></Button>
    </ChatMessageActions>:<Button asChild><Link href={`/workbench/ai/tasks/${confirmedTaskId}`} prefetch={false}>{projectTask?"查看任务":"查看已确认任务"}</Link></Button> :
      canUse && !trialState ? <Button disabled={disabled || !recovering&&(!proposal.detailsAvailable || readiness !== "AVAILABLE" || !ready || !proposal.executionAuthorized)} onClick={onConfirm}>{recovering?"核对原确认请求":"确认并创建任务"}</Button> : null}
    {recovering&&missing&&!confirmedTaskId&&canUse&&!trialState&&(
      onContinue&&proposal.detailsAvailable&&readiness==="AVAILABLE"&&ready&&proposal.executionAuthorized ? <>
        <p role="status">暂未查到原任务。继续会按上方方案创建任务，可能调用模型并产生费用。</p>
        <Button disabled={disabled} onClick={onContinue}>继续确认并创建原任务</Button>
      </> : <p role="status">暂未查到原任务，当前无法继续确认。请核对原方案和执行权限。</p>
    )}
  </Card>;
}
