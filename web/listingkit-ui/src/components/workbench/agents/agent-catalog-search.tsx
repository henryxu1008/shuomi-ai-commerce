import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import styles from "./agent-market.module.css";

export function AgentCatalogSearch({ children, onSearch, onReset }: {
  children?: ReactNode;
  onSearch: (keyword: string) => void;
  onReset: () => void;
}) {
  const [draft, setDraft] = useState("");

  return (
    <form className={styles.search} role="search" aria-label="智能体搜索"
      onSubmit={event => {
        event.preventDefault();
        onSearch(draft.trim().toLocaleLowerCase());
      }}>
      <Input type="search" value={draft} onChange={event => setDraft(event.target.value)}
        aria-label="搜索智能体" placeholder="输入智能体名称或关键词" />
      {children}
      <div className={styles.searchActions}>
        <Button type="submit" size="sm">搜索</Button>
        <Button type="button" size="sm" variant="outline" onClick={() => {
          setDraft("");
          onReset();
        }}>重置</Button>
      </div>
    </form>
  );
}

export function matchesAgentKeyword(keyword: string, ...terms: string[]) {
  return !keyword || terms.some(term => term.toLocaleLowerCase().includes(keyword));
}
