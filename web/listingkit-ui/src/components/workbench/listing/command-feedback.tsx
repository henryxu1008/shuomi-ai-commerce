"use client";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {requiresDraftPurpose} from "@/lib/api/supply-chain";
import type { ListingCommandState } from "./use-listing-command";

const supplyFailureText:Record<string,string>={INVALID_REQUEST:"请检查填写内容。",PERMISSION_DENIED:"当前权限不足，请确认原身份与企业权限。",NOT_FOUND:"尚未读取到原操作。",NOT_READY:"资料、图片或当前店铺尚未就绪。",SPLIT_ALREADY_EXISTS:"此商品已创建颜色草稿，请重新读取已保存的拆分草稿。",REVISION_CONFLICT:"资料已发生变化，请重新读取后补齐。",UPLOADED_ORIGINALS_CHANGED:"这次确认未采用图片。商品版本或图库已有变化，请重新打开刊登资料核对。",OUTCOME_UNKNOWN:"操作结果待核实。",DEPENDENCY_UNAVAILABLE:"当前服务暂时不可用，请稍后重新读取。",ORGANIZATION_CONTEXT_CHANGED:"当前企业已变化，请回到原企业核实。",IDENTITY_CONTEXT_CHANGED:"当前登录身份已变化，请回到原身份核实。",BROWSER_STORAGE_UNAVAILABLE:"浏览器无法保存或清除原操作键，请检查浏览器存储空间后重试。"};
export function ListingCommandFeedback({state,chat=false}:{state:ListingCommandState;chat?:boolean}){
 const pending=state.pending;
 const failure=chat && state.error==="BROWSER_STORAGE_UNAVAILABLE"
  ? "无法在浏览器保存操作记录，请检查存储空间。"
  : state.error && state.error!=="OUTCOME_UNKNOWN" ? supplyFailureText[state.error]??"当前操作未完成，请稍后查看状态。" : null;
 return <>
  {pending && <Card className="mb-4 space-y-3 border-border bg-muted p-4" role="status">
   <h2 className="font-semibold">结果待核实</h2>
   {chat ? <p>请先查看上次操作的结果，避免重复提交。</p> : <p className="break-all text-sm">原操作键：{pending.key}</p>}
   {requiresDraftPurpose(pending) && <p>{chat?"请回到之前的商品页面，选择「本地测试草稿」查看保存结果。查询不会重新保存。":"已保留旧页面的待核实保存。请在原来源选择「本地测试草稿」后核实原操作；这里只读核对，不重发保存。"}</p>}
   {state.foreign ? <p>{chat?"请使用之前的账号和企业，回到原来的商品页面查看结果。":"请回到原登录身份、企业、来源和草稿用途后核实。"}</p> :
    <div className="flex flex-wrap gap-2">
     <Button disabled={state.busy} onClick={state.verify}>{chat?"查看上次操作结果":"核实原操作"}</Button>
     {state.error==="NOT_FOUND" && !pending.lookupOnly && !requiresDraftPurpose(pending) &&
      <Button variant="outline" disabled={state.busy} onClick={state.retry}>{chat?"再次确认提交":"重试原请求"}</Button>}
    </div>}
  </Card>}
  {failure && <p className="mb-4 text-sm text-destructive" role="alert">{failure}</p>}
 </>;
}
