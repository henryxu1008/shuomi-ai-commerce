import type {CommerceGoalOffer,CommerceGoalUsage} from "@/lib/contracts/ai-workbench";
import {formatMicropoints} from "@/lib/contracts/ai-points";

// The ordinary message page owns freshness, authorization, pending requests and
// the single send path. This component only renders those established states.
type GoalControlsProps={
  plainInput:boolean;
  plainAvailable:boolean;
  goalOffer?:CommerceGoalOffer;
  goalUnavailable:boolean;
  goalNeedsModelRefresh?:boolean;
  goalMode:boolean;
  goalFresh:boolean;
  pending:boolean;
  askGoal:boolean;
  onModeChange:(selected:boolean)=>void;
};

export function GoalControls({plainInput,plainAvailable,goalOffer,goalUnavailable,
  goalMode,goalFresh,pending,askGoal,onModeChange,goalNeedsModelRefresh}:GoalControlsProps){
  return <>
      {plainInput&&(goalOffer||goalUnavailable||goalMode)&&<label className="flex w-fit items-center gap-2 text-sm"><input type="checkbox" checked={goalMode}
        disabled={pending||(!goalMode&&!goalFresh)} onChange={event=>onModeChange(event.target.checked)}/>作为经营任务</label>}
      {askGoal&&goalOffer&&goalFresh&&<><GoalCost offer={goalOffer}/>{goalOffer.textOnly&&<p role="status">本次仅授权模型处理你输入的文字。未授权的项目或市场资料只在本地核查，不会发送给模型。</p>}</>}
      {plainInput&&!plainAvailable&&goalOffer&&!goalMode&&goalFresh&&<p role="status">当前无法普通回复。可选择「作为经营任务」查看本次额度。</p>}
      {plainInput&&(goalMode||!plainAvailable)&&!goalOffer&&goalFresh&&<p role="status">{goalNeedsModelRefresh?"经营模型已配置，但需要刷新官方模型资料。可在企业 AI 配置中打开该模型的测试报价以刷新资料；资料相同无需再次执行生成测试。":plainAvailable?"当前没有可用的经营任务模型或额度。取消「作为经营任务」可普通回复。":"当前没有可用的经营任务模型或额度，此任务尚不能开始。"}</p>}
  </>;
}

function GoalCost({offer}:{offer:CommerceGoalOffer}){
  return <p aria-label="本次任务费用">{offer.model} · {offer.billingMode==="platform_points"
    ? `本任务最多使用企业的 ${formatMicropoints(offer.maxMicropoints)} AI 点，按实际用量结算。`
    : `本任务使用企业自有渠道，最多调用 ${offer.maxModelCalls} 次。平台不扣 AI 点，模型供应商可能另行收费。`}</p>;
}
export function GoalUsage({usage:u}:{usage:CommerceGoalUsage}){
  const unresolved=u.state==="pending"||u.state==="unknown";
  const state=unresolved?"用量待核对，不会重复发送":u.state==="not_sent"?(u.inputCountState==="sent"?"未进行模型生成":"未调用模型"):"已结算";
  const cap=formatMicropoints(u.maxMicropoints);
  const points=unresolved&&u.settledMicropoints==="0" ? `任务上限 ${cap} AI 点` : `已扣 ${formatMicropoints(u.settledMicropoints)} / ${cap} AI 点`;
  const amount=u.billingMode==="platform_points"?points:
    "企业自有渠道"+(u.modelCalls>0?`，已调用 ${u.modelCalls} 次`:"")+"；平台不扣 AI 点，供应商费用以其账单为准。";
  const count=u.inputCountState==="sent"?" · 已发送输入计数请求，未进行对应模型生成":u.inputCountState==="unknown"?" · 输入计数或生成状态待核对":"";
  return <p aria-label="本次经营任务用量">{state} · {amount}{count}</p>;
}
