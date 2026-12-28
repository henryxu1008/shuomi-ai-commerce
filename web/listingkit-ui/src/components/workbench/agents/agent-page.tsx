"use client";
import {nativeRunDestination,type NativeRunDestinations} from "@/lib/agent-run-destination";
import {ShopDiagnosisFlow} from "./shop-diagnosis-flow";
import Link from "next/link";
import { AgentMarket } from "./agent-market";
import { AgentMine } from "./agent-mine";
import { AgentCapabilityPanel } from "./agent-capability-panel";
import {ProductSelectionFlow, SavedProductComparison} from "./product-selection-flow";
import { ConfigurationOperationLinks } from "./selection-operation-links";
import { canInspectFacts, hasDetailFlow, needsGroupCatalog } from "./agent-responsibilities";
import {PODArtworkFlow} from "./pod-artwork-flow";
import { useEffect, useId, useRef, useState } from "react";
import { z } from "zod";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { clearTemplateReceipts, templateAuthority, templateReceiptSlot } from "./template-receipt-scope";
import { forgetTemplateSave, prepareTemplateSave, withTemplateLock, type TemplateSave } from "./pending-template";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { useResourcePending } from "../resources/resource-pending";
import {
  configurationRequest,
  readTemplateReceipt,
  ConfigurationError,
  type ConfigurationScope,
} from "@/lib/api/agent-configuration";
import {
  catalogEntrySchema,
  catalogPageSchema,
  configReceiptSchema,
  recentRunsSchema,
  templateSchema,
  templatesPageSchema,
  configVersion,
  type AgentTemplate,
  type CatalogEntry,
} from "@/lib/contracts/agent-configuration";
import { basesSchema, knowledgeRequest } from "@/lib/api/knowledge";
import styles from "./agents.module.css";
import { ExecutionModeSettings } from "./execution-mode-settings";
import { SkillManagerTrigger } from "../skills/skill-manager";
import { ImageAgentPage } from "./image-agent-page";
import { configurationError, isConfigurationRevisionMismatch, useConfigurationRead as useRead } from "./agent-configuration-hooks";
import { PrivateAgentCards } from "./private-agent-page";
import { accessChanged, archiveTemplate, clearDefault, matchesTemplateAction, originalTemplateAction, setDefault, useTemplateRecoveryAccess, type ActionTarget } from "./template-pending-action";
import { ContentSelectionFields } from "./content-selection-fields";
import { contentSelectionSchema, contentSelectionLabel, type ContentSelection } from "@/lib/contracts/content-selection";

const labels: Record<string, string> = {
  NOT_ENABLED: "尚未启用",
  ENABLED: "已启用",
  DISABLED: "已停用",
  AVAILABLE: "可用",
  NEEDS_CONFIGURATION: "需要配置",
  REQUIRES_AUTHORIZATION: "需要授权",
  UNAVAILABLE: "不可用",
  NOT_SUPPORTED: "不支持",
  REQUIRED: "必需",
  OPTIONAL: "可选",
  running: "执行中",
  interrupted: "等待继续",
  human_review_required: "待人工审核",
  stopped: "已停止",
};
type Intent = TemplateSave & { absent?: boolean; target?: ActionTarget };
const pendingDisableSchema = z.strictObject({ key: z.uuid(), revision: configVersion });
export function AgentPage({
  mode,
  id,
  useView = false,
  collectionsAvailable = false,
  podAvailable = false,
  nativeRunDestinations,
}: {
  mode: "market" | "mine";
  id?: string;
  useView?: boolean;
  collectionsAvailable?: boolean;
  podAvailable?: boolean;
  nativeRunDestinations?:NativeRunDestinations;
}) {
  const ctx = useWorkbenchContext();
  if (ctx.error || ctx.blockingError)
    return (
      <ConsoleState kind="error" title="企业上下文不可用">
        <Button onClick={() => void ctx.retry()}>重新确认</Button>
      </ConsoleState>
    );
  if (ctx.isLoading || ctx.isSwitching)
    return <ConsoleState kind="loading" title="正在确认当前企业" />;
  if (!ctx.user || !ctx.effectiveOrganization || ctx.selectionRequired)
    return <ConsoleState kind="unavailable" title="请先选择企业" />;
  const authority = templateAuthority(ctx.user.id, ctx.effectiveOrganization.id, ctx.effectiveMemberId,
    ctx.roles, ctx.permissions);
  return (
    id === "product.image.agent" ? <ImageAgentPage
      key={authority}
      scope={{userId:ctx.user.id,organizationId:ctx.effectiveOrganization.id}}
      organization={ctx.effectiveOrganization.name}
    /> :
    <ScopedPage
      key={JSON.stringify([authority,mode,id,useView])}
      useView={useView}
      authority={authority}
      scope={{
        userId: ctx.user.id,
        organizationId: ctx.effectiveOrganization.id,
      }}
      organization={ctx.effectiveOrganization.name}
      mode={mode}
      id={id}
      collectionsAvailable={collectionsAvailable}
      podAvailable={podAvailable}
      nativeRunDestinations={nativeRunDestinations}
      researchEnabled={!!ctx.marketResearchAvailable && !!ctx.projectCenterAvailable}
      permissions={ctx.permissions}
    />
  );
}
function ScopedPage({
  authority,
  scope,
  organization,
  mode,
  id,
  useView = false,
  collectionsAvailable = false,
  podAvailable = false,
  nativeRunDestinations,
  researchEnabled,
  permissions,
}: {
  authority: string;
  scope: ConfigurationScope;
  organization: string;
  mode: "market" | "mine";
  id?: string;
  useView?: boolean;
  collectionsAvailable?: boolean;
  podAvailable?: boolean;
  nativeRunDestinations?:NativeRunDestinations;
  researchEnabled:boolean;
  permissions:readonly string[];
}) {
  const agentId = id ?? "product.title.agent";
  const recoveryId = useId();
  const pendingDisable = useResourcePending(
    { expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId },
    ["agent-disable", id ?? ""], pendingDisableSchema, { storage: "local", maxLength: 128 },
  );
  const retained = id ? pendingDisable.command : null;
  const [after, setAfter] = useState(""),
    [nonce, setNonce] = useState(0),
    [intent, setIntent] = useState<Intent | null>(null),
    [busy, setBusy] = useState(false),
    [failure, setFailure] = useState<unknown>(null),
    [message, setMessage] = useState("");
  const [templateAfter, setTemplateAfter] = useState(""),
    [recentAfter, setRecentAfter] = useState("");
  const [disable, setDisable] = useState<CatalogEntry | null>(null),
    [editor, setEditor] = useState<AgentTemplate | "new" | null>(null),
    [templateDenied, setTemplateDenied] = useState(false),
    [editorClosed, setEditorClosed] = useState(false),
    [missingReceipt, setMissingReceipt] = useState<Intent | null>(null),
    [chosen, setChosen] = useState<AgentTemplate | null>(null),
    [history, setHistory] = useState("");
  const active = useRef(true),
    flight = useRef(false),
    abort = useRef<AbortController | null>(null);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
      abort.current?.abort();
    };
  }, []);
  const path = id
    ? agentId
    : `${mode}?pageSize=20${after ? "&cursor=" + after : ""}`;
  const list = useRead<CatalogEntry | z.infer<typeof catalogPageSchema>>(
    scope,
    path,
    id ? catalogEntrySchema : catalogPageSchema,
    nonce,
  );
  const using = useView && mode === "mine" && hasDetailFlow(agentId);
  const data = list.data;
  const detail = id && data ? (data as CatalogEntry) : null;
  const entries =
    !id && data ? (data as z.infer<typeof catalogPageSchema>).items : [];
  const usesRunParameters = ["product.research.agent","product.selection.agent","shop.operations-diagnosis.agent","product.own.intake.agent"].includes(agentId);
  const templates = useRead(
    scope,
    `${agentId}/templates?pageSize=100${templateAfter ? "&cursor=" + templateAfter : ""}`,
    templatesPageSchema,
    nonce,
    !!detail && detail.agent.activation !== "NOT_ENABLED" && !usesRunParameters,
  );
  const recent = useRead(
    scope,
    `${agentId}/recent-runs?pageSize=20${recentAfter ? "&cursor=" + recentAfter : ""}`,
    recentRunsSchema,
    nonce,
    !!detail?.canReadRuns && agentId!=="pod.design.agent" && !usesRunParameters,
  );
  const defaultRef = using ? undefined : detail?.agent.defaultTemplate;
  const defaultTemplate = useRead(
    scope,
    defaultRef
      ? `${agentId}/templates/${defaultRef.templateId}/revisions/${defaultRef.revision}`
      : "",
    templateSchema,
    nonce,
    !!defaultRef,
  );
  const old = useRead(
    scope,
    chosen && history && configVersion.safeParse(history).success
      ? `${agentId}/templates/${chosen.templateId}/revisions/${history}`
      : "",
    templateSchema,
    nonce,
    !!chosen && !!history && configVersion.safeParse(history).success,
  );
  const recoveryAccess = useTemplateRecoveryAccess(nonce, templates.error, defaultTemplate.error, old.error);
  async function send(original: Intent, action: "operation" | "template" | "retry-template" | "retry-disable" = "operation") {
    if (flight.current || !active.current) return;
    if (original.target && (!detail?.canConfigure || detail.agent.agentId !== agentId || (intent && (original !== intent || !recoveryAccess)))) return;
    const template = action === "template" || action === "retry-template" || original.marker !== undefined;
    const retryDisable = action === "retry-disable";
    if (action === "retry-template" && (original !== missingReceipt || !original.marker?.scope ||
        !editor || editorClosed || templateDenied || !detail?.canConfigure)) return;
    const disabling = original.path === `${agentId}/disable`;
    const stop = disabling && original.revision ? { key: original.key, revision: original.revision } : null;
    if (disabling && (!stop || !id || !detail?.canConfigure || !pendingDisable.ready)) return;
    flight.current = true;
    setBusy(true);
    setFailure(null);
    setMissingReceipt(null);
    const controller = new AbortController();
    abort.current = controller;
    let command = original;
    let verifying = original.marker !== undefined;
    let dispatched = false;
    const perform = async () => {
      if (template) {
        command = await prepareTemplateSave(original, scope.userId, authority, controller.signal);
        if (!active.current || controller.signal.aborted) return;
        verifying ||= command.key !== original.key;
      }
      if (stop) {
        if (retryDisable) {
          const current = pendingDisable.read();
          if (current?.key !== stop.key || current.revision !== stop.revision) {
            setMessage("原停用请求已变化，请刷新当前状态后重新核对。");
            return;
          }
        } else pendingDisable.persist(stop);
      } else setIntent(command);
      const headers = new Headers({
        "Content-Type": "application/json",
        "Idempotency-Key": command.key,
      });
      if (command.absent) headers.set("If-None-Match", "*");
      else if (command.revision) headers.set("If-Match", `"${command.revision}"`);
      const request = { headers, body: JSON.stringify(command.payload), signal: controller.signal };
      let receipt: z.infer<typeof configReceiptSchema>;
      // A refresh may recover a pending key from the matching form. Even then
      // the first action is only a lookup, never the original mutation.
      if (template && verifying && action !== "retry-template") {
        const result = await readTemplateReceipt(scope, command.path, request);
        if (!active.current) return;
        if (!result) {
          setMissingReceipt(command);
          setMessage("");
          return;
        }
        receipt = result;
      } else {
        dispatched = true;
        receipt = await configurationRequest(scope, command.path, configReceiptSchema, { ...request, method: command.method });
      }
      if (!active.current) return;
      if (!matchesTemplateAction(agentId, command, receipt)) throw new ConfigurationError("OUTCOME_UNKNOWN");
      if (template && (receipt.agentId !== agentId || !receipt.templateId || !receipt.version ||
          (command.method === "POST" ? receipt.operation !== "create-template" :
            receipt.operation !== "update-template" || receipt.beforeRevision !== command.revision ||
            command.path !== `${agentId}/templates/${receipt.templateId}`))) {
        throw new ConfigurationError("OUTCOME_UNKNOWN");
      }
      if (stop) {
        if (receipt.agentId !== agentId || receipt.operation !== "disable") throw new ConfigurationError("OUTCOME_UNKNOWN");
        pendingDisable.clear(stop);
      } else forgetTemplateSave(command);
      setIntent(null);
      setEditor(null);
      setEditorClosed(false);
      setDisable(null);
      setChosen(null);
      setHistory("");
      setMessage("操作已保存，正在读取当前状态。");
      setNonce((n) => n + 1);
    };
    const onFailure = (error: unknown) => {
      if (!active.current) return;
      setFailure(template && !dispatched && !(error instanceof ConfigurationError)
        ? new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED") : error);
      setMessage("");
      if (template && error instanceof ConfigurationError &&
          ["IDENTITY_CONTEXT_CHANGED", "ORGANIZATION_CONTEXT_CHANGED"].includes(error.code)) {
        clearTemplateReceipts();
        setEditor(null);
        setEditorClosed(false);
        setIntent(null);
      } else if (template) {
        if (error instanceof ConfigurationError && [401, 403].includes(error.status)) setTemplateDenied(true);
        const stale = command.method === "PUT" && isConfigurationRevisionMismatch(error);
        if (dispatched && (stale || (!verifying && error instanceof ConfigurationError &&
            error.code !== "OUTCOME_UNKNOWN" && error.status < 500))) {
          forgetTemplateSave(command);
          setIntent(null);
          if (stale) setNonce(n => n + 1);
        }
      } else if (stop) {
        const stale = isConfigurationRevisionMismatch(error);
        if (dispatched && (stale || (!retryDisable && error instanceof ConfigurationError &&
            error.code !== "OUTCOME_UNKNOWN" && error.status < 500))) {
          try { pendingDisable.clear(stop); } catch (storageError) { setFailure(storageError); return; }
          if (stale) { setDisable(null); setNonce(n => n + 1); }
        }
      } else if (command.target && original === intent) {
        // A denied or unavailable replay cannot settle the original request.
        const stale = isConfigurationRevisionMismatch(error);
        if (stale) setIntent(null);
        if (stale || accessChanged(error)) setNonce(n => n + 1);
      } else if (!(error instanceof ConfigurationError) || error.code !== "OUTCOME_UNKNOWN") {
        setIntent(null);
      }
    };
    try {
      if (template && original.method === "POST") {
        // Release the slot only after a definitive rejection has removed its key.
        await withTemplateLock(`${templateReceiptSlot}:${original.path}`, controller.signal, () => perform().catch(onFailure));
      } else await perform();
    } catch (error) {
      onFailure(error);
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  function mutate(
    path: string,
    payload: unknown = {},
    revision?: string,
    absent = false,
    method: "POST" | "PUT" = "POST",
    template = false,
  ) {
    if (mutationDisabled) return;
    void send({
      path,
      payload,
      revision,
      absent,
      method,
      key: crypto.randomUUID(),
    }, template ? "template" : "operation");
  }
  const mutationDisabled = busy || !!intent || !!retained;
  function changeTemplate(command: ReturnType<typeof archiveTemplate | typeof setDefault | typeof clearDefault>) {
    if (!mutationDisabled) void send({...command, key:crypto.randomUUID()});
  }
  const disableStorageError = !!id && pendingDisable.error;
  const templateFailure = (failure != null || missingReceipt) && (editor || intent?.marker !== undefined) ? (
    <div role="alert" className={styles.notice}>
      {failure != null && <span>{configurationError(failure)}</span>}
      {intent && <>
        {missingReceipt && <p>暂未查到原保存回执。原请求可能仍在处理。核实只查询回执，不会保存模板。</p>}
        {templateDenied && <p>无法确认当前授权。请恢复权限后刷新并重新核对原配置。</p>}
        {intent.marker && !intent.marker.scope
          ? <p>无法核对登录时间。刷新或关闭本页后，可在此浏览器手动输入相同内容查询回执。若始终查不到回执，无法重试或新建同一模板。</p>
          : intent.marker
          ? <p>本次登录内，{intent.method === "POST" ? "在此浏览器的任一标签页" : "刷新本页后"}手动保存同一版本的相同内容，会先核实原请求。</p>
          : <p>本次登录暂时无法核对，仅可在本页查询原回执。刷新后无法找回本次请求编号。</p>}
        <Button type="button" disabled={busy} onClick={() => void send(intent)}>核实原保存操作</Button>
        {editorClosed && !templateDenied && detail?.canConfigure &&
          <Button type="button" disabled={busy} onClick={() => setEditorClosed(false)}>查看原配置</Button>}
      </>}
    </div>
  ) : null;
  const operationFailure = (failure != null || retained || disableStorageError) && !templateFailure ? (
    <div role="alert" className={styles.notice}>
      {failure != null && configurationError(failure)}
      {disableStorageError && <p>原停用请求无法读取，请保留浏览器数据并核对。</p>}
      {intent ? detail?.canConfigure && detail.agent.agentId === agentId && (!intent.target || recoveryAccess) ? <>
        <p id={recoveryId} className="break-words">
          {intent.target ? originalTemplateAction(intent.target, intent.revision) : `启用「${detail.name}」。`}
          将重新提交原请求，若此前未生效，本次可能生效。
        </p>
        <Button aria-describedby={recoveryId} disabled={busy} onClick={() => void send(intent)}>
          重试同一次操作
        </Button>
      </> : <p>原请求已保留，请确认当前企业的配置权限后刷新。</p>
      : retained && detail && (detail.canConfigure ? <>
        <p>待核实的停用请求基于配置版本 {retained.revision}。将重新提交同一次请求，若此前未生效，本次可能停用智能体。</p>
        <Button disabled={busy} onClick={() => void send({
          ...retained, method: "POST", path: `${agentId}/disable`, payload: {},
        }, "retry-disable")}>重试同一次操作</Button>
      </> : <p>当前身份没有配置权限，原停用请求已保留。请恢复权限后刷新。</p>)}
      {!disable && <Button variant="outline" disabled={busy} onClick={() => {
        setNonce(n => n + 1);
        if (!intent) setFailure(null);
      }}>刷新当前状态</Button>}
    </div>
  ) : null;
  const nextCursor = !id && data && "nextCursor" in data ? data.nextCursor : "";
  const pageScoped = Boolean(after || nextCursor);
  const operations = detail ? [detail] : entries;
  const directory = useRead(scope, "market?pageSize=100", catalogPageSchema, nonce,
    mode === "mine" && !using && !pageScoped && needsGroupCatalog(operations));
  const catalog = directory.data?.nextCursor === "" ? directory.data.items : undefined;
  const pagination = pageScoped ? <nav aria-label="智能体分页" className={styles.actions}>
    {after ? <Button variant="outline" onClick={() => setAfter("")}>返回智能体首页</Button> : null}
    {nextCursor ? <Button variant="outline" onClick={() => setAfter(nextCursor)}>下一页</Button> : null}
  </nav> : null;
  const templatePages = (templateAfter || templates.data?.nextCursor) && (
    <nav aria-label="模板分页" className={styles.actions}>
      {templateAfter && <Button variant="outline" onClick={() => setTemplateAfter("")}>回到模板首页</Button>}
      {templates.data?.nextCursor && <Button variant="outline" onClick={() => setTemplateAfter(templates.data!.nextCursor)}>下一页模板</Button>}
    </nav>
  );
  const flow = detail && detail.agent.agentId === agentId && <>
    {agentId==="shop.operations-diagnosis.agent"&&<ShopDiagnosisFlow scope={scope} entry={detail} nonce={nonce}/>}
    {agentId==="product.selection.agent"&&<ProductSelectionFlow scope={scope} entry={detail} nonce={nonce}/>}
    {agentId==="pod.design.agent"&&<PODArtworkFlow scope={scope} entry={detail}
      templates={templates.data?.items.filter(t=>t.agentId==="pod.design.agent")??[]} nonce={nonce} podAvailable={podAvailable}/>}
  </>;
  if (using) {
    const current = detail?.agent.agentId === agentId ? detail : null;
    return <ConsolePage title="使用智能体" description={<>当前企业 · {organization}</>}
      breadcrumbs={[{label:"我的智能体",href:"/workbench/agents/mine"},{label:"使用智能体"}]}
      actions={<>
        {current?.canConfigure && <Button asChild variant="outline"><Link href={`/workbench/agents/mine/${agentId}`} prefetch={false}>能力配置</Link></Button>}
        <Button asChild variant="outline"><Link href="/workbench/agents/mine" prefetch={false}>返回我的智能体</Link></Button>
      </>}>
      {list.error || (detail && !current) ? <ConsoleState kind="error" title="暂时无法核实当前智能体">
        <Button onClick={() => setNonce(n => n + 1)}>重新读取</Button>
      </ConsoleState> : !current ? <ConsoleState kind="loading" title="正在读取企业智能体"/> : <>
        {canInspectFacts(current) && current.agent.activation !== "ENABLED" && <p>{labels[current.agent.activation]}，本次仅查看事实。</p>}
        {flow}
        {templates.error && <p role="alert">{configurationError(templates.error)} <Button onClick={() => setNonce(n => n + 1)}>重新读取模板</Button></p>}
        {templatePages}
      </>}
    </ConsolePage>;
  }
  return (
    <ConsolePage
      layout={id ? undefined : "overview"}
      title={
        id ? "智能体配置" : mode === "market" ? "智能体市场" : "我的智能体"
      }
      description={
        <>
          当前企业 · {organization}。
          {mode === "mine"
            ? "管理当前企业的智能体，在这里启用、配置并进入使用。"
            : "按业务分类查找智能体，在我的智能体中启用与配置。"}
        </>
      }
      breadcrumbs={[
        { label: "智能市场", href: "/workbench/agents" },
        {
          label: id
            ? "我的智能体"
            : mode === "market"
              ? "智能体市场"
              : "我的智能体",
          href: id ? "/workbench/agents/mine" : undefined,
        },
        ...(id ? [{ label: "智能体配置" }] : []),
      ]}
      actions={<Button asChild variant={id ? "outline" : "default"} size="sm">
        <Link href={id || mode === "market" ? "/workbench/agents/mine" : "/workbench/agents/market"} prefetch={false}>
          {id ? "返回我的智能体" : mode === "market" ? "我的智能体" : "前往智能体市场"}
        </Link>
      </Button>}
    >

      {(!editor || editorClosed) && templateFailure}
      {!disable && operationFailure}
      {message && <p role="status">{message}</p>}
      {mode === "mine" && !id && collectionsAvailable &&
        permissions.includes("workbench.collection.read") && permissions.includes("workbench.agent.use") &&
        <SavedProductComparison scope={scope} />}
      {mode === "market" && !id ? <AgentMarket entries={list.error ? [] : entries} pageScoped={pageScoped} pagination={pagination} research={{enabled:researchEnabled,permissions}} catalogNotice={!data && !list.error ? <ConsoleState kind="loading" title="正在读取企业智能体" /> : list.error ? <ConsoleState kind="error" title="智能体配置不可用"><p>{configurationError(list.error)}</p><Button onClick={() => setNonce((n) => n + 1)}>重新读取</Button></ConsoleState> : undefined} /> : !data && !list.error ? (
        <ConsoleState kind="loading" title="正在读取企业智能体" />
      ) : list.error ? (
        <ConsoleState kind="error" title="智能体配置不可用">
          <p>{configurationError(list.error)}</p>
          <Button onClick={() => setNonce((n) => n + 1)}>重新读取</Button>
        </ConsoleState>
      ) : id && detail ? (
        <>
          {agentId==="product.content.agent"&&<SkillManagerTrigger key={`${scope.userId}:${scope.organizationId}:${detail.canConfigure}`} scope={scope} space="organization" canConfigure={detail.canConfigure}/>}
          <Card className={styles.detailHead}>
            <div>
              <h2>{agentId === "product.title.agent" ? "商品内容与本地化 · 标题优化配置" : detail.name}</h2>
              <p>{detail.description}</p>
              {agentId === "product.content.agent" && detail.canUse && <p>打开商品资料，选择“优化商品内容”；确认时可选标题技能，建议人工审核后单独确认采用。</p>}
              <p>
                {labels[detail.agent.activation]} · {detail.definitionVersion}
              </p>
              <ConfigurationOperationLinks entry={detail} catalog={catalog ?? operations} className={styles.actions}/>
            </div>
            <div className={styles.actions}>
              {detail.canUse && agentId==="product.own.intake.agent" && <Link href="/workbench/data/mine/own/new">前往添加自有商品 →</Link>}
              {detail.canUse && agentId!=="pod.design.agent" && !usesRunParameters && (
                <Link href={agentId==="product.content.agent"?"/workbench/data/mine?view=own":"/workbench/supply/acquisition"}>
                  选择商品并进入使用 →
                </Link>
              )}
              {detail.canConfigure &&
                (detail.agent.activation === "ENABLED" ? (
                  <Button
                    variant="outline"
                    disabled={mutationDisabled || !pendingDisable.ready}
                    onClick={() => { setFailure(null); setDisable(detail); }}
                  >
                    停用智能体
                  </Button>
                ) : (
                  <Button
                    disabled={mutationDisabled}
                    onClick={() =>
                      mutate(
                        `${agentId}/enable`,
                        {},
                        detail.agent.revision || undefined,
                        detail.agent.activation === "NOT_ENABLED",
                      )
                    }
                  >
                    启用到当前企业
                  </Button>
                ))}
            </div>
          </Card>
          <div className={styles.detailGrid}>
            <Card className={styles.panel}>
              <AgentCapabilityPanel entry={detail}/>
            </Card>
            <div className={styles.detailSidebar}>
            {detail.agent.activation !== "NOT_ENABLED" ? <ExecutionModeSettings scope={scope} subject={{kind:"registered_agent",id:detail.agent.agentId}} onSaved={()=>setNonce(n=>n+1)} onRefresh={()=>setNonce(n=>n+1)}/> : null}
          <Card className={styles.panel}>
              <div className={styles.cardActions}>
                <h2>默认模板</h2>
                {detail.canConfigure && defaultRef && (
                  <Button
                    variant="outline"
                    disabled={mutationDisabled}
                    onClick={() => changeTemplate(clearDefault(agentId, detail.agent.revision, defaultRef, defaultTemplate.data))}
                  >
                    清除默认
                  </Button>
                )}
              </div>
              {!defaultRef ? (
                <p>{usesRunParameters?"分析使用本次明确目标，不使用内容、刊登或图片模板。":"暂无默认模板；执行时仍可显式选择平台和是否引用知识。"}</p>
              ) : defaultTemplate.error ? (
                <p role="alert">
                  默认模板当前不可用。执行前须明确选择其他模板或不使用模板。
                </p>
              ) : defaultTemplate.data ? (
                <>
                  <h3>
                    {defaultTemplate.data.name} · v
                    {defaultTemplate.data.version}
                  </h3>
                  <p>素材平台：{defaultTemplate.data.targetPlatform}</p>
                  {defaultTemplate.data.agentId==="pod.design.agent"&&<p>创作风格：{defaultTemplate.data.artwork.style||"未指定"} · 约束：{defaultTemplate.data.artwork.constraints||"未指定"}</p>}
                  {defaultTemplate.data.agentId === "product.content.agent" && <p>{contentSelectionLabel(defaultTemplate.data.content.selection)}</p>}
                  <p>
                    {defaultTemplate.data.knowledgeAvailability ===
                    "UNAVAILABLE"
                      ? "默认知识当前不可用，执行前须重新选择或明确不使用知识。"
                      : defaultTemplate.data.defaultKnowledgeBaseId
                        ? "保存了默认企业知识；执行时仍需明确确认。"
                        : "默认不引用企业知识。"}
                  </p>
                  <p>模板更新不会自动移动此精确版本。</p>
                </>
              ) : (
                <p role="status">正在读取默认版本…</p>
              )}
            </Card>
            </div>
          </div>
          {flow}
            {agentId==="product.research.agent"&&<Card className={styles.panel}><h2>在研究项目内使用</h2><p>选择同一项目的2–5件商品资料，核对事实后准备预算，历史按项目查看。查看已有资料与历史继续使用原业务权限；AI建议还需启用本项操作并确认模型与预算。</p><Button asChild><Link href="/workbench/supply/selection?step=analysis" prefetch={false}>打开项目资料分析</Link></Button></Card>}
          <Card className={styles.panel}>
            <div className={styles.cardActions}>
              <h2>{usesRunParameters?"本次分析参数":"版本化模板"}</h2>
              {detail.canConfigure && !usesRunParameters && (
                <Button
                  disabled={
                    mutationDisabled ||
                    detail.agent.activation === "NOT_ENABLED"
                  }
                  onClick={() => { setTemplateDenied(false); setFailure(null); setEditor("new"); }}
                >
                  新建模板
                </Button>
              )}
            </div>
            {usesRunParameters?<p>商品、店铺与本次分析目标在相应操作面板选择，第一版不开放命名模板。</p>:templates.error ? (
              <p role="alert">{configurationError(templates.error)}</p>
            ) : templates.data?.items.length ? (
              <div className={styles.templateList}>
                {templates.data.items.map((t) => (
                  <section key={t.templateId} className={styles.templateRow}>
                    <div>
                      <h3>
                        {t.name} · v{t.version}
                      </h3>
                      <p>
                        {t.targetPlatform} ·{" "}
                        {t.lifecycle === "ACTIVE" ? "可选用" : "已归档"}
                      </p>
                      {t.agentId === "product.content.agent" && <p>{contentSelectionLabel(t.content.selection)}</p>}
                      <p>
                        {t.knowledgeAvailability === "UNAVAILABLE"
                          ? "默认知识不可用"
                          : t.defaultKnowledgeBaseId
                            ? "含默认知识选择"
                            : "不引用企业知识"}
                      </p>
                    </div>
                    <div className={styles.actions}>
                      <Button
                        variant="outline"
                        onClick={() => {
                          setChosen(t);
                          setHistory(t.version);
                        }}
                      >
                        查看版本
                      </Button>
                      {detail.canConfigure && t.lifecycle === "ACTIVE" && (
                        <>
                          <Button
                            variant="outline"
                            disabled={mutationDisabled}
                            onClick={() => { setTemplateDenied(false); setFailure(null); setEditor(t); }}
                          >
                            编辑
                          </Button>
                          <Button
                            disabled={mutationDisabled}
                            onClick={() => changeTemplate(setDefault(agentId, detail.agent.revision, t))}
                          >
                            设为默认 v{t.version}
                          </Button>
                          <Button
                            variant="outline"
                            disabled={mutationDisabled}
                            onClick={() => changeTemplate(archiveTemplate(agentId, t))}
                          >
                            归档
                          </Button>
                        </>
                      )}
                    </div>
                  </section>
                ))}
              </div>
            ) : (
              <p>
                {detail.agent.activation === "NOT_ENABLED"
                  ? "请先启用到当前企业。"
                  : "当前企业尚无模板。"}
              </p>
            )}
            {templatePages}
            {chosen && (
              <section className={styles.version}>
                <label>
                  查看不可变版本
                  <Input
                    value={history}
                    onChange={(e) => setHistory(e.target.value)}
                    inputMode="numeric"
                  />
                </label>
                {old.error ? (
                  <p role="alert">该版本在当前企业不可用。</p>
                ) : old.data ? (
                  <>
                    <h3>
                      {old.data.name} · v{old.data.version}
                    </h3>
                    {old.data.agentId==="pod.design.agent"&&<p>创作风格：{old.data.artwork.style||"未指定"} · 约束：{old.data.artwork.constraints||"未指定"}</p>}
                    {old.data.agentId === "product.content.agent" && <p>{contentSelectionLabel(old.data.content.selection)}</p>}
                    <p>
                      素材平台 {old.data.targetPlatform} ·{" "}
                      {old.data.knowledgeAvailability === "UNAVAILABLE"
                        ? "知识不可用"
                        : old.data.defaultKnowledgeBaseId
                          ? "默认企业知识"
                          : "不使用知识"}
                    </p>
                    {detail.canConfigure && old.data.lifecycle === "ACTIVE" && (
                      <Button
                        disabled={mutationDisabled}
                        onClick={() => changeTemplate(setDefault(agentId, detail.agent.revision, old.data!))}
                      >
                        设为默认 v{old.data.version}
                      </Button>
                    )}
                  </>
                ) : null}
                <Button
                  variant="outline"
                  onClick={() => {
                    setChosen(null);
                    setHistory("");
                  }}
                >
                  关闭版本
                </Button>
              </section>
            )}
          </Card>
          {!usesRunParameters&&<Card className={styles.panel}>
            <h2>本人最近发起的任务</h2>
            <p>
              仅展示当前企业中你有商品访问权限的任务；采用方式以本次冻结权限为准。
            </p>
            {!detail.canReadRuns ? (
              <p>当前身份无权读取商品智能体任务。</p>
            ) : recent.error ? (
              <p>{configurationError(recent.error)}</p>
            ) : recent.data?.items.length ? (
              <ul className={styles.recent}>
                {recent.data.items.map((run) => {
                  const destination=nativeRunDestination(scope,agentId,run.contextKind,run.operationId,run.requestKey,run.targetPlatform,nativeRunDestinations);
                  return (
                  <li key={run.runId}>
                    <span>
                      {run.productKey} · {labels[run.phase]} · {run.runId}
                    </span>
                    {destination.direct?<Link href={destination.href}>查看任务 →</Link>:<p>该上下文暂无详情入口，暂不能重新打开；可按运行编号核对原记录。</p>}
                  </li>
                );})}
              </ul>
            ) : recent.data ? (
              <p>暂无本人已领取执行的任务。</p>
            ) : (
              <p role="status">正在读取最近任务…</p>
            )}
            {(recentAfter || recent.data?.nextCursor) && (
              <nav aria-label="最近任务分页" className={styles.actions}>
                {recentAfter && (
                  <Button variant="outline" onClick={() => setRecentAfter("")}>
                    最近任务首页
                  </Button>
                )}
                {recent.data?.nextCursor && (
                  <Button
                    variant="outline"
                    onClick={() => setRecentAfter(recent.data!.nextCursor)}
                  >
                    更早的任务
                  </Button>
                )}
              </nav>
            )}
          </Card>}
        </>
      ) : (
        <AgentMine scope={scope} entries={entries} catalog={catalog} pageScoped={pageScoped} pagination={pagination}/>
      )}
      {mode === "mine" && !id ? <PrivateAgentCards scope={scope}/> : null}
      {disable && (
        <ConfirmDisable
          busy={busy}
          pending={!!retained || !pendingDisable.ready}
          feedback={operationFailure}
          onCancel={() => setDisable(null)}
          onConfirm={() =>
            mutate(`${disable.agent.agentId}/disable`, {}, disable.agent.revision)
          }
        />
      )}
      {editor && (
        <TemplateEditor
          scope={scope}
          agentId={agentId}
          template={editor === "new" ? undefined : editor}
          busy={mutationDisabled || templateDenied}
          saving={busy}
          feedback={templateFailure}
          denied={templateDenied}
          closed={editorClosed}
          missingReceipt={missingReceipt}
          onRetry={missingReceipt?.marker?.scope && detail?.canConfigure && !templateDenied
            ? () => void send(missingReceipt, "retry-template") : undefined}
          onCancel={() => {
            if (busy) return;
            if (intent) setEditorClosed(true);
            else { setEditor(null); setFailure(null); }
          }}
          onSave={(payload) =>
            mutate(
              editor === "new"
                ? `${agentId}/templates`
                : `${agentId}/templates/${editor.templateId}`,
              payload,
              editor === "new" ? undefined : editor.revision,
              false,
              editor === "new" ? "POST" : "PUT",
              true,
            )
          }
        />
      )}
    </ConsolePage>
  );
}
function ConfirmDisable({
  busy,
  pending,
  feedback,
  onConfirm,
  onCancel,
}: {
  busy: boolean;
  pending: boolean;
  feedback: React.ReactNode;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const e = dialog.current;
    e?.showModal();
    return () => e?.close();
  }, []);
  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby="disable-agent-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) onCancel();
      }}
    >
      <h2 id="disable-agent-title">停用当前企业智能体</h2>
      <p>
        停用后阻止新启动和继续执行。已经领取的有限执行可以完成。原结果、人工审核及应用不会因此删除。
      </p>
      {feedback}
      <div className={styles.actions}>
        <Button variant="outline" disabled={busy} onClick={onCancel}>
          {pending ? "关闭" : "取消"}
        </Button>
        <Button disabled={busy || pending} onClick={onConfirm}>
          确认停用
        </Button>
      </div>
    </dialog>
  );
}
function TemplateEditor({
  scope,
  agentId,
  template,
  busy,
  saving,
  feedback,
  denied,
  closed,
  missingReceipt,
  onRetry,
  onSave,
  onCancel,
}: {
  scope: ConfigurationScope;
  agentId: string;
  template?: AgentTemplate;
  busy: boolean;
  saving: boolean;
  feedback: React.ReactNode;
  denied: boolean;
  closed: boolean;
  missingReceipt: Intent | null;
  onRetry?: () => void;
  onSave: (v: unknown) => void;
  onCancel: () => void;
}) {
  const content = agentId === "product.content.agent";
  const materials=agentId==="listing.materials.agent";
  const artwork=agentId==="pod.design.agent";
  const dialog = useRef<HTMLDialogElement>(null);
  const [name, setName] = useState(template?.name ?? ""),
    [platform, setPlatform] = useState(template?.targetPlatform ?? (artwork ? "sds" : content ? "product" : "shein")),
    [base, setBase] = useState(
      template?.knowledgeAvailability === "UNAVAILABLE"
        ? "unresolved"
        : (template?.defaultKnowledgeBaseId ?? ""),
    ),
    [basePage, setBasePage] = useState(1),
    [knowledge, setKnowledge] = useState<{
      page: number; check: Intent | null; items: z.infer<typeof basesSchema>["items"]; total: number; error?: string;
    } | null>(null);
  const current = !denied && knowledge?.page === basePage && knowledge.check === missingReceipt ? knowledge : null;
  const bases = current?.items ?? [];
  const baseTotal = current?.total ?? 0;
  const baseVisible = !base || bases.some((b) => b.id === base);
  const [selection, setSelection] = useState<ContentSelection>(template?.agentId === "product.content.agent" ? template.content.selection : { targetLanguage: "", title: true, description: true, sellingPoints: true, seoKeywords: true });
  const [artStyle,setArtStyle]=useState(template?.agentId==="pod.design.agent"?template.artwork.style:""),[artConstraints,setArtConstraints]=useState(template?.agentId==="pod.design.agent"?template.artwork.constraints:"");
  const validSelection = !content || contentSelectionSchema.safeParse(selection).success;
  useEffect(() => {
    const e = dialog.current;
    e?.showModal();
    return () => e?.close();
  }, [closed]);
  const { userId, organizationId } = scope;
  useEffect(() => {
    if (closed || materials || artwork || denied) return;
    const controller = new AbortController();
    knowledgeRequest(
      { userId, organizationId },
      `knowledge-bases?pageSize=100&page=${basePage}`,
      basesSchema,
      { signal: controller.signal },
    )
      .then((result) => {
        if (!controller.signal.aborted) {
          setKnowledge({ page: basePage, check: missingReceipt, items: result.items.filter((b) => b.state === "ACTIVE"), total: result.pagination.total });
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setKnowledge({
          page: basePage, check: missingReceipt, items: [], total: 0, error: "企业知识当前不可用。",
        });
      });
    return () => controller.abort();
  }, [userId, organizationId, basePage, materials, artwork, denied, closed, missingReceipt]);
  if (closed) return null;
  function closeEditor() {
    if (saving) return;
    setKnowledge(null);
    onCancel();
  }
  const payload = {
    name: name.trim(),
    targetPlatform: platform,
    ...(!materials && !artwork ? { defaultKnowledgeBaseId: base || null } : {}),
    ...(artwork ? { artwork: { schema: "pod-artwork-config-v1", style: artStyle, constraints: artConstraints } } : {}),
    ...(content ? { content: { schema: "content-config-v1", selection } } : {}),
  };
  const canSave = !busy && !denied && baseVisible && !!name.trim() && validSelection;
  const retryMatches = missingReceipt && baseVisible && validSelection &&
    JSON.stringify(payload) === JSON.stringify(missingReceipt.payload) &&
    (template ? missingReceipt.method === "PUT" && missingReceipt.path === `${agentId}/templates/${template.templateId}` &&
      missingReceipt.revision === template.revision : missingReceipt.method === "POST" && missingReceipt.path === `${agentId}/templates`);
  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby="template-editor-title"
      onCancel={(e) => {
        e.preventDefault();
        closeEditor();
      }}
    >
      <h2 id="template-editor-title">
        {template ? "保存模板新版本" : artwork ? "保存原创图案模板" : materials ? "保存平台资料模板" : content ? "保存内容模板" : "保存标题模板"}
      </h2>
      <p>{materials?"模板保存目标平台；执行前仍核对当前企业权限、预算、标准商品和店铺规则。":"模板保存默认配置，执行前仍需确认当前企业权限、预算和知识版本。"}</p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (canSave) onSave(payload);
        }}
      >
        <label>
          模板名称
          <Input
            required
            maxLength={120}
            value={name}
            disabled={busy}
            onChange={(e) => setName(e.target.value)}
            placeholder={materials ? "例如：SHEIN 美国站资料" : content ? "例如：英文商品内容" : "例如：品牌标题优化"}
          />
        </label>
        <label>
          {materials?"目标平台":"素材平台"}
          <select
            value={platform}
            disabled={busy}
            onChange={(e) => setPlatform(e.target.value as typeof platform)}
          >
            {content && <option value="product">标准商品（不指定平台）</option>}
            {artwork?<option value="sds">POD 原创图案</option>:<option value="shein">SHEIN</option>}
            {!materials&&!artwork&&<option value="temu">TEMU</option>}
            {!materials&&!artwork&&<option value="amazon">Amazon</option>}
          </select>
        </label>
        {artwork&&<><label>默认创作风格<Input maxLength={512} value={artStyle} disabled={busy} onChange={e=>setArtStyle(e.target.value)}/></label><label>创作约束<textarea className="min-h-24 rounded-md border bg-background p-3" maxLength={4096} value={artConstraints} disabled={busy} onChange={e=>setArtConstraints(e.target.value)}/></label></>}
        {content && <ContentSelectionFields value={selection} onChange={setSelection} disabled={busy} />}
        {!materials&&!artwork&&!denied&&<label>
          默认企业知识
          <select disabled={busy} value={base} onChange={(e) => setBase(e.target.value)}>
            {base === "unresolved" && (
              <option value="unresolved">
                原默认知识不可用，请明确重新选择
              </option>
            )}
            <option value="">不引用企业知识</option>
            {!baseVisible && base !== "unresolved" && (
              <option value={base}>
                {current ? "原知识库当前不可见" : "正在核对原知识库"}
              </option>
            )}
            {bases.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </select>
        </label>}
        {!materials&&!denied&&baseTotal > 100 && (
          <nav aria-label="模板知识库分页" className={styles.actions}>
            <Button
              type="button"
              variant="outline"
              disabled={busy || basePage === 1}
              onClick={() => {
                setBase("unresolved");
                setBasePage((n) => n - 1);
              }}
            >
              上一页知识库
            </Button>
            <span>第 {basePage} 页</span>
            <Button
              type="button"
              variant="outline"
              disabled={busy || basePage * 100 >= baseTotal}
              onClick={() => {
                setBase("unresolved");
                setBasePage((n) => n + 1);
              }}
            >
              下一页知识库
            </Button>
          </nav>
        )}
        {current?.error && <p role="status">{current.error}{!busy && "仍可明确保存为不引用知识。"}</p>}
        <p className={styles.notice}>
          保存新版本不会移动企业默认版本；“设为默认”需单独确认。
        </p>
        {feedback}
        {onRetry && retryMatches && (
          <div className={styles.notice}>
            <p>{template ? `将基于「${template.name}」v${template.version} 保存新版本。` : "将新建模板。"}
              请核对以上配置，如原请求尚未生效，将按原请求编号保存。</p>
            <Button type="button" disabled={saving} onClick={onRetry}>确认重试原保存</Button>
          </div>
        )}
        <div className={styles.actions}>
          <Button
            type="button"
            variant="outline"
            disabled={saving}
            onClick={closeEditor}
          >
            {busy && !saving ? "关闭" : "取消"}
          </Button>
          <Button
            type="submit"
            disabled={!canSave}
          >
            保存模板
          </Button>
        </div>
      </form>
    </dialog>
  );
}
