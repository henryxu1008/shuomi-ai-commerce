import { useState, type ReactNode } from "react";
import { Maximize2, Minimize2 } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { getAccountProfile } from "@/lib/api/account";
import { Button } from "@/components/ui/button";
import styles from "./chat-page.module.css";

const contentExamples = [
  { title: "整理商品内容", description: "把已保存商品的描述和卖点整理成英文", prompt: "把这个商品的描述和卖点整理成英文，保留已有资料支持的品牌、型号和规格。" },
  { title: "优化商品标题", description: "保留品牌、型号和规格，让标题更清楚", prompt: "优化这个商品的标题，保留已核实的品牌、型号和规格，突出已有资料支持的卖点。" },
  { title: "完善商品卖点", description: "根据已确认的资料，梳理清楚的商品卖点", prompt: "根据这个商品已保存的资料整理商品卖点，缺少依据的内容请列出供我确认。" },
];

export function ChatComposeWorkspace({
  createAction, directCompose, canUse, userId, navigation, workModes, workModeLabel = "创建会话", onExample, examples = contentExamples,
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
  return <div id="chat-compose-workspace" className={styles.newWorkspace} data-with-sidebar={canUse && !expanded}>
    <section className={styles.composeMain} aria-labelledby="chat-new-goal">
      <header className={styles.composeHeader}>
        <div className={styles.composeHeading}>
          <h2 id="chat-new-goal">有什么想交给硕米？</h2>
          {canUse && <p>{displayName && `${displayName}，`}直接描述问题或工作目标。</p>}
        </div>
        <div className={styles.composeNavigation}>
          {canUse && <Button type="button" variant="outline" size="sm" aria-expanded={expanded} aria-controls="chat-compose-workspace"
            onClick={() => setExpanded(value => !value)}>
            {expanded ? <Minimize2 aria-hidden="true" /> : <Maximize2 aria-hidden="true" />}
            {expanded ? "恢复布局" : "展开会话"}
          </Button>}
          {navigation}
        </div>
        {workModes && !expanded && <a className={styles.mobileModeLink} href="#chat-work-modes">选择工作方式</a>}
      </header>
      {directCompose && canUse && <div className={styles.conversationArea} role="region" aria-label="聊天记录">
        <p>开始对话后，可在会话中继续查看消息和处理结果。</p>
      </div>}
      <div className={directCompose ? styles.composePanel : styles.createAction}>{createAction}</div>
    </section>
    {canUse && <aside id="chat-work-modes" aria-label="工作方式与示例" className={styles.composeSide} tabIndex={-1} hidden={expanded}>
      <section>
        <h2>{workModes ? "选择工作方式" : "工作方式"}</h2>
        {workModes ?? <p className={styles.currentWorkMode}>{workModeLabel}</p>}
      </section>
      {onExample && <section className={styles.promptExamples}>
        <h2>试试这样说</h2>
        <p>选择示例，将需求填入输入框。</p>
        <div>{examples.map(example => <button key={example.title} type="button" onClick={() => onExample(example.prompt)}>
          <strong>{example.title}</strong><span>{example.description}</span>
        </button>)}</div>
      </section>}
    </aside>}
  </div>;
}
