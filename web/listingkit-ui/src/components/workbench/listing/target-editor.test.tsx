import { cleanup,render,screen,waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach,beforeEach,expect,it,vi } from "vitest";
import { ListingTargetEditor } from "./target-editor";
import type { SupplySourceDetail,SupplyRules,SupplyTarget } from "@/lib/contracts/supply-chain";
import {initialListingDraft} from "./draft-fields";
import type { ListingCommandState } from "./use-listing-command";
const state=vi.hoisted(()=>({rules:vi.fn(),inventory:vi.fn(),execute:vi.fn(),imagePanel:vi.fn(),completion:vi.fn(),configuration:vi.fn()}));
vi.mock("@/lib/api/agent-configuration",async original=>({...await original<object>(),configurationRequest:state.configuration}));
const materialsCapabilities=[{id:"listing.materials.inspect",support:"REQUIRED",readiness:"AVAILABLE"},{id:"text.generate",support:"REQUIRED",readiness:"AVAILABLE"}];
const materialsEntry={canUse:true,agent:{agentId:"listing.materials.agent",activation:"ENABLED"},capabilities:materialsCapabilities};
vi.mock("../acquisition/product-image-set-panel",()=>({ProductImageSetPanel:(props:{onSaved:()=>void;effectiveVersion:string})=>{state.imagePanel(props);return <button onClick={props.onSaved}>保存图片测试回调</button>}}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),supplyRules:state.rules,supplyInventory:state.inventory,readSupplyCompletionDraft:state.completion}));
const id="11111111-1111-4111-8111-111111111111";
const source:SupplySourceDetail={source:{id,preparationId:id,collectionItemId:id,collectionRevision:1,source:{productKey:"product-a",publicationId:id,version:"1",kind:"own"}},product:{title:"原始商品",variants:[{sku:"source-sku",price:{amount:99},stock:42}]},images:[{id,url:"https://example.org/main.jpg",width:900,height:900}]};
const command={execute:state.execute} as unknown as ListingCommandState;
it("keeps a color child on its fixed SKU and approved inventory without material mutation entries",async()=>{
 state.completion.mockResolvedValue({revision:1,content:{description:""}});
 state.rules.mockResolvedValue(rules("self_operated"));
 const draft=initialListingDraft(source);
 const existing={id,targetId:id,revision:1,effectiveVersion:"1",input:{sourceId:id,storeId:id,expectedRevision:0,effectiveVersion:"1",targetId:id,draft,colorPartition:{familyId:id,partitionId:id,colorAttributeId:12,colorValueId:34,baseRecordId:id,completionDraft:{recordId:id,revision:1},members:[],localOnly:true}},merchant:{site:"shein-us",application_type:"self_operated"},result:{ready_for_upload:false,issues:[]}} as unknown as SupplyTarget;
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} existing={existing} command={command} disabled={false} saved={0} materialsAvailable completionAvailable/>);
 await waitFor(()=>expect(state.inventory).toHaveBeenCalled());
 expect(state.configuration).not.toHaveBeenCalled();
 expect(screen.queryByRole("checkbox",{name:"使用来源图 1"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"确认完整图片选择"})).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"准备平台资料"})).not.toBeInTheDocument();
 expect(state.imagePanel).not.toHaveBeenCalled();
 expect(screen.getByLabelText("商家 SKU 1-1")).toHaveAttribute("readonly");
 expect(screen.getByRole("button",{name:"添加 SKU"})).toBeDisabled();
});
it("opens materials only for an unchanged saved Target and removes the entry after manual edits",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));
 const draft=initialListingDraft(source);
 const existing={id,targetId:id,revision:1,effectiveVersion:"1",input:{sourceId:id,storeId:id,expectedRevision:0,effectiveVersion:"1",draft},merchant:{site:"shein-us",application_type:"self_operated"},result:{ready_for_upload:false,issues:[]}} as unknown as SupplyTarget;
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} existing={existing} command={command} disabled={false} saved={0} materialsAvailable/>);
 expect(await screen.findByRole("link",{name:"准备平台资料"})).toHaveAttribute("href",`/workbench/listing/materials/${id}`);
 expect(screen.getByRole("link",{name:"查询候选类目规则"})).toHaveAttribute("target","_blank");
 await userEvent.type(screen.getByLabelText("商品标题内容 1")," 修改");
 expect(screen.queryByRole("link",{name:"准备平台资料"})).toBeNull();expect(state.execute).not.toHaveBeenCalled();
 expect(screen.getByRole("link",{name:"查询候选类目规则"})).toHaveAttribute("href",`/workbench/listing/materials/${id}?purpose=category-rules`);
 expect(screen.getByLabelText("商品标题内容 1")).toHaveValue("原始商品 修改");
});
it.each([
 ["unavailable text",{...materialsEntry,capabilities:[materialsCapabilities[0],{...materialsCapabilities[1],readiness:"UNAVAILABLE"}]}],
 ["missing evidence",{...materialsEntry,capabilities:[materialsCapabilities[1]]}],
 ["duplicate evidence",{...materialsEntry,capabilities:[...materialsCapabilities,materialsCapabilities[0]]}],
 ["other agent",{...materialsEntry,agent:{...materialsEntry.agent,agentId:"product.content.agent"}}],
 ["inactive agent",{...materialsEntry,agent:{...materialsEntry.agent,activation:"NOT_ENABLED"}}],
 ["forbidden agent",{...materialsEntry,canUse:false}],
] as const)("keeps both links hidden for %s despite the product flag",async(_state,entry)=>{
 state.rules.mockResolvedValue(rules("self_operated"));state.configuration.mockResolvedValue(entry);
 const existing={id,revision:1,effectiveVersion:"1",input:{draft:initialListingDraft(source)},merchant:{site:"shein-us",application_type:"self_operated"},result:{issues:[],ready_for_upload:false}} as unknown as SupplyTarget;
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} existing={existing} command={command} disabled={false} saved={0} materialsAvailable/>);
 await waitFor(()=>expect(state.configuration).toHaveBeenCalledWith({userId:"actor",organizationId:"org"},"listing.materials.agent",expect.anything(),expect.objectContaining({signal:expect.any(AbortSignal)})));
 await screen.findByLabelText("美国站售价 USD");
 expect(screen.queryByRole("link",{name:"准备平台资料"})).toBeNull();
 expect(screen.queryByRole("link",{name:"查询候选类目规则"})).toBeNull();
});
it("does not carry a ready entry into another enterprise when its check is pending or denied",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));state.configuration.mockImplementation(async(scope)=>{
  if(scope.organizationId==="org")return materialsEntry;
  throw Object.assign(new Error("fixture denied"),{status:403});
 });
 const existing={id,revision:1,effectiveVersion:"1",input:{draft:initialListingDraft(source)},merchant:{site:"shein-us",application_type:"self_operated"},result:{issues:[],ready_for_upload:false}} as unknown as SupplyTarget;
 const editor=(organizationId:string)=><ListingTargetEditor scope={{userId:"actor",organizationId}} source={source} storeId={id} existing={existing} command={command} disabled={false} saved={0} materialsAvailable/>;
 const view=render(editor("org"));await screen.findByRole("link",{name:"准备平台资料"});
 view.rerender(editor("other"));
 expect(screen.queryByRole("link",{name:"准备平台资料"})).toBeNull();expect(screen.queryByRole("link",{name:"查询候选类目规则"})).toBeNull();
 await waitFor(()=>expect(state.configuration).toHaveBeenCalledWith({userId:"actor",organizationId:"other"},"listing.materials.agent",expect.anything(),expect.anything()));
 expect(screen.queryByRole("link",{name:"查询候选类目规则"})).toBeNull();
});
it("requires an unchanged saved Target before entering independent candidate preview",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));state.completion.mockResolvedValue({revision:3,content:{title:"明确带入的候选",description:"待补全描述"}});
 const existing={id,revision:1,effectiveVersion:"1",input:{draft:initialListingDraft(source)},merchant:{site:"shein-us",application_type:"self_operated"},result:{issues:[],ready_for_upload:false}} as unknown as SupplyTarget;
 const view=render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} existing={existing} command={command} disabled={false} saved={0} completionAvailable/>);
 expect(await screen.findByRole("link",{name:"SHEIN 带入预览"})).toHaveAttribute("href",`/workbench/listing/missing/${id}/shein?preparation=${id}&item=${id}&target=${id}&revision=3`);expect(screen.getByLabelText("商品标题内容 1")).toHaveValue("原始商品");
 await userEvent.type(screen.getByLabelText("商品标题内容 1")," 手工修改");expect(screen.queryByRole("link",{name:"SHEIN 带入预览"})).not.toBeInTheDocument();expect(state.execute).not.toHaveBeenCalled();view.unmount();
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0} completionAvailable/>);await screen.findByText(/请先保存当前平台编辑内容/);expect(screen.queryByRole("link",{name:"SHEIN 带入预览"})).not.toBeInTheDocument();
});
function rules(mode:SupplyRules["merchant"]["application_type"]){return {merchant:{application_type:mode},rules:{application_type:mode,categories:[{category_id:123,product_type_id:456,category_name:"可发布类目",last_category:true,children:[]}],brands:[],warehouses:[],fill:{fill_in_standard_list:[],currency:"CNY",supplier_code_in_spu_dimension:false,picture_config_list:[]},attributes:{attribute_infos:[]}}} as unknown as SupplyRules}
beforeEach(()=>{state.rules.mockReset();state.inventory.mockReset().mockResolvedValue({assets:[{id:"approved-main",role:"main",url:"https://example.org/main.jpg",width:900,height:900}]});state.execute.mockReset();state.imagePanel.mockReset();state.configuration.mockReset().mockResolvedValue(materialsEntry)});afterEach(()=>{cleanup();vi.unstubAllGlobals()});

it("passes the exact signed-64-bit source version into the image panel",async()=>{
 const version="9223372036854775807";
 state.rules.mockResolvedValue(rules("self_operated"));
 const actual=await vi.importActual<typeof import("@/lib/api/supply-chain")>("@/lib/api/supply-chain");
 state.inventory.mockImplementation(actual.supplyInventory);
 const fetch=vi.fn().mockResolvedValue(Response.json({scope:{tenant_id:"org",product_key:"product-a",target_platform:"shein",source_snapshot_version:version},assets:[{id:"approved-main",role:"main",url:"https://example.org/main.jpg",width:900,height:900}]}));vi.stubGlobal("fetch",fetch);
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={{...source,source:{...source.source,source:{...source.source.source,version}}}} storeId={id} command={command} disabled={false} saved={0}/>);
 await screen.findByLabelText("美国站售价 USD");
 expect(state.imagePanel.mock.lastCall?.[0].effectiveVersion).toBe(version);
 await waitFor(()=>expect(screen.getByRole("button",{name:"保存并校验平台资料"})).toBeEnabled());
 expect(JSON.parse(String(fetch.mock.calls[0][1].body))).toMatchObject({originalSnapshotVersion:version,effectiveCatalogVersion:version});
});
for(const mode of ["self_operated","semi_managed","fully_managed"] as const)it(`renders the live ${mode} price and shelving fields without source inventory guesses`,async()=>{
 state.rules.mockResolvedValue(rules(mode));render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0}/>);
 const price=await screen.findByLabelText(mode==="self_operated"?"美国站售价 USD":"供货价 CNY");expect(price).toHaveValue(mode==="self_operated"?null:"");
 expect(screen.queryByLabelText("库存数量")).not.toBeInTheDocument();
 if(mode!=="self_operated"){expect(screen.getByLabelText("上架方式")).toHaveValue("");await userEvent.selectOptions(screen.getByLabelText("上架方式"),"2");expect(screen.getByLabelText("期望上架时间（北京时间）")).toBeInTheDocument()}
 if(mode==="fully_managed")expect(screen.getByLabelText("上架要求")).toHaveValue("");
 await userEvent.click(screen.getByRole("button",{name:"保存并校验平台资料"}));
 await waitFor(()=>expect(state.execute).toHaveBeenCalled());const input=state.execute.mock.calls[0]![1];expect(input.sourceId).toBe(id);expect(input.draft.product.skc_list[0].sku_list[0].stock_info_list).toEqual([]);
 if(mode==="fully_managed")expect(input.draft.product.site_list).toBeUndefined();
});
it("approves only the explicit full source selection with original provenance",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0}/>);
 await screen.findByLabelText("美国站售价 USD");await userEvent.click(screen.getByLabelText("使用来源图 1"));await userEvent.selectOptions(screen.getByLabelText("来源图 1 用途"),"main");await userEvent.click(screen.getByRole("button",{name:"确认完整图片选择"}));
 expect(state.execute).toHaveBeenCalledWith("approve",{selection:{itemId:id,originalPublicationId:id,originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"shein"},images:[{id,role:"main"}],approved:[]});
});
it("requires an explicit stock quantity instead of supplying zero",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0}/>);
 await screen.findByLabelText("美国站售价 USD");await userEvent.click(screen.getByRole("button",{name:"添加库存记录"}));
 expect(screen.getByLabelText("库存数量")).toHaveValue(null);
 await userEvent.type(screen.getByLabelText("库存数量"),"0");expect(screen.getByLabelText("库存数量")).toHaveValue(0);
 await userEvent.clear(screen.getByLabelText("库存数量"));expect(screen.getByLabelText("库存数量")).toHaveValue(null);
});

it("collects one stock proof only when the current official field is shown",async()=>{
 const current=rules("semi_managed");current.rules.fill.fill_in_standard_list=[{field_key:"proof_of_stock",module:"skc",required:true,show:true}];state.rules.mockResolvedValue(current);
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0}/>);
 await userEvent.click(await screen.findByRole("button",{name:"添加库存证明"}));
 await userEvent.type(screen.getByLabelText("库存证明文件名 1"),"stock.pdf");await userEvent.selectOptions(screen.getByLabelText("库存证明类型 1"),"2");await userEvent.type(screen.getByLabelText("库存证明链接 1"),"https://files.example.org/stock.pdf");
 expect(screen.queryByRole("button",{name:"添加库存证明"})).not.toBeInTheDocument();await userEvent.click(screen.getByRole("button",{name:"保存并校验平台资料"}));
 expect(state.execute.mock.calls[0]![1].draft.product.skc_list[0].proof_of_stock_list).toEqual([{file_name:"stock.pdf",type:"2",url:"https://files.example.org/stock.pdf"}]);
});

it("refreshes the existing official inventory after the image set is saved",async()=>{
 state.rules.mockResolvedValue(rules("self_operated"));
 state.inventory.mockResolvedValueOnce({assets:[{id:"old",role:"main",url:"https://example.org/main.jpg"}]}).mockResolvedValue({assets:[{id:"new",role:"main",url:"https://example.org/new.jpg"}]});
 render(<ListingTargetEditor scope={{userId:"actor",organizationId:"org"}} source={source} storeId={id} command={command} disabled={false} saved={0}/>);
 await screen.findByLabelText("美国站售价 USD");await waitFor(()=>expect(state.inventory).toHaveBeenCalledOnce());
 await userEvent.click(screen.getByRole("button",{name:"添加图片位置"}));expect(screen.getByLabelText("图片 1").querySelector('option[value="old"]')).toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"保存图片测试回调"}));
 await waitFor(()=>expect(state.inventory).toHaveBeenCalledTimes(2));
 expect(screen.getByLabelText("图片 1").querySelector('option[value="new"]')).toBeInTheDocument();
 expect(screen.getByLabelText("图片 1").querySelector('option[value="old"]')).toBeNull();
});
