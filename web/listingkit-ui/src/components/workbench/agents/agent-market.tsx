"use client";

import { useId, useState, type ReactNode } from "react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
import { ConsoleState } from "../console/console-page";
import styles from "./agent-market.module.css";

import { agentCategories as categories, contentOperationCopy, groupAgentEntries, type AgentCategory as Category } from "./agent-responsibilities";
import { SelectionOperationLinks } from "./selection-operation-links";
import { matchingResearchEntries, ResearchEntries } from "./research-entries";
import { AgentCatalogSearch, matchesAgentKeyword } from "./agent-catalog-search";

export function AgentMarket({ entries, research, catalogNotice, pageScoped = false, pagination, activationOnly = false }: {
  entries: readonly CatalogEntry[];
  activationOnly?: boolean;
  research?: { enabled: boolean; permissions: readonly string[] };
  catalogNotice?: ReactNode;
  pageScoped?: boolean;
  pagination?: ReactNode;
}) {
  const [category, setCategory] = useState<Category>("全部");
  const [keyword, setKeyword] = useState("");
  const prefix = useId();
  const cards = groupAgentEntries(entries, pageScoped ? undefined : entries).flatMap(group => {
    if ((research && group.id === "product-selection") || (category !== "全部" && category !== group.category)) return [];
    const eligible = group.entries.filter(entry => !activationOnly || entry.agent.activation !== "ENABLED");
    if (!eligible.length) return [];
    const names = eligible.filter(entry => matchesAgentKeyword(keyword, entry.name));
    const matches = names.length ? names : eligible.filter(entry => matchesAgentKeyword(keyword, entry.description));
    const candidates = matches.length ? matches : eligible;
    const {description, summary} = group.id === "product-content" && candidates.length === 1
      ? contentOperationCopy(candidates[0]) : group;
    if (!matches.length && !matchesAgentKeyword(keyword, group.name, description, summary)) return [];
    return [{...group, description, summary, candidates}];
  });
  const researchCards = research && (category === "全部" || category === "选品") ? matchingResearchEntries(keyword) : [];
  const emptyTitle = keyword ? "未找到匹配的智能体"
    : category !== "全部" ? "该分类暂无智能体"
    : pageScoped ? "本页暂无可展示的智能体" : "当前没有可展示的智能体";

  return (
    <section className={styles.market} aria-label="智能体列表">
      <div className={styles.intro}>
        <h2>智能体列表</h2>
        <p>{pageScoped ? "分类与搜索适用于当前页，可翻页查看更多智能体。" : "按分类和关键词查找适合的智能体。"}</p>
      </div>
      <AgentCatalogSearch onSearch={setKeyword} onReset={() => { setCategory("全部"); setKeyword(""); }}>
        <div className={styles.categories} role="group" aria-label="智能体业务分类">
          {categories.map(value => (
            <Button key={value} type="button" variant="outline" size="sm" aria-pressed={category === value}
              onClick={() => setCategory(value)} className={styles.category}>{value}</Button>
          ))}
        </div>
      </AgentCatalogSearch>
      {catalogNotice}
      {cards.length || researchCards.length ? <div className={styles.grid}>
        {research && researchCards.length ? <ResearchEntries enabled={research.enabled} permissions={research.permissions} entries={entries} visible={researchCards} /> : null}
        {cards.map(card => {
          const {candidates} = card;
          const showOperations = card.id === "product-content" && (candidates.length > 1 || !!keyword);
          const target = candidates.find(entry => entry.canConfigure) ?? candidates[0];
          const manage = !activationOnly && card.status.active;
          const href = manage ? "/workbench/agents/mine" : "/workbench/agents/mine/" + target.agent.agentId;
          const action = manage ? "前往我的智能体" : target.canConfigure ? "前往启用" : "查看智能体";
          const heading = prefix + "-" + card.id;
          return <Card key={card.id} role="article" aria-labelledby={heading} className={styles.card} data-category={card.category}>
            <div className={styles.copy}>
              <h3 id={heading}>{card.name}</h3>
              <p className={styles.description}>{card.description}</p>
              <p className={styles.summary}>{card.summary}</p>
            </div>
            <div className={styles.actions}>
              <span className={styles.activation} data-enabled={card.status.active}>{card.status.label}</span>
              {card.id === "product-selection" ? <SelectionOperationLinks className={styles.operationLinks} configuration={false} agentIds={candidates.map(entry=>entry.agent.agentId)}/> : showOperations ? (
                <div className={styles.operationLinks}>
                  {candidates.map(({agent, name, canConfigure}) => (
                    <Link key={agent.agentId} href={"/workbench/agents/mine/" + agent.agentId} prefetch={false}>
                      {name} · {agent.activation === "ENABLED" || !canConfigure ? "查看智能体" : "前往启用"}
                    </Link>
                  ))}
                  {manage && !keyword && <Link href={href} prefetch={false}>{action}</Link>}
                </div>
              ) : <Link href={href} prefetch={false} className={styles.action}>{action}</Link>}
            </div>
          </Card>;
        })}
      </div> : !catalogNotice ? <ConsoleState kind="empty" title={emptyTitle}>
        <p>{keyword ? "换个关键词、切换分类，或重置筛选后再试。" : "请选择其他分类查看当前已提供的智能体。"}</p>
      </ConsoleState> : null}
      {pagination}
    </section>
  );
}
