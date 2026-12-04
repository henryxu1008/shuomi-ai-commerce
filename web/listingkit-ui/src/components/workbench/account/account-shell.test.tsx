import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { AccountShell } from "./account-shell";

afterEach(cleanup);
it.each([
  ["/workbench/account/organization/members", "成员管理"],
  ["/workbench/account/organization/roles", "角色权限"],
  ["/workbench/account/organization/resources", "资源与额度"],
  ["/workbench/account/organization/audit", "操作记录"],
  ["/workbench/account/organization/resources/source-accounts", "源账号"],
])("provides the canonical account breadcrumb for %s", (pathname, title) => {
  render(<AccountShell pathname={pathname} title={title}><p>真实内容</p></AccountShell>);
  const breadcrumb = within(screen.getByRole("navigation", { name: "面包屑" }));
  expect(breadcrumb.getByRole("link", { name: "我的账户" })).toHaveAttribute("href", "/workbench/account");
  expect(breadcrumb.getByRole("link", { name: "企业空间" })).toHaveAttribute("href", "/workbench/account/organization");
  expect(breadcrumb.getByText(title)).toHaveAttribute("aria-current", "page");
  expect(screen.getByRole("heading", { level: 1, name: title })).toBeVisible();
});

it.each([
  ["账户概览", "/workbench/account/profile"],
  ["账户设置", "/workbench/account/profile/settings"],
  ["经营画像", "/workbench/account/profile/business"],
  ["认证信息", "/workbench/account/profile/verification"],
])("links to each existing profile route and selects %s", (current, pathname) => {
  render(<AccountShell pathname={pathname} title={current}><p>真实内容</p></AccountShell>);
  const navigation = within(screen.getByRole("navigation", { name: "账户资料导航" }));
  expect(navigation.getAllByRole("link").map(link => link.textContent)).toEqual(["账户概览", "账户设置", "经营画像", "认证信息"]);
  expect(navigation.getByRole("link", { current: "page", name: current })).toHaveAttribute("href", pathname);
});

it.each([
  ["/workbench/account/organization/members", "企业空间业务导航", "成员管理", ["企业空间", "成员管理", "角色权限", "资源与额度", "操作记录"]],
  ["/workbench/account/organization/roles", "企业空间业务导航", "角色权限", ["企业空间", "成员管理", "角色权限", "资源与额度", "操作记录"]],
  ["/workbench/account/referrals/earnings", "推广与收益业务导航", "收益明细", ["推广与收益", "推广中心", "收益明细", "提现管理", "推广规则"]],
])("uses the canonical business navigation on %s", (pathname, label, current, links) => {
  render(<AccountShell pathname={pathname} title={current}><p>真实内容</p></AccountShell>);
  const navigation = within(screen.getByRole("navigation", { name: label }));
  expect(navigation.getAllByRole("link").map(link => link.textContent)).toEqual(links);
  expect(navigation.getByRole("link", { current: "page", name: current })).toHaveAttribute("href", pathname);
});
