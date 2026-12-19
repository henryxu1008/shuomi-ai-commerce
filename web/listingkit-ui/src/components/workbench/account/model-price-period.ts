import {formatCurrencyMicros,type PriceInput} from "@/lib/contracts/model-route-pricing";

type EffectiveInterval = Pick<PriceInput["prices"][number],"effectiveFrom"|"effectiveUntil">;

export function pricePeriod({effectiveFrom,effectiveUntil}:EffectiveInterval, at:number) {
 const start=Date.parse(effectiveFrom);
 const end=Date.parse(effectiveUntil);
 if (start<=at&&at<end) return "current";
 if (at<start) return "scheduled";
 if (end<=at) return "expired";
 return "unknown";
}

export function currentExchangeRate(rates:PriceInput["fx"],currency:string,at:number) {
 const matches=rates.filter(rate=>rate.currency===currency&&pricePeriod(rate,at)==="current");
 return matches.length===1?matches[0]:undefined;
}

export const rateLabels={inputText:"文字输入 / 百万计费单位",cachedInputText:"缓存文字输入 / 百万计费单位",inputImage:"图片输入 / 百万计费单位",cachedInputImage:"缓存图片输入 / 百万计费单位",outputText:"文字输出 / 百万计费单位",outputImage:"图片输出 / 百万计费单位",outputImagePerItem:"图片输出 / 张"};
export function compactReferenceRates(price:PriceInput["prices"][number]){
 const amounts = (Object.keys(rateLabels) as (keyof typeof rateLabels)[])
  .filter(key => (price.rates[key] ?? 0) > 0);
 const main = (price.serviceType === "image-sync" || price.serviceType === "image-async")
  ? amounts.filter(key => key === "outputImage" || key === "outputImagePerItem")
  : amounts.filter(key => key === "inputText" || key === "outputText");
 return (main.length ? main : amounts).slice(0,2).map(key=>({key,label:rateLabels[key],amount:formatCurrencyMicros(price.rates[key]??0)+" "+price.currency}));
}
