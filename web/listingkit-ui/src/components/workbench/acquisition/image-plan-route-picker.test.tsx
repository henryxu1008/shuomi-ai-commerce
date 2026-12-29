import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {ImagePlanRoutePicker} from "./image-plan-route-picker";
import {imageGenerationOptionsSchema} from "@/lib/contracts/product-image-set";
const scope={userId:"actor",organizationId:"org",kind:"acquisition" as const,contextId:"11111111-1111-4111-8111-111111111111"};
const route={BindingID:"retired-plan-binding",RevisionID:"original-revision"};
const response={contextKind:scope.kind,contextId:scope.contextId,options:[{unitVersion:"ai-micropoint-v1",model:"synthetic-image",quality:"auto",resolution:"1024x1024",points:"1250000"}]};
afterEach(()=>{cleanup();vi.unstubAllGlobals();document.documentElement.className=""});
it("retains the enterprise default before any automatic platform choice",async()=>{
 const platform={...response.options[0],route:{BindingID:"platform-product-image-default",RevisionID:"version"}};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[platform,...response.options]})));
 const change=vi.fn();
 render(<ImagePlanRoutePicker scope={{...scope,kind:"supply"}} value={null} disabled={false} onChange={change} onValidity={vi.fn()} allowOwned preferPlatformDefault/>);
 const picker=await screen.findByRole("combobox");
 expect(picker).toHaveValue("default");
 expect(change).not.toHaveBeenCalled();
 fireEvent.change(picker,{target:{value:"platform-product-image-default/version"}});
 expect(change).toHaveBeenCalledExactlyOnceWith(platform.route);
});

it("allows a single recommendation only for eligible listing editors",()=>{
 const option={unitVersion:"provider-image-count-v1",provider:"openai",model:"gpt-image-2.5-flare-2026-09-08",quality:"auto",resolution:"1024x1024",points:"0",channelName:"企业渠道",
  route:{BindingID:"b".repeat(64),RevisionID:"c".repeat(64)},recommendedForPlan:true};
 const valid=(options:unknown[],contextKind="supply")=>imageGenerationOptionsSchema.safeParse({...response,contextKind,options}).success;
 expect(valid([option])).toBe(true);
 expect(valid([option],"own_product")).toBe(false);
 expect(valid([option],"acquisition")).toBe(false);
 expect(valid([option,option])).toBe(false);
 expect(valid([{...option,provider:"grsai",model:"gpt-image-2.6"}])).toBe(false);
 expect(valid([{...response.options[0],recommendedForPlan:true}])).toBe(false);
 expect(valid([{...editing,recommendedForPlan:true}])).toBe(true);
 expect(valid([{...editing,unitVersion:"provider-image-count-v1",points:"0",recommendedForPlan:true}])).toBe(true);
 expect(valid([{...editing,recommendedForPlan:true}],"acquisition")).toBe(false);
 expect(valid([{...editing,ability:"generation",route:{...editing.route,BindingID:editing.route.BindingID.replace("editing","generation")},recommendedForPlan:true}])).toBe(false);
});
it("shows model and output dimensions while reference pricing stays internal",async()=>{
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,options:[{...response.options[0],referencePriceVersion:"reference-v1"}]})));
 render(<ImagePlanRoutePicker scope={scope} value={null} disabled={false} onChange={vi.fn()} onValidity={vi.fn()}/>);
 expect(await screen.findByText(/synthetic-image.*auto.*1024×1024/)).toBeVisible();
 expect(screen.queryByText(/预留|参考估算|参考费率|扣点|计费/)).not.toBeInTheDocument();
});
// RETIRE per-plan VIP selection; EXTRACT original binding/uncertain-request safety.
it.each(["light","dark"])("uses the enterprise model read-only with output information in %s",async theme=>{
 document.documentElement.className=theme;const change=vi.fn(),validity=vi.fn();vi.stubGlobal("fetch",vi.fn(async()=>Response.json(response)));
 render(<ImagePlanRoutePicker scope={scope} value={null} disabled={false} onChange={change} onValidity={validity}/>);
 const model=await screen.findByRole("textbox",{name:"企业图片模型"});await waitFor(()=>expect(model).toHaveValue("synthetic-image"));expect(model).toHaveAttribute("readonly");expect(screen.queryByRole("combobox")).not.toBeInTheDocument();expect(screen.getByText(/synthetic-image.*auto.*1024×1024/)).toBeVisible();expect(screen.queryByText(/每张预留上界/)).toBeNull();expect(change).not.toHaveBeenCalled();expect(validity).toHaveBeenLastCalledWith(true);
});
it("preserves an old exact binding without silently adopting the enterprise default",async()=>{
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(response)));const change=vi.fn(),validity=vi.fn();
 render(<ImagePlanRoutePicker scope={scope} value={route} disabled={false} onChange={change} onValidity={validity}/>);
 const reset=await screen.findByRole("button",{name:"新计划使用企业模型"});await waitFor(()=>expect(reset).toBeEnabled());expect(validity).toHaveBeenLastCalledWith(false);expect(change).not.toHaveBeenCalled();expect(screen.getByRole("status")).toHaveTextContent("original-revision");fireEvent.click(reset);expect(change).toHaveBeenCalledExactlyOnceWith(null);
});
it("cannot replace the original selection or refresh during an uncertain outcome",async()=>{
 vi.stubGlobal("fetch",vi.fn(async()=>{throw Error("unavailable")}));const change=vi.fn();
 render(<ImagePlanRoutePicker scope={scope} value={route} disabled onChange={change} onValidity={vi.fn()}/>);
 await screen.findByText(/企业图片模型读取失败/);expect(screen.getByRole("button",{name:"新计划使用企业模型"})).toBeDisabled();expect(screen.getByRole("button",{name:"重新读取图片模型"})).toBeDisabled();expect(change).not.toHaveBeenCalled();
});
it("rejects a per-plan route option or a unitless price as current enterprise readiness",async()=>{
 const validity=vi.fn();vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,options:[{...response.options[0],route}]})));
 const view=render(<ImagePlanRoutePicker scope={scope} value={null} disabled={false} onChange={vi.fn()} onValidity={validity}/>);await waitFor(()=>expect(validity).toHaveBeenLastCalledWith(false));expect(screen.getByRole("textbox")).toHaveValue("尚未取得可用的企业模型");view.unmount();
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,options:[{...response.options[0],unitVersion:undefined}]})));render(<ImagePlanRoutePicker scope={scope} value={null} disabled={false} onChange={vi.fn()} onValidity={validity}/>);await screen.findByText(/企业图片模型读取失败/);expect(validity).toHaveBeenLastCalledWith(false);
});


it("uses the server limit for explicitly selected GRSai Flare and accepts every admitted connection",async()=>{
 const owned=(index:number,flare:boolean)=>({unitVersion:"provider-image-count-v1",provider:"grsai",model:flare?"gpt-image-2.5-flare":"gpt-image-2.6",quality:"auto",resolution:"1024x1024",points:"0",channelName:"GRSai",
  route:{BindingID:`grsai-${index}-${flare}`,RevisionID:"test-revision"},...(flare?{maximumReferences:3}:{})});
 const configured=Array.from({length:16},(_,index)=>({...owned(index,true),model:`configured-fixture-${index}`,
  route:{BindingID:`configured-${index}`,RevisionID:"test-revision"},maximumReferences:2}));
 const options=[...response.options,
  {...response.options[0],route:{BindingID:"platform-product-image-default",RevisionID:"platform-fixture"},maximumReferences:3},
  ...Array.from({length:128},(_,index)=>[owned(index,false),owned(index,true)]).flat(),...configured];
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,options})));
 const change=vi.fn(),validity=vi.fn(),selection=vi.fn();
 const props={scope,value:null,disabled:false,onChange:change,onValidity:validity,onOwnedSelection:selection,allowOwned:true};
 const view=render(<ImagePlanRoutePicker {...props}/>);
 const picker=await screen.findByRole("combobox");
 expect(screen.getAllByRole("option")).toHaveLength(274);
 expect(change).not.toHaveBeenCalled();
 fireEvent.change(picker,{target:{value:"grsai-0-true/test-revision"}});
 expect(change).toHaveBeenCalledExactlyOnceWith(owned(0,true).route);
 view.rerender(<ImagePlanRoutePicker {...props} value={owned(0,true).route}/>);
 await waitFor(()=>expect(selection).toHaveBeenLastCalledWith(true,"grsai",false,3));
 view.rerender(<ImagePlanRoutePicker {...props} value={owned(0,false).route}/>);
 await waitFor(()=>expect(selection).toHaveBeenLastCalledWith(true,"grsai",false,1));
 view.rerender(<ImagePlanRoutePicker {...props} value={configured[0].route}/>);
 await waitFor(()=>expect(selection).toHaveBeenLastCalledWith(true,"grsai",false,2));
});

const editing={ability:"editing",provider:"openai",channelName:"官方账号",model:"current-image",quality:"low",resolution:"1024x1024",
 route:{BindingID:"editing-11111111-1111-8111-8111-111111111111",RevisionID:"saved-v1"},unitVersion:"ai-micropoint-v1",points:"70000000"};
it("rejects mixed image protocols and out-of-budget low image quotes",()=>{
 const accepts=(option:object)=>imageGenerationOptionsSchema.safeParse({...response,options:[option]}).success;
 expect(accepts(editing)).toBe(true);
 for(const invalid of [{quality:"auto"},{provider:"bailian"},{provider:"toapis"},{provider:"zhipu"},{maximumReferences:2},{points:"70000001"},
  {referencePriceVersion:"flare-price"},{ability:"generation"},{unitVersion:"provider-image-count-v1"}]){
  expect(accepts({...editing,...invalid})).toBe(false);
 }
 expect(accepts({...response.options[0],quality:"low"})).toBe(false);
});
it.each(["openai","openrouter","grsai"])("omits manual %s editing for a non-owned supply product",async provider=>{
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[...response.options,{...editing,provider}]})));
 render(<ImagePlanRoutePicker scope={{...scope,kind:"supply"}} value={null} disabled={false} allowOwned onValidity={vi.fn()} onChange={vi.fn()}/>);
 await screen.findByText(/synthetic-image.*auto.*1024×1024/);expect(screen.queryByText(/每张预留上界/)).toBeNull();
 expect(screen.queryByRole("option",{name:/current-image/})).toBeNull();
});
it.each([
 ["openai","OpenAI",true],["openai","OpenAI",false],["grsai","GRSai",true],["google","Gemini",true],["openrouter","OpenRouter",true],["openrouter","OpenRouter",false],
 ["minimax","MiniMax",true],["siliconflow","硅基流动",true],["volcengine","火山",true],
] as const)("shows the actual single-source %s recipient and model ownership for editing (%s, owned=%s)",async(provider,label,owned)=>{
 const option=owned?{...editing,provider,unitVersion:"provider-image-count-v1",points:"0"}:{...editing,provider};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[option]})));
 const change=vi.fn(),selection=vi.fn();
 const props={scope:{...scope,kind:"supply" as const},value:null,disabled:false,onChange:change,onValidity:vi.fn(),onOwnedSelection:selection,allowOwned:true,ownProduct:true};
 const view=render(<ImagePlanRoutePicker {...props}/>);
 const picker=await screen.findByRole("combobox");
 expect(change).not.toHaveBeenCalled();
 fireEvent.change(picker,{target:{value:editing.route.BindingID+"/"+editing.route.RevisionID}});
 expect(change).toHaveBeenCalledExactlyOnceWith(editing.route);
 view.rerender(<ImagePlanRoutePicker {...props} value={editing.route}/>);
 expect(await screen.findByText(new RegExp("1 张原图.*发给 .*"+label))).toBeVisible();
 expect(screen.queryByText(/百炼|预留上界/)).toBeNull();
 expect(screen.getByText(/current-image.*low.*1024×1024/)).toBeVisible();
 expect(screen.queryByText(/预留|最多扣|不扣点|超出估算|超过 US\$|超过 ¥|计费/)).toBeNull();
 expect(selection).toHaveBeenLastCalledWith(owned,owned?(provider==="openai"?provider:"image"):undefined,!owned,1);
});
it("requires explicit selection and identifies enterprise OpenAI, never falling back to platform",async()=>{
 const selected={BindingID:"b".repeat(64),RevisionID:"c".repeat(64)};
 const option={unitVersion:"provider-image-count-v1",provider:"openai",model:"gpt-image-2.5-flare-2026-09-08",quality:"auto",resolution:"1024x1024",points:"0",channelName:"企业原连接",route:selected,maximumReferences:3};
 const fetcher=vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[option,{...response.options[0],route:{BindingID:"platform-product-image-default",RevisionID:"platform-fixture"}}]}));
 vi.stubGlobal("fetch",fetcher);
 const change=vi.fn(),validity=vi.fn(),selection=vi.fn();
 const props={scope:{...scope,kind:"supply" as const},value:null,disabled:false,onChange:change,onValidity:validity,onOwnedSelection:selection,allowOwned:true,preferPlatformDefault:true};
 const view=render(<ImagePlanRoutePicker {...props}/>);
 const picker=await screen.findByRole("combobox");
 expect(change).not.toHaveBeenCalled();
 fireEvent.change(picker,{target:{value:selected.BindingID+"/"+selected.RevisionID}});
 expect(change).toHaveBeenCalledExactlyOnceWith(selected);
 view.rerender(<ImagePlanRoutePicker {...props} value={selected}/>);
 expect(await screen.findByText(/企业自有 OpenAI/)).toBeVisible();expect(screen.queryByText(/厂商向企业计费|硕米不扣/)).toBeNull();
 expect(screen.getByText(/发送给 OpenAI/)).toBeVisible();
 expect(selection).toHaveBeenLastCalledWith(true,"openai",false,3);
 view.rerender(<ImagePlanRoutePicker {...props} value={route}/>);
 await waitFor(()=>expect(validity).toHaveBeenLastCalledWith(false));
 expect(change).toHaveBeenCalledTimes(1);
 expect(fetcher).toHaveBeenCalledTimes(1);
});

it.each([true,false])("preselects the exact editing default only for a fresh manual plan (owned=%s)",async owned=>{
 const saved={...editing,recommendedForPlan:true,...(owned?{unitVersion:"provider-image-count-v1",points:"0"}:{})};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[...response.options,saved]})));
 const change=vi.fn();
 const props={scope:{...scope,kind:"supply" as const},value:null,disabled:false,allowOwned:true,ownProduct:true,onChange:change,onValidity:vi.fn()};
 const view=render(<ImagePlanRoutePicker {...props}/>);
 await screen.findByRole("combobox");
 expect(change).not.toHaveBeenCalled();
 view.rerender(<ImagePlanRoutePicker {...props} preferManualPlan value={route}/>);
 expect(change).not.toHaveBeenCalled();
 view.rerender(<ImagePlanRoutePicker {...props} preferManualPlan/>);
 await waitFor(()=>expect(change).toHaveBeenCalledExactlyOnceWith(editing.route));
});
it("keeps an unavailable editing default from selecting a different payer",async()=>{
 const platform={...response.options[0],route:{BindingID:"platform-product-image-default",RevisionID:"version"},editingDefaultUnavailable:true};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...response,contextKind:"supply",options:[platform]})));
 const change=vi.fn(),validate=vi.fn();
 render(<ImagePlanRoutePicker scope={{...scope,kind:"supply"}} value={null} disabled={false} onChange={change} onValidity={validate} allowOwned ownProduct preferPlatformDefault preferManualPlan/>);
 const picker=await screen.findByRole("combobox");
 expect(screen.getByText(/图片编辑默认模型.*不可用/)).toBeVisible();
 expect(validate).toHaveBeenLastCalledWith(false);
 expect(change).not.toHaveBeenCalled();
 fireEvent.change(picker,{target:{value:"platform-product-image-default/version"}});
 expect(change).toHaveBeenCalledExactlyOnceWith(platform.route);
});
