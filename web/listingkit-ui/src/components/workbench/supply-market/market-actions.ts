import type { MarketCommand } from "@/lib/contracts/supply-market";

export const categoryTitles = {category_create:"新增类目",category_rename:"修改类目名称",category_disable:"停用类目",category_enable:"恢复类目"};
export const actionNames: Record<string, string> = {
  ...categoryTitles,
  select_release: "加入我的数据",
  submit_selected:"提交优选申请",
  create_official_draft:"建立发布草稿",
  submit_connection:"提交货盘对接",
  evaluate:"开始评估",
  request_supplement:"要求补充",
  supplement:"补充资料",
  approve:"审核通过",
  reject:"未通过",
  publish:"明确发布",
  revoke:"撤销发布",
  confirm_plan:"线下方案已确认",
  close:"结束对接",
  confirm_category:"确认类目",
} satisfies Record<MarketCommand["action"], string>;
