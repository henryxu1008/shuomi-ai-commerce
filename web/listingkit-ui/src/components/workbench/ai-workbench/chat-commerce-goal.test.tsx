import {fireEvent,render,screen} from "@testing-library/react";
import {describe,expect,it} from "vitest";
import type {CommerceGoalOffer,CommerceGoalUsage} from "@/lib/contracts/ai-workbench";
import {GoalControls,GoalUsage} from "./chat-commerce-goal";

const previous:CommerceGoalOffer={revision:"a".repeat(64),model:"Model A",billingMode:"platform_points",maxMicropoints:"2500000",maxModelCalls:4};
const configured:CommerceGoalOffer={...previous,routeRevision:"b".repeat(64),billingMode:"usage_only",maxMicropoints:"0",textOnly:true};
const base={plainInput:true,plainAvailable:true,goalFresh:true};
const usage:CommerceGoalUsage={billingMode:"platform_points",maxMicropoints:"2500000",settledMicropoints:"125000",modelCalls:2,state:"settled"};

describe("commerce task presentation",()=>{
  it("retains truthful current text disclosure without requiring a mode or fee choice",()=>{
    const view=render(<GoalControls {...base} goalOffer={configured}/>);
    expect(screen.getByText(/未经授权的项目和市场资料不会发送给模型/)).toBeVisible();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByText(/费用|AI 点/)).toBeNull();
    view.rerender(<GoalControls {...base} goalOffer={configured} goalFresh={false}/>);
    expect(screen.queryByText(/未经授权的项目/)).toBeNull();
  });

  it("does not promote an old paid offer or claim unavailable tools",()=>{
    const view=render(<GoalControls {...base} goalOffer={previous}/>);
    expect(screen.getByRole("status")).toHaveTextContent("经营工具暂不可用");
    view.rerender(<GoalControls {...base} goalOffer={previous} plainAvailable={false}/>);
    expect(screen.getByRole("status")).toHaveTextContent("当前没有可用的聊天模型或额度");
    expect(screen.queryByRole("checkbox")).toBeNull();
    view.rerender(<GoalControls {...base} plainAvailable={false} goalNeedsModelRefresh/>);
    expect(screen.getByRole("status")).toHaveTextContent("需要刷新官方模型资料");
  });

  it("preserves outcome and usage record status without an inline fee notice",()=>{
    const view=render(<GoalUsage usage={usage}/>);
    const receipt=()=>screen.getByLabelText("本次经营任务用量");
    expect(receipt()).toHaveTextContent("用量已记录 · 已调用 2 次");
    view.rerender(<GoalUsage usage={{...usage,state:"unknown"}}/>);
    expect(receipt()).toHaveTextContent("用量待核对，不会重复发送");
    expect(screen.getByText("已扣 0.125 / 2.5 AI 点")).not.toBeVisible();
    fireEvent.click(screen.getByText("查看用量详情"));expect(screen.getByText("已扣 0.125 / 2.5 AI 点")).toBeVisible();
    fireEvent.click(screen.getByText("查看用量详情"));
    view.rerender(<GoalUsage usage={{...usage,state:"pending",modelCalls:0,settledMicropoints:"0"}}/>);
    expect(receipt()).toHaveTextContent("用量待核对");
    expect(screen.getByText(/任务上限 2.5 AI 点/)).not.toBeVisible();
    fireEvent.click(screen.getByText("查看用量详情"));expect(screen.getByText(/任务上限 2.5 AI 点/)).toBeVisible();
    expect(screen.queryByText(/已扣 0 /)).toBeNull();fireEvent.click(screen.getByText("查看用量详情"));
    view.rerender(<GoalUsage usage={{...usage,state:"not_sent",modelCalls:0,settledMicropoints:"0"}}/>);
    expect(receipt()).toHaveTextContent("未调用模型");
    view.rerender(<GoalUsage usage={{...usage,billingMode:"usage_only",maxMicropoints:"0",settledMicropoints:"0",inputCountState:"sent"}}/>);
    expect(receipt()).toHaveTextContent("已发送输入计数请求");
    expect(screen.getByText(/供应商费用以其账单为准/)).not.toBeVisible();fireEvent.click(screen.getByText("查看用量详情"));
    expect(screen.getByText(/供应商费用以其账单为准/)).toBeVisible();
  });
});
