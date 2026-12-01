import { enterpriseRoleKey } from "@/lib/api/enterprise-role-schema";

const enterpriseRoleLabels = new Map([
  ["listingkit_admin", "企业管理员"],
  ["listingkit_viewer", "查看者"],
  ["viewer", "查看者"],
  ["platform_admin", "平台管理员"],
]);

export function accountRoleLabels(roles: readonly string[]) {
  return [...new Set(roles.map(role =>
    enterpriseRoleLabels.get(role) ?? (enterpriseRoleKey.safeParse(role).success ? "自定义角色" : "角色名称暂未提供"),
  ))];
}
