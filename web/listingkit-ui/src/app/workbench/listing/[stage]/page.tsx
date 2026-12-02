import { connection } from "next/server";
import { notFound } from "next/navigation";
import { PreparationsPage } from "@/components/workbench/listing/preparations-page";
import { ListingStagePage } from "@/components/workbench/listing/listing-stage-page";
import { ListingPage } from "@/components/workbench/listing/listing-page";
import { CompletionDraftsPage } from "@/components/workbench/listing/completion-drafts-page";
import { stageSchema } from "@/lib/contracts/supply-chain";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import { ConsoleState } from "@/components/workbench/console/console-page";
import { isReportSheinTargetAvailable } from "@/lib/server/report-center-availability";
import { z } from "zod";
import { shopifyMediaPreviewInput, shopifyMediaProductNumber } from "@/lib/contracts/shopify-media-preview";

const shopifyMediaTrialMode = "shopify-media-trial";
const shopifyMediaTrialTarget = shopifyMediaPreviewInput.extend({
 product: z.string().refine(value => value === shopifyMediaProductNumber(value)),
});

function readShopifyMediaTrialTarget() {
 const target = process.env.LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET;
 if (process.env.LISTINGKIT_PUBLIC_BASE_URL !== "https://127.0.0.1:36528" || !target) return;
 try {
  return shopifyMediaTrialTarget.safeParse(JSON.parse(target)).data;
 } catch {
  return;
 }
}

export default async function Page({params,searchParams}:{params:Promise<{stage:string}>;searchParams:Promise<Record<string,string|string[]|undefined>>}){
 await connection();
 const full=process.env.LISTINGKIT_SUPPLY_CHAIN_ENABLED==="true";
 const sourceMaterials=process.env.LISTINGKIT_SOURCE_MATERIALS_ENABLED==="true";
 const preparation=process.env.LISTINGKIT_ACQUISITION_PLANS_ENABLED==="true";
 const completion=process.env.LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED==="true";
 const stage=stageSchema.safeParse((await params).stage);if(!stage.success)notFound();
 const query=await searchParams;
 const mode = query.mode;
 if (mode === shopifyMediaTrialMode || Array.isArray(mode) && mode.includes(shopifyMediaTrialMode)) {
  if (stage.data !== "waiting" || mode !== shopifyMediaTrialMode || Object.keys(query).length !== 1) notFound();
  const target = readShopifyMediaTrialTarget();
  if (!target) notFound();
  return <ListingPage shopifyMediaTrial={target}/>;
 }
 const waitingAvailable = process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED === "true" && (full || preparation || completion);
 const stageAvailable = waitingAvailable && (full || stage.data === "waiting" || completion && stage.data === "missing");
 if (!stageAvailable) {
  const context=Object.fromEntries(["preparation","store","operation","plan"].flatMap(key=>{
   const value=query[key];
   return typeof value==="string"&&isAcquisitionUUID(value)?[[key,value]]:[];
  }));
  return <ListingStagePage current={stage.data} context={context} waitingAvailable={waitingAvailable} description="按目标店铺整理商品资料并查看上传结果。">
    <ConsoleState kind="unavailable" title="当前阶段暂未开放">
      {waitingAvailable ? "可返回待上传查看已保存的商品和批次。" : "当前环境暂不能办理商品刊登。"}
    </ConsoleState>
  </ListingStagePage>;
 }
 const read=(name:string)=>{const value=query[name];if(value===undefined)return undefined;if(typeof value!=="string"||!isAcquisitionUUID(value))notFound();return value};
 const record=read("record");
 if(record){
  if(stage.data!=="ready"||Object.keys(query).some(key=>key!=="record"))notFound();
  return <ListingPage initialStage={stage.data} initialRecord={record} reportSourcesAvailable={isReportSheinTargetAvailable()}/>;
 }
 if(query.mode==="google"){
  if(!full||stage.data!=="waiting"||process.env.NEXT_PUBLIC_GOOGLE_MERCHANT_ENABLED!=="true")notFound();
  return <PreparationsPage initialPreparation={read("preparation")} sourceMaterialsAvailable={sourceMaterials}/>;
 }
 if(query.mode!==undefined&&(query.mode!=="platform"||stage.data!=="missing"||!full)&&(query.mode!=="local"||stage.data!=="waiting"||!completion))notFound();
 if(completion&&stage.data==="missing"&&query.mode!=="platform"&&!query.plan)return <CompletionDraftsPage initialPreparation={read("preparation")} initialSource={read("source")} fullAvailable={full}/>;
 if(!full||completion&&stage.data==="waiting"&&query.mode==="local")return <PreparationsPage initialPreparation={read("preparation")} completionAvailable={completion} sourceMaterialsAvailable={sourceMaterials}/>;
 return <ListingPage shopifyImagesAvailable={process.env.LISTINGKIT_SHOPIFY_ISOLATED_GENERATED_IMAGES_ENABLED==="true"} amazonAvailable={process.env.LISTINGKIT_ISOLATED_AMAZON_LISTING_ENABLED==="true"} initialStage={stage.data} initialPreparation={read("preparation")} initialStore={read("store")} initialOperation={read("operation")} initialPlan={read("plan")} completionAvailable={completion} sourceMaterialsAvailable={sourceMaterials} materialsAvailable={full&&process.env.LISTINGKIT_PRODUCT_AGENT_ENABLED==="true"}/>;
}
