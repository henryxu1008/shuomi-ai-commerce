import type { ReactNode } from "react";
import { ConsolePage } from "../console/console-page";
import { KnowledgeNavigation } from "./knowledge-navigation";

const root = "/workbench/ai/knowledge";
const home = { label: "知识库", href: root };
const workbench = { label: "AI工作台", href: "/workbench/ai" };

export const officialKnowledgeDescription = "由硕米维护的应用指南，查看正文、版本和内容依据。AI 引用尚未开放。";
export const enterpriseKnowledgeDescription = "知识库归当前企业所有，默认不会自动用于 AI。支持 TXT、Markdown、可提取正文的 PDF 和 DOCX，不支持扫描件 OCR。";

const views = {
  home: { title: "知识库", description: "知识库完全可选。企业共享资料默认不会自动引用。", breadcrumbs: [workbench, home] },
  official: { title: "官方知识库", description: officialKnowledgeDescription, breadcrumbs: [workbench, home, { label: "官方知识库" }] },
  mine: { title: "我的知识库（当前企业）", description: enterpriseKnowledgeDescription, breadcrumbs: [workbench, home, { label: "我的知识库" }] },
};

export function KnowledgeListLayout({ view, enterpriseAvailable, actions, children }: {
  view: keyof typeof views;
  enterpriseAvailable: boolean;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return <ConsolePage layout="overview" {...views[view]} actions={actions}>
    <KnowledgeNavigation current={view} enterpriseAvailable={enterpriseAvailable} />
    {children}
  </ConsolePage>;
}
