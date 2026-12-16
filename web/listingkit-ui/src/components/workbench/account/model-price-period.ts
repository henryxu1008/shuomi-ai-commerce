import type {PriceInput} from "@/lib/contracts/model-route-pricing";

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
