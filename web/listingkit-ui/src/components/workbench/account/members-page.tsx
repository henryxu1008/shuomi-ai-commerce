"use client";

import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";

import { useEffect, useId, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";

import { changeMemberRole, getMember, getMemberOperation, getMemberOperations, getMembers, isMembershipAuthorityFailure, MemberError, MemberFilters, memberListFilterSchema, MemberOperation, MemberOperations, MemberRole, MemberScope, type Members, removeMember, verifyMemberOperation } from "@/lib/api/members";
import { WORKBENCH_CONTEXT_QUERY_KEY } from "@/lib/api/workbench-context";
import { Pending, readPending, retiredBusinessRole, retainAdvancedReceipt, savePending, terminalReceipt } from "./member-pending";
import { ConsoleState } from "../console/console-page";
import { AccountShell } from "./account-shell";
import styles from "./members.module.css";
import {InvitationsPanel} from "./invitations";
import { AccountDialog } from "./account-dialog";
import { accountRoleLabels } from "./account-role-labels";
import accountStyles from "./account.module.css";
import { OrganizationIdentity } from "./organization-identity";
import { RolePermissions } from "./role-permissions";
import { EnterpriseRole, getEnterpriseRoles } from "@/lib/api/enterprise-roles";
import { getAdministratorModuleDisplay } from "./administrator-permission-display";
import {MemberPermissionDetails,MemberStats,RecentMemberActivity} from "./member-facts";

const displayRoles = (definitions: EnterpriseRole[]) => Object.fromEntries(definitions.map(role => [role.id, role.name]));
function canAdjustMemberRole(member: Members["items"][number], assignableRoles: readonly MemberRole[]) {
  const currentRole = member.roles.length === 1 ? member.roles[0] : "";
  return member.canChangeRole && assignableRoles.some(role => role !== currentRole);
}
const subscribe = (notify: () => void) => { window.addEventListener("membership-pending", notify); window.addEventListener("storage", notify); return () => { window.removeEventListener("membership-pending", notify); window.removeEventListener("storage", notify); }; };
const noPending = () => null;

export function MembersPage({ expectedUserId, view = "members" }: { expectedUserId: string; view?: "members" | "roles" }) {
  const context = useWorkbenchContext(); const [leaving, setLeaving] = useState(false);
  useEffect(() => { const click = (event: MouseEvent) => { const link = event.target instanceof Element ? event.target.closest("a") : null; if (link && new URL(link.href, location.href).pathname === "/api/zitadel-auth/logout") setLeaving(true); }; document.addEventListener("click", click, true); return () => document.removeEventListener("click", click, true); }, []);
  const org = context.effectiveOrganization;
  const scope = JSON.stringify([expectedUserId, context.user?.id, org?.id, context.roles, context.permissions, context.isLoading, context.error?.code, context.blockingError?.code]);
  let content;
  if (leaving || context.user?.id !== expectedUserId) content = <MemberFailure code="AUTHENTICATION_REQUIRED" />;
  else if (context.isSwitching || context.isLoading) content = <ConsoleState kind="loading" title="正在确认当前企业">旧成员资料已清除。</ConsoleState>;
  else if (!org || context.selectionRequired || context.error || context.blockingError) content = <MemberFailure code={context.blockingError?.code ?? context.error?.code ?? "ORGANIZATION_SELECTION_REQUIRED"} />;
  else {
    const memberScope = { expectedUserId, expectedOrganizationId: org.id };
    return view === "roles"
      ? <RolePermissions key={scope} scope={memberScope} organizationName={org.name} />
      : <ScopedMembers key={scope} scope={memberScope} organizationName={org.name} />;
  }
  return <AccountShell pathname={"/workbench/account/organization/" + view} title={view === "roles" ? "角色权限" : "成员管理"}>{content}</AccountShell>;
}

function ScopedMembers({ scope, organizationName }: { scope: MemberScope; organizationName: string }) {
  const [inviteRequest,setInviteRequest]=useState(0),[canInvite,setCanInvite]=useState(false);

  const [memberTab,setMemberTab]=useState<"formal"|"inviting">("formal");
  const [offset, setOffset] = useState(0); const [selected, setSelected] = useState<string | null>(null);
  const [filters, setFilters] = useState<MemberFilters>({q:"",role:"",state:""});
  const [search, setSearch] = useState(""); const [filterError, setFilterError] = useState("");
  const filtered = !!(filters.q || filters.role || filters.state);
  const applyFilters = (next:MemberFilters) => { setSelected(null);setOffset(0);setFilters(next);setFilterError(""); };
  const [busy, setBusy] = useState(false); const busyRef = useRef(false); const [error, setError] = useState("");
  const [receipts, setReceipts] = useState<Record<string, MemberOperation>>({});
  const businessRoleRefreshed = useRef(new Set<string>());
  const remember = (items: MemberOperation[]) => setReceipts(previous => {
    const next = {...previous};
    for (const item of items) next[item.id] = retainAdvancedReceipt(previous[item.id], item)!;
    return next;
  });
  const [chosen, setChosen] = useState<string | null>(null); const [closed, setClosed] = useState<string[]>([]);
  const queryClient = useQueryClient();
  const [authorityError, setAuthorityError] = useState<MemberError | null>(null);
  const authorityRevision = useRef(0);
  const quarantine = (failure: unknown) => {
    if (!isMembershipAuthorityFailure(failure)) return;
    authorityRevision.current++; setAuthorityError(failure); setSelected(null); };
  const controllerRef = useRef<AbortController | null>(null);
  useEffect(() => { const current = new AbortController(); controllerRef.current = current; return () => current.abort(); }, []);
  const storageKey = `membership.pending:${JSON.stringify([scope.expectedUserId, scope.expectedOrganizationId])}`;
  const raw = useSyncExternalStore(subscribe, () => { try { return sessionStorage.getItem(storageKey); } catch { return "unreadable"; } }, noPending);
  const local = useMemo(() => { try { return {items:readPending(raw),error:false}; } catch { return {items:[] as Pending[],error:true}; } }, [raw]);
  const query = useQuery({ queryKey: ["members", scope.expectedUserId, scope.expectedOrganizationId, filters, offset], queryFn: async ({ signal }) => { try { return await getMembers({ ...scope, signal }, offset, filters); } catch(failure) { if(!signal.aborted)quarantine(failure);throw failure; } }, gcTime: 0, staleTime: 0, retry: false });
  const ready = query.isSuccess && !query.isFetching && !authorityError;
  const canManage = ready && query.data.canManage;
  const roleNames=displayRoles(query.data?.roleDefinitions ?? []);
  const operations = useInfiniteQuery({queryKey:["member-operations",scope.expectedUserId,scope.expectedOrganizationId],initialPageParam:"",getNextPageParam:(page:MemberOperations)=>page.next || undefined,queryFn:async({signal,pageParam})=>{try{const page=await getMemberOperations({...scope,signal},pageParam);if(!signal.aborted)remember(page.items);return page;}catch(failure){if(!signal.aborted)quarantine(failure);throw failure;}},enabled:canManage,gcTime:0,staleTime:0,retry:false});
  const durable = useMemo(() => operations.data?.pages.flatMap(page=>page.items) ?? [], [operations.data]);
  const keys = [...new Set([...local.items.map(item=>item.key),...durable.map(item=>item.id),...Object.keys(receipts)])].filter(key=>!closed.includes(key));
  const activeKey = chosen && keys.includes(chosen) ? chosen : keys[0];
  const pending = local.items.find(item=>item.key===activeKey);
  const operationKey = ["member-operation",scope.expectedUserId,scope.expectedOrganizationId,activeKey];
  const operation = useQuery({ queryKey:operationKey, queryFn: async ({ signal }) => { try { const receipt=await getMemberOperation({ ...scope, signal }, activeKey!);if(!signal.aborted)remember([receipt]);return receipt; } catch (failure) { if (!signal.aborted) quarantine(failure); throw failure; } }, enabled:!!activeKey && !authorityError, gcTime:0,staleTime:0,retry:false });
  const memberReceiptKeys = local.items
    .filter(item => "target" in item && item.target === selected && item.key !== activeKey)
    .map(item => item.key);
  const unreadReceiptKeys = memberReceiptKeys.filter(key => !receipts[key] && !durable.some(receipt => receipt.id === key));
  useQuery({
    queryKey: ["member-detail-receipts", scope.expectedUserId, scope.expectedOrganizationId, selected, memberReceiptKeys],
    queryFn: async ({ signal }) => {
      const reads = await Promise.allSettled(unreadReceiptKeys.map(async key => {
        try {
          return await getMemberOperation({ ...scope, signal }, key);
        } catch (failure) {
          if (!signal.aborted) quarantine(failure);
          throw failure;
        }
      }));
      const found = reads.flatMap(read => read.status === "fulfilled" ? [read.value] : []);
      if (!signal.aborted && found.length) remember(found);
      return found;
    },
    enabled: canManage && unreadReceiptKeys.length > 0,
    gcTime: 0, staleTime: 0, retry: false,
  });
  const receiptFor = (key:string) => retainAdvancedReceipt(retainAdvancedReceipt(durable.find(item=>item.id===key),receipts[key]),operation.data?.id===key ? operation.data : undefined);
  const targetPending = (id:string) => local.items.some(item=>"target" in item && item.target === id && !terminalReceipt(receiptFor(item.key))) || durable.some(item=>item.authorizationId === id && !terminalReceipt(receiptFor(item.id)));
  const historicalOperation = retiredBusinessRole(pending?.kind) || retiredBusinessRole(activeKey ? receiptFor(activeKey)?.kind : undefined);
  const currentReceipt = authorityError ? undefined : activeKey ? receiptFor(activeKey) : undefined;
  const resumeDescription = useId();
  const kind = pending?.kind ?? currentReceipt?.kind;
  const resumeLabel = kind === "role" ? "继续调整角色" : kind === "remove" ? "继续移除成员" : "继续原邀请";
  const targetId = pending && "target" in pending ? pending.target : currentReceipt?.authorizationId;
  const targetMember = query.data?.items.find(item => item.id === targetId && (!currentReceipt || item.userId === currentReceipt.targetUserId));
  const target = targetMember?.displayName || currentReceipt?.targetUserId || targetId || (pending?.kind === "invite" ? pending.input.email : undefined);
  useEffect(() => {
    if (authorityError || !controllerRef.current || controllerRef.current.signal.aborted) return;
    const completed = Object.values(receipts).filter(item=>item.status === "acknowledged" && item.kind.startsWith("business_role_") && !businessRoleRefreshed.current.has(item.id));
    if (!completed.length) return;
    completed.forEach(item=>businessRoleRefreshed.current.add(item.id));
    void queryClient.invalidateQueries({queryKey:["members",scope.expectedUserId,scope.expectedOrganizationId]});
    void queryClient.invalidateQueries({queryKey:["member-detail",scope.expectedUserId,scope.expectedOrganizationId]});
    void queryClient.invalidateQueries({queryKey:WORKBENCH_CONTEXT_QUERY_KEY});
  }, [receipts, authorityError, queryClient, scope.expectedUserId, scope.expectedOrganizationId]);
  const refreshMembers = async () => {
    const revision = authorityRevision.current;
    setSelected(null); const refreshed = await query.refetch();
    // An older refresh must not undo an authority failure observed in flight.
    if (refreshed.isSuccess && revision === authorityRevision.current) { setAuthorityError(null); setError(""); }
  };
  const persist = (value: Pending | string) => { savePending(sessionStorage,storageKey,value); window.dispatchEvent(new Event("membership-pending")); };
  const run = async (key: string, command?: Pending) => {
    const controller = controllerRef.current;
    if (!controller || controller.signal.aborted || busyRef.current || !canManage) return;
    if (retiredBusinessRole(command?.kind) || retiredBusinessRole(receiptFor(key)?.kind) || terminalReceipt(receiptFor(key))) return;
    busyRef.current=true;
    setBusy(true); setError("");
    try {
      await queryClient.cancelQueries({queryKey:["member-operation",scope.expectedUserId,scope.expectedOrganizationId,key]});
      const requestScope = { ...scope, signal: controller.signal };
      // Only explicit submissions reach the write path. The receipt query stays read-only.
      const result = command?.kind === "role"
        ? await changeMemberRole(requestScope, key, command.target, command.input)
        : command?.kind === "remove"
          ? await removeMember(requestScope, key, command.target, command.input)
          : await verifyMemberOperation(requestScope, key);
      if (!controller.signal.aborted) { remember([result]); queryClient.setQueryData(["member-operation",scope.expectedUserId,scope.expectedOrganizationId,key],result); void query.refetch(); void operations.refetch(); }
    } catch (failure) { if (!controller.signal.aborted) { quarantine(failure); setError(failure instanceof MemberError ? failure.code : "DEPENDENCY_UNAVAILABLE"); } }
    finally { busyRef.current=false; if (!controller.signal.aborted) setBusy(false); }
  };
  const submit = (command: Pending) => {
    if (busyRef.current || !canManage || local.error || retiredBusinessRole(command.kind)) return;
    try { persist(command); setChosen(command.key); setSelected(null); void run(command.key,command); }
    catch { setError("OPERATION_STORAGE_UNAVAILABLE"); }
  };
  return <AccountShell pathname="/workbench/account/organization/members" title="成员管理"
    description="邀请成员、分配角色并管理业务权限。成员消费上限可在「资源与额度」中设置。"
    actions={canManage ? <Button disabled={!canInvite || busy} onClick={()=>setInviteRequest(value=>value+1)}>邀请成员</Button> : undefined}>
    <div className={styles.page}>
    {!authorityError && <>
      <Card className={accountStyles.enterpriseHeader}><OrganizationIdentity name={organizationName} detail="当前企业" /></Card>
      <MemberStats scope={scope} />
    </>}
    {error && !authorityError && <MemberFailure code={error} />}
    {local.error && <MemberFailure code="OPERATION_STORAGE_UNAVAILABLE" />}
    {canManage && (keys.length > 0 || operations.isError) && <section className={styles.panel} aria-label="待处理成员操作">
      <div className={styles.toolbar}><h2>待处理成员操作</h2><Button variant="outline" disabled={busy || operations.isFetching} onClick={()=>void operations.refetch()}>刷新待处理操作</Button></div>
      <p>结果待核实的操作仍保留原成员或邮箱占用。其他成员的操作可以继续。</p>
      {operations.isError && <p role="alert">待处理列表暂不可用；已保存的操作标识继续保留。</p>}
      {operations.isPending && <p>正在找回待处理操作…</p>}
      <ul className={styles.pendingList}>{keys.map(key=>{
        const receipt = receiptFor(key);
        return <li key={key}><Button variant={key===activeKey ? "secondary" : "outline"} onClick={()=>setChosen(key)} disabled={busy} aria-pressed={key===activeKey}><span>{receipt?.kind === "role" ? "角色调整" : receipt?.kind === "remove" ? "移除成员" : "成员操作"}</span><code>{key}</code><span>{!receipt ? "尚未读取回执" : terminalReceipt(receipt) ? "已有终局回执" : receipt.status === "unknown" ? "待核实" : "待继续"}</span></Button></li>;
      })}</ul>
      {operations.isSuccess && keys.length===0 && <p>当前没有待处理操作。</p>}
      {operations.hasNextPage && <Button variant="outline" disabled={busy || operations.isFetching} onClick={()=>void operations.fetchNextPage()}>加载更多待处理操作</Button>}
    </section>}
    {activeKey && <section className={styles.panel} aria-labelledby="pending-title"><h2 id="pending-title">{!currentReceipt ? "尚未读取正式回执" : currentReceipt.status === "acknowledged" ? "操作已获服务确认" : currentReceipt.status === "rejected" ? "操作未执行" : currentReceipt.status === "unknown" ? "结果待核实" : "操作待继续"}</h2>
      <p>{!currentReceipt ? "当前仅保留操作标识；读取正式回执前不判断操作结果。" : currentReceipt.status === "acknowledged" ? "操作回执与当前成员状态分别显示，请以最新读取的成员资料为准。" : historicalOperation ? "此类角色操作已停止执行，仅保留原回执供读取；原状态和占用保持不变。角色请由具有相应权限的管理员通过 ZITADEL 原生管理端维护。" : currentReceipt.status === "rejected" ? "原操作已被拒绝，可关闭回执。" : "查看原结果只读取回执，不会提交操作。"}</p>
      <p>当前操作：<span>{activeKey}</span></p>
      {canManage && !historicalOperation && !terminalReceipt(currentReceipt) && <p id={resumeDescription}>
        {target && <>操作对象：{target}。</>}
        {pending?.kind === "role" && roleNames[pending.input.role] && <>目标角色：{roleNames[pending.input.role]}。</>}
        继续时可能执行尚未发送的步骤，已经发送的步骤不会重发。
      </p>}
      {operation.isError && !authorityError && <p role="alert">暂未取得此操作的正式回执，原标识仍保留。</p>}
      {currentReceipt?.userEvidence === "identity_verified" && <p>已核实新用户身份；这不代表验证邮件已送达。</p>}
      {currentReceipt?.observation === "not_visible" && <p>当前读取未看到该成员；这不能单独证明本次移除成功。</p>}
      <div className={styles.actions}>{terminalReceipt(currentReceipt) ? <Button variant="outline" disabled={busy || !canManage} onClick={()=>{try{persist(activeKey);setClosed(previous=>[...previous,activeKey]);setChosen(null);setError("");}catch{setError("OPERATION_STORAGE_UNAVAILABLE");}}}>关闭回执</Button> : <>
        <Button variant="outline" disabled={busy || !canManage || operation.isFetching} onClick={()=>{setError(""); void operation.refetch();}}>{historicalOperation ? "读取原回执" : "查看原结果"}</Button>
        {!historicalOperation && kind && <Button variant="outline" aria-describedby={resumeDescription} disabled={busy || !canManage || operation.isFetching} onClick={()=>void run(activeKey,pending)}>{resumeLabel}</Button>}
      </>}</div>
    </section>}
    <p className="sr-only" role="status">{ready ? `${filtered ? "筛选结果" : "当前企业"} · ${query.data.total} 位成员` : "当前企业成员"}</p>
    <section className={styles.listPanel} aria-labelledby="member-list-title">
    <h2 id="member-list-title">成员列表</h2>
    <div className={styles.memberListToolbar}>{!authorityError && <div className={styles.memberTabs} role="tablist" aria-label="成员列表"><button role="tab" aria-selected={memberTab==="formal"} onClick={()=>setMemberTab("formal")}>正式成员</button><button role="tab" disabled={!canManage} aria-selected={memberTab==="inviting"} onClick={()=>setMemberTab("inviting")}>邀请中</button></div>}{(memberTab === "formal" || !ready) && <Button className={styles.refreshMembers} variant="ghost" onClick={()=>void refreshMembers()} disabled={busy}>刷新成员</Button>}</div>
    <div hidden={!!authorityError}>
      {canManage && <InvitationsPanel scope={scope} organizationName={organizationName} assignableRoles={query.data.assignableRoles} roleDefinitions={query.data.roleDefinitions} showList={memberTab==="inviting"} inviteRequest={inviteRequest} onInviteAvailability={setCanInvite} onChanged={()=>{void query.refetch();void queryClient.invalidateQueries({queryKey:["invitation-summary",scope.expectedUserId,scope.expectedOrganizationId]});}} onAuthorityFailure={quarantine}/>}

    <div hidden={memberTab!=="formal"}><form className={styles.memberFilters} aria-label="成员筛选" onSubmit={event=>{event.preventDefault();const next=memberListFilterSchema.safeParse({...filters,q:search});if(next.success){applyFilters(next.data);setSearch(next.data.q);}else setFilterError("搜索内容过长或包含无效字符，请缩短后重试。");}}>
      <div className={styles.searchField}><label htmlFor="member-search">搜索成员</label><div className={styles.searchInput}><input id="member-search" value={search} onChange={event=>setSearch(event.target.value)} placeholder="搜索姓名或登录账号" aria-describedby="member-search-hint member-search-error" aria-invalid={!!filterError} disabled={busy || !!authorityError}/><Button type="submit" variant="outline" disabled={busy || !!authorityError}>搜索</Button></div></div>
      <label>角色筛选<select value={filters.role} onChange={event=>applyFilters({...filters,role:event.target.value as MemberFilters["role"]})} disabled={busy || !!authorityError}><option value="">全部角色</option>{Object.entries(roleNames).map(([value,label])=><option key={value} value={value}>{label}</option>)}</select></label>
      <label>状态筛选<select value={filters.state} onChange={event=>applyFilters({...filters,state:event.target.value as MemberFilters["state"]})} disabled={busy || !!authorityError}><option value="">全部状态</option><option value="active">有效</option><option value="inactive">已停用</option></select></label>
      <Button className={styles.clearFilters} type="button" variant="ghost" disabled={busy || !!authorityError} onClick={()=>{setSearch("");applyFilters({q:"",role:"",state:""});}}>清除筛选</Button>
    </form>
    <p id="member-search-hint" className="sr-only">搜索当前企业完整目录的姓名和登录账号；手机号或邮箱作为登录账号时可匹配。角色、状态可组合筛选，成员统计仍为企业全量。</p>
    <p id="member-search-error" className={styles.authorityNote} role={filterError ? "alert" : undefined}>{filterError}</p></div>
    </div>
    {!ready ? authorityError ? <MemberFailure code={authorityError.code} /> : query.isError ? <MemberFailure code={query.error instanceof MemberError ? query.error.code : "DEPENDENCY_UNAVAILABLE"} /> : <ConsoleState kind="loading" title="正在读取成员">正在确认成员目录与当前权限。</ConsoleState> : <><div hidden={memberTab!=="formal"}>
      {selected && <MemberDetail key={selected} id={selected} scope={scope} disabled={busy || local.error} awaitingReceipt={targetPending(selected)} onClose={() => setSelected(null)} onSubmit={submit} onAuthorityFailure={quarantine} />}
      {query.data.items.length === 0 ? (
        <ConsoleState kind="empty" title={filtered ? "没有匹配的成员" : "当前没有可显示的成员"}>
          {filtered ? "当前企业目录读取成功，请调整或清除筛选条件。" : "当前企业的成员目录读取成功。"}
        </ConsoleState>
      ) : (
        <div className={styles.tableWrap} role="region" aria-label="成员表格，可横向滚动" tabIndex={0}>
          <table className={styles.table}>
            <caption className={styles.caption}>当前企业成员</caption>
            <thead>
              <tr>
                <th scope="col">成员／登录账号</th>
                <th scope="col">角色</th>
                <th scope="col">状态</th>
                <th scope="col">加入时间</th>
                <th scope="col">操作</th>
              </tr>
            </thead>
            <tbody>
              {query.data.items.map(member => {
                const name = member.displayName || member.loginName || "未提供姓名";
                const active = member.state === "active";
                return (
                  <tr key={member.id}>
                    <td>
                      <strong>{name}</strong>
                      {member.loginName && member.loginName !== name && (
                        <span className={styles.tableSecondary}>{member.loginName}</span>
                      )}
                    </td>
                    <td>{member.roles.map(value => roleNames[value as MemberRole] ?? value).join("、") || "未授予角色"}</td>
                    <td><span className={styles.tableStatus} data-tone={active ? "success" : undefined}>{active ? "有效" : "已停用"}</span></td>
                    <td><time dateTime={member.createdAt}>{new Date(member.createdAt).toLocaleString("zh-CN")}</time></td>
                    <td>
                      <Button variant="ghost" onClick={() => setSelected(member.id)}>
                        {canAdjustMemberRole(member, query.data.assignableRoles) ? "查看／调整" : "查看详情"}
                      </Button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <div className={styles.pagination}>
        <span>共 {query.data.total} 位成员</span>
        <div>
          <Button variant="outline" disabled={offset === 0 || busy} onClick={() => { setSelected(null); setOffset(value => Math.max(0, value - 20)); }}>上一页</Button>
          <span>第 {Math.floor(offset / 20) + 1} 页</span>
          <Button variant="outline" disabled={offset + 20 >= query.data.total || busy} onClick={() => { setSelected(null); setOffset(value => value + 20); }}>下一页</Button>
        </div>
      </div>
      </div>
    </>}
    </section>
  </div></AccountShell>;
}

function useMemberRoleCatalog(scope: MemberScope, enabled: boolean, onAuthorityFailure: (failure: unknown) => void, includeAdministratorPermissions = false) {
  const catalogKey = ["enterprise-roles", scope.expectedUserId, scope.expectedOrganizationId];
  return useQuery({
    queryKey: includeAdministratorPermissions ? [...catalogKey, "administrator-permissions"] : catalogKey,
    queryFn: async ({ signal }) => {
      try {
        return await getEnterpriseRoles({ ...scope, signal }, { includeAdministratorPermissions });
      } catch (failure) {
        if (!signal.aborted) onAuthorityFailure(failure);
        throw failure;
      }
    },
    enabled,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });
}

function MemberDetail({ id, scope, disabled, awaitingReceipt, onClose, onSubmit, onAuthorityFailure }: { id: string; scope: MemberScope; disabled: boolean; awaitingReceipt: boolean; onClose: () => void; onSubmit: (pending: Pending) => void; onAuthorityFailure: (failure: unknown) => void }) {
  const detail = useQuery({ queryKey: ["member-detail", scope.expectedUserId, scope.expectedOrganizationId, id], queryFn: async ({ signal }) => { try { return await getMember({ ...scope, signal }, id); } catch (failure) { if (!signal.aborted) onAuthorityFailure(failure); throw failure; } }, gcTime: 0, staleTime: 0, retry: false });
  const [confirmed, setConfirmed] = useState(false);
  const data = detail.isSuccess && !detail.isFetching && detail.data.items.length === 1 ? detail.data : undefined;
  const member = data?.items[0];
  const catalog = useMemberRoleCatalog(scope, !!member?.permissions.length, onAuthorityFailure);
  const definitions = data?.roleDefinitions ?? [];
  const roleNames = displayRoles(definitions);
  const roleSummary = member && (
    <dl className={styles.currentRole}>
      <dt>当前角色</dt>
      <dd>{member.roles.map(role => Object.hasOwn(roleNames, role) ? roleNames[role] : accountRoleLabels([role])[0]).join("、") || "未授予角色"}</dd>
    </dl>
  );
  const readOnlyReason = !data?.canManage
    ? "当前账号没有调整成员角色的权限。"
    : member?.canChangeRole
      ? "当前没有其他可分配的角色。"
      : "此处仅可查看该成员的角色。请前往企业身份管理后台调整。";
  const removeDisabled = disabled || awaitingReceipt;
  return (
    <AccountDialog title="成员详情" framed className={styles.memberDialog} onClose={onClose}>
      <div className={styles.memberDialogBody}>
        {detail.isPending || detail.isFetching ? <ConsoleState kind="loading" title="正在读取成员详情" /> :
          !data || !member ? <MemberFailure code={detail.error instanceof MemberError ? detail.error.code : "MEMBER_NOT_FOUND"} /> :
        <div className={styles.detail}>
          <div className={styles.memberIdentity}>
            <h3>{member.displayName || member.loginName || "成员"}</h3>
            <p>{member.loginName || "未提供账号"}</p>
          </div>
          {canAdjustMemberRole(member, data.assignableRoles) ? (
            <MemberRoleForm
              key={member.observedVersion}
              scope={scope}
              currentRole={member.roles.length === 1 ? member.roles[0] : ""}
              roleSummary={roleSummary}
              roles={data.assignableRoles}
              definitions={definitions}
              disabled={disabled}
              awaitingReceipt={awaitingReceipt}
              onAuthorityFailure={onAuthorityFailure}
              onSave={role => onSubmit({
                key: crypto.randomUUID(),
                kind: "role",
                target: id,
                input: { role, expectedVersion: member.observedVersion },
              })}
            />
          ) : (
            <>
              {roleSummary}
              <p className={styles.readOnlyNote}>{readOnlyReason}</p>
            </>
          )}
          <MemberPermissionDetails permissions={member.permissions} catalog={catalog.isSuccess ? catalog.data.catalog : []}
            catalogLoading={member.permissions.length > 0 && catalog.isPending} catalogUnavailable={catalog.isError} />
          <details className={styles.memberRecord}>
            <summary>成员记录</summary>
            <dl className={styles.facts}>
              <div><dt>加入时间</dt><dd><time dateTime={member.createdAt}>{new Date(member.createdAt).toLocaleString()}</time></dd></div>
              <div><dt>最近变更</dt><dd><time dateTime={member.changedAt}>{new Date(member.changedAt).toLocaleString()}</time></dd></div>
              <div><dt>最近操作</dt><dd><RecentMemberActivity scope={scope} userId={member.userId} /></dd></div>
              <div><dt>成员 ID</dt><dd>{member.id}</dd></div>
              <div><dt>用户 ID</dt><dd>{member.userId}</dd></div>
            </dl>
          </details>
          {member.canRemove && (
            <details className={styles.memberRecord}>
              <summary>移除成员</summary>
              <div className={styles.removal}>
                <label>
                  <input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} disabled={removeDisabled} />
                  确认移除该成员在当前企业项目中的访问权限
                </label>
                <Button variant="destructive" disabled={removeDisabled || !confirmed} onClick={() => onSubmit({
                  key: crypto.randomUUID(), kind: "remove", target: id,
                  input: { expectedVersion: member.observedVersion },
                })}>移除成员</Button>
              </div>
            </details>
          )}
        </div>}
      </div>
      <footer><Button variant="outline" onClick={onClose}>关闭</Button></footer>
    </AccountDialog>
  );
}

function MemberRoleForm({ scope, currentRole, roleSummary, roles, definitions, disabled, awaitingReceipt, onAuthorityFailure, onSave }: {
  scope: MemberScope;
  currentRole: string;
  roleSummary: ReactNode;
  roles: MemberRole[];
  definitions: EnterpriseRole[];
  disabled: boolean;
  awaitingReceipt: boolean;
  onAuthorityFailure: (failure: unknown) => void;
  onSave: (role: MemberRole) => void;
}) {
  const id = useId();
  const [selectedRole, setSelectedRole] = useState(currentRole);
  const replacement = roles.find(role => role === selectedRole && role !== currentRole);
  const definition = definitions.find(role => role.id === replacement);
  const catalog = useMemberRoleCatalog(scope, !!definition?.modules.length, onAuthorityFailure, definition?.system);
  const roleNames = displayRoles(definitions);
  const preview = catalog.data?.items.find(role => role.id === replacement);
  const included = catalog.data?.catalog.filter(module => preview?.modules.includes(module.id)) ?? [];
  const missingCurrentRole = !roles.some(role => role === currentRole);
  const saveBlocked = disabled || awaitingReceipt;

  return (
    <form className={styles.roleEditor} onSubmit={event => {
      event.preventDefault();
      if (!saveBlocked && replacement) onSave(replacement);
    }}>
      <div className={styles.roleChangeFields}>
        {roleSummary}
        <div className={styles.roleField}>
          <label htmlFor={id}>新的成员角色</label>
          <select id={id} className={styles.select} value={selectedRole} disabled={disabled} onChange={event => setSelectedRole(event.target.value)} aria-describedby={`${id}-effect`}>
            {missingCurrentRole && (
              <option value={currentRole} disabled>
                {currentRole ? (roleNames[currentRole] ?? currentRole) : "请选择角色"}
              </option>
            )}
            {roles.map(role => <option key={role} value={role}>{roleNames[role] ?? role}</option>)}
          </select>
          <p id={`${id}-effect`}>
            {currentRole ? "保存后，所选角色会替换当前角色。" : "保存后，成员将拥有所选角色。"}
          </p>
        </div>
      </div>
      {definition && (
        <div className={styles.rolePreview} aria-live="polite">
          <strong>{definition.name}</strong>
          {included.length > 0 ? (
            <ul aria-label="角色包含的功能">{included.map(module => {
              const administratorModule = definition.system
                ? getAdministratorModuleDisplay(module.id, catalog.data?.administratorPermissions ?? null)
                : null;
              if (!administratorModule) return <li key={module.id}>{module.label}</li>;

              return <li key={module.id}>
                <span>{administratorModule.label}</span>
                {administratorModule.operations.length > 0
                  ? <ul>{administratorModule.operations.map(operation => <li key={operation}>{operation}</li>)}</ul>
                  : <p>{administratorModule.emptyStatus}</p>}
              </li>;
            })}</ul>
          ) : (
            <p>{!definition.modules.length || (preview && preview.modules.length === 0)
              ? definition.system ? "包含企业管理员的系统权限。" : "角色尚未配置可用功能。"
              : catalog.isPending ? "正在读取角色包含的功能…" : "暂时无法读取角色包含的功能。"}</p>
          )}
        </div>
      )}
      {awaitingReceipt && (
        <p className={styles.readOnlyNote} role="status">
          上一项成员操作尚未确认，暂不能保存角色。
        </p>
      )}
      <Button className={styles.saveRole} disabled={saveBlocked || !replacement} type="submit">保存角色</Button>
    </form>
  );
}
function MemberFailure({ code }: { code: string }) {
  const messages: Record<string, string> = { AUTHENTICATION_REQUIRED: "登录已失效，请重新登录", IDENTITY_CONTEXT_CHANGED: "登录身份已变化", ORGANIZATION_SELECTION_REQUIRED: "请选择当前企业", ORGANIZATION_CONTEXT_CHANGED: "当前企业已变化", PERMISSION_DENIED: "当前没有成员管理权限", MEMBER_NOT_FOUND: "当前无法读取该成员或操作", MEMBER_OPERATION_CONFLICT: "成员状态或操作已变化，请核实原操作后刷新", DEADLINE_EXCEEDED: "请求超时，写入结果需核实", OPERATION_STORAGE_UNAVAILABLE: "无法保存本次操作标识，请检查浏览器存储", INVALID_UPSTREAM_RESPONSE: "成员服务响应无效" };
  return <ConsoleState kind="error" title={messages[code] ?? "成员服务暂不可用"}>本次未取得完整结果。请确认登录和当前企业后重试；已有操作请沿原标识核实。</ConsoleState>;
}
