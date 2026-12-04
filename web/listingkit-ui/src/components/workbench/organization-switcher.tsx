"use client";

import { useId, useState } from "react";
import { Building2, Search } from "lucide-react";

import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { accountRoleLabels } from "./account/account-role-labels";
import styles from "./organization-switcher.module.css";

export function OrganizationSwitcher({ onConfirm, onCancel }: { onConfirm?: () => void; onCancel?: () => void }) {
  const controlId = useId();
  const [search, setSearch] = useState("");
  const [selectedOrganizationId, setSelectedOrganizationId] = useState<string | null>(null);
  const {
    organizations,
    effectiveOrganization,
    homeOrganizationId,
    selectionRequired,
    isLoading,
    isSwitching,
    blockingError,
    switchOrganization,
  } = useWorkbenchContext();

  if (blockingError) {
    return (
      <p className="text-sm text-destructive" role="alert">
        {workbenchErrorMessage(blockingError.code)}
      </p>
    );
  }

  if (isLoading) {
    return <p className="text-sm text-muted-foreground">正在加载企业...</p>;
  }

  if (organizations.length <= 1) {
    return (
      <div aria-label="当前企业" className="min-w-0">
        <p className="text-xs text-muted-foreground">当前企业</p>
        <p className="truncate text-sm font-medium">
          {organizations[0]?.name ?? "暂无可用企业"}
        </p>
      </div>
    );
  }

  const currentOrganization = selectionRequired ? null : effectiveOrganization;
  const currentId = currentOrganization?.id;
  const selectedId = organizations.find(organization => organization.id === selectedOrganizationId)?.id ?? currentId;
  const term = search.trim().toLocaleLowerCase();
  const visibleOrganizations = organizations.filter(({ name }) => name.toLocaleLowerCase().includes(term));
  const canConfirm = !isSwitching && selectedId !== currentId &&
    visibleOrganizations.some(organization => organization.id === selectedId);

  function confirmSwitch() {
    if (!canConfirm || !selectedId) return;
    setSelectedOrganizationId(null);
    onConfirm?.();
    switchOrganization(selectedId);
  }

  return (
    <div className={styles.panel}>
      <div className={styles.current}>
        <span className={styles.icon}><Building2 size={20} aria-hidden="true" /></span>
        <div className={styles.details}>
          <p className={styles.meta}>当前企业</p>
          <p className={styles.name}>{currentOrganization?.name || "尚未选择企业"}</p>
          {currentOrganization?.roles.length ? (
            <p className={styles.meta}>{accountRoleLabels(currentOrganization.roles).join("、")}</p>
          ) : null}
        </div>
        {currentOrganization && <span className={styles.active}>使用中</span>}
      </div>

      <div className={styles.search}>
        <Label htmlFor={controlId}>搜索企业</Label>
        <div className={styles.searchField}>
          <Search size={17} aria-hidden="true" />
          <Input
            id={controlId}
            className="pl-9"
            type="search"
            placeholder="搜索企业名称"
            value={search}
            disabled={isSwitching}
            onChange={event => setSearch(event.currentTarget.value)}
          />
        </div>
      </div>

      <fieldset className={styles.options} disabled={isSwitching} aria-busy={isSwitching}>
        <legend className={styles.legend}>选择企业</legend>
        <div className={styles.list}>
          {visibleOrganizations.length === 0 ? <p className={styles.empty} role="status">没有找到匹配的企业</p> : null}
          {visibleOrganizations.map(({ id, name, roles }) => {
            const details = accountRoleLabels(roles);
            if (id === homeOrganizationId) details.push("所属企业");
            return (
              <label key={id} className={styles.option}>
                <span className={styles.icon}><Building2 size={17} aria-hidden="true" /></span>
                <span className={styles.details}>
                  <span className={styles.name}>{name}</span>
                  {details.length > 0 && <span className={styles.meta}>{details.join(" · ")}</span>}
                </span>
                {id === currentId && <span className={styles.active}>使用中</span>}
                <input type="radio" name={controlId} value={id} checked={selectedId === id} onChange={() => setSelectedOrganizationId(id)} />
              </label>
            );
          })}
        </div>
      </fieldset>

      <footer className={styles.actions}>
        {onCancel ? <Button type="button" variant="outline" onClick={onCancel}>取消</Button> : null}
        <Button type="button" disabled={!canConfirm} onClick={confirmSwitch}>确认切换</Button>
      </footer>
    </div>
  );
}

export function workbenchErrorMessage(code: string) {
  switch (code) {
    case "AUTHENTICATION_REQUIRED":
      return "登录状态已失效，请重新登录";
    case "ORGANIZATION_ACCESS_DENIED":
      return "你没有访问所选企业的权限";
    case "ORGANIZATION_ACCESS_REVOKED":
      return "你对所选企业的访问权限已被撤销";
    case "ORGANIZATION_SUSPENDED":
      return "所选企业当前不可用";
    case "DEPENDENCY_UNAVAILABLE":
      return "企业权限服务暂时不可用，请稍后重试";
    default:
      return "工作台访问状态无法确认，请重试";
  }
}
