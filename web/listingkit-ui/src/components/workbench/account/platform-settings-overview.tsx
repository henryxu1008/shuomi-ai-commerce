import type {z} from "zod";
import type {PriceInput} from "@/lib/contracts/model-route-pricing";
import type {currentPlatformProductImageDefault,platformChannelList} from "@/lib/contracts/platform-model-channels";
import {currentExchangeRate} from "./model-price-period";
import {platformImageSettingsEntries} from "./platform-image-settings-entries";
type Channels=z.infer<typeof platformChannelList>["channels"];
type ImageDefault=z.infer<typeof currentPlatformProductImageDefault>["result"];
type State={label:string;description:string;tone:"normal"|"attention"|"muted"};
const state=(label:string,description:string,tone:State["tone"]="muted"):State=>({label,description,tone});

export function platformImageOverviewState(rows:Channels,prices:PriceInput["prices"],fx:PriceInput["fx"],now:number,
 entries:{policy:ImageDefault;mode:"planning"|"openai"|"grsai"}[]):State {
 const stages=entries.map(({policy,mode})=>{
  const x=platformImageSettingsEntries(rows,prices,now,mode);
  if(!x.imageChannels.length)return {policy,x,stage:x.officialChannels.length?1:0};
  if(!x.imagePrices.length)return {policy,x,stage:2};
  if(!policy.enabled)return {policy,x,stage:3};
  if(!x.imageChannels.some(c=>c.connectionId===policy.connectionId))return {policy,x,stage:1};
  const price=x.pricesFor(policy.connectionId).find(p=>p.id===policy.priceId);
  if(!price)return {policy,x,stage:2};
  if(price.currency!=="CNY"&&!currentExchangeRate(fx,price.currency,now))return {policy,x,stage:4};
  return {policy,x,stage:5};
 });
 const max=Math.max(0,...stages.map(x=>x.stage));
 if(max===5)return state("已发布配置","已设置默认渠道，参考价和汇率齐全；是否可用以对应企业和服务核验为准。","normal");
 if(max===4)return state("已配连接 · 待补汇率","默认服务已有参考价，需配有效汇率。","attention");
 if(max===3)return state("已配连接 · 未设默认","已有适用参考价，可在服务设置中选择默认渠道。","attention");
 if(max===2)return state("已配连接 · 缺参考价","已保存服务连接，暂无该服务适用的参考价。","attention");
 if(max===1)return state("渠道尚未就绪","检查已有连接是否启用并保存了密钥。","attention");
 return state("未开通","尚未配置此项服务。");
}
