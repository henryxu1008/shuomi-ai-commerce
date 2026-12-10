"use client";

import type { RefObject } from "react";
import Link from "next/link";
import * as Popover from "@radix-ui/react-popover";
import { skipToken, useQuery } from "@tanstack/react-query";
import { ChevronDown, LogOut, UserCircle2, UserRound, UsersRound, X } from "lucide-react";
import { getAccountProfile } from "@/lib/api/account";
import toolbarStyles from "./workbench-toolbar.module.css";

export function WorkbenchAccountPopover({
  userId, organizationName, onSwitchOrganization, triggerRef, iconOnly = false,
}: {
  userId?: string;
  organizationName?: string;
  onSwitchOrganization?: () => void;
  triggerRef: RefObject<HTMLButtonElement | null>;
  iconOnly?: boolean;
}) {
  const profileAction = (
    <Popover.Close asChild type={undefined}>
      <Link href="/workbench/account/profile" prefetch={false}>
        {iconOnly ? <UserCircle2 size={16} aria-hidden="true" /> : null}
        账户资料
      </Link>
    </Popover.Close>
  );
  const switchAction = onSwitchOrganization ? (
    <Popover.Close className="console-user-action" aria-haspopup="dialog" onClick={onSwitchOrganization}>
      {iconOnly ? <UsersRound size={16} aria-hidden="true" /> : null}
      切换企业
    </Popover.Close>
  ) : null;

  return (
    <Popover.Root>
      <Popover.Trigger
        ref={triggerRef}
        className={iconOnly ? toolbarStyles.accountTrigger : "console-user-trigger"}
        aria-label="我的账户"
        title={iconOnly ? "我的账户" : undefined}
      >
        {iconOnly ? (
          <>
            <UserRound size={21} aria-hidden="true" />
            {userId ? <span className={toolbarStyles.accountSignedIn} aria-hidden="true" /> : null}
          </>
        ) : (
          <>我的账户<ChevronDown aria-hidden="true" className="console-user-chevron" size={16} strokeWidth={1.5} /></>
        )}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          className={iconOnly ? `console-user-popover ${toolbarStyles.accountPopover}` : "console-user-popover"}
          aria-label="账户快捷操作"
          align="end"
          sideOffset={iconOnly ? 11 : 8}
          collisionPadding={12}
        >
          <div className={iconOnly ? toolbarStyles.accountHeader : undefined}>
            {iconOnly ? null : <p className="text-xs text-muted-foreground">已登录账号</p>}
            <AccountIdentity userId={userId} showEmail={iconOnly} />
            {organizationName !== undefined ? (
              <div className={iconOnly ? toolbarStyles.accountOrganization : "mt-3 border-t border-border pt-3"}>
                <p className="text-xs text-muted-foreground">当前企业</p>
                <p className={iconOnly ? undefined : "mt-1 break-words text-sm"}>{organizationName.trim() || "名称未提供"}</p>
              </div>
            ) : null}
          </div>
          <div className={iconOnly ? toolbarStyles.accountActions : undefined}>
            {iconOnly ? <>{profileAction}{switchAction}</> : <>{switchAction}{profileAction}</>}
            <a className={iconOnly ? toolbarStyles.accountLogout : undefined} href="/api/zitadel-auth/logout">
              {iconOnly ? <LogOut size={16} aria-hidden="true" /> : null}
              退出登录
            </a>
          </div>
          {iconOnly ? (
            <Popover.Close className={toolbarStyles.accountClose} aria-label="关闭账户菜单">
              <X size={16} aria-hidden="true" />
            </Popover.Close>
          ) : null}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}

function AccountIdentity({ userId, showEmail }: { userId?: string; showEmail: boolean }) {
  const profile = useQuery({
    queryKey: ["account", "popover-profile", userId],
    queryFn: userId ? async ({ signal }) => {
      const account = await getAccountProfile({ expectedUserId: userId, signal });
      return { name: account.displayName?.trim(), email: account.email?.trim() };
    } : skipToken,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const fallback = userId && profile.isPending ? "正在读取姓名…" : "当前账户";
  const email = profile.isSuccess && showEmail ? profile.data.email : undefined;

  return (
    <>
      <p className={showEmail ? toolbarStyles.accountName : "mt-1 break-words text-sm"} role="status">
        {(profile.isSuccess ? profile.data.name : undefined) || fallback}
      </p>
      {email ? <p className={toolbarStyles.accountEmail}>{email}</p> : null}
    </>
  );
}
