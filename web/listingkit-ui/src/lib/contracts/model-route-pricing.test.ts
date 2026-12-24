import {describe, expect, it} from "vitest";
import {modelOption, priceInput, pricePreview, routeOptions} from "./model-route-pricing";
import {matchesPlatformRegisteredTextSettings,selectionEndpoint} from "./platform-model-channels";

it("keeps a platform image generation alias distinct from its frozen wire snapshot",()=>{
 const purpose="image.generation.default",channel="openai-direct",model="example-platform-image";
 const price={wireModel:"example-platform-image-2026-12-09",unitVersion:"ai-micropoint-v1",priceVersion:"media-1",fxVersion:"fx-v1",
  currency:"USD",cnyMicrosPerCurrencyUnit:7000000,model,channel,usageVersion:"openai-image-low-tokens-v1",
  rates:{inputText:1250000,cachedInputText:0,inputImage:5000000,cachedInputImage:0,outputText:0,outputImage:20000000}};
 const option={billingMode:"platform_points",source:"platform",quote:"proof",channelName:"Platform OpenAI",category:"image-generation",
  reference:{id:"generation-375e1ce0-317a-859c-8a70-0860bb7b20a6",version:"media-1"},channel,model,ready:true,price};
 const endpoint=selectionEndpoint(["enterprise","model-purposes","options",purpose],"GET")!;
 const accepts=(price:object)=>endpoint.output.safeParse({organizationId:"org",view:{revision:"p1",
  rows:[{purpose,category:"image-generation",specified:false}],options:[{...option,price}]}}).success;
 expect(accepts(price)).toBe(true);
 expect(accepts({...price,wireModel:model})).toBe(true);
 for(const change of [{model:"other"},{model:"other",wireModel:model},{wireModel:undefined},{currency:"CNY"},{usageVersion:"openai-text-v1"},
  {rates:{...price.rates,inputImage:0}},{rates:{...price.rates,outputImagePerItem:10000}}]){
  expect(accepts({...price,...change})).toBe(false);
 }
 for(const change of [{category:"text"},{channel:"other",price:{...price,channel:"other"}},{billingMode:undefined}]){
  expect(modelOption.safeParse({...option,...change}).success).toBe(false);
 }
});

it.each(["image.generation.default"])("limits %s to its own image generation options and writes",purpose=>{
 const options=selectionEndpoint(["enterprise","model-purposes","options",purpose],"GET");
 const row={purpose,category:"image-generation",specified:false};
 const response=(item:typeof row)=>({organizationId:"org",view:{revision:"r1",rows:[item],options:[]}});
 expect(options?.output.safeParse(response(row)).success).toBe(true);
 expect(options?.output.safeParse(response({...row,category:"multimodal"})).success).toBe(false);
 expect(options?.output.safeParse(response({...row,purpose:"product.image.manual"})).success).toBe(false);
 const select=selectionEndpoint(["enterprise","model-purposes","select"],"POST")!.input!;
 const input={purpose,expectedRevision:"r1",expectedMemberId:"member",reference:{id:"generation-approved",version:"snapshot"},quote:"proof"};
 expect(select.safeParse(input).success).toBe(true);
 expect(selectionEndpoint(["enterprise","model-purposes","options","pod.artwork.generate"],"GET")).toBeUndefined();
 expect(select.safeParse({...input,purpose:"pod.artwork.generate"}).success).toBe(false);
 expect(select.safeParse({...input,confirmArtwork:true}).success).toBe(true);
 expect(select.safeParse({...input,purpose:"product.image.manual",confirmArtwork:true}).success).toBe(false);
 expect(select.safeParse({...input,quote:undefined}).success).toBe(false);
 expect(select.safeParse({...input,reference:null,quote:undefined,clear:true}).success).toBe(true);
 expect(select.safeParse({...input,purpose:"pod.artwork.not-registered"}).success).toBe(false);
});

it("accepts explicit per-model access with the original Beijing account revision only on an empty parent",()=>{
 const connectionId="uc-00000000-0000-4000-8000-000000000001";
 const grant={expectedMemberId:"member",expectedRevision:"publication",expectedConnectionRevision:"2",
  channel:{connectionId,priceId:"",organizations:[]},textModel:{model:"qwen-future-47",priceId:"price",organizations:["org-a"]}};
 const publish=selectionEndpoint(["platform-channels",connectionId,"publish"],"POST")!.input!;
 expect(publish.safeParse(grant).success).toBe(true);
 expect(publish.safeParse({...grant,channel:{...grant.channel,organizations:["org-a"]}}).success).toBe(false);
 expect(publish.safeParse({...grant,textModel:{...grant.textModel,priceId:""}}).success).toBe(false);
 expect(publish.safeParse({...grant,expectedConnectionRevision:"0"}).success).toBe(false);
});

it("requires the original registered text settings in immediate and recovered publication receipts",()=>{
 const connectionId="uc-00000000-0000-4000-8000-000000000001",key="request-id";
 const wanted={connectionId,expectedConnectionRevision:"8",model:"provider/opaque-Model",priceId:"price-1",organizations:["org-b","org-a"]};
 const row={model:wanted.model,priceId:wanted.priceId,organizations:["org-a","org-b"],version:"earlier-original-terms",publicationVersion:"published"};
 const result={connectionId,priceId:"",organizations:[],textModels:[row]};
 const receipt={organizationId:"fixture",actorId:"actor",requestKey:key,revision:"published",
  result,registeredText:true,credentialRevision:"8"};
 expect(matchesPlatformRegisteredTextSettings(receipt,wanted)).toBe(true);
 for(const change of [{model:"different-SAME-PROVIDER"}, {priceId:"other-price"},{organizations:["org-a"]}]){
  expect(matchesPlatformRegisteredTextSettings({...receipt,result:{...result,textModels:[{...row,...change}]}},wanted)).toBe(false);
 }
 expect(matchesPlatformRegisteredTextSettings({...receipt,credentialRevision:"9"},wanted)).toBe(false);
 expect(matchesPlatformRegisteredTextSettings({...receipt,registeredText:undefined,credentialRevision:undefined},wanted)).toBe(false);
 const edit={expectedMemberId:"member",expectedRevision:"old",registeredText:true,channel:{connectionId,priceId:"",organizations:[]},
  textModel:{model:wanted.model,priceId:wanted.priceId,organizations:wanted.organizations}};
 const response=selectionEndpoint(["platform-channels",connectionId,"registered-text-receipts",key],"GET")!;
 const publish=selectionEndpoint(["platform-channels",connectionId,"publish"],"POST")!;
 expect(response.output.safeParse(receipt).success).toBe(true);
 expect(response.output.safeParse({...receipt,credentialRevision:undefined}).success).toBe(false);
 expect(publish.input?.safeParse(edit).success).toBe(false);
 expect(publish.input?.safeParse({...edit,expectedConnectionRevision:wanted.expectedConnectionRevision}).success).toBe(true);
});

const rates = {inputText: 10000, cachedInputText: 0, inputImage: 0, cachedInputImage: 0, outputText: 20000, outputImage: 0};

it("reads automatic prices only on snapshots and rejects ambiguous or writable origins",()=>{
 const origin={connectionId:"uc-00000000-0000-4000-8000-000000000001",model:"future",credentialRevision:"1",modelVersion:"v1",
  sourceDigest:"a".repeat(64),maxInput:4096};
 const draft={inputText:1000000,outputText:4000000,currency:"CNY",verifiedAt:"2026-12-01T00:00:00Z",effectiveUntil:"2026-12-08T00:00:00Z"};
 const snapshot={schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:[],fx:[],automatic:[{...origin,draft}]};
 const read=(automatic:unknown)=>pricePreview.safeParse({expectedRevision:"r1",snapshot:{...snapshot,automatic}}).success;
 expect(read(snapshot.automatic)).toBe(true);
 expect(read([...snapshot.automatic,...snapshot.automatic])).toBe(false);
 for(const invalid of [{...origin,draft,priceId:"p1",priceVersion:"v1"},{...origin,priceId:"p1"},origin,{...origin,draft,maxInput:0},{...origin,draft,sourceDigest:"bad"}])
  expect(read([invalid])).toBe(false);
 expect(priceInput.safeParse({expectedRevision:"r1",prices:[],fx:[],automatic:snapshot.automatic}).success).toBe(false);
});
const price = {unitVersion: "ai-micropoint-v1", priceVersion: "price-v1", fxVersion: "fx-v1", currency: "CNY",
  cnyMicrosPerCurrencyUnit: 1000000, model: "model", wireModel: "vendor/model", channel: "configured-channel",
  usageVersion: "reference-text-totals-v1", rates};

describe("qualified multi-provider model contracts", () => {
  it("reads an explicitly bound channel model without replacing the manufacturer price model", () => {
    const dto = {organizationId: "org", channels: ["configured-channel"], models: [{
      category: "text", reference: {id: "configured-model", version: "v1"},
      model: "vendor/model", channel: "configured-channel", ready: true, price,
    }]};
    expect(routeOptions.safeParse(dto).success).toBe(true);
    expect(routeOptions.safeParse({...dto, models: [{...dto.models[0], model: "other/model"}]}).success).toBe(false);
    expect(routeOptions.safeParse({...dto, models: [{...dto.models[0], price: {...price, wireModel: undefined}}]}).success).toBe(false);
  });

  it("allows the existing platform price entry to publish an Anthropic reference, in the same unit", () => {
    const entry = {id: "claude", provider: "anthropic", region: "global", serviceType: "standard-sync",
      channel: "configured-channel", model: "model", currency: "CNY", usageVersion: "reference-text-totals-v1", rates,
      sourceUrl: "https://www.anthropic.com/pricing", verifiedAt: "2026-11-04T00:00:00Z",
      effectiveFrom: "2026-11-04T00:00:00Z", effectiveUntil: "2026-11-05T00:00:00Z"};
    expect(priceInput.safeParse({expectedRevision: "NONE", prices: [entry], fx: []}).success).toBe(true);
    expect(priceInput.safeParse({expectedRevision: "NONE", prices: [{...entry, provider: "unqualified-vendor"}], fx: []}).success).toBe(false);
  });

  it("accepts a connection-specific System One price for validation and reads its preview", () => {
    const entry = {id: "beijing-decision", provider: "bailian", region: "cn-beijing", serviceType: "standard-sync",
      platformConnectionId: "beijing-workspace", channel: "bailian-systemone", model: "decision-model",
      currency: "CNY", usageVersion: "bailian-systemone-input-v1",
      rates: {...rates, inputText: 300000, outputText: 0},
      sourceUrl: "https://help.aliyun.com/zh/model-studio/decision-model-stable", verifiedAt: "2026-11-04T00:00:00Z",
      effectiveFrom: "2026-11-04T00:00:00Z", effectiveUntil: "2026-11-05T00:00:00Z"};
    const snapshot = {schemaVersion: 1, unitVersion: "ai-micropoint-v1", prices: [entry], fx: []};
    expect(priceInput.safeParse({expectedRevision: "NONE", prices: snapshot.prices, fx: snapshot.fx}).success).toBe(true);
    expect(pricePreview.safeParse({expectedRevision: "NONE", snapshot}).success).toBe(true);
  });
});

it("accepts a matching preset generation price without admitting text or mixed tariffs",()=>{
 const channel="google-gemini-content-v1",model="new-image";
 const rates={inputText:500000,cachedInputText:0,inputImage:500000,cachedInputImage:0,outputText:3000000,outputImage:60000000};
 const price={unitVersion:"ai-micropoint-v1",priceVersion:"media-1",fxVersion:"fx-v1",currency:"USD",
  cnyMicrosPerCurrencyUnit:7000000,model,channel,usageVersion:"preset-image-tokens-v1",rates};
 const option={billingMode:"platform_points",source:"platform",quote:"proof",category:"image-generation",
  reference:{id:"generation-375e1ce0-317a-859c-8a70-0860bb7b20a6",version:"media-1"},channel,model,ready:true,price};
 expect(modelOption.safeParse(option).success).toBe(true);
 for(const change of [{category:"text"},{price:{...price,model:"other"}},{price:{...price,rates:{...rates,outputImagePerItem:123}}}]){
  expect(modelOption.safeParse({...option,...change}).success).toBe(false);
 }
});

it("only accepts unavailable options for the task purpose with a reason and without billing authority",()=>{
 const unavailable={model:"C",channel:"demo",source:"enterprise",category:"text",ready:false,reference:{id:"example-c",version:"v1"},reason:"MODEL_EVIDENCE_MISSING"};
 const read=(purpose:string,option:object,category="text")=>selectionEndpoint(["enterprise","model-purposes","options",purpose],"GET")?.output.safeParse({
   organizationId:"test",view:{revision:"v1",rows:[{purpose,category,specified:false}],options:[option]}}).success;
 expect(read("commerce.goal.decision",unavailable)).toBe(true);
 for(const patch of [{quote:"fake"},{billingMode:"usage_only"},{reason:undefined},{ready:true},{category:"multimodal"}])expect(read("commerce.goal.decision",{...unavailable,...patch})).toBe(false);
 expect(read("commerce.goal.decision",{...unavailable,category:"multimodal"},"multimodal")).toBe(false);
 expect(read("product.selection.decision",unavailable)).toBe(false);
});


it("accepts configuration-only enterprise capacity only on the commerce purpose BFF contract",()=>{
 const purpose="commerce.goal.decision";
 const option={model:"qualified-snapshot",channel:"openai-direct",source:"enterprise",category:"text",ready:true,reference:{id:"um-commerce-qualified",version:"v1"},billingMode:"usage_only",configurationOnly:true,quote:"quote-123"};
 const read=(p:string,current:object,choices:boolean)=>selectionEndpoint(["enterprise","model-purposes",...(choices?["options",p]:[])],"GET")?.output.safeParse({organizationId:"org-a",view:{revision:"r1",rows:[{purpose:p,category:"text",specified:true,current:{...current,quote:undefined}}],options:choices?[current]:[]}}).success;
 expect(modelOption.safeParse(option).success).toBe(false);
 expect(read(purpose,option,true)).toBe(true);
 expect(read(purpose,option,false)).toBe(true);
 for(const p of ["product.selection.decision","product.content.default"])expect(read(p,option,true)).toBe(false);
 for(const patch of [{plainChatReady:true},{billingMode:undefined},{ready:false},{source:"platform"}])expect(read(purpose,{...option,...patch},true)).toBe(false);
});
