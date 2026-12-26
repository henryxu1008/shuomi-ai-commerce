import type {SupplyIntent} from "@/lib/api/supply-chain";
import {colorSplitPlanSchema,completionInputSchema,imageApprovalSchema,operationInputSchema,resolveUploadSchema,
 sheinShelfConfirmInputSchema,targetInputSchema,transferInputSchema} from "@/lib/contracts/supply-chain";
import {uploadPlanCancelIntentSchema,uploadPlanContinueIntentSchema,uploadPlanInputSchema,type UploadPlanPreview} from "@/lib/contracts/upload-plan";

function Sources({ids}:{ids?:string[]}){
 return ids?.length?<details><summary>指定商品（{ids.length} 件）</summary>{ids.join("、")}</details>:
  <p>范围为原请求中的全部商品。</p>;
}

export function OriginalListingCommand({intent,plan}:{intent:SupplyIntent;plan?:UploadPlanPreview}){
 const value=intent.command;
 switch(intent.route){
  case "approve":{
   const {selection,images,approved}=imageApprovalSchema.parse(value);
   const roles={main:"主图",gallery:"附图",white_background:"白底图",design:"设计图"};
   return <>
    <p>商品 {selection.itemId}，来源 {selection.originalPublicationId}，原始版本 {selection.originalSnapshotVersion}，商品版本 {selection.effectiveCatalogVersion}，目标 {{product:"商品图库",shein:"SHEIN",temu:"Temu",tiktokshop:"TikTok Shop",walmart:"Walmart"}[selection.targetPlatform]}。</p>
    <ol>{images.map((image,i)=><li key={i}>{i+1}. {roles[image.role]} {image.id}</li>)}
     {approved.map((asset,i)=><li key={images.length+i}>已批准素材 {asset.assetId}，采用记录 {asset.actionId}</li>)}</ol>
   </>;
  }
  case "resolve-upload":{
   const input=resolveUploadSchema.parse(value);
   return <p>商品款号 {input.spu}，刊登记录 {input.recordId}，原上传批次 {input.attemptId}。</p>;
  }
  case "shein-shelf-confirm":{
   const input=sheinShelfConfirmInputSchema.parse(value);
   return <p>确认在 SHEIN 店铺 {input.storeId} 上架商品 {input.sourceId}，款色 {input.skc}，刊登回执 {input.receiptId}。再次提交可能首次执行上架。</p>;
  }
  case "continue-upload-plan":{
   const input=uploadPlanContinueIntentSchema.parse(value);
   return <>
    <p>继续刊登计划 {input.planId}，版本 {input.expectedRevision}。再次提交将按原范围执行下一步。</p>
    <Sources ids={input.sourceIds}/>
    {plan&&<p>店铺 {plan.plan.input.storeId}，适配 {plan.counts.adapt??0} 件，优化 {plan.counts.optimize??0} 件，
     {plan.plan.input.publicationMode==="platform_draft"?"上传为草稿":"上传"} {plan.counts.upload??0} 件。{input.initialInventoryHash&&"包含设置首次库存。"}</p>}
   </>;
  }
  case "create-upload-plan":{
   const input=uploadPlanInputSchema.parse(value);
   return <><p>为店铺 {input.storeId} 创建刊登计划，准备单 {input.preparationId}，版本 {input.expectedRevision}。</p><Sources ids={input.sourceIds}/></>;
  }
  case "cancel-upload-plan":{
   const input=uploadPlanCancelIntentSchema.parse(value);
   return <p>取消刊登计划 {input.planId}，版本 {input.expectedRevision}。</p>;
  }
  case "create-operation":{
   const input=operationInputSchema.parse(value);
   return <><p>{{adapt:"适配",optimize:"优化",upload:"上传"}[input.action]}商品，店铺 {input.storeId}，准备单 {input.preparationId}，版本 {input.expectedRevision}。</p>
    <Sources ids={input.sourceIds}/></>;
  }
  case "transfer":{
   const input=transferInputSchema.parse(value);
   return <><p>转入刊登准备，批次 {input.batchId}，版本 {input.expectedRevision}。</p><Sources ids={input.itemIds}/></>;
  }
  case "save-target":{
   const input=targetInputSchema.parse(value);
   return <p>保存商品 {input.sourceId} 的{intent.draftKind==="local"?"本地测试":""}草稿，店铺 {input.storeId}。{"expectedRevision" in input&&<>原版本 {input.expectedRevision}。</>}</p>;
  }
  case "save-completion-draft":{
   const input=completionInputSchema.parse(value);
   return <p>保存商品 {input.sourceId} 的资料草稿，原版本 {input.expectedRevision}。</p>;
  }
  case "create-color-split":{
   const {request}=colorSplitPlanSchema.parse(value);
   return <p>按颜色拆分商品 {request.sourceId}，原草稿 {request.baseRecordId}。</p>;
  }
  default:return null;
 }
}
