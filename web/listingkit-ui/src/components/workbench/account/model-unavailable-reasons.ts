import type {ModelOption} from "@/lib/contracts/model-route-pricing";

// The shared catalog keeps an unregistered vision preset visible. Its display
// name and channel do not identify a configured model or a payer.
export function isVisionPreset(model?:ModelOption) {
 return model?.category==="multimodal"&&!model.ready&&model.reason==="VISION_CONSUMER_NOT_IMPLEMENTED";
}
export const missingVisionModel="尚未配置可用模型";

export const reasonLabels: Record<string, string> = {
 PLATFORM_ACCESS_WITHDRAWN: "平台已收回授权，请切换。不会自动改用其他账号。",
 PLATFORM_BINDING_REPLACED: "平台已更新型号配置，请重新选择。",
 PLATFORM_CHANNEL_UNAVAILABLE: "平台账号暂不可用，请切换。",
 MODEL_EVIDENCE_MISSING: "该用途还未核验，请先核验对应能力或联系账号管理员。",
 CHANNEL_DISABLED: "所选渠道已停用，请更换",
 MODEL_BINDING_DISABLED: "此模型已取消关联，请更换",
 POINT_BUDGET_EXCEEDED: "费用估算超出本次分析的点数预算，请改选价格更低的型号",
 POINT_BUDGET_MISSING: "尚未配置本次分析的点数预算，请联系管理员",
 METERING_MAPPING_NOT_ADMITTED: "暂时无法按该模型的用量计算点数，请改选支持计量的型号",
 BINDING_NOT_ADMITTED: "当前企业暂不能使用此选项，请改选已获准的型号",
 PROTOCOL_AND_COST_BOUND_MISSING: "图片生成服务尚未配置，请先设置图片服务",
 OFFICIAL_PRICE_MISSING: "缺少适用参考价，请联系平台管理员核对价格",
 PRICE_OR_FX_NOT_APPLICABLE: "参考价或汇率缺失、过期或不适用，请联系平台管理员更新",
 CREDENTIAL_NOT_ADMITTED: "渠道暂不可用，请核对渠道配置",
 CREDENTIAL_READER_MISSING: "暂时无法读取渠道状态，请联系系统维护人员",
 COMPLETE_BILLING_USAGE_MISSING: "暂时无法确认该模型的计费用量，请改选用量可核实的型号",
 COST_BOUND_MISSING: "暂时无法估算该模型所需点数，请改选费用可核实的型号",
 PRICE_APPLICABILITY_MISSING: "参考价格的地区、服务类型或图片参数不匹配，请联系平台管理员核对",
 OPEN_CONSUMER_MISSING: "部分已开放用途暂不能使用这个型号，请为支持的业务单独指定",
 CONSUMER_NOT_QUALIFIED: "该用途暂不能使用这个型号，请改选支持该用途的型号",
 CONSUMER_BINDING_MISMATCH: "所选模型与当前用途不匹配，请重新选择",
 DEPENDENCY_MISSING: "当前环境暂不能使用该模型，请联系系统维护人员",
};
