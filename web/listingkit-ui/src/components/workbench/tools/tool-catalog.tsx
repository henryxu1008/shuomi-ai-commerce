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
      {tool.id === "product-acquisition" && <p>可通过本地插件或当前安装开放的在线入口采集，结果统一在「我的数据」查看。</p>}
    </div>
  </ResourceDialog>;
}
