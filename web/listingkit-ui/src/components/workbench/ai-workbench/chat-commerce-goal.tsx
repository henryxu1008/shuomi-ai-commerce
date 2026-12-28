import type {CommerceGoalOffer,CommerceGoalUsage} from "@/lib/contracts/ai-workbench";
import {formatMicropoints} from "@/lib/contracts/ai-points";

// The composer sends through the current configured route; a previous offer
// without a configured route remains an old readback fact, not a new grant.
type GoalControlsProps={
  plainInput:boolean;
  plainAvailable:boolean;
  goalOffer?:CommerceGoalOffer;
  goalFresh:boolean;
  goalUnavailable?:boolean;
  goalNeedsModelRefresh?:boolean;
  goalCanPrepare?:boolean;
};

export function GoalControls({plainInput,plainAvailable,goalOffer,goalFresh,goalUnavailable,goalNeedsModelRefresh,goalCanPrepare}:GoalControlsProps){
  if(!plainInput||!goalFresh)return null;
  const ownedHistory = "企业自有模型最多可参考本对话最近六轮连续的普通文字问答。遇到任务、图片、长文引用或模型配置变化时，只参考之后的问答。";
  const platformHistory = "平台模型不会引用之前的问答。请把必要的背景写在这条消息里。";
  if(goalOffer?.routeRevision)return <p className="text-xs text-muted-foreground">{goalOffer.billingMode==="usage_only"?ownedHistory:platformHistory}未经授权的项目和市场资料不会发送给模型。</p>;
  if(plainAvailable)return goalOffer||goalUnavailable?<p role="status">当前使用已配置的普通聊天模型，经营工具暂不可用。</p>:null;
  if(goalCanPrepare)return <p role="status">发送时会自动核对当前模型的官方资料。暂不可用时会保留原文。{ownedHistory}{platformHistory}</p>;
  return <p role="status">{goalNeedsModelRefresh?"暂时无法核对已配置模型的官方资料。请稍后刷新聊天页面；如果仍不可用，再到企业 AI 配置核对该模型。资料相同无需再次执行生成测试。":"当前没有可用的聊天模型或额度。输入已保留，请检查模型设置。"}</p>;
}
export function GoalUsage({usage:u}:{usage:CommerceGoalUsage}){
  const unresolved=u.state==="pending"||u.state==="unknown";
  const state=unresolved?"用量待核对，不会重复发送":u.state==="not_sent"?(u.inputCountState==="sent"?"未进行模型生成":"未调用模型"):"用量已记录";
  const count=u.inputCountState==="sent"?" · 已发送输入计数请求，未进行对应模型生成":u.inputCountState==="unknown"?" · 输入计数或生成状态待核对":"";
  const cap=formatMicropoints(u.maxMicropoints);
  const points=unresolved&&u.settledMicropoints==="0"?`任务上限 ${cap} AI 点；用量尚待核对`:`已扣 ${formatMicropoints(u.settledMicropoints)} / ${cap} AI 点`;
  return <div aria-label="本次经营任务用量"><p>{state}{u.modelCalls>0?` · 已调用 ${u.modelCalls} 次`:""}{count}</p>
    <details><summary>查看用量详情</summary><p>{u.billingMode==="platform_points"?points:"企业自有渠道；平台不扣 AI 点，供应商费用以其账单为准。"}</p></details>
  </div>;
}
