import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { Tool } from "@/lib/contracts/tool-market";
import { ResourceDialog } from "../resources/resource-dialog";
import styles from "./tools.module.css";

export function ToolSearch({ label, children, onSearch, onReset }: {
  label: string;
  children?: ReactNode;
  onSearch: (keyword: string) => void;
  onReset: () => void;
}) {
  const [value, setValue] = useState("");
  return <form className={styles.search} role="search" aria-label={label} onSubmit={event => {
    event.preventDefault();
    onSearch(value.trim().toLocaleLowerCase());
  }}>
    <Input type="search" aria-label={label} placeholder="输入工具名称或关键词"
      value={value} onChange={event => setValue(event.target.value)} />
    {children}
    <div className={styles.searchActions}>
      <Button type="submit" size="sm">搜索</Button>
      <Button type="button" size="sm" variant="outline" onClick={() => {
        setValue("");
        onReset();
      }}>重置</Button>
    </div>
  </form>;
}

export function matchesToolKeyword(tool: Tool, keyword: string, tags?: string) {
  return !keyword || [tool.name, tool.description, tool.category, tags ?? ""]
    .some(value => value.toLocaleLowerCase().includes(keyword));
}

export function CaptureReadiness({ tool }: { tool: Tool }) {
  return <dl className={styles.captureReadiness} aria-label="采集配置状态">
    <div><dt>本地接收</dt><dd>{tool.localCapture ? "入口已配置" : "未开放"}</dd></div>
    <div><dt>插件包下载</dt><dd>{tool.download ? "可下载" : "不可下载"}</dd></div>
    <div><dt>在线采集</dt><dd>{tool.onlineCapture ? "入口已配置" : "未开放"}</dd></div>
  </dl>;
}

export function ToolIntroduction({ tool, status, onClose }: {
  tool: Tool;
  status: string;
  onClose: () => void;
}) {
  return <ResourceDialog title={tool.name} onClose={onClose}>
    <div className={styles.toolIntroduction}>
      <p>{tool.description}</p>
      <dl>
        <div><dt>分类</dt><dd>{tool.category}</dd></div>
        <div><dt>当前状态</dt><dd>{status}</dd></div>
      </dl>
      {tool.id === "product-acquisition" && <>
        <CaptureReadiness tool={tool} />
        <p>入口已配置不代表本机已安装插件或已验证采集。成功保存的结果可在「我的数据」查看。</p>
      </>}
    </div>
  </ResourceDialog>;
}
