"use client";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {requiresDraftPurpose} from "@/lib/api/supply-chain";
import {contentValueLabels,ValueDisplay} from "../task-center/content-review-presentation";
import {OriginalListingCommand} from "./command-summary";
import type { useListingCommand } from "./use-listing-command";

const supplyFailureText:Record<string,string>={TARGET_UNVERIFIED:"目前无法核实原保存结果。请保留原请求，稍后再查。",PENDING_CHANGED:"另有一笔操作待核实，本次未提交。请先查看原操作的进度。",PLAN_RECHECK_FAILED:"未能核对原刊登计划，请稍后再查。",PLAN_CHANGED:"原刊登计划或待执行内容已变化，请重新打开计划核对。",REVIEW_MISSING:"未查到原审核回执。请核对提案和当前权限，再决定是否继续。",REVIEW_ADVANCED:"未查到原审核回执，提案已变化。请重新打开提案查看当前状态。",INVALID_REQUEST:"请检查填写内容。",PERMISSION_DENIED:"当前权限不足，请确认原身份与企业权限。",NOT_FOUND:"尚未读取到原操作。",NOT_READY:"资料、图片或当前店铺尚未就绪。",SPLIT_ALREADY_EXISTS:"此商品已创建颜色草稿，请重新读取已保存的拆分草稿。",REVISION_CONFLICT:"资料已发生变化，请重新读取后补齐。",UPLOADED_ORIGINALS_CHANGED:"这次确认未采用图片。商品版本或图库已有变化，请重新打开刊登资料核对。",OUTCOME_UNKNOWN:"操作结果待核实。",DEPENDENCY_UNAVAILABLE:"当前服务暂时不可用，请稍后重新读取。",ORGANIZATION_CONTEXT_CHANGED:"当前企业已变化，请回到原企业核实。",IDENTITY_CONTEXT_CHANGED:"当前登录身份已变化，请回到原身份核实。",BROWSER_STORAGE_UNAVAILABLE:"浏览器无法保存或清除原操作键，请检查浏览器存储空间后重试。"};
export function RecheckListingAccess({state}:{state:ReturnType<typeof useListingCommand>}){
 return <div role="status" className="space-y-2">
  <p>暂时不能继续原操作。请重新核对当前身份和权限，核对不会提交。</p>
  <Button disabled={state.busy||!state.ready} onClick={state.recheckAccess}>重新核对权限</Button>
 </div>;
}
export function ListingCommandFeedback({state,chat=false}:{state:ReturnType<typeof useListingCommand>;chat?:boolean}){
 const pending=state.pending;
 const action=state.reviewAction&&({accept:"接受提案",reject:"拒绝提案",edit:"保存编辑",apply:"应用到标准商品"} as const)[state.reviewAction];
 const edit=state.edit;
 const continuation=pending?.route==="approve"?"按原请求确认图片":pending?.route==="resolve-upload"?"继续查询并记录上传结果":null;
 const failure=action && !state.foreign && state.error==="OUTCOME_UNKNOWN"
  ? "暂时无法核实审核结果，请保留原请求并稍后再查。"
  : chat && state.error==="BROWSER_STORAGE_UNAVAILABLE"
  ? "无法在浏览器保存操作记录，请检查存储空间。"
  : state.error && state.error!=="OUTCOME_UNKNOWN" ? supplyFailureText[state.error]??"当前操作未完成，请稍后查看状态。" : null;
 return <>
  {pending && <Card className="mb-4 space-y-3 border-border bg-muted p-4" role="status">
   <h2 className="font-semibold">结果待核实</h2>
    {state.visible && <div className="break-all text-sm"><OriginalListingCommand intent={pending} plan={state.plan}/></div>}
    {state.visible && (continuation?<p>{pending.route==="approve"?"继续会按原请求确认图片，可能更新该版本采用的图片。":"继续会按原请求查询平台并记录结果，不会重新上传商品。"}</p>:
     action&&state.review?<p className="break-all">原操作为{action}，商品 {state.review.productKey} 版本 {state.review.baseVersion}，提案 {state.review.proposalId} 修订 {state.review.input.expected_revision}。查看回执不会提交审核或应用。</p>:
     chat?<p>请先查看上次操作的结果，避免重复提交。</p>:<p className="break-all text-sm">原操作键：{pending.key}</p>)}
   {edit&&<div className="break-all text-sm">{"title" in edit?<p>待保存的标题：{edit.title}</p>:edit.content.map(value=>
    <div key={value.field}>待保存的{contentValueLabels[value.field]}<ValueDisplay {...value}/></div>)}</div>}
   {state.visible&&!state.canRetry&&state.error==="NOT_FOUND"&&(pending.route==="continue-upload-plan"||pending.route==="shein-shelf-confirm")&&
    <p>仅可查看原操作。请确认原身份和提交权限后重新核对。</p>}
   {requiresDraftPurpose(pending) && <p>{chat?"请回到之前的商品页面，选择「本地测试草稿」查看保存结果。查询不会重新保存。":"已保留旧页面的待核实保存。请在原来源选择「本地测试草稿」后核实原操作；这里只读核对，不重发保存。"}</p>}
   {state.foreign ? <p>{chat?"请使用之前的账号和企业，回到原来的商品页面查看结果。":"请回到原登录身份、企业、来源和草稿用途后核实。"}</p> :
    state.denied&&continuation?<RecheckListingAccess state={state}/>:
    <div className="flex flex-wrap gap-2">
     <Button disabled={state.busy||!state.ready||!state.recoveryAllowed} onClick={state.verify}>{continuation??(action?"查看审核回执":chat?"查看上次操作结果":"核实原操作")}</Button>
     {!state.recoveryAllowed&&<p>请恢复原操作权限后继续。</p>}
     {state.canRetry && <Button variant="outline" disabled={state.busy||!state.ready} onClick={state.retry}>{action?"按原请求"+action:chat?"再次确认提交":"重试原请求"}</Button>}
    </div>}
  </Card>}
  {failure && <p className="mb-4 text-sm text-destructive" role="alert">{failure}</p>}
 </>;
}
