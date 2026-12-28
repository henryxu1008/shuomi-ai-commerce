"use client";

import { useEffect, useRef, useState } from "react";
import { z } from "zod";
import {
  ArrowRight, ArrowUp, Bookmark, Check, ChevronDown, ChevronRight, Clock3, FileCheck2,
  MessageSquarePlus, Package, Settings2, Store, X,
} from "lucide-react";
import { ChatGreeting } from "@/components/workbench/ai-workbench/chat-introduction";
import { Button } from "@/components/ui/button";
import {
  chatView, labels, page, prepared, query, receipt, setting, store, updated,
  type Choice, type Query, type Receipt, type Setting, type Style,
} from "./contract";

const stores = { north: "北岸店", south: "南岸店" };
const names = { concise: "标题尽量简短", plain: "不用促销语" };
const date = new Intl.DateTimeFormat("zh-CN", {
  month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit",
});
const when = (timestamp: string) => date.format(new Date(timestamp));
type Which = keyof typeof stores;
type Selected = { which: Which; store: Choice; setting: Setting };
type Modal = "edit" | "forget" | Receipt;

class Status extends Error {
  constructor(readonly code: number) { super("Unavailable"); }
}
async function call<T>(q: Query, schema: z.ZodType<T>): Promise<T> {
  const r = await fetch("/api", {
    method: "POST", headers: { "content-type": "application/json" },
    body: JSON.stringify(query.parse(q)), cache: "no-store", signal: AbortSignal.timeout(16000),
  });
  if (!r.ok) throw new Status(r.status);
  return schema.parse(await r.json());
}

function ReceiptDetails({ item, shop }: { item: Receipt; shop: string }) {
  return <>
    <h2 id="dialog-title">商品标题 · {labels[item.state]}</h2>
    <p>{shop} · {when(item.createdAt)} · {item.taskId.slice(0,8)}</p>
    {item.state === "UNKNOWN" && <p className="warning">还没有确定结果。这里只查看原记录，不会重新生成。</p>}
    {item.state === "PAUSED" && <p className="warning">原任务已中断，未重新启动。</p>}
    {item.state === "WAITING_CONFIRMATION" && <p>标题已准备好，等待审核。这里只查看，不会采用或发布。</p>}
    {item.state === "ERROR" && <p>没有完成这次任务。这里只查看，不会自动重试。</p>}
    <details key={item.taskId}>
      <summary>查看完整编号</summary>
      <dl>
      <dt>任务编号</dt><dd>{item.taskId}</dd>
      <dt>原会话</dt><dd>{item.conversationId}</dd>
      <dt>原消息</dt><dd>{item.messageId}</dd>
      {item.runId && <><dt>执行回执</dt><dd>{item.runId}</dd></>}
      {item.reviewId && <><dt>审核回执</dt><dd>{item.reviewId}</dd></>}
      </dl>
    </details>
  </>;
}

export function ShopTitleWorkspace({ firstChat }: { firstChat: string }) {
  const [chat, setChat] = useState(firstChat);
  const [selected, setSelected] = useState<Selected>();
  const [draft, setDraft] = useState<Style>("concise");
  const [apply, setApply] = useState(false);
  const [modal, setModal] = useState<Modal>();
  const [recent, setRecent] = useState<Receipt[]>();
  const [text, setText] = useState("");
  const [offer, setOffer] = useState<string>();
  const [error, setError] = useState("");
  const [pending, setPending] = useState("");
  const locked = useRef(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const active = selected && "ref" in selected.setting ? selected.setting : undefined;
  const needsReset = selected && "needsReset" in selected.setting && selected.setting.needsReset;

  useEffect(() => {
    const el = dialog.current;
    if (modal && el && !el.open) {
      returnFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      el.showModal();
    } else if (!modal && el?.open) {
      el.close();
      returnFocus.current?.focus();
    }
  }, [modal, pending]);

  function clearStore() {
    setSelected(undefined);
    setApply(false);
    setRecent(undefined);
    setOffer(undefined);
    setModal(undefined);
  }

  // Serialize all context changes. Missing or stale state is never silently
  // retried with a different preference or treated as successful.
  async function run(label: string, action: () => Promise<void>) {
    if (locked.current) return;
    locked.current = true;
    setPending(label);
    setError("");
    try {
      await action();
    } catch (e) {
      clearStore();
      setError(e instanceof Status && e.code === 409 ? "记录已变化，请重新选择店铺查看。"
        : e instanceof Status && [403, 404].includes(e.code) ? "当前无法访问，请重新选择店铺。"
        : "未能确认结果。请重新选择店铺查看，不会自动重试。");
    } finally {
      locked.current = false;
      setPending("");
    }
  }

  async function selectShop(which: Which) {
    clearStore();
    const choice = await call({ op: "scope", which }, store);
    const current = await call({ op: "read", chat, store: choice }, setting);
    setSelected({ which, store: choice, setting: current });
    setApply("ref" in current);
  }

  function changeStyle(style: Style | null) {
    if (!selected) return;
    void run("正在保存", async () => {
      const { revision } = await call({
        op: "change", chat, store: selected.store, revision: selected.setting.revision,
        key: crypto.randomUUID(), confirmed: true, style,
      }, updated);
      const current = await call({ op: "read", chat, store: selected.store }, setting);
      if (current.revision !== revision || (style === null ? "ref" in current
        : !("ref" in current) || current.style !== style)) throw new Status(409);
      setSelected({ ...selected, setting: current });
      setApply("ref" in current);
      setModal(undefined);
      setOffer(undefined);
    });
  }

  function inspect(item: Receipt) {
    if (!selected) return;
    void run("正在读取回执", async () => {
      const result = await call({ op: "tasks", chat, store: selected.store, task: item.taskId }, receipt);
      if (result.taskId !== item.taskId || result.messageId !== item.messageId ||
          result.conversationId !== item.conversationId || (item.runId && result.runId !== item.runId))
        throw new Status(409);
      setModal(result);
    });
  }

  return <main>
    <header className="bar">
      <strong>硕米 <span>/</span> 商品标题</strong>
      <Button type="button" variant="outline" disabled={!!pending} onClick={() => void run("正在新建", async () => {
        const result = await call({ op: "create", key: crypto.randomUUID() }, chatView);
        clearStore();
        setText("");
        setChat(result.id);
      })}><MessageSquarePlus />新建会话</Button>
    </header>
    <section className="space" aria-label="准备商品标题" aria-busy={!!pending}>
      <ChatGreeting />
      <div className="writer">
        <div className="line product">
          <span><Package />自有商品 B</span>
          <span className="store">
            <Store />
            <select aria-label="本次店铺" value={selected?.which ?? ""} disabled={!!pending}
              onChange={e => {
                const value = e.currentTarget.value;
                if (value === "north" || value === "south")
                  void run("正在读取店铺", () => selectShop(value));
                else clearStore();
              }}>
              <option value="">选择店铺</option>
              <option value="north">北岸店</option><option value="south">南岸店</option>
            </select>
            <ChevronDown />
          </span>
        </div>

        {selected && <div className="preference">
          {active ? <label className={apply ? "applied" : ""}>
            <input type="checkbox" checked={apply} disabled={!!pending || !!offer}
              aria-label="本次使用标题偏好" onChange={() => setApply(!apply)} />
            <span>{names[active.style]}<small>{apply ? "本次使用" : "本次不用"}</small></span>
          </label> : <span className="empty"><Bookmark />{needsReset ? "请重新设置偏好" : "未设置标题偏好"}</span>}
          <Button type="button" variant="ghost" disabled={!!pending || !!offer}
            onClick={() => { setDraft(active?.style ?? "concise"); setModal("edit"); }}>
            <Settings2 />{active ? "管理偏好" : "设置偏好"}
          </Button>
        </div>}
        <label className="sr" htmlFor="goal">本次要求</label>
        <textarea id="goal" maxLength={500} value={text} disabled={!!pending || !!offer}
          placeholder="这次想怎样写标题？比如保留品牌和尺寸。" onChange={e => setText(e.currentTarget.value)} />
        <div className="line foot">
          <span role="status">{pending || (selected ? "本次要求优先" : "先选择本次店铺")}</span>
          <Button className="action" disabled={!selected || !!pending || !text.trim() || !!offer}
            onClick={() => selected && void run("正在准备", async () => {
              const result = await call({
                op: "prepare", chat, store: selected.store, key: crypto.randomUUID(),
                content: text, preference: apply ? active?.ref : undefined,
              }, prepared);
              setOffer(result.id);
            })}>
            {offer ? <>已准备<Check /></> : <>准备标题<ArrowUp /></>}
          </Button>
        </div>
      </div>
      {error && <p role="alert" className="warning">{error}</p>}
      {offer && <div className="notice" role="status"><FileCheck2 />标题方案已准备，尚未生成。</div>}
      {selected && <div className="history">
        <Button variant="ghost" disabled={!!pending} aria-expanded={!!recent} aria-controls="receipts"
          onClick={() => recent ? setRecent(undefined) : void run("正在读取任务", async () => {
            const data = await call({ op: "tasks", chat, store: selected.store }, page);
            setRecent(data.items);
          })}><Clock3 />本店最近的标题任务 {recent ? <ChevronDown /> : <ChevronRight />}</Button>
        <div id="receipts" hidden={!recent}>
          {recent?.length === 0 && <p>暂时没有可查看的标题任务。</p>}
          {recent?.map(item => <button type="button" key={item.taskId} disabled={!!pending}
            className="list-row" aria-haspopup="dialog" onClick={() => inspect(item)}>
            <span><time dateTime={item.createdAt}>{when(item.createdAt)}</time>
              <small>任务 {item.taskId.slice(0, 8)}</small></span>
            <span data-unknown={item.state === "UNKNOWN"}>{labels[item.state]}<ArrowRight /></span>
          </button>)}
        </div>
      </div>}
    </section>

    <dialog ref={dialog} aria-labelledby="dialog-title" onCancel={e => {
      e.preventDefault(); if (!locked.current) setModal(undefined);
    }}>
      <Button type="button" className="close" variant="ghost" aria-label="关闭" disabled={!!pending}
        onClick={() => setModal(undefined)}><X /></Button>
      {typeof modal === "object" && selected ? <ReceiptDetails item={modal} shop={stores[selected.which]} /> : selected && modal === "edit" ? <>
        <h2 id="dialog-title">{stores[selected.which]} · 标题偏好</h2>
        <p>只对你生效。新会话选择这家店后可用。</p>
        <fieldset disabled={!!pending}><legend className="sr">选择标题风格</legend>
          {(["concise", "plain"] as const).map(s => <label key={s}>
            <input type="radio" name="preference" value={s} checked={draft === s} onChange={() => setDraft(s)} />
            {names[s]}
          </label>)}
        </fieldset>
        {active && <p className="origin"><Bookmark />{active.sourceId === chat ? "本次会话" : "之前的会话"} · {when(active.savedAt)} 保存</p>}
        <div className="line controls">
          {active || needsReset ? <Button type="button" variant="ghost" className="remove"
            disabled={!!pending} onClick={() => setModal("forget")}>忘记偏好</Button>
            : <Button type="button" variant="ghost" disabled={!!pending} onClick={() => setModal(undefined)}>取消</Button>}
          <Button type="button" className="action" disabled={!!pending || active?.style === draft}
            onClick={() => changeStyle(draft)}>{active ? "保存更改" : "确认记住"}</Button>
        </div>
      </> : modal === "forget" && <>
        <h2 id="dialog-title">忘记这条偏好？</h2>
        <p>之后不再使用。已发送的任务不会撤回，原来的回执会保留。</p>
        <div className="line controls">
          <Button type="button" variant="ghost" disabled={!!pending} onClick={() => setModal("edit")}>取消</Button>
          <Button type="button" className="remove action" disabled={!!pending}
            onClick={() => changeStyle(null)}>确认忘记</Button>
        </div>
      </>}
    </dialog>
  </main>;
}
