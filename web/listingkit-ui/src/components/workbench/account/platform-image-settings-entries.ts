import type { z } from "zod";
import type {platformChannelList} from "@/lib/contracts/platform-model-channels";
import type {routeCurrent} from "@/lib/contracts/model-route-pricing";
import {canonicalSetupBase} from "@/lib/contracts/channel-credentials";
import {grsaiChinaImageURL} from "@/lib/contracts/managed-model-channels";

type Row=z.infer<typeof platformChannelList>["channels"][number];
type Snapshot=NonNullable<NonNullable<z.infer<typeof routeCurrent>["revision"]>["payload"]["platformPrices"]>;

export type PlatformImageService="planning"|"openai"|"grsai";
export const platformImageServiceLabel:Record<PlatformImageService,string>={planning:"看图分析",openai:"生图与图片编辑",grsai:"手动商品生图"};

// Projection for provider detail: eligibility to configure, not model/Key qualification.
export function platformProviderImageServices(c:Row["connection"]):PlatformImageService[]{
 if(c.organizationId!=="platform-model-channel-owner"||c.registration?.organizationId!==c.organizationId||c.registration.connectionId!==c.connectionId)return [];
 const t=c.registration.template;
 if(t==="openai-mini-v1"&&c.provider==="openai"&&c.channel==="openai-direct"&&c.region==="global"&&c.baseUrl==="https://api.openai.com/v1")return ["planning","openai"];
 if(t==="grsai-responses-v1"&&c.provider==="grsai"&&c.channel==="grsai-responses"&&c.region==="global"&&c.baseUrl==="https://grsaiapi.com/v1")return ["planning"];
 if(t==="bailian-responses-v1"&&c.provider==="bailian"&&c.channel==="bailian-responses"&&c.region==="cn-beijing"&&c.baseUrl&&canonicalSetupBase("platform-bailian-text-setup-v1",c.baseUrl)===c.baseUrl)return ["planning"];
 if(t==="platform-grsai-product-image-v1"&&c.provider==="grsai"&&c.channel==="grsai-platform-product-image"&&c.region==="cn"&&c.baseUrl===grsaiChinaImageURL)return ["grsai"];
 return [];
}

// The server can narrow management scope, never extend the client’s protocol checks.
export function accountImageServices(row:Row):PlatformImageService[]{
 const capabilities=row.services;
 const templates=platformProviderImageServices(row.connection);
 if(!capabilities)return templates;
 return templates.filter(mode=>mode==="planning"?capabilities.vision==="platform-default":
   mode==="grsai"?capabilities.images==="platform-option":capabilities.images==="platform-default");
}

// A shared OpenAI tariff is shared only by eligible OpenAI accounts. The
// manufacturer and billing channel for vision can differ from the Key's provider.
function matchesImagePrice(c:Row["connection"],p:Snapshot["prices"][number],mode:PlatformImageService){
 if(p.region!==c.region||p.platformConnectionId&&p.platformConnectionId!==c.connectionId)return false;
 if(mode==="planning"){
  if(p.serviceType!=="standard-sync"||p.image)return false;
  if(c.channel==="bailian-responses")return p.platformConnectionId===c.connectionId&&p.provider==="qwen"&&
   p.channel==="bailian-product-vision"&&p.model==="qwen3.8-flash"&&p.currency==="CNY"&&p.usageVersion==="openai-text-v1";
  if(c.channel==="grsai-responses")return p.platformConnectionId===c.connectionId&&p.provider==="grsai"&&
   p.channel==="grsai-gemini-product-vision"&&p.model==="gemini-3.8-flash"&&p.currency==="CNY"&&p.usageVersion==="reference-text-totals-v1";
  return c.channel==="openai-direct"&&p.provider==="openai"&&p.channel===c.channel&&p.model==="gpt-5.4-mini-2026-03-17"&&
   p.currency==="USD"&&p.usageVersion==="openai-text-v1";
 }
 if(p.image?.width!==1024||p.image.height!==1024||p.image.quality!=="auto"||p.channel!==c.channel||p.provider!==c.provider)return false;
 return mode==="grsai"
  ?p.platformConnectionId===c.connectionId&&p.model==="gpt-image-2.5-flare"&&p.currency==="CNY"&&
   p.serviceType==="image-async"&&p.usageVersion==="grsai-images-count-v1"
  :p.model==="gpt-image-2.5-flare-2026-09-08"&&p.serviceType==="image-sync"&&
   p.usageVersion==="reference-images-totals-v1"&&!!p.image.referenceEstimate;
}

export function platformImageSettingsEntries(rows:Row[],prices:Snapshot["prices"],imagePriceTime:number,mode:PlatformImageService){
 const officialChannels=rows.filter(row=>accountImageServices(row).includes(mode));
 const imageChannels=officialChannels.map(item=>item.connection).filter(channel=>channel.enabled&&channel.keyPresent);
 const imagePrices=prices.filter(p=>Date.parse(p.effectiveFrom)<=imagePriceTime&&imagePriceTime<Date.parse(p.effectiveUntil)&&
  imageChannels.some(c=>matchesImagePrice(c,p,mode)));
 function pricesFor(connectionId:string){
  const channel=imageChannels.find(c=>c.connectionId===connectionId);
  return channel?imagePrices.filter(p=>matchesImagePrice(channel,p,mode)):[];
 }
 return {officialChannels,imageChannels,imagePrices,pricesFor};
}
