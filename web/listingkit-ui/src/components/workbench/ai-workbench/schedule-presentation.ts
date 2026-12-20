export const occurrenceStates:Record<string,string>={CLAIMED:"已开始处理",DISPATCHED:"已交接执行",SKIPPED:"已跳过",BLOCKED:"执行前受阻",UNKNOWN:"执行结果待核实",RECONCILED:"已完成"};
export const reasons:Record<string,string>={REPORT_SAVED:"经营日报已保存，可在我的报告中查看。",REPORT_CAPTURE_UNRESOLVED:"正在核对报告保存结果，请勿重复创建。",RUN_QUIESCENT:"是否生成建议，请以原任务为准。",PLAN_NOT_ACTIVE:"计划当时未启用",PREVIOUS_RUN_ACTIVE:"上一次任务尚未处理完成，本次未启动",MAX_OCCURRENCES:"已达到次数上限",CATCHUP_EXPIRED:"已错过执行时间，本次未启动",MISSED_TRIGGER:"该时刻未能启动，不再补执行",CURRENT_AUTHORIZATION_UNAVAILABLE:"当前账号暂时无权执行这项计划",FROZEN_EXECUTION_UNAVAILABLE:"计划所需的商品、设置或额度暂不可用",EXECUTION_HANDOFF_UNRESOLVED:"任务已提交，执行结果仍在确认",ORIGINAL_RUN_OUTCOME_UNRESOLVED:"上一次执行的结果仍在确认，暂不启动下一次"};

export function occurrenceLabel({state,reason}:{state:string;reason?:string}) {
  return state === "RECONCILED" && reason === "RUN_QUIESCENT" ? "已结束" : occurrenceStates[state];
}
