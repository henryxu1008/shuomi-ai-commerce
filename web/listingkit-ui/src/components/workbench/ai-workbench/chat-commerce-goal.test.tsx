import {fireEvent,render,screen} from "@testing-library/react";
import {describe,expect,it,vi} from "vitest";
import type {CommerceGoalOffer,CommerceGoalUsage} from "@/lib/contracts/ai-workbench";
import {GoalControls,GoalUsage} from "./chat-commerce-goal";

const offer:CommerceGoalOffer={revision:"a".repeat(64),model:"Model A",billingMode:"platform_points",maxMicropoints:"2500000",maxModelCalls:4};
const enterprise:CommerceGoalOffer={...offer,billingMode:"usage_only",maxMicropoints:"0"};
const base={plainInput:true,plainAvailable:true,goalOffer:offer,goalUnavailable:false,goalMode:false,goalFresh:true,pending:false,askGoal:false};
const usage:CommerceGoalUsage={billingMode:"platform_points",maxMicropoints:"2500000",settledMicropoints:"125000",modelCalls:2,state:"settled"};

describe("commerce task presentation",()=>{
  it("only reports an explicit choice and never displays a cost without current consent context",()=>{
    const onModeChange=vi.fn();
    const view=render(<GoalControls {...base} onModeChange={onModeChange}/>);
    const toggle=screen.getByRole("checkbox",{name:"作为经营任务"});
    expect(toggle).not.toBeChecked();
    expect(screen.queryByLabelText("本次任务费用")).toBeNull();
    fireEvent.click(toggle);
    expect(onModeChange).toHaveBeenCalledOnce();
    expect(onModeChange).toHaveBeenCalledWith(true);
    view.rerender(<GoalControls {...base} goalMode askGoal onModeChange={onModeChange}/>);
    expect(screen.getByLabelText("本次任务费用")).toHaveTextContent("2.5 AI 点，按实际用量结算");
    view.rerender(<GoalControls {...base} goalMode askGoal goalFresh={false} onModeChange={onModeChange}/>);
    expect(screen.queryByLabelText("本次任务费用")).toBeNull();
    // A stale selection can still be cancelled, but cannot be newly selected.
    expect(toggle).not.toBeDisabled();
    view.rerender(<GoalControls {...base} goalFresh={false} onModeChange={onModeChange}/>);
    expect(toggle).toBeDisabled();
    view.rerender(<GoalControls {...base} pending onModeChange={onModeChange}/>);
    expect(toggle).toBeDisabled();
  });

  it("separates unavailable ordinary replies, unavailable tasks, and supplier costs",()=>{
    const onModeChange=vi.fn();
    const view=render(<GoalControls {...base} plainAvailable={false} onModeChange={onModeChange}/>);
    expect(screen.getByRole("status")).toHaveTextContent("当前无法普通回复");
    view.rerender(<GoalControls {...base} goalOffer={undefined} goalUnavailable goalMode onModeChange={onModeChange}/>);
    expect(screen.getByRole("status")).toHaveTextContent("取消「作为经营任务」可普通回复");
    view.rerender(<GoalControls {...base} goalOffer={undefined} goalUnavailable plainAvailable={false} onModeChange={onModeChange}/>);
    expect(screen.getByRole("status")).toHaveTextContent("此任务尚不能开始");
    view.rerender(<GoalControls {...base} goalOffer={enterprise} goalMode askGoal onModeChange={onModeChange}/>);
    expect(screen.getByLabelText("本次任务费用")).toHaveTextContent("最多调用 4 次。平台不扣 AI 点，模型供应商可能另行收费");
  });

  it("shows persisted points and unknown outcomes without implying a resend or zero supplier cost",()=>{
    const view=render(<GoalUsage usage={usage}/>);
    const receipt=()=>screen.getByLabelText("本次经营任务用量");
    expect(receipt()).toHaveTextContent("已结算 · 已扣 0.125 / 2.5 AI 点");
    view.rerender(<GoalUsage usage={{...usage,state:"unknown"}}/>);
    expect(receipt()).toHaveTextContent("用量待核对，不会重复发送");
    expect(receipt()).toHaveTextContent("已扣 0.125 / 2.5 AI 点");
    view.rerender(<GoalUsage usage={{...usage,state:"pending",modelCalls:0,settledMicropoints:"0"}}/>);
    expect(receipt()).toHaveTextContent("任务上限 2.5 AI 点");
    view.rerender(<GoalUsage usage={{...usage,state:"not_sent",modelCalls:0,settledMicropoints:"0"}}/>);
    expect(receipt()).toHaveTextContent("未调用模型");
    view.rerender(<GoalUsage usage={{...usage,billingMode:"usage_only",maxMicropoints:"0",settledMicropoints:"0"}}/>);
    expect(receipt()).toHaveTextContent("已调用 2 次；平台不扣 AI 点，供应商费用以其账单为准");
  });
});
