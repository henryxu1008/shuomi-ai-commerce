import Link from "next/link";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import type {CollectionCommand} from "@/lib/contracts/product-collection";
import {collectionFailureText,type useCollectionCommand} from "./use-collection-command";

function describe(command:CollectionCommand){
  switch(command.action){
    case "archive_item":return `归档商品 ${command.itemId}，原版本 ${command.expectedRevision}。归档后商品将从列表隐藏，原始资料和发布记录保留。`;
    case "archive_batch":return `归档批次 ${command.batchId}，原版本 ${command.expectedRevision}。归档后批次将从列表隐藏，原始资料和发布记录保留，不会取消采集任务。`;
    case "move_item":return `移动商品 ${command.itemId}，原版本 ${command.expectedRevision}，目标批次 ${command.targetBatchId}。`;
    case "rename_batch":return `重命名批次 ${command.batchId}，原版本 ${command.expectedRevision}，新名称“${command.name}”。`;
    case "create_batch":return `新建批次“${command.name}”。`;
    case "import_products":return `将 ${command.products.length} 件自有商品导入新批次“${command.name}”。`;
    case "revise_product":return `修改自有商品 ${command.itemId}“${command.product.title}”，原版本 ${command.expectedRevision}，原资料版本 ${command.expectedSourceVersion}。`;
    case "create_product":return `新建自有商品“${command.product.title}”${command.batchId?"，目标批次 "+command.batchId:""}。`;
    case "add_acquisition":return `添加采集结果 ${command.sourceOperationId}${command.batchId?"，目标批次 "+command.batchId:""}。`;
  }
}

export function CollectionCommandError({error}:{error:string|null}){
  return error&&error!=="OUTCOME_UNKNOWN"?<p role="alert" className="mb-4 text-sm text-destructive">{collectionFailureText[error]??"暂时无法完成请求，请刷新或核实原操作。"}</p>:null;
}

export function CollectionCommandFeedback({state,canRetry=true,checkingBlocked=false,matchingProduct=false,showError=true}:{showError?:boolean;state:ReturnType<typeof useCollectionCommand>;canRetry?:boolean;checkingBlocked?:boolean;matchingProduct?:boolean}){
  const {pending,foreign,error}=state;
  const command=pending?.command;
  const product=!matchingProduct&&(command?.action==="create_product"||command?.action==="revise_product")?command:null;
  const showRetry=canRetry&&state.canRetry&&!product;
  return <>
    {pending?<Card role="status" className="mb-4 min-w-0 space-y-3 break-all border-border bg-muted p-4">
      <h2 className="font-semibold">{foreign?"原身份下有待核实的操作":"结果待核实"}</h2>
      {foreign?<p>请回到原身份与企业后处理。</p>:!state.canRead?<p>请恢复读取权限后核实原操作。</p>:<>
        {!state.accessDenied?<>
          <p>{describe(pending.command)}</p>
          {product&&canRetry?<>{product.product.variants?.length?<p>原商品 SKU {product.product.variants.map(v=>v.sku||v.sourceId).join("、")}</p>:null}
            <Button asChild variant="outline"><Link target="_blank" rel="noopener noreferrer" prefetch={false} href={product.action==="create_product"?"/workbench/data/mine/own/new":`/workbench/data/mine/own/${product.itemId}/edit`}>在新标签页查看原请求</Link></Button>
          </>:null}
          <p className="text-sm text-muted-foreground">请求编号 {pending.key}</p>
        </>:null}
        <p>{state.missing?showRetry?"暂未查到原操作的回执。重试会按以上内容重新提交，可能在这次生效。":"暂未查到原操作的回执，请保留原请求。":"核实只查询原操作的结果，不会重新提交。"}</p>
        <div className="flex flex-wrap gap-2">
          <Button type="button" disabled={!state.canCheck||checkingBlocked} onClick={()=>void state.run(pending.command,pending,true)}>核实原操作</Button>
          {showRetry?<Button type="button" variant="outline" onClick={()=>void state.run(pending.command,pending)}>重试原请求</Button>:null}
        </div>
      </>}
    </Card>:null}
    {showError&&<CollectionCommandError error={error}/>}
  </>;
}
