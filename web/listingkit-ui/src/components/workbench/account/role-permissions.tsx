"use client";
import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { isMembershipAuthorityFailure, MemberError, MemberScope } from "@/lib/api/members";
import { createEnterpriseRole, createRoleInput, EnterpriseRole, EnterpriseRoles, getEnterpriseRoles, saveEnterpriseRole, saveRoleInput } from "@/lib/api/enterprise-roles";
import { z } from "zod";
import { enterpriseRoleKey } from "@/lib/api/enterprise-role-schema";
import { Card } from "@/components/ui/card";
import { AccountDialog } from "./account-dialog";
import { AccountShell } from "./account-shell";
import { OrganizationIdentity } from "./organization-identity";
import { ConsoleState } from "../console/console-page";
import accountStyles from "./account.module.css";
import memberStyles from "./members.module.css";
import styles from "./roles.module.css";

type Intent = { key: string; id: string; input: { name?: string; modules: string[]; expectedVersion?: number } };

const administratorOperationGroups = new Map<string, { label: string; operations: Record<string, string[]> }>([
  ["plans", {
    label: "套餐与权益",
    operations: {
      "workbench.commercial.read": ["查看套餐与权益"],
      "workbench.commercial.purchase": ["购买资源"],
      "workbench.commercial.wallet_topup": ["企业钱包充值"],
    },
  }],
  ["members", {
    label: "成员与权限",
    operations: {
      "workbench.organization_member.read": ["查看成员"],
      "workbench.organization_member.manage": ["邀请成员", "管理自定义角色", "调整成员角色"],
    },
  }],
]);

export function RolePermissions({ scope, organizationName }: { scope: MemberScope; organizationName: string }) {
  const queryClient = useQueryClient();
  const catalogKey = ["enterprise-roles", scope.expectedUserId, scope.expectedOrganizationId];
  const query = useQuery({
    queryKey: [...catalogKey, "administrator-permissions"],
    queryFn: ({ signal }) => getEnterpriseRoles({ ...scope, signal }, { includeAdministratorPermissions: true }),
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  const [selected, setSelected] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [intent, setIntent] = useState<Intent | null>(null);
  const [storageError, setStorageError] = useState(false);
  const [authorityFailed, setAuthorityFailed] = useState(false);
  const key = `enterprise-role.intent:${JSON.stringify([scope.expectedUserId, scope.expectedOrganizationId])}`;
  const controller = useRef<AbortController | null>(null), active = useRef(false);
  useEffect(() => {
    const c = new AbortController(); controller.current = c;
    queueMicrotask(() => { if(c.signal.aborted) return; try { const raw = sessionStorage.getItem(key); if (raw) { const value = JSON.parse(raw); if (!z.uuid().safeParse(value.key).success || (value.id !== "" && !enterpriseRoleKey.safeParse(value.id).success)) throw new Error("invalid intent"); const parsed = value.id ? saveRoleInput.parse(value.input) : createRoleInput.parse(value.input); setIntent({ key: value.key, id: value.id, input: parsed }); } } catch { setStorageError(true); } });
    return () => c.abort();
  }, [key]);
  async function run(value: Intent) {
    const c = controller.current; if (!c || c.signal.aborted || active.current || !query.data?.canManage || query.isFetching || authorityFailed || storageError) return;
    active.current = true; setBusy(true); setError("");
    try {
      sessionStorage.setItem(key, JSON.stringify(value)); setIntent(value);
      const request = { ...scope, signal: c.signal };
      if (value.id) await saveEnterpriseRole(request, value.key, value.id, saveRoleInput.parse(value.input));
      else await createEnterpriseRole(request, value.key, createRoleInput.parse(value.input));
      if (!c.signal.aborted) {
        sessionStorage.removeItem(key);
        setIntent(null);
        setSelected(null);
        setCreating(false);
        await query.refetch();
        void queryClient.invalidateQueries({ queryKey: catalogKey, exact: true });
        void queryClient.invalidateQueries({ queryKey: ["members", scope.expectedUserId, scope.expectedOrganizationId] });
      }
    } catch (failure) {
      if (!c.signal.aborted) {
        if (isMembershipAuthorityFailure(failure)) {
          setAuthorityFailed(true);
          setCreating(false);
          setSelected(null);
        }
        if (failure instanceof MemberError && [400, 403, 409].includes(failure.status)) {
          sessionStorage.removeItem(key);
          setIntent(null);
          if (!isMembershipAuthorityFailure(failure)) void query.refetch();
          setError(failure.status === 409 ? "角色已变化或名称已存在，请重新读取后修改。" : "无法保存，请检查角色名称和所选权限后重试。");
        } else {
          setCreating(false);
          setSelected(null);
          setError("本次尚未取得保存结果，请核实原操作。");
        }
      }
    } finally { active.current = false; if (!c.signal.aborted) setBusy(false); }
  }
  const data = query.isSuccess && !authorityFailed ? query.data : undefined;
  const role = data?.items.find(item => item.id === selected);
  const formOpen = creating || !!role;
  const locked = busy || !!intent || storageError || query.isFetching;
  const mayCreate = !!data?.canCreate && !locked;
  const refresh = async () => {
    const result = await query.refetch();
    if (result.isSuccess) setAuthorityFailed(false);
  };
  const closeDialog = () => {
    if (busy) return;
    setCreating(false);
    setSelected(null);
    setError("");
  };

  return <AccountShell pathname="/workbench/account/organization/roles" title="角色权限"
    description="查看企业角色及其可用模块。自定义角色可分配给企业成员。"
    actions={data?.canManage ? <div className={styles.createAction}>
      <Button disabled={!mayCreate} onClick={() => setCreating(true)}>新建角色</Button>
      {!data.canCreate && <small>当前企业没有可用的角色名额</small>}
    </div> : undefined}>
    {query.isPending ? <ConsoleState kind="loading" title="正在读取当前企业的角色权限" /> :
      !data ? <ConsoleState kind="error" title="角色权限暂不可用">
        <Button variant="outline" disabled={query.isFetching} onClick={() => void refresh()}>重新读取角色</Button>
      </ConsoleState> :
      <div className={styles.page}>
        <Card className={accountStyles.enterpriseHeader}><OrganizationIdentity name={organizationName} detail="当前企业" /></Card>
        <RoleSummary data={data} />
        {(storageError || (error && !formOpen)) && <p className={styles.notice} role="alert">
          {storageError ? "暂不能更改角色，请检查浏览器是否允许保存操作信息。" : error}
        </p>}
        {intent && <div className={styles.notice}>
          <p>有一项角色保存结果待确认。操作编号：{intent.key}</p>
          <Button disabled={busy || !data.canManage || query.isFetching || storageError} variant="outline" onClick={() => void run(intent)}>核实原保存</Button>
        </div>}
        <section className={memberStyles.listPanel} aria-labelledby="organization-role-list">
          <h2 id="organization-role-list">企业角色</h2>
          <div className={styles.tableWrap} role="region" aria-label="角色表格，可横向滚动" tabIndex={0}>
            <table className={styles.table}>
              <thead><tr><th scope="col">角色名称</th><th scope="col">权限范围</th><th scope="col">性质</th><th scope="col">操作</th></tr></thead>
              <tbody>{data.items.map(item => {
                const modules = data.catalog.filter(module => item.modules.includes(module.id)).map(module =>
                  item.system ? administratorOperationGroups.get(module.id)?.label ?? module.label : module.label,
                );
                const action = item.system || !data.canManage ? "查看权限" : "配置权限";
                return <tr key={item.id}>
                  <th scope="row">{item.name}</th>
                  <td>{modules.join("、") || "未配置模块权限"}</td>
                  <td>{item.system ? "系统角色" : "自定义角色"}</td>
                  <td><Button variant="ghost" disabled={locked} aria-label={action + "：" + item.name} onClick={() => setSelected(item.id)}>{action}</Button></td>
                </tr>;
              })}</tbody>
            </table>
          </div>
          <Button asChild variant="outline"><Link href="/workbench/account/organization/members" prefetch={false}>管理成员角色</Link></Button>
        </section>
        {creating && <AccountDialog title="新建角色" onClose={closeDialog}>
          {error && <p className={styles.notice} role="alert">{error}</p>}
          <NewRole data={data} disabled={locked || !data.canCreate} cancel={closeDialog} submit={(name, modules) => void run({ key: crypto.randomUUID(), id: "", input: { name, modules } })} />
        </AccountDialog>}
        {role && <AccountDialog title={role.system || !data.canManage ? "查看角色权限" : "配置角色权限"} onClose={closeDialog} framed className={styles.permissionDialog}>
          {error && <p className={styles.notice} role="alert">{error}</p>}
          <RoleEditor key={role.id + ":" + role.version} role={role} data={data} disabled={locked} busy={busy} onCancel={closeDialog}
            onSave={modules => void run({ key: crypto.randomUUID(), id: role.id, input: { modules, expectedVersion: role.version } })} />
        </AccountDialog>}
      </div>}
  </AccountShell>;
}

function RoleSummary({ data }: { data: EnterpriseRoles }) {
  const system = data.items.filter(role => role.system).length;
  return <section className={memberStyles.roleMetrics} aria-label="角色摘要">
    <article><span>系统角色</span><strong>{system}</strong><small>管理员权限由系统管理</small></article>
    <article><span>自定义角色</span><strong>{data.items.length - system}</strong><small>由企业按需设置</small></article>
  </section>;
}

function RoleEditor({ role, data, disabled, busy, onCancel, onSave }: {
  role: EnterpriseRole;
  data: EnterpriseRoles;
  disabled: boolean;
  busy: boolean;
  onCancel: () => void;
  onSave: (modules: string[]) => void;
}) {
  const [modules, setModules] = useState(role.modules);
  const editable = !role.system && data.canManage;
  const changed = modules.length !== role.modules.length || modules.some(module => !role.modules.includes(module));
  return <section className={styles.configuration} aria-label="角色模块权限">
    <h3>{role.name}</h3>
    <p>{role.system ? "管理员的权限由系统授予。具体操作能否办理，以对应页面的提示为准。" : "角色控制可使用的业务模块。企业管理和财务权限按现有授权单独管理。"}</p>
    <div className={styles.permissionTree} tabIndex={0} role="region" aria-label="模块权限列表">
      <ModuleTree catalog={data.catalog} modules={modules} disabled={disabled || !editable} change={setModules}
        readOnly={!editable} administratorPermissions={role.system ? data.administratorPermissions ?? null : undefined} />
    </div>
    <footer>
      <Button variant="outline" disabled={busy} onClick={onCancel}>{editable ? "取消" : "关闭"}</Button>
      {editable && <Button disabled={disabled || !changed} onClick={() => onSave(modules)}>保存</Button>}
    </footer>
  </section>;
}
function NewRole({ data, disabled, submit, cancel }: { data: EnterpriseRoles; disabled: boolean; submit: (name: string, modules: string[]) => void; cancel: () => void }) {
  const [name, setName] = useState(""), [modules, setModules] = useState<string[]>([]);
  return <form onSubmit={e => { e.preventDefault(); if (createRoleInput.safeParse({ name, modules }).success) submit(name, modules); }}><label className={styles.nameField}>角色名称<input autoComplete="off" value={name} disabled={disabled} onChange={e => setName([...e.target.value].slice(0, 40).join(""))} placeholder="请输入角色名称" required /><small>{[...name].length}/40</small></label><h3>模块权限</h3><div className={styles.modalTree}><ModuleTree catalog={data.catalog} modules={modules} disabled={disabled} change={setModules} checkboxes /></div><footer><Button variant="outline" type="button" disabled={disabled} onClick={cancel}>取消</Button><Button type="submit" disabled={disabled || !createRoleInput.safeParse({ name, modules }).success}>创建</Button></footer></form>;
}
function ModuleTree({ catalog, modules, disabled, change, checkboxes = false, readOnly = false, administratorPermissions }: {
  catalog: EnterpriseRoles["catalog"]; modules: string[]; disabled: boolean; change: (modules: string[]) => void;
  checkboxes?: boolean; readOnly?: boolean; administratorPermissions?: string[] | null;
}) {
  const groups = [...new Set(catalog.map(m => m.group))];
  const toggle = (id: string) => change(modules.includes(id) ? modules.filter(m => m !== id) : [...modules, id]);
  return <div className={checkboxes ? undefined : styles.moduleList}>
    {groups.map(group => {
      const groupModules = catalog.filter(module => module.group === group);
      const count = groupModules.filter(module => modules.includes(module.id)).length;
      const rows = groupModules.map(module => {
        const included = modules.includes(module.id);
        const administratorModule = administratorPermissions !== undefined ? administratorOperationGroups.get(module.id) : undefined;
        if (administratorModule) {
          const operations = Object.entries(administratorModule.operations)
            .filter(([permission]) => administratorPermissions?.includes(permission))
            .flatMap(([, labels]) => labels);
          return <div className={`${styles.module} ${styles.grantedModule}`} key={module.id}>
            {administratorModule.label !== group && <span>{administratorModule.label}</span>}
            {operations.length > 0
              ? <ul>{operations.map(operation => <li key={operation}>{operation}</li>)}</ul>
              : <small>{administratorPermissions ? "未包含" : "暂无法确认操作权限"}</small>}
          </div>;
        }
        const action = included ? "移除" : "添加";
        return <div className={styles.module} key={module.id}>
          {checkboxes ? (
            <label>
              <input type="checkbox" checked={included} disabled={disabled || !module.available} onChange={() => toggle(module.id)} />
              {module.label}
            </label>
          ) : <span>{module.label}</span>}
          {!module.available ? <small>尚未开放</small> : !checkboxes && (
            readOnly ? <small>{included ? "已包含" : "未包含"}</small> :
              <Button variant="outline" size="sm" disabled={disabled} aria-label={action + module.label} onClick={() => toggle(module.id)}>{action}</Button>
          )}
        </div>;
      });
      return checkboxes ? (
        <details key={group} className={styles.group}>
          <summary><strong>{group}</strong><span>{count}项</span></summary>
          {rows}
        </details>
      ) : (
        <section key={group} className={styles.moduleGroup}>
          <header><h4>{group}</h4><span>{count} 项</span></header>
          {rows}
        </section>
      );
    })}
  </div>;
}
