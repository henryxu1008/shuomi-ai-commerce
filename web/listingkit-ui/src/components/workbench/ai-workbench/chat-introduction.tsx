import { useState, type ReactNode } from "react";
import { ArrowUpRight, FileText, ListChecks, Maximize2, Minimize2, PenLine } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { getAccountProfile } from "@/lib/api/account";
import { Button } from "@/components/ui/button";
import styles from "./chat-page.module.css";

const contentExamples = [
  { title: "整理商品内容", description: "把已保存商品的描述和卖点整理成英文", prompt: "把这个商品的描述和卖点整理成英文，保留已有资料支持的品牌、型号和规格。" },
  { title: "优化商品标题", description: "保留品牌、型号和规格，让标题更清楚", prompt: "优化这个商品的标题，保留已核实的品牌、型号和规格，突出已有资料支持的卖点。" },
  { title: "完善商品卖点", description: "根据已确认的资料，梳理清楚的商品卖点", prompt: "根据这个商品已保存的资料整理商品卖点，缺少依据的内容请列出供我确认。" },
];

const exampleIcons = [FileText, PenLine, ListChecks];

export function ChatGreeting({ children, titleId }: { children?: ReactNode; titleId?: string }) {
  return <div className={styles.composeHeading}>
    <svg aria-hidden="true" className={styles.brand} viewBox="0 0 96 80" fill="none">
      <defs>
        <linearGradient id="sumi-rice" x1="17" y1="68" x2="57" y2="6" gradientUnits="userSpaceOnUse">
          <stop stopColor="#6146e4"/><stop offset=".55" stopColor="#9485ff"/><stop offset="1" stopColor="#bfcaff"/>
        </linearGradient>
        <linearGradient id="sumi-fold" x1="32" y1="73" x2="76" y2="18" gradientUnits="userSpaceOnUse">
          <stop stopColor="#9686ff"/><stop offset=".46" stopColor="#6354eb"/><stop offset="1" stopColor="#85d9ff"/>
        </linearGradient>
      </defs>
      <path d="M30 69C4 60 13 21 51 9c12-4 18 1 16 8-3 11-18 13-26 22-7 8-1 18-11 30Z" fill="url(#sumi-rice)"/>
      <path d="M24 68c13 1 12-17 20-26 9-10 24-12 27-24 12 17-3 44-25 52-8 3-17 3-22-2Z" fill="url(#sumi-fold)"/>
      <path d="M78 48q0 10 11 11-11 1-11 12-1-11-12-12 11-1 12-11Z" fill="#968aff"/>
    </svg>
    <h2 id={titleId}>有什么想交给<span>硕米</span>？</h2>
    {children}
  </div>;
}

export function ChatPromptExamples({ onExample, examples = contentExamples }: {
  onExample: (prompt: string) => void;
  examples?: typeof contentExamples;
}) {
  return <div className={styles.promptExamples} role="group" aria-label="选用示例填入输入框">
    {examples.map((example, index) => {
      const Icon = exampleIcons[index % exampleIcons.length];
      return <button key={example.title} type="button" onClick={() => onExample(example.prompt)}>
        <Icon aria-hidden="true"/><span><strong>{example.title}</strong><small>{example.description}</small></span>
        <ArrowUpRight aria-hidden="true"/>
      </button>;
    })}
  </div>;
}

export function ChatComposeWorkspace({
  createAction, directCompose, canUse, userId, navigation, workModes, workModeLabel = "创建会话", onExample, examples,
}: {
  createAction: ReactNode;
  directCompose: boolean;
  canUse: boolean;
  userId: string;
  navigation: ReactNode;
  workModes?: ReactNode;
  workModeLabel?: string;
  onExample?: (prompt: string) => void;
  examples?: typeof contentExamples;
}) {
  const [expanded, setExpanded] = useState(false);
  const profile = useQuery({
    queryKey: ["account", "chat-display-name", userId],
    queryFn: ({ signal }) => getAccountProfile({ expectedUserId: userId, signal }),
    gcTime: 0, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const name = profile.isSuccess && !profile.isFetching ? profile.data.displayName?.trim() : "";
  const displayName = name && name !== userId && !/^\d+$/.test(name) ? name : "";
  return <div id="chat-compose-workspace" className={styles.newWorkspace} data-compose={directCompose && canUse || undefined}>
    <section className={styles.composeMain} aria-labelledby="chat-new-goal">
      <header className={styles.composeHeader}>
        {navigation}
        {canUse && <Button type="button" variant="ghost" size="sm" aria-expanded={expanded} aria-controls="chat-compose-workspace"
          onClick={() => setExpanded(value => !value)}>
          {expanded ? <Minimize2 aria-hidden="true" /> : <Maximize2 aria-hidden="true" />}
          {expanded ? "恢复布局" : "展开会话"}
        </Button>}
      </header>
      <div className={styles.welcome}>
        <ChatGreeting titleId="chat-new-goal">
          {canUse && <p>{displayName && `${displayName}，`}直接描述问题或工作目标。</p>}
        </ChatGreeting>
        <div className={directCompose ? styles.composePanel : styles.createAction}>{createAction}</div>
        {canUse && <aside id="chat-work-modes" aria-label="工作方式与示例" className={styles.composeSide} hidden={expanded}>
          {workModes ?? <span className={styles.visuallyHidden}>{workModeLabel}</span>}
          {onExample && <ChatPromptExamples examples={examples} onExample={onExample}/>}
        </aside>}
      </div>
    </section>
  </div>;
}
