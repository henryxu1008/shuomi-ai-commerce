"use client";
import {useEffect,useLayoutEffect,useState,type ReactNode} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import {ImageSetError,imageSetRequest,type ImageSetScope} from "@/lib/api/product-image-set";
import {imageGenerationOptionsSchema,imageAbilityCharge,imageProviderName,providerImageUsageUnit,type ImageRouteSelection} from "@/lib/contracts/product-image-set";

const platformImageBinding="platform-product-image-default";
const platformGRSaiBinding="platform-product-image-grsai";

type ImageOption=z.infer<typeof imageGenerationOptionsSchema>["options"][number];
function isPlatformRoute(option?:ImageOption) {
 return option?.route?.BindingID===platformImageBinding||option?.route?.BindingID===platformGRSaiBinding||
  option?.ability==="editing"&&option.unitVersion!==providerImageUsageUnit;
}

function optionKey(route?:ImageRouteSelection|null){
 return route?`${route.BindingID}/${route.RevisionID}`:"default";
}

export function ImagePlanRoutePicker({scope,value,disabled,onChange,onValidity,onOwnedSelection,allowOwned=false,ownProduct=false,grsaiOnly=false,preferPlatformDefault=false,preferManualPlan=false,modelSettings}:{scope:ImageSetScope;value:ImageRouteSelection|null;disabled:boolean;onChange:(value:ImageRouteSelection|null)=>void;onValidity:(valid:boolean)=>void;onOwnedSelection?:(owned:boolean,provider:"grsai"|"openai"|"bailian"|"image"|undefined,platformDefault:boolean,maximumReferences:number)=>void;allowOwned?:boolean;ownProduct?:boolean;grsaiOnly?:boolean;preferPlatformDefault?:boolean;preferManualPlan?:boolean;modelSettings?:ReactNode}){
 const[data,setData]=useState<z.infer<typeof imageGenerationOptionsSchema>>(),[failure,setFailure]=useState<"unavailable"|"read-error">(),[nonce,setNonce]=useState(0);
 useEffect(()=>{const abort=new AbortController();void imageSetRequest(scope,"model-options",imageGenerationOptionsSchema,{signal:abort.signal}).then(result=>{if(!abort.signal.aborted){setData(result);setFailure(undefined)}}).catch(error=>{if(!abort.signal.aborted){setData(undefined);setFailure(error instanceof ImageSetError&&error.code==="IMAGE_ROUTE_CHANGED"?"unavailable":"read-error")}});return()=>abort.abort()},[scope,nonce]);
 const options=data?.options.filter(option=>grsaiOnly
  ?allowOwned&&!option.ability&&!!option.route&&option.unitVersion===providerImageUsageUnit&&option.model==="gpt-image-2.6"
  :!option.route||allowOwned&&(option.ability!=="editing"||option.provider==="bailian"||ownProduct)&&
   (option.unitVersion===providerImageUsageUnit||isPlatformRoute(option)))??[];
 const platformDefault=options.find(option=>option.route?.BindingID===platformImageBinding);
 const selected=options.find(option=>optionKey(option.route)===optionKey(value));
 const valid=!!selected,owned=selected?.unitVersion===providerImageUsageUnit;
 const platformSelected=isPlatformRoute(selected);
 const platformGRSai=selected?.route?.BindingID===platformGRSaiBinding;
 const hasPlatform=options.some(option=>isPlatformRoute(option));
 const toapis=selected?.provider==="toapis"&&owned;
 const openAI=selected?.provider==="openai"&&owned;
 const hasEnterpriseOpenAI=options.some(option=>option.provider==="openai"&&option.unitVersion===providerImageUsageUnit);
 const editing=selected?.ability==="editing";
 const provider=imageProviderName(selected?.provider??"grsai");
 const showChoices=hasPlatform||options.some(option=>option.unitVersion===providerImageUsageUnit);
 const defaultModel=options.find(option=>!option.route);
 useLayoutEffect(()=>{
  onValidity(valid);
  return ()=>onValidity(false);
 },[valid,onValidity]);
 const maximumReferences=selected?.maximumReferences??1;
 useEffect(()=>onOwnedSelection?.(owned,openAI?"openai":editing&&owned?(selected.provider==="bailian"?"bailian":"image"):owned&&!toapis?"grsai":undefined,platformSelected,maximumReferences),[owned,toapis,openAI,editing,selected?.provider,platformSelected,maximumReferences,onOwnedSelection]);
 const recommended=options.find(option=>option.recommendedForPlan);
 useEffect(()=>{
  if(value||disabled||defaultModel)return;
  if(preferManualPlan&&recommended?.route)onChange(recommended.route);
  else if(preferPlatformDefault&&!hasEnterpriseOpenAI&&platformDefault?.route)onChange(platformDefault.route);
 },[preferManualPlan,recommended,preferPlatformDefault,value,defaultModel,hasEnterpriseOpenAI,disabled,platformDefault,onChange]);
 return <section aria-label={hasPlatform?"图片模型":"企业配置的图片模型"} className="space-y-2 rounded-lg border border-border p-4">
  <label className="flex flex-col gap-2 text-sm font-medium">{hasPlatform?"图片模型":"企业图片模型"}{showChoices?<select disabled={disabled} value={selected?optionKey(selected.route):""} onChange={event=>{
   const option=options.find(row=>optionKey(row.route)===event.target.value);
   if(option)onChange(option.route??null);
  }}>
   {!selected&&<option value="" disabled>选择图片模型</option>}
   {options.map(option=><option key={optionKey(option.route)} value={optionKey(option.route)}>{option.ability==="editing"?`${option.channelName} · ${option.model} · ${option.unitVersion===providerImageUsageUnit?"企业自有":"平台提供"}`:option===platformDefault?`平台默认 · ${option.model}`:option.route?.BindingID===platformGRSaiBinding?`平台 GRSai · ${option.model}`:option.channelName?`${option.channelName} · ${option.model}`:`企业默认 · ${option.model}`}</option>)}
  </select>:<input readOnly value={defaultModel?.model??(grsaiOnly?"尚未取得可用的企业 GRSai 模型":"尚未取得可用的企业模型")}/>}</label>
  {selected&&<p className="text-xs text-muted-foreground">{selected.model} · {selected.quality} · {toapis?"1K 档位，成品 1024×1024":owned?"成品 1024×1024":"原始输出 1024×1024"} · {
   editing&&selected.quality==="low"&&selected.provider?imageAbilityCharge(selected.unitVersion,selected.points,selected.provider):
   openAI?"企业自有 OpenAI · 厂商向企业计费 · 硕米不扣 AI 点。":owned?`企业向 ${provider} 付费，硕米不扣点。`:
   platformGRSai?`每张预留 ${formatMicropoints(selected.points)} 点，确认出图后按这个报价扣点。`:
   selected.referencePriceVersion?`参考估算预留 ${formatMicropoints(selected.points)} 点，按本次用量及冻结参考价结算。`:
   `每张预留上界 ${formatMicropoints(selected.points)} 点，最终按完整实际用量结算。`
  }{selected.referencePriceVersion?<><br/>参考版本 {selected.referencePriceVersion}。缺输入细分时按较高输入参考费率估算。缺基础用量或超出预留保持待核实。</>:null}</p>}
  <p className="text-xs text-muted-foreground">{editing?`确认生成后，每张成品所选的 1 张原图和生成要求将发给 ${provider}。`:openAI?`每张候选图最多选 ${maximumReferences} 张原图。确认生成后，所选原图和生成要求会一起发送给 OpenAI。`:owned?(toapis?"可生成主图、轮播图和详情图。确认后会将选用的 1688 公共原图链接发送给 ToAPIs。":"可生成主图、轮播图和详情图。确认后会将各项选用的原图发送给 GRSai。"):"确认后，本次使用的模型、报价和技能版本将固定。"}</p>
  {value&&!selected&&<><p role="status">原计划绑定 {value.BindingID} / {value.RevisionID} 只读保留。请核实原请求，再为新计划选择模型。</p>{!showChoices&&<Button variant="outline" size="sm" disabled={disabled||!defaultModel} onClick={()=>onChange(null)}>新计划使用企业模型</Button>}</>}
  {failure&&<p role="status">{failure==="unavailable"?"图片模型暂不可用。已有请求和结果仍可查看。":"企业图片模型读取失败。请重新读取，已有请求和结果仍可查看。"}</p>}
  {!selected&&(data||failure)&&modelSettings}<Button variant="outline" size="sm" disabled={disabled} onClick={()=>{setData(undefined);setNonce(v=>v+1)}}>重新读取图片模型</Button>
 </section>;
}
