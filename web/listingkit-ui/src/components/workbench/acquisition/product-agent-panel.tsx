"use client";
import {ImageAdvicePanel} from "./image-advice-panel";
import Link from "next/link";
import {useProductStart,useProductModelPreview,sameStart,type RetainedStart} from "./product-agent-start";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useSearchParams } from "next/navigation";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { requestProductAgent, ProductAgentError } from "@/lib/api/product-agent";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import type { ProductAgentResult, ProductAgentStart } from "@/lib/contracts/product-agent";
import { agentStartRequestSchema, contentAgentStartRequestSchema,ownContentStartRequestSchema,type OwnSourceSelection } from "@/lib/contracts/product-agent";
import { contentSelectionSchema, contentSelectionLabel, type ContentSelection } from "@/lib/contracts/content-selection";
import { ContentSelectionFields } from "../agents/content-selection-fields";
import {TitleAgentTemplates} from "./title-agent-templates";
import type {AgentTemplate} from "@/lib/contracts/agent-configuration";
import { TitleAgentConfirmation } from "./title-agent-confirmation";
import { executionModeViewSchema } from "@/lib/contracts/execution-mode";
import { useConfigurationRead } from "../agents/agent-configuration-hooks";
import { executionModeLabels } from "../agents/execution-mode-settings";
import { KnowledgeCitations } from "../task-center/knowledge-citations";
import {skillSelectionSchema,type SkillSelection} from "@/lib/contracts/skill";
import {SkillMethodSummary} from "../skills/skill-method-summary";
import {ScriptExecutionDetails, ScriptExecutionSummary} from "../skills/script-execution-summary";
const platformLabels: Record<string, string> = {
    product: "标准商品（不指定平台）", shein: "SHEIN", temu: "Temu", amazon: "Amazon",
};
const contentInputLimit = "所选资料超过商品内容生成上限。可减少本次引用的资料后再试。";
function awaitingReceipt(result:ProductAgentResult) {
    return result.phase==="running" || result.usageStatus==="unknown_reserved" ||
        ["usage_unknown","model_outcome_unknown","execution_outcome_unknown"].includes(result.stopReason??"");
}
const reasons: Record<string, string> = { execution_outcome_unknown:"执行结果待核实，请保留本次编号，勿重新生成。", content_input_limit: contentInputLimit, budget_steps: "已达到步骤上限", budget_model_calls: "已达到模型调用上限", budget_tokens: "剩余 token 预算不足", budget_cost: "剩余费用预算不足", budget_runtime: "已达到运行时限", usage_unknown: "用量尚未确认，预留额度仍保留", model_outcome_unknown: "模型结果尚未确认，请勿重新生成", unauthorized: "当前权限不可用", dependency_unavailable: "模型配置、计费策略或依赖尚未就绪", invalid_model_output: "模型输出格式无效", repair_limit: "两次修复后仍未通过校验", audit_unavailable: "调用记录保存失败", tool_error: "工具处理失败，请查看本次执行状态" };
const errors: Record<string, string> = { CONTENT_INPUT_TOO_LARGE: contentInputLimit, CONTENT_QUOTE_LIMIT: "本次预计费用超过任务预算，尚未开始生成。请由管理员核对预算后再试。", MANUAL_REVIEW_REQUIRED:"本次操作需要默认或只读模式，本次没有开始模型调用。",REQUEST_NOT_RETAINED:"原请求无法完整保留，本次未发送。", PRODUCT_AGENT_UNAVAILABLE: "当前企业尚未开放标题诊断，或文本模型配置尚未就绪。", OUTCOME_UNKNOWN: "请求结果尚未确认。请保留本次编号，读取当前结果，不要重新生成。", AGENT_CONFLICT: "运行状态已经变化，请读取当前结果。", CONFIGURATION_CHANGED:"模型、费用归属或执行配置已变化。",PRECONDITION_REQUIRED:"需要核对本次生成模型和费用归属。",AGENT_DEFINITION_UNAVAILABLE:"当前执行引用的智能体版本不可用，请核实当前版本与原运行状态。",AGENT_NOT_ENABLED:"当前企业智能体已停用，请由管理员重新启用。",TEMPLATE_ARCHIVED:"所选模板已归档，请核实当前结果和模板。",IDEMPOTENCY_CONFLICT:"本次编号已绑定其他配置，请保留编号并读取当前结果。", FORBIDDEN: "当前身份没有操作权限。", ORGANIZATION_ACCESS_REVOKED: "当前企业权限已撤销。", DEPENDENCY_UNAVAILABLE: "暂时无法读取结果，请稍后用同一编号查询。" };
const knowledgeStartErrors:Record<string,string>={KNOWLEDGE_CONTEXT_TOO_LARGE:"所选知识完整内容超过输入上限，本次未启动。请缩小知识范围后重新确认。",KNOWLEDGE_NOT_READY:"所选知识没有完整可读版本，本次未启动。",KNOWLEDGE_DISABLED:"所选知识已停用，本次未启动。",KNOWLEDGE_NOT_FOUND:"所选知识当前不可用，本次未启动。",KNOWLEDGE_FORBIDDEN:"当前身份无权读取所选知识，本次未启动。"};
export type StartIntent=ProductAgentStart;
function restoredStart(params:{get:(name:string)=>string|null},userId:string,organizationId:string,content:boolean,own=false):StartIntent|null {
    if(!isAcquisitionUUID(params.get("agent_key")??"")||params.get("agent_actor")!==userId||params.get("agent_org")!==organizationId)return null;
    const baseId=params.get("agent_knowledge_base");
    const templateId=params.get("agent_template"),revision=params.get("agent_template_version");
    let selection: unknown,method:unknown;
    const rawSkill=params.get("agent_skill");if(rawSkill){if(!content||rawSkill.length>1024)return null;try{method=skillSelectionSchema.parse(JSON.parse(rawSkill))}catch{return null}}
    if(content){const raw=params.get("agent_content");if(!raw||raw.length>2048)return null;try{selection=JSON.parse(raw)}catch{return null}}
    const parsed=(own?ownContentStartRequestSchema:content?contentAgentStartRequestSchema:agentStartRequestSchema).safeParse({expectedModeRevision:params.get("agent_mode_revision"),...(own?{ownSource:{catalogVersion:params.get("agent_own_version"),publicationId:params.get("agent_own_publication")}}:{}),...(templateId!==null||revision!==null?{templateSelection:{templateId,revision}}:{}),targetPlatform:params.get("agent_platform"),...(baseId!==null?{knowledgeSelection:{knowledgeBaseId:baseId}}:{}),...(content?{contentSelection:selection}:{}),...(method?{skillSelection:method}:{})});
    return parsed.success?parsed.data:null;
}
export type ImageTranslationEntry={language:string;storageKey?:string;original?:{key:string;start:StartIntent};persist:(key:string,start:StartIntent)=>void;reset?:()=>void;onReview:(id:string)=>void};
const intentParams=["agent_key","agent_platform","agent_knowledge_base","agent_actor","agent_org","agent_template","agent_template_version","agent_mode_revision","agent_kind","agent_content","agent_skill","agent_own_version","agent_own_publication"];
export function ProductAgentPanel({ enabled, knowledgeAvailable=false, operationId, productKey, catalogVersion,ownSource,initialSkill,lockInitialSkill,initialSkillReady=true,onRequestLocation,onAccessLost,imageTranslation }: {
    enabled: boolean;
    knowledgeAvailable?:boolean;
    operationId: string;
    productKey: string;
    catalogVersion: string;
    ownSource?:OwnSourceSelection;
    initialSkill?:SkillSelection;
    lockInitialSkill?:boolean;
    initialSkillReady?:boolean;
    onRequestLocation?:(path:string)=>void;
    onAccessLost?:(error:ProductAgentError)=>void;
    imageTranslation?:ImageTranslationEntry;
}) {
    const context = useWorkbenchContext();
    const params = useSearchParams();
    const [selectedKind,setKind]=useState<"title"|"content">(params.get("agent_kind")==="content"?"content":"title");
    const userId = context.user?.id, organizationId = context.effectiveOrganization?.id;
    const pending=useProductStart(userId??"",organizationId??"",operationId,imageTranslation?"translation":ownSource?"own":"acquisition");
    const linked=params.get("agent_key")??"";
    const original=!imageTranslation && pending.command && (!isAcquisitionUUID(linked)||linked===pending.command.key) ? pending.command : null;
    const kind=ownSource||imageTranslation?"content":original?("contentSelection" in original.input?"content":"title"):selectedKind;
    if(original&&!ownSource&&kind!==selectedKind)setKind(kind);
    if (!enabled)
        return <Card><h2>标题诊断</h2><p>当前环境尚未开放 Product Agent。</p></Card>;
    if (!userId || !organizationId || context.isSwitching || context.isLoading || context.error || context.blockingError || context.selectionRequired)
        return null;
    if(!imageTranslation&&!pending.ready&&!isAcquisitionUUID(linked))
        return <Card><p role="status">{pending.error?"无法读取原启动记录，已暂停新启动。请检查浏览器存储后重试。":"正在核对原启动记录。"}</p></Card>;
    return <ScopedAgentPanel onAccessLost={onAccessLost} pending={pending} key={JSON.stringify([userId,organizationId,operationId,productKey,kind,imageTranslation?.language,!!ownSource])} ownSource={ownSource} kind={kind} onKindChange={setKind} knowledgeAvailable={knowledgeAvailable} userId={userId} organizationId={organizationId} operationId={operationId} productKey={productKey} catalogVersion={catalogVersion} initialKey={imageTranslation?imageTranslation.original?.key??"":original?original.key:ownSource&&(params.get("agent_actor")!==userId||params.get("agent_org")!==organizationId)?"":params.get("agent_key")??""} initialSkill={initialSkill} lockInitialSkill={lockInitialSkill} initialSkillReady={initialSkillReady} onRequestLocation={onRequestLocation} imageTranslation={imageTranslation} initialStart={imageTranslation?imageTranslation.original?.start??null:original?.input??restoredStart(params,userId,organizationId,kind==="content",!!ownSource)}/>;
}
function ScopedAgentPanel({ pending,userId, organizationId, operationId, productKey, catalogVersion, initialKey,initialStart,knowledgeAvailable,kind,onKindChange,ownSource,initialSkill,lockInitialSkill,initialSkillReady=true,onRequestLocation,onAccessLost,imageTranslation }: {
    ownSource?:OwnSourceSelection;
    pending:ReturnType<typeof useProductStart>;
    kind:"title"|"content";onKindChange:(kind:"title"|"content")=>void;
    knowledgeAvailable:boolean;
    userId: string;
    organizationId: string;
    operationId: string;
    productKey: string;
    catalogVersion: string;
    initialKey: string;
    initialStart:StartIntent|null;
    initialSkill?:SkillSelection;
    lockInitialSkill?:boolean;
    initialSkillReady?:boolean;
    onRequestLocation?:(path:string)=>void;
    onAccessLost?:(error:ProductAgentError)=>void;
    imageTranslation?:ImageTranslationEntry;
}) {
    const context = useWorkbenchContext();
    const content=kind==="content",agentId=content?"product.content.agent":"product.title.agent";
    const [modeNonce,setModeNonce]=useState(0);
    const executionMode=useConfigurationRead({userId,organizationId},`execution-modes/registered_agent/${agentId}`,executionModeViewSchema,modeNonce);
    const [key, setKey] = useState(isAcquisitionUUID(initialKey) ? initialKey : "");
    // Public normalized command only; protected Knowledge payload and authority
    // stay with the server. Explicit replay never replaces an uncertain key.
    const [intent,setIntent]=useState<StartIntent|null>(initialStart);
    const authorizationKey=JSON.stringify([context.effectiveMemberId,[...context.roles].sort(),[...context.permissions].sort()]);
    const [authority,setAuthority]=useState({authorizationKey,generation:0});
    const generation=authority.authorizationKey===authorizationKey?authority.generation:authority.generation+1;
    const knowledgeReadable=context.permissions.includes("workbench.knowledge.read");
    const [result, setResult] = useState<ProductAgentResult | null>(null);
    // Keep only the immutable run binding when the visible projection expires.
    // A later read cannot bind a different run or unlock another start.
    const binding = useRef<Pick<ProductAgentResult,"runId"|"catalogVersion"|"publicationId"> | null>(null);
    const [proposal, setProposal] = useState("");
    const [feedback, setFeedback] = useState("");
    // A history key has no complete Start intent. Let its first verified result
    // establish the platform, then retain the known run's exact binding.
    const [platform, setPlatform] = useState<string>(initialStart?.targetPlatform??(isAcquisitionUUID(initialKey)?"":content?"product":""));
    const [selection,setSelection]=useState<ContentSelection>(initialStart&&"contentSelection" in initialStart?initialStart.contentSelection:imageTranslation?{targetLanguage:imageTranslation.language,title:true,sellingPoints:true}:ownSource?{targetLanguage:"zh-CN",title:true}:{targetLanguage:"",title:true,description:true,sellingPoints:true,seoKeywords:true});
    const [busy, setBusy] = useState(false);
    const [confirming,setConfirming]=useState(!!imageTranslation&&!initialKey);
    const [missing,setMissing]=useState<number>();
    const canStart=context.permissions.includes("local_agent.write") && context.permissions.includes("workbench.agent.use");
    const showConfirmation=confirming && canStart && !key && (!imageTranslation || executionMode.data?.mode==="default");
    const mode=executionMode.data?.subject.id===agentId ? executionMode.data : undefined;
    const modelPreview=useProductModelPreview({
        userId, organizationId, operationId, catalogVersion, generation, nonce:modeNonce, onAccessLost,
        input:showConfirmation && mode ? {
            targetPlatform:platform, expectedModeRevision:mode.revision,
            contentSelection:content ? selection : undefined, ownSource,
        } : undefined,
    });
    const retained=imageTranslation?null:pending.command;
    if(!key&&retained&&retained.key===initialKey){
        setKey(retained.key);setIntent(retained.input);setPlatform(retained.input.targetPlatform);setConfirming(false);
        if("contentSelection" in retained.input)setSelection(retained.input.contentSelection);
    }
    const bound=!!intent && (imageTranslation
        ? imageTranslation.original?.key===key && sameStart(imageTranslation.original.start,intent)
        : retained?.key===key && retained.productKey===productKey && sameStart(retained.input,intent));
    const retry=missing===generation && bound && canStart && initialSkillReady &&
        (!intent?.ownSource || sameStart(ownSource,intent.ownSource)) &&
        (!retained||retained.catalogVersion===catalogVersion) &&
        (!imageTranslation||executionMode.data?.mode==="default");
    const latest=useRef({canStart,retry,generation,ownSource,catalogVersion,imageTranslation});
    useLayoutEffect(()=>{latest.current={canStart,retry,generation,ownSource,catalogVersion,imageTranslation}});
    const [failure, setFailure] = useState("");
    const [reconfirmable,setReconfirmable]=useState(false);
    const [template,setTemplate]=useState<AgentTemplate|null>(null),[templateReady,setTemplateReady]=useState(!!imageTranslation);
    function withdrawResult() {
        setResult(null);
        setProposal("");
        setFeedback("");
        setMissing(undefined);
        setFailure("ACCESS_CHANGED");
        setReconfirmable(false);
    }
    if(authority.authorizationKey!==authorizationKey) {
        setAuthority({authorizationKey,generation});
        if(key)withdrawResult();
        // The new member needs a fresh selector and confirmation. Already
        // dispatched starts keep their original command and recovery key.
        if(!key&&!imageTranslation) {
            setConfirming(false);
            setTemplate(null);
            setTemplateReady(false);
        }
    }
    const active = useRef(true), inFlight = useRef(false), abort = useRef<AbortController | null>(null);
    useLayoutEffect(() => { active.current = true; return () => { active.current = false; abort.current?.abort(); }; }, [generation]);
    useEffect(() => context.registerOrganizationSwitchGuard(() => !inFlight.current), [context]);
    async function requestRun(action: "start" | "read" | "resume" | "review", requestKey: string, signal: AbortSignal, start?: StartIntent | null) {
        const next = await requestProductAgent(action, operationId, requestKey, {userId, organizationId}, signal, {
            kind, own:!!ownSource, start, revision:result?.revision, feedback,
        });
        // All result reads, including knowledge rechecks, stay bound to this run.
        const original = binding.current;
        if (!("proposalId" in next) && (next.productKey !== productKey || platform && next.targetPlatform !== platform ||
            original && (next.runId !== original.runId || next.catalogVersion !== original.catalogVersion || next.publicationId !== original.publicationId)))
            throw new ProductAgentError("AGENT_CONFLICT");
        return next;
    }
    async function execute(action:"start"|"read"|"resume"|"review",knowledgeBaseId?:string,method?:SkillSelection) {
        if(inFlight.current || !active.current || latest.current.generation!==generation)return;
        if(action!=="read" && !latest.current.canStart)return;
        if(action!=="start")return dispatch(action);
        const lockName=imageTranslation?.storageKey??pending.storageKey;
        if(!canStart || (key&&!retry) || !navigator.locks){setFailure("REQUEST_NOT_RETAINED");return}
        inFlight.current=true;
        setBusy(true);
        try {
            await navigator.locks.request(lockName,{ifAvailable:true},async lock=>{
                const current=latest.current;
                if(!active.current)return;
                if(!lock || !current.canStart || current.generation!==generation || current.catalogVersion!==catalogVersion ||
                    !sameStart(current.ownSource,ownSource) || (key&&!current.retry) ||
                    !sameStart(imageTranslation?.original,current.imageTranslation?.original) ||
                    (!imageTranslation&&!sameStart(pending.read(),key?retained:null)))throw new Error("Start changed");
                await dispatch(action,knowledgeBaseId,method);
            });
        }catch{
            if(active.current)setFailure("REQUEST_NOT_RETAINED");
        }finally{
            inFlight.current=false;
            if(active.current)setBusy(false);
        }
    }
    async function dispatch(action: "start" | "read" | "resume" | "review",knowledgeBaseId?:string,method?:SkillSelection) {
        const start:StartIntent|null|undefined=action==="start"?intent??(ownSource?ownContentStartRequestSchema:content?contentAgentStartRequestSchema:agentStartRequestSchema).safeParse({expectedModeRevision:mode?.revision,expectedModelDigest:modelPreview?.digest,targetPlatform:platform,...(imageTranslation?{manualReviewOnly:true}:{}),...(ownSource?{ownSource}:{}),...(template?{templateSelection:{templateId:template.templateId,revision:template.version}}:{}),...(knowledgeBaseId?{knowledgeSelection:{knowledgeBaseId}}:{}),...(content?{contentSelection:selection}:{}),...(method?{skillSelection:method}:{})}).data:null;
        if (!active.current || action === "start" && !start)
            return;
        const freshStart=action==="start"&&!key;
        if(freshStart && (!templateReady || !modelPreview))return;
        const requestKey = key || crypto.randomUUID();
        let saved:RetainedStart|null=retained?.key===requestKey && bound?retained:null;
        if(start){
            if(imageTranslation)imageTranslation.persist(requestKey,start);
            else{
                saved={key:requestKey,input:start,productKey,catalogVersion};
                pending.persist(saved);
            }
        }
        setMissing(undefined);
        function release(){
            if(!saved)return;
            try{pending.clear(saved)}catch{/* Never remove another tab's newer request. */}
        }

        if (!key) {
            setKey(requestKey);
            if(imageTranslation){setIntent(start??null)}else{
            const url = new URL(window.location.href);
            url.searchParams.set("agent_key", requestKey);
            url.searchParams.set("agent_kind",kind);
            if(start){
                setIntent(start);url.searchParams.set("agent_platform",start.targetPlatform);
                url.searchParams.set("agent_mode_revision",start.expectedModeRevision);
                url.searchParams.set("agent_actor",userId);url.searchParams.set("agent_org",organizationId);
                url.searchParams.delete("agent_template");url.searchParams.delete("agent_template_version");
                if(start.templateSelection){url.searchParams.set("agent_template",start.templateSelection.templateId);url.searchParams.set("agent_template_version",start.templateSelection.revision)}
                url.searchParams.delete("agent_knowledge_base");
                if(start.knowledgeSelection)url.searchParams.set("agent_knowledge_base",start.knowledgeSelection.knowledgeBaseId);
                url.searchParams.delete("agent_skill");if("skillSelection" in start&&start.skillSelection)url.searchParams.set("agent_skill",JSON.stringify(start.skillSelection));
                url.searchParams.delete("agent_content");if("contentSelection" in start)url.searchParams.set("agent_content",JSON.stringify(start.contentSelection));
                if(start.ownSource){url.searchParams.set("agent_own_version",start.ownSource.catalogVersion);url.searchParams.set("agent_own_publication",start.ownSource.publicationId)}
            }
            window.history.replaceState(null, "", url);
            }
        }
        if(action==="start"&&onRequestLocation){try{onRequestLocation(window.location.pathname+window.location.search)}catch{setFailure("REQUEST_NOT_RETAINED");return}}
        const controller = new AbortController();
        abort.current = controller;
        inFlight.current = true;
        setBusy(true);
        setFailure("");
        setReconfirmable(false);
        try {
            const next = await requestRun(action,requestKey,controller.signal,start??(action==="read"?intent:null));
            if (!active.current || controller.signal.aborted || latest.current.generation!==generation)
                return;
            if (!latest.current.canStart) { withdrawResult(); return; }
            if ("proposalId" in next) {
                setProposal(next.proposalId);
                imageTranslation?.onReview(next.proposalId);
                return;
            }
            if(!awaitingReceipt(next))release();
            setPlatform(next.targetPlatform);
            if(next.reviewId){setProposal(next.reviewId);imageTranslation?.onReview(next.reviewId)}
            binding.current = {runId:next.runId,catalogVersion:next.catalogVersion,publicationId:next.publicationId};
            setResult(next);
        }
        catch (error) {
            if (active.current && !controller.signal.aborted && latest.current.generation===generation) {
                // A denied Skill or Knowledge selection on Start has its own
                // recovery path. It does not revoke access to the product.
                if (error instanceof ProductAgentError && error.accessLost &&
                    (error.contextLost || !(action==="start" && (error.code==="SKILL_FORBIDDEN" || error.code==="KNOWLEDGE_FORBIDDEN")))) {
                    withdrawResult();
                    onAccessLost?.(error);
                    return;
                }
                if(action==="read" && error instanceof ProductAgentError && error.code==="AGENT_RUN_NOT_FOUND" && !binding.current){
                    setMissing(generation);return;
                }
                setFailure(error instanceof ProductAgentError ? error.code : "OUTCOME_UNKNOWN");
                const rejected=action==="start"&&!result&&error instanceof ProductAgentError&&["CONFIGURATION_CHANGED","PRECONDITION_REQUIRED","TEMPLATE_ARCHIVED","AGENT_NOT_ENABLED","AGENT_DEFINITION_UNAVAILABLE","SKILL_NOT_ENABLED","SKILL_FORBIDDEN","SKILL_NOT_FOUND","SKILL_IDEMPOTENCY_CONFLICT","MANUAL_REVIEW_REQUIRED","CONTENT_INPUT_TOO_LARGE","CONTENT_QUOTE_LIMIT"].includes(error.code);
                setReconfirmable(rejected);
                if(rejected)release();
                if(freshStart&&error instanceof ProductAgentError&&knowledgeStartErrors[error.code]){
                    release();setKey("");setIntent(null);const url=new URL(window.location.href);for(const name of intentParams)url.searchParams.delete(name);window.history.replaceState(null,"",url);
                }
            }
        }
        finally {
            inFlight.current = false;
            if (active.current)
                setBusy(false);
        }
    }
    const busyNotice = busy && <p role="status">正在处理，请保持页面打开。离开页面可能使已发送的调用结果未知；返回后请用本次编号读取，勿重新生成。</p>;
    const failureNotice = failure && <p role="alert">{failure==="ACCESS_CHANGED"?"原结果和关联知识当前不可用，请核对登录身份和权限后重新读取。":reconfirmable&&(failure==="CONTENT_INPUT_TOO_LARGE"||failure==="CONTENT_QUOTE_LIMIT")?errors[failure]:reconfirmable?`${errors[failure]??"所选技能准入已变化。"} 本次未领取执行。请明确重新确认配置，再使用新编号生成。`:key&&knowledgeStartErrors[failure]?"知识当前不可用，已保留原编号；已有运行结果尚需核实，请勿换编号重新生成。":key&&failure==="CONTENT_INPUT_TOO_LARGE"?"所选资料超过商品内容生成上限。请先用本次编号查看已有结果。":knowledgeStartErrors[failure] ?? errors[failure] ?? "请求未完成，请核对当前身份和企业。"}</p>;
    const reviewAction = result?.canSubmitReview && !proposal && <Button disabled={busy} onClick={() => void execute("review")}>{result.executionMode==="read_only"?"保存内容建议":"提交人工审核"}</Button>;
    const proposalLink = proposal && <Button asChild variant="outline"><Link href={`/workbench/ai/tasks/pending/other?proposal_id=${proposal}`}>{content?"打开内容建议":"打开标题审核"}</Link></Button>;
    const resumeForm = result?.phase === "interrupted" && result.canResume === true && <>
        <label htmlFor="agent-feedback">补充说明</label>
        <Input id="agent-feedback" value={feedback} onChange={e => setFeedback(e.target.value)} disabled={busy}/>
        <Button disabled={busy || !feedback.trim()} onClick={() => void execute("resume")}>继续本次诊断</Button>
    </>;
    const knowledgeCitations = result && !busy && <KnowledgeCitations key={JSON.stringify([key,generation,result.revision])} read={async signal => {
        const fresh = await requestRun("read",key,signal).catch(error => {
            if (active.current && !signal.aborted && latest.current.generation===generation && error instanceof ProductAgentError && error.accessLost) {
                withdrawResult();
                onAccessLost?.(error);
            }
            throw error;
        });
        if ("proposalId" in fresh || fresh.revision !== result.revision) return;
        return fresh.knowledge;
    }} knowledge={result.knowledge&&!knowledgeReadable?{status:"unavailable",originAgentRunId:result.knowledge.originAgentRunId,citations:[]}:result.knowledge}/>;
    const stopReason = result?.stopReason ? reasons[result.stopReason] ?? "本次运行已停止" : undefined;
    const unresolved = result?.unresolved?.length ? <ul>{result.unresolved.map((item, index) => <li key={index}>{item}</li>)}</ul> : null;
    const steps = result && <ol>{result.steps.map(step => <li key={step.step}>{step.step}：{step.tool || "文本模型"} · {step.callId}</li>)}</ol>;
    const usage = result && !awaitingReceipt(result) && result.usageStatus === "observed"
        ? `已记录用量 ${result.tokens} tokens`
        : "本次用量尚未确认。";

    if (ownSource && !imageTranslation && result) {
        const receipt = "scriptReceipt" in result ? result.scriptReceipt : undefined;
        const title = result.candidate.Changes?.find(change => change.Field === "title");
        const nextStep = awaitingReceipt(result) ? "本次执行结果或用量待核实，请重新查看本次结果。" : result.policyAdoption ? "已按企业规则采用。"
            : proposal ? "可打开建议查看处理记录。"
                : result.canSubmitReview ? (result.executionMode === "read_only" ? "可保存为内容建议。" : "可提交人工审核，审核后再采用。")
                    : result.phase === "running" ? "本次结果尚未确认，请重新查看本次结果。"
                        : result.phase === "interrupted" ? "本次处理需要补充说明。"
                            : "当前建议暂不能采用。";
        return <Card className="space-y-4 p-5">
            <h2 className="text-lg font-semibold">标题建议结果</h2>
            {receipt ? <ScriptExecutionSummary receipt={receipt} before={"scriptOriginalTitle" in result ? result.scriptOriginalTitle : undefined} after={title?.Value} titleNextStep={nextStep}/>
                : <div className="space-y-3">
                    <p role="status" className="text-sm">{nextStep}</p>
                    {title && <dl className="space-y-1 rounded-lg border border-border bg-muted p-3">
                        <dt className="text-sm text-muted-foreground">标题建议</dt>
                        <dd className="whitespace-pre-wrap font-medium [overflow-wrap:anywhere]">{title.Value}</dd>
                    </dl>}
                </div>}
            {stopReason && (receipt === undefined || result.stopReason !== "tool_error") && <p className="text-sm">{stopReason}</p>}
            {unresolved}
            {resumeForm}
            <div className="flex flex-wrap items-center gap-2">
                {reviewAction}
                {proposalLink}
                <Button variant="outline" disabled={busy} onClick={() => void execute("read")}>重新查看本次结果</Button>
            </div>
            {busyNotice}
            {failureNotice}
            {knowledgeCitations}
            <details className="border-t border-border pt-2">
                <summary className="w-fit cursor-pointer rounded-sm py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">查看本次详情</summary>
                <div className="space-y-2 pt-2 text-sm text-muted-foreground [overflow-wrap:anywhere]">
                    <p>本次编号：{key}</p>
                    <p>本次权限：{result.executionMode ? executionModeLabels[result.executionMode] : "历史记录未保存权限设置"}</p>
                    {"contentSelection" in result && <p>目标语言：{result.contentSelection.targetLanguage}</p>}
                    {result.templateSelection && <p>模板版本：{result.templateSelection.revision} · {result.templateSelection.templateId}</p>}
                    <SkillMethodSummary method={"skillVersionRef" in result ? result.skillVersionRef : undefined}/>
                    {receipt && <ScriptExecutionDetails receipt={receipt}/>}
                    {title && <p>标题依据：{title.EvidenceIDs?.join("、") || "未提供"}</p>}
                    {result.confidence?.map(value => <p key={value.Field}>模型给出的可信度（供参考）：{value.Known ? `${Math.round(value.Value * 100)}%` : "未知"}</p>)}
                    <p className="tabular-nums">{usage}</p>
                    {result.steps.length > 0 && <><p className="font-medium text-foreground">调用记录</p>{steps}</>}
                </div>
            </details>
        </Card>;
    }
    return <Card className="space-y-3 p-5"><h2 className="text-lg font-semibold">商品内容与本地化</h2>
  {imageTranslation?<p>目标语言：{imageTranslation.language} · 自动翻译后人工审核，不应用商品</p>:ownSource?<p>自有商品标题优化 · 无需绑定店铺</p>:<label className="block">处理内容<select className="block rounded-lg border p-2" value={kind} disabled={!!key||busy||confirming} onChange={event=>onKindChange(event.target.value as "title"|"content")}><option value="title">标题优化</option><option value="content">内容完善与本地化</option></select></label>}
  <p>从当前已保存版本读取证据，生成{content?"选中内容":"标题"}建议。最多修复两次；按本次确认的权限模式处理本地采用。</p>
  {!key ? <>{!imageTranslation&&<TitleAgentTemplates key={authorizationKey} agentId={agentId} scope={{userId,organizationId}} onReady={setTemplateReady} onChoose={value=>{setTemplate(value);if(value){if(!ownSource)setPlatform(value.targetPlatform);if(value.agentId==="product.content.agent"&&!ownSource)setSelection(value.content.selection)}}}/>}<label htmlFor="agent-platform">素材查询平台</label><select id="agent-platform" className="block rounded-lg border p-2" value={platform} onChange={event => setPlatform(event.target.value)} disabled={!!ownSource||!!imageTranslation||busy||confirming}><option value="">请选择平台</option>{Object.entries(platformLabels).map(([value,label])=>
      (content || value!=="product") && <option key={value} value={value}>{label}</option>
  )}</select>{content&&(ownSource&&!imageTranslation?<label className="block">目标语言<Input value={selection.targetLanguage} disabled={busy||confirming} onChange={event=>setSelection({targetLanguage:event.target.value,title:true})}/><span className="text-sm">本入口仅优化标题，其他商品资料保持原样。</span></label>:imageTranslation?<p>翻译商品名称与卖点；目标语言随当前图片模板固定。</p>:<ContentSelectionFields value={selection} onChange={setSelection} disabled={busy||confirming}/>)}<p className="text-sm">{ownSource?"读取已保存的自有商品证据；请选择标准商品、仅标题模板，或不使用模板。":"用于读取已批准的素材；本次不评估平台发布规则。"}</p><Button disabled={!canStart || !initialSkillReady || busy || !!imageTranslation&&executionMode.data?.mode!=="default" || !platform || !templateReady || !!ownSource&&!!template&&(template.targetPlatform!=="product"||template.agentId!=="product.content.agent"||!template.content.selection.title||!!template.content.selection.description||!!template.content.selection.sellingPoints||!!template.content.selection.seoKeywords) || content&&!contentSelectionSchema.safeParse(selection).success} onClick={() => setConfirming(true)}>{content?"生成内容建议":"生成标题建议"}</Button></> : <><p className="break-all text-sm">本次编号：{key}</p><Button variant="outline" disabled={busy} onClick={() => void execute("read")}>读取当前结果</Button>{intent&&!result&&<>
    <p className="break-all text-sm">原请求平台：{platformLabels[intent.targetPlatform]} · 权限模式版本 {intent.expectedModeRevision} · {intent.knowledgeSelection?`知识库编号：${intent.knowledgeSelection.knowledgeBaseId}`:"未选择企业知识"}</p>
    {intent.templateSelection&&<p className="break-all">原模板：{intent.templateSelection.templateId} · 版本 {intent.templateSelection.revision}</p>}
    {"skillSelection" in intent&&intent.skillSelection&&<p className="break-all">原技能：{intent.skillSelection.skillId} · 版本 {intent.skillSelection.version}</p>}
    {intent.ownSource&&<p className="break-all">原商品版本 {intent.ownSource.catalogVersion} · {intent.ownSource.publicationId}</p>}
    {"contentSelection" in intent&&<p>{contentSelectionLabel(intent.contentSelection)}</p>}
    <p className="text-sm">读取只查询原编号，不会启动任务。</p>
    {missing===generation&&<p role="status">暂未查到原任务，仍可能已受理。{retry?"重试会用原编号和原条件提交，可能产生费用。":"请保留编号，稍后重新读取。"}</p>}
    {retry&&<Button variant="outline" disabled={busy} onClick={()=>void execute("start")}>重试原启动</Button>}
  </>}</>}
  {imageTranslation&&executionMode.data&&executionMode.data.mode!=="default"&&<p role="status">图片文字翻译仅支持人工确认模式；当前模式不能开始翻译，可返回选择不加文字。</p>}
  {showConfirmation&&<TitleAgentConfirmation modelPreview={modelPreview} onRetryModel={()=>setModeNonce(v=>v+1)} lockSkill={lockInitialSkill} initialSkill={initialSkill} key={authorizationKey} executionMode={mode} contentSelection={content?selection:undefined} scope={{userId,organizationId}} organization={context.effectiveOrganization?.name||organizationId} platform={platformLabels[platform]} template={template??undefined} knowledgeAvailable={knowledgeAvailable} knowledgeReadable={knowledgeReadable} onCancel={()=>setConfirming(false)} onConfirm={(baseId,method)=>{setConfirming(false);void execute("start",baseId,method)}}/>}
  {result?<p>本次权限：{result.executionMode?`${executionModeLabels[result.executionMode]} · 模式版本 ${result.modeRevision}`:"历史记录未冻结权限模式，新采用不可用"}{result.policyAdoption?" · 已按策略采用，未逐项人工审阅":""}</p>:null}
  {busyNotice}
  {failureNotice}
  {reconfirmable&&<Button variant="outline" disabled={busy} onClick={()=>{if(inFlight.current)return;if(imageTranslation){try{imageTranslation.reset?.()}catch{setFailure("REQUEST_NOT_RETAINED");return}}setModeNonce(v=>v+1);setKey("");setIntent(null);setTemplate(null);setTemplateReady(!!imageTranslation);setPlatform(ownSource||imageTranslation?"product":"");setFailure("");setReconfirmable(false);if(imageTranslation)return;const url=new URL(window.location.href);for(const name of intentParams)url.searchParams.delete(name);window.history.replaceState(null,"",url)}}>重新确认配置</Button>}
  {result && <div className="space-y-2"><SkillMethodSummary method={"skillVersionRef" in result?result.skillVersionRef:undefined}/>{"contentSelection" in result&&<p>{contentSelectionLabel(result.contentSelection)}</p>}{result.templateSelection&&<p>采用模板版本：{result.templateSelection.revision} · {result.templateSelection.templateId}</p>}<p>素材查询平台：{platformLabels[result.targetPlatform]}</p><p>状态：{awaitingReceipt(result)&&result.phase!=="running"?"执行结果或用量待核实，请勿重复发送":result.policyAdoption?"已按策略采用，未经逐项人工审阅":result.phase === "human_review_required" ? (result.canSubmitReview ? "候选已通过校验，等待人工审核" : ("scriptReceipt" in result && result.scriptReceipt ? "候选结果仅可查看，当前不能提交人工审核" : "候选未通过校验，不能提交人工审核")) : result.phase === "interrupted" ? "需要补充说明" : result.phase === "running" ? "运行记录尚未完成，不能重复发送" : "已停止"}</p>
   {stopReason && <p>{stopReason}</p>}
   {"scriptReceipt" in result&&<ScriptExecutionSummary receipt={result.scriptReceipt} before={result.scriptOriginalTitle} after={result.candidate.Changes?.find(change=>change.Field==="title")?.Value}/>}
   {result.candidate.Changes?.map((change, index) => <div key={index}><p>{change.Field}：{change.Value}</p><p className="text-sm">证据：{change.EvidenceIDs?.join("、") || "未提供"}</p></div>)}
   {knowledgeCitations}
   {!("contentSelection" in result)&&<ImageAdvicePanel advice={result.imageAdvice}/>}
   {result.confidence?.map(value => <p key={value.Field}>模型自报置信度（供参考）：{value.Field} {value.Known ? `${Math.round(value.Value * 100)}%` : "未知"}</p>)}
   {unresolved}
   <details><summary>查看调用记录</summary><p className="text-sm tabular-nums">{usage}</p>{steps}</details>
   {resumeForm}
   {reviewAction}
  </div>}
  {proposalLink}
 </Card>;
}
