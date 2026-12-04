export const administratorOperationGroups = new Map<string, { label: string; operations: Record<string, string[]> }>([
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

export function getAdministratorModuleDisplay(moduleId: string, permissions: readonly string[] | null) {
  const group = administratorOperationGroups.get(moduleId);
  if (!group) return null;

  const operations = Object.entries(group.operations)
    .filter(([permission]) => permissions?.includes(permission))
    .flatMap(([, labels]) => labels);

  return {
    label: group.label,
    operations,
    emptyStatus: permissions === null ? "暂无法确认操作权限" : "未包含",
  };
}
