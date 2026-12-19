"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import {CategoryIcon, StatePill} from "./model-workspace";
import {AccountDialog} from "./account-dialog";
import panel from "./model-workspace.module.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { modelRouteRequest, ModelRouteError, type ModelRouteScope } from "@/lib/api/model-route-pricing";
import { searchKeyResponse, searchPlatformResponse, searchPublicationResponse, searchSelectionResponse, searchSettingsResponse } from "@/lib/contracts/web-search";
import { useResourcePending } from "../resources/resource-pending";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {platformSearchServicesPath,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";

type Props = { workspace?:boolean; inline?:boolean; disabled?:boolean; scope: ModelRouteScope; member: string; configure: boolean; owned: boolean; platform: boolean; canWrite: boolean; otherSearchHref?: string; platformView?: "policy"|"credential"|"account" };

const pendingSchema = z.strictObject({ key: z.uuid(), action: z.enum(["enterprise", "platform", "platform-key", "owned-key"]) });
type Action = z.infer<typeof pendingSchema>["action"];
const readSchemas = { enterprise: searchSettingsResponse, platform: searchPlatformResponse, "owned-key": searchKeyResponse, "platform-key": searchKeyResponse };
const writeSchemas = { ...readSchemas, enterprise: searchSelectionResponse, platform: searchPublicationResponse };

export const disabledSearch = (error:unknown) => error instanceof ModelRouteError && error.code === "SEARCH_NOT_ENABLED";

async function readSetting<T extends {actorId:string;organizationId:string;memberId:string}>(scope: ModelRouteScope, action: Action, schema: z.ZodType<T>, signal?: AbortSignal,member?:string) {
  const value=await modelRouteRequest(scope, "/search/" + action, schema, { signal });
  if(value.organizationId!==scope.organizationId||value.actorId!==scope.userId||member&&value.memberId!==member)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return value;
}

export function useSearchSettingsAvailable(scope: ModelRouteScope, configure: boolean, owned: boolean, platform: boolean) {
  return useQuery({
    queryKey: ["search-services-available", scope, configure, owned, platform],
    queryFn: async ({ signal }) => {
      const reads: Promise<unknown>[] = [];
      if (configure) reads.push(readSetting(scope, "enterprise", searchSettingsResponse, signal));
      if (owned) reads.push(readSetting(scope, "owned-key", searchKeyResponse, signal));
      if (platform) reads.push(readSetting(scope, "platform", searchPlatformResponse, signal));
      await Promise.any(reads);
      return true;
    },
    enabled: configure || owned || platform, retry: false, gcTime: 0, refetchOnWindowFocus: false,
  });
}

export function useSearchSettingsPending(scope: ModelRouteScope, member: string) {
  return useResourcePending({ expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId },
    ["search-settings", member], pendingSchema, { storage: "session" });
}

export function useEnterpriseSearch(scope:ModelRouteScope,member:string,configure:boolean) {
  return useQuery({
    queryKey: ["search-selection", scope, member],
    queryFn: ({ signal }) => readSetting(scope, "enterprise", searchSettingsResponse, signal,member),
    enabled: configure, retry: false, gcTime: 0,
  });
}

export function usePlatformSearchCredential(scope:ModelRouteScope,member:string,enabled:boolean) {
 return useQuery({queryKey:["search-key",scope,member,"platform-key"],queryFn:({signal})=>readSetting(scope,"platform-key",searchKeyResponse,signal,member),
  enabled:enabled&&!!member,retry:false,gcTime:0,refetchOnWindowFocus:false});
}

export function SearchServiceSettings({ workspace=false, inline=false, disabled=false, scope, member, configure, owned, platform, canWrite, otherSearchHref, platformView="policy" }: Props) {
  const client = useQueryClient();
  const select = useEnterpriseSearch(scope,member,configure);
  const platformPolicy=platform&&platformView!=="credential", platformCredential=platform&&platformView!=="policy";
  const credentialHref=withPlatformServiceType(providerWorkspaceHref("platform",{step:"brave-search"}),"search");
  const publication = useQuery({
    queryKey: ["search-platform", scope, member],
    queryFn: ({ signal }) => readSetting(scope, "platform", searchPlatformResponse, signal,member),
    enabled: platformPolicy, retry: false, gcTime: 0,
  });
  const [selection, setSelection] = useState("");
  const [editing, setEditing] = useState<"service"|"key">();
  const [openedSearchRevision,setOpenedSearchRevision]=useState<number>();
  const [notice, setNotice] = useState("");
  const [missing, setMissing] = useState<string>();
  const [busy, setBusy] = useState(false);
  const running = useRef<AbortController | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => () => running.current?.abort(), []);
  const pending = useSearchSettingsPending(scope, member);
  const original = pending.command;
  const access: Record<Action, boolean> = { enterprise: configure, "owned-key": owned, "platform-key": platformCredential, platform:platformPolicy };
  const originalIsPlatform = original?.action === "platform" || original?.action === "platform-key";
  const originalCanBeReadHere = original && access[original.action];
  const locked = disabled || busy || !pending.ready || pending.error || Boolean(pending.command) || !member;

  async function refreshConfiguration(action: Action) {
    if (action === "platform") {
      if (configure) void select.refetch();
      return (await publication.refetch()).isSuccess;
    }
    const reads: Promise<unknown>[] = [];
    if (configure) reads.push(select.refetch({ throwOnError: true }));
    if (platformPolicy) reads.push(publication.refetch({ throwOnError: true }));
    if (action === "owned-key" || action === "platform-key") {
      reads.push(client.refetchQueries({ queryKey: ["search-key", scope, member, action], exact: true }, { throwOnError: true }));
    }
    return (await Promise.allSettled(reads)).every(result => result.status === "fulfilled");
  }

  async function abandon(command: z.infer<typeof pendingSchema>) {
    if (running.current || busy || !access[command.action]) return;
    const controller = new AbortController();
    running.current = controller;
    setBusy(true);
    try {
      const refreshed = await refreshConfiguration(command.action);
      if (controller.signal.aborted) return;
      if (!refreshed) {
        setNotice("暂时无法读取当前配置，请稍后再核对。");
        return;
      }
      pending.clear(command);
      setMissing(undefined);
      setSelection("");
      setNotice("已放弃核对，请确认当前配置后重新操作。");
    } finally {
      if (running.current === controller) running.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  async function update(action: Action, input: object, recover = false) {
    if (running.current || !member || !pending.ready) return false;
    const prior = pending.read();
    if (recover && !prior || !recover && prior) return false;
    const command = prior ?? { key: crypto.randomUUID(), action };
    if (!access[command.action]) return false;
    const controller = new AbortController();
    running.current = controller;
    setBusy(true);
    setNotice("");
    try {
      if (!recover) pending.persist(command);
      const schema = writeSchemas[command.action];
      if (recover) {
        await modelRouteRequest(scope, "/search/" + command.action + "/receipts/" + command.key, schema as z.ZodType<unknown>, { signal: controller.signal });
      } else {
        await modelRouteRequest(scope, "/search/" + command.action, schema as z.ZodType<unknown>, {
          method: "POST",
          headers: { "Content-Type": "application/json", "Idempotency-Key": command.key },
          body: JSON.stringify({ ...input, expectedMemberId: member }), signal: controller.signal,
        });
      }
      if (controller.signal.aborted) return false;
      pending.clear(command);
      if (command.action === "enterprise") setSelection("");
      const refreshed = await refreshConfiguration(command.action);
      if (!controller.signal.aborted) setNotice(refreshed ? "已保存，当前配置已重新读取。" : "操作已确认，当前配置暂时无法读取。");
      return !controller.signal.aborted;
    } catch (error) {
      if (controller.signal.aborted) return false;
      if (!recover && error instanceof ModelRouteError && [400,403,404,409].includes(error.status)) {
        if (pending.read()?.key === command.key) pending.clear(command);
        setNotice(error.status === 409 ? "配置有变化，请重新读取后再保存。" : "保存被拒绝，请核对权限和输入。");
      } else if (recover && error instanceof ModelRouteError && error.code === "NOT_FOUND") {
        setMissing(command.key);
        setNotice("尚未找到原操作。重新保存前请先重新读取当前配置。");
      } else {
        setNotice("操作结果待核实，请查看原操作。");
      }
      return false;
    } finally {
      if (running.current === controller) running.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  const searchChanged=inline&&editing==="service"&&openedSearchRevision!==select.data?.result.selection.revision;
  const chosen = selection || select.data?.result.selection.source || "";
  const current=select.data?.result.options.find(item=>!!item.source&&item.source===select.data?.result.selection.source);
  const visible=workspace&&configure&&!platform&&!!select.data&&!select.isError;
  const active=current?.available;
  async function applySelection(action:Action,input:object) {
    const saved=await update(action,input);
    if(saved)setEditing(undefined);
    return saved;
  }
  const services=select.data&&<>
    <label className="block">选择搜索服务<Select value={chosen} onChange={event => setSelection(event.target.value)} disabled={locked||searchChanged}>
      <option value="">请选择</option>
      {(["platform","owned"] as const).map(source=>{
       const items=select.data.result.options.filter(item=>item.source===source);
       return items.length>0&&<optgroup key={source} label={source==="platform"?"平台已开放":"企业自有"}>
        {items.map(item=><option key={item.source} value={item.source} disabled={!item.available}>{item.name} · 每日最多 {item.limit} 次{!item.available?" · 当前不可用":""}</option>)}
       </optgroup>;
      })}
    </Select></label>
    <Button type="button" disabled={!selection || locked || searchChanged || select.isError || select.isFetching || selection === select.data.result.selection.source ||
      !select.data.result.options.some(option=>option.source===selection&&option.available)}
     onClick={() => void applySelection("enterprise", { revision: select.data!.result.selection.revision, source: selection })}>保存选择</Button>
  </>;
  if(inline)return <div className={panel.businessAction}>
   {select.isError&&!disabledSearch(select.error)&&<Button type="button" variant="link" onClick={()=>void select.refetch()}>重新读取</Button>}
   {select.data&&select.data.result.options.length>0&&!select.isError&&<Button ref={trigger} type="button" variant="link"
    disabled={locked||select.isFetching} onClick={()=>{setOpenedSearchRevision(select.data.result.selection.revision);setSelection("");setNotice("");setEditing("service")}} aria-label="选择搜索服务">更换</Button>}
   {original?.action==="enterprise"&&<Button type="button" variant="outline" disabled={busy} onClick={()=>void update("enterprise",{},true)}>核对原操作</Button>}
   {original?.action==="enterprise"&&missing===original.key&&<Button type="button" variant="ghost" disabled={busy} onClick={()=>void abandon(original)}>放弃核对</Button>}
   {!editing&&notice&&<small role="status">{notice}</small>}
   {pending.error&&<small role="alert">原操作记录暂时无法读取。</small>}
   {editing==="service"&&<AccountDialog title="选择搜索服务" returnFocusRef={trigger} onClose={()=>{if(!busy)setEditing(undefined)}}>
    <div className={panel.subpanel}>{services}
     {searchChanged&&<p role="alert">搜索设置已变化，请重新打开选择。</p>}
     <p>只更改联网搜索。{selection&&(selection==="owned"?"企业自有":"平台提供")+" · 费用待确认。"}</p>
     {notice&&<p role="status">{notice}</p>}
     <Button variant="outline" disabled={busy} onClick={()=>setEditing(undefined)}>取消</Button>
    </div>
   </AccountDialog>}
  </div>;
  return <section className={workspace?panel.card:"min-w-0 space-y-4"} aria-labelledby="search-settings-title">
    <h2 id="search-settings-title" className={visible?"sr-only":"text-base font-semibold"}>搜索服务</h2>
    {original && (originalCanBeReadHere
      ? <Button type="button" variant="outline" disabled={busy} onClick={() => void update(original.action, {}, true)}>核对原操作</Button>
      : <div className="space-y-2">
          <p role="status">{originalIsPlatform?"平台搜索服务":"企业搜索服务"}有一项操作待核实，请在原设置页面核对。</p>
          {platform&&originalIsPlatform?<Button asChild variant="outline"><Link href={original.action==="platform-key"?credentialHref:platformSearchServicesPath} prefetch={false}>
            {original.action==="platform-key"?"到提供方核对原操作":"到联网搜索核对原操作"}</Link></Button>:
           otherSearchHref&&platform!==originalIsPlatform&&<Button asChild variant="outline"><Link href={otherSearchHref} prefetch={false}>前往核对原操作</Link></Button>}
        </div>)}
    {original && originalCanBeReadHere && missing === original.key && <Button type="button" variant="ghost" disabled={busy} onClick={() => void abandon(original)}>放弃核对</Button>}
    {notice && <p role="status">{notice}</p>}
    {pending.error && <p role="alert">原操作记录暂时无法读取。</p>}
    {visible?<div className={panel.setting}>
      <header>
       <div className={panel.identity}><CategoryIcon category="search"/><h2>Chat 查询公开资料</h2></div>
       <StatePill ready={!!active} attention={!active}>{active?"已配置":select.data.result.selection.source?"待处理":"未配置"}</StatePill>
      </header>
      {current?<div className={panel.selected}><strong>{current.name}</strong>
       <p>{current.source==="owned"?"企业自有":"平台提供"} · 每日最多 {current.limit} 次</p>
       {!active&&<p>当前服务不可用，请更换搜索服务。</p>}
      </div>:<p>{select.data.result.selection.source?"原服务暂不可用，请切换":select.data.result.options.length?"尚未选择搜索服务。":"暂无可选的搜索服务。"}</p>}
      <div className={panel.tools}>
       {select.data.result.options.length>0&&<Button disabled={locked} onClick={()=>{setSelection("");setNotice("");setEditing("service")}}>选择搜索服务</Button>}
       {owned&&<Button disabled={locked} variant={select.data.result.options.length?"outline":"default"} onClick={()=>{setNotice("");setEditing("key")}}>管理自有搜索账号</Button>}
       <Button variant="ghost" disabled={busy||select.isFetching} onClick={()=>void select.refetch()}>重新读取</Button>
      </div>
      {editing&&<AccountDialog title={editing==="key"?"自有搜索账号":"选择搜索服务"} onClose={()=>{if(!busy)setEditing(undefined)}}>
       <div className={panel.subpanel}>
        {editing==="key"?<SearchKeyEditor scope={scope} member={member} action="owned-key" locked={locked} update={applySelection}/>:services}
        {notice&&<p role="status">{notice}</p>}
        <Button variant="outline" disabled={busy} onClick={()=>setEditing(undefined)}>返回</Button>
       </div>
      </AccountDialog>}
    </div>:configure && <div className="space-y-2">
      <h3 className="font-medium">Chat 查公开资料</h3>
      {select.data ? <>
        <p>当前选用：{select.data.result.options.find(item => item.source === select.data.result.selection.source)?.name ??
          (select.data.result.selection.source ? "原服务暂不可用，请切换" : "尚未选择")}</p>
        {services}
      </> : <p role="status">{select.isPending ? "正在读取搜索服务…" : disabledSearch(select.error)?"当前环境还没开通联网搜索。聊天仍可正常使用，但不会查网页。":"暂时无法读取搜索服务，请稍后重试。"}</p>}
      {!disabledSearch(select.error)&&<Button type="button" variant="ghost" disabled={busy} onClick={() => void select.refetch()}>重新读取</Button>}
    </div>}
    {!visible && owned && !disabledSearch(select.error) && <SearchKeyEditor scope={scope} member={member} action="owned-key" locked={locked} update={update} />}
    {platformCredential&&<SearchKeyEditor scope={scope} member={member} action="platform-key" locked={locked||!canWrite} update={update}/>}
    {platformPolicy&&publication.data&&!publication.isError&&<>
      {!platformCredential&&<p><Link href={credentialHref} prefetch={false}>到服务提供方管理 Brave 搜索账号</Link></p>}
      <SearchPlatformEditor key={publication.data.result.revision} value={publication.data.result} organizations={publication.data.organizations ?? []}
        locked={locked||!canWrite||!publication.data.canWrite||publication.isFetching} update={update}/>
    </>}
    {platformPolicy&&publication.isError&&(disabledSearch(publication.error)?<p role="status">当前环境还没开通联网搜索，不能开放搜索，也不会产生搜索费用。</p>:<><p role="alert">暂时无法读取平台搜索设置，请稍后重试。</p><Button variant="outline" onClick={() => void publication.refetch()}>重新读取</Button></>)}
  </section>;
}

type Update = (action: Action, input: object) => Promise<boolean>;

function SearchKeyEditor({ scope, member, action, locked, update }: { scope: ModelRouteScope; member: string; action: "owned-key" | "platform-key"; locked: boolean; update: Update }) {
  const status = useQuery({
    queryKey: ["search-key", scope, member, action],
    queryFn: ({ signal }) => readSetting(scope, action, searchKeyResponse, signal,member),
    enabled:!!member,retry:false,gcTime:0,refetchOnWindowFocus:false,
  });
  const [apiKey, setKey] = useState("");
  const value = !status.isError ? status.data?.result : undefined;
  async function save(enabled: boolean) {
    if (!value || locked || status.isFetching || (enabled && !apiKey.trim())) return;
    const key = enabled ? apiKey.trim() : undefined;
    setKey("");
    await update(action, { revision: value.revision, apiKey: key, enabled });
  }
  const title=action === "platform-key" ? "平台搜索账号" : "企业自有搜索密钥";
  if(!value)return <div className="space-y-2">
    <h3 className="font-medium">{title}</h3>
    <p role="status">{status.isPending?"正在查看搜索账号…":disabledSearch(status.error)?"当前环境还没开通联网搜索。":"暂时无法查看搜索账号，恢复后才能填写密钥。"}</p>
    {status.isError&&!disabledSearch(status.error)&&<Button type="button" variant="ghost" onClick={() => void status.refetch()}>重新读取账号状态</Button>}
  </div>;
  return <div className="space-y-2">
    <h3 className="font-medium">{title}</h3>
    <p>{value ? value.enabled ? "密钥已保存，还没试过是否能搜索" : value.keyPresent ? "已停用" : "尚未保存密钥" : "当前无法读取 Key 状态"}</p>
    {value?.updatedAt && <p className="text-sm text-muted-foreground">更新时间 {new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" }).format(new Date(value.updatedAt))}</p>}
    <label className="block">Brave 搜索密钥<Input type="password" value={apiKey} autoComplete="off" onChange={event => setKey(event.target.value)} disabled={locked || !value || status.isFetching} maxLength={4096} /></label>
    <div className="flex flex-wrap gap-2">
      <Button type="button" disabled={locked || !value || status.isFetching || !apiKey.trim()} onClick={() => void save(true)}>{value?.keyPresent ? "更换密钥" : "保存密钥"}</Button>
      {value?.enabled && <Button type="button" variant="outline" disabled={locked || status.isFetching} onClick={() => void save(false)}>停用</Button>}
      <Button type="button" variant="ghost" onClick={() => void status.refetch()}>重新读取账号状态</Button>
    </div>
  </div>;
}

type Publication = z.infer<typeof searchPlatformResponse>["result"];

function SearchPlatformEditor({ value, organizations, locked, update }: { value: Publication; organizations: string[]; locked: boolean; update: Update }) {
  const [draft, setDraft] = useState(() => ({
    ...value, name: value.name || "平台 Brave 搜索", country: value.country || "US", language: value.language || "en",
    organizations: value.organizations ?? [],
  }));
  const include = (org: string, on: boolean) => setDraft({ ...draft, organizations: on ? [...draft.organizations, org] : draft.organizations.filter(item => item !== org) });
  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!locked) void update("platform", draft);
  }
  return <form className="space-y-2" onSubmit={save}>
    <h3 className="font-medium">配置平台开放</h3>
    <p>厂商费用由平台承担，企业使用搜索不扣 AI 点数。</p>
    <fieldset disabled={locked} className="grid gap-2 sm:grid-cols-2">
      <label>显示名称<Input value={draft.name} onChange={event => setDraft({ ...draft, name: event.target.value })} maxLength={128} required /></label>
      <label>地区<Select value={draft.country} onChange={event => setDraft({ ...draft, country: event.target.value })}><option value="US">美国</option><option value="ALL">不限</option></Select></label>
      <label>语言<Select value={draft.language} onChange={event => setDraft({ ...draft, language: event.target.value })}><option value="en">英文</option><option value="zh-hans">简体中文</option></Select></label>
      <label>每次成本上限（百万分之一美元）<Input type="number" min={1} max={1000000} required value={draft.maxUsdMicros || ""} onChange={event => setDraft({ ...draft, maxUsdMicros: Number(event.target.value) })} /></label>
      <label>平台每日搜索次数上限<Input type="number" min={1} max={10000} required value={draft.totalLimit || ""} onChange={event => setDraft({ ...draft, totalLimit: Number(event.target.value) })} /></label>
      <label>每个企业每日搜索次数上限<Input type="number" min={1} max={draft.totalLimit || 10000} required value={draft.tenantLimit || ""} onChange={event => setDraft({ ...draft, tenantLimit: Number(event.target.value) })} /></label>
      <div className="space-y-1 sm:col-span-2"><p>开放给指定企业</p>{organizations.map(org => <label key={org} className="block break-all"><input type="checkbox" checked={draft.organizations.includes(org)} onChange={event => include(org, event.target.checked)} /> {org}</label>)}</div>
      <label className="sm:col-span-2"><input type="checkbox" checked={draft.published} disabled={!draft.organizations.length && !draft.published} onChange={event => setDraft({ ...draft, published: event.target.checked })} /> 开放服务</label>
    </fieldset>
    <Button type="submit" disabled={locked}>{draft.published ? "保存并开放" : "保存草稿"}</Button>
  </form>;
}
