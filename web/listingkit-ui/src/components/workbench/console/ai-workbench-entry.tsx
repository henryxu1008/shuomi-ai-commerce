"use client";

import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import type { AIWorkbenchEntryCapabilities } from "@/lib/workbench/ai-workbench-entry";
import { availableAIWorkbenchEntries } from "./ai-workbench-access";
import { ConsolePage, ConsoleState } from "./console-page";
import styles from "./ai-workbench-home.module.css";

const guide = [
  { title: "描述你的目标", description: "从硕米Chat发起工作", tone: "blue" },
  { title: "跟进任务执行", description: "查看进度和待确认事项", tone: "green" },
  { title: "按需使用资源", description: "管理项目，查阅知识和技能", tone: "purple" },
  { title: "查看并复用成果", description: "回顾已保存的报告", tone: "amber" },
];

const entries = [
  {
    title: "硕米Chat",
    path: "/workbench/ai/chat",
    destination: "/workbench/ai/chat/new",
    description: "用自然语言描述经营需求，或查找历史会话。进入后可查看当前可用的操作。",
    topics: ["新建会话", "收藏会话"],
  },
  {
    title: "任务中心",
    path: "/workbench/ai/tasks",
    description: "集中查看业务任务的执行进度，处理需要你确认的事项。",
    topics: ["进行中", "待确认"],
  },
  {
    title: "项目中心",
    path: "/workbench/ai/projects",
    description: "围绕店铺、品牌或经营计划整理工作，持续跟进项目目标与进展。",
    topics: ["我的项目", "项目模板"],
  },
  {
    title: "知识库",
    path: "/workbench/ai/knowledge",
    description: "查阅硕米维护的应用指南，也可在功能开通后管理企业共享资料。",
    topics: ["官方知识库", "我的知识库"],
  },
  {
    title: "技能库",
    path: "/workbench/agents/skills",
    destination: "/workbench/agents/skills/official",
    description: "查看官方技能模板，复用商品标题和图片的处理方法。",
    topics: ["官方模板", "我的技能"],
  },
  {
    title: "我的报告",
    path: "/workbench/ai/reports",
    description: "回顾已保存的工作报告，收藏重要结果并按需下载。",
    topics: ["最近报告", "收藏报告"],
  },
] as const;

export function AIWorkbenchEntry(props: Omit<AIWorkbenchEntryCapabilities, "aiWorkbenchAvailable" | "projectCenterAvailable">) {
  const context = useWorkbenchContext();
  if (context.isLoading || context.isSwitching || context.selectionRequired || !context.effectiveOrganization || context.error || context.blockingError) {
    return <ConsoleState kind="loading" title="正在读取工作台..." />;
  }

  const available = availableAIWorkbenchEntries({
    ...props,
    aiWorkbenchAvailable: context.aiWorkbenchAvailable,
    imageDeliveryTasksAvailable: context.imageDeliveryTasksAvailable,
    projectCenterAvailable: context.projectCenterAvailable,
    userId: context.user?.id,
    permissions: context.permissions,
  });

  return (
    <ConsolePage
      layout="overview"
      breadcrumbs={[{ label: "AI工作台" }]}
      title="说出需求，让 AI 帮你推进每一步"
      description="从对话发起工作，按需跟进任务、管理项目、查阅知识、使用技能，并回顾已保存的报告。"
    >
      <div className={styles.content}>
        <ol className={styles.guide} aria-label="使用指引" role="list">
          {guide.map((step, index) => (
            <li key={step.title} data-tone={step.tone}>
              <span className={styles.stepNumber} aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
              <div>
                <strong>{step.title}</strong>
                <p>{step.description}</p>
              </div>
            </li>
          ))}
        </ol>

        <nav className={styles.cards} aria-label="AI工作台入口">
          {entries.map(entry => (
            <Card key={entry.path} className={styles.card}>
              <h2>{entry.title}</h2>
              <p>{entry.description}</p>
              <div className={styles.entryFooter}>
                <ul className={styles.topics} role="list">
                  {entry.topics.map(topic => <li key={topic}>{topic}</li>)}
                </ul>
                {available[entry.path] ? (
                  <Button asChild className={styles.action}>
                    <Link href={"destination" in entry ? entry.destination : entry.path} prefetch={false} aria-label={`进入${entry.title}`}>
                      进入
                    </Link>
                  </Button>
                ) : <span className={styles.unavailable}>暂不可用</span>}
              </div>
            </Card>
          ))}
        </nav>

        <p className={styles.tip}>
          <strong>使用建议</strong>
          <span>各模块可独立使用。可进入的模块取决于企业已开通的功能和你的权限。</span>
        </p>
      </div>
    </ConsolePage>
  );
}
