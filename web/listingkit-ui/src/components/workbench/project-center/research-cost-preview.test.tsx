import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { ResearchCostPreview } from "./research-cost-preview";
import {ResearchError} from "@/lib/api/market-research";

import {useState,type ComponentProps} from "react";
import {blankCostDraft} from "@/lib/workbench/research-cost-preview";

function Preview({calculate}:Pick<ComponentProps<typeof ResearchCostPreview>,"calculate">) {
  const [draft,setDraft]=useState(blankCostDraft);
  const [error,setError]=useState("");
  return <><ResearchCostPreview draft={draft} onEdit={setDraft} calculate={calculate}
    onUnavailable={message=>{setDraft(blankCostDraft());setError(message)}}/>{error}</>;
}
afterEach(cleanup);

function pendingRead() {
  let resolve!: (current: import("@/lib/workbench/research-cost-preview").CostResult) => void;
  const promise = new Promise<import("@/lib/workbench/research-cost-preview").CostResult>(done => { resolve = done; });
  return { promise, resolve };
}

it("ignores a late read after editing and retains input after a transient read failure", async () => {
  const old = pendingRead();
  const calculate = vi.fn().mockReturnValueOnce(old.promise).mockRejectedValueOnce(new Error("unavailable"))
    .mockResolvedValueOnce({status:"INSUFFICIENT_INPUT",fields:["price"]});
  render(<Preview calculate={calculate} />);
  const price = screen.getByLabelText("假设售价（USD/件）");
  fireEvent.change(price, { target: { value: "30" } });
  fireEvent.click(screen.getByRole("button", { name: "查看参考试算" }));
  fireEvent.change(price, { target: { value: "20" } });
  expect(calculate.mock.calls[0][1].aborted).toBe(true);
  await act(async () => old.resolve({status:"INSUFFICIENT_INPUT",fields:["price"]}));
  expect(screen.queryByText("资料仍有缺项")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "查看参考试算" }));
  expect(await screen.findByText(/已保留输入/)).toBeVisible();
  expect(price).toHaveValue("20");
  fireEvent.click(screen.getByRole("button", { name: "查看参考试算" }));
  expect(await screen.findByText("资料仍有缺项")).toBeVisible();
});

it("clears the draft when evidence is no longer visible", async () => {
  render(<Preview calculate={async () => {throw new Error("FORBIDDEN")}} />);
  const price = screen.getByLabelText("假设售价（USD/件）");
  fireEvent.change(price, { target: { value: "30" } });
  fireEvent.click(screen.getByRole("button", { name: "查看参考试算" }));
  expect(await screen.findByText(/原商品资料已变化或暂不可读/)).toBeVisible();
  expect(price).toHaveValue("");
  expect(screen.queryByText("资料仍有缺项")).not.toBeInTheDocument();
});

it("requires new procurement amounts after the currency changes", () => {
  render(<Preview calculate={async () => ({status:"INSUFFICIENT_INPUT",fields:["price"]})} />);
  fireEvent.change(screen.getByLabelText("正常成交 采购与包装消耗（USD/件）"), { target: { value: "8" } });
  fireEvent.change(screen.getByLabelText("采购币种"), { target: { value: "CNY" } });
  expect(screen.getByLabelText("正常成交 采购与包装消耗（CNY/件）")).toHaveValue("");
  expect(screen.getByLabelText("人工汇率（1 CNY 折合多少 USD）")).toHaveValue("");
});

it("retains the whole draft when the server rejects a refund percentage",async()=>{
 const calculate=vi.fn().mockRejectedValue(new ResearchError("INVALID_REQUEST",400,["refundRate"]));
 render(<Preview calculate={calculate}/>);
 const channel=screen.getByLabelText("计划销售渠道"),refund=screen.getByLabelText("全额退款概率（%）");
 fireEvent.change(channel,{target:{value:"Amazon US"}});fireEvent.change(refund,{target:{value:"100.01"}});
 fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));
 expect(await screen.findByText("有输入需要更正")).toBeVisible();expect(screen.getByText("全额退款概率")).toBeVisible();expect(channel).toHaveValue("Amazon US");expect(refund).toHaveValue("100.01");
 expect(screen.queryByText(/原商品资料已变化或暂不可读/)).not.toBeInTheDocument();
});
