import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ListingPage } from "./listing-page";
import ListingEntry from "@/app/workbench/listing/page";
import {previewShopifyDraftMedia, SupplyAPIError} from "@/lib/api/supply-chain";
import {sheinImportFixture} from "@/test/shein-import-fixture";
import ListingStage from "@/app/workbench/listing/[stage]/page";
vi.mock("next/server",()=>({connection:vi.fn()}));
const mediaPreview=vi.hoisted(()=>vi.fn());
const state=vi.hoisted(()=>({context:{} as Record<string,unknown>,preparation:vi.fn(),preparations:vi.fn(),stages:vi.fn(),sources:vi.fn(),history:vi.fn(),stores:vi.fn(),storeById:vi.fn(),options:vi.fn(),write:vi.fn(),detail:vi.fn(),target:vi.fn(),publication:vi.fn(),operation:vi.fn(),items:vi.fn(),control:vi.fn(),attempt:vi.fn(),record:vi.fn(),plans:vi.fn(),plan:vi.fn(),preview:vi.fn(),rules:vi.fn(),completion:vi.fn()}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.context}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),readSupplyPreparation:state.preparation,listSupplyPreparations:state.preparations,listSupplyStages:state.stages,listSupplySources:state.sources,listSupplyOperations:state.history,supplyCommand:state.write,readSupplyOptimizationOptions:state.options,readSupplySource:state.detail,readSupplyTarget:state.target,readSupplySavedTarget:state.target,readSupplyPublication:state.publication,readSupplyOperation:state.operation,listSupplyOperationItems:state.items,controlSupplyOperation:state.control,readSupplyUploadAttempt:state.attempt,readSupplyRecord:state.record,listUploadPlans:state.plans,readUploadPlan:state.plan,previewUploadPlan:state.preview,supplyRules:state.rules,readSupplyCompletionDraft:state.completion,supplyInventory:vi.fn().mockResolvedValue({assets:[]}),previewShopifyDraftMedia:mediaPreview}));
vi.mock("./temu-target-editor",()=>({TemuTargetEditor:({existing}:{existing?:{temu:{mode:string}}})=><p>TEMU 原生资料 {existing?.temu.mode}</p>}));
vi.mock("./bulk-review-panel",()=>({BulkListingReviewPanel:({items}:{items:unknown[]})=><p>实际批量提案 {items.length} 件</p>}));
vi.mock("@/lib/api/workbench-stores",async original=>({...await original<typeof import("@/lib/api/workbench-stores")>(),listWorkbenchStores:state.stores,getWorkbenchStore:state.storeById}));
const prep="11111111-1111-4111-8111-111111111111",store="22222222-2222-4222-8222-222222222222",source="33333333-3333-4333-8333-333333333333";
const mediaTrialTarget={sourceId:source,storeId:store,product:"10427342880930"};
beforeEach(()=>{
 state.detail.mockReset();state.target.mockReset();state.publication.mockReset();
 for(const name of ["LISTINGKIT_SUPPLY_CHAIN_ENABLED","LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED"])vi.stubEnv(name,"true");
 state.context={user:{id:"actor-a"},effectiveOrganization:{id:"org-a"},permissions:["workbench.supply.read","workbench.supply.manage","workbench.listing.submit","workbench.store.read"],supplyIntentReady:true,pendingSupplyIntent:null,pendingCollectionIntent:null,setPendingSupplyIntent:()=>true,registerOrganizationSwitchGuard:()=>()=>{}};
 state.plans.mockReset().mockResolvedValue({items:[]});state.plan.mockReset();state.preview.mockReset();
 state.rules.mockReset();state.completion.mockReset();
 state.options.mockReset().mockResolvedValue({titles:[],reason:"未启用"});
 state.stages.mockReset().mockResolvedValue({items:[],total:205,batchTotal:205,counts:{all:205,waiting:205,missing:0,ready:0,review:0,uploaded:0},nextCursor:source});
 state.preparations.mockReset().mockResolvedValue({items:[{id:prep,name:"完整批次",count:205,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 state.preparation.mockReset().mockResolvedValue({id:prep,sourceBatchId:prep,sourceRevision:1,name:"完整批次",count:205,revision:1,createdAt:"2026-10-08T00:00:00Z"});
 state.sources.mockReset().mockResolvedValue({items:[],total:205,nextCursor:source});state.history.mockReset().mockResolvedValue({items:[],total:0});state.write.mockReset().mockResolvedValue({operation:{id:source,input:{preparationId:prep,expectedRevision:1,storeId:store,action:"adapt"},count:205,completed:0,status:"pending",execution:"started",createdAt:"2026-10-08T00:00:00Z"},replayed:false});
 state.storeById.mockReset().mockRejectedValue(new Error('unavailable'));
 state.stores.mockReset().mockResolvedValue({items:[{id:store,name:"美国试用店铺",platform:"shein",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"}],pagination:{page:1,pageSize:100,total:1}});
});afterEach(cleanup);
it.each(["waiting","review","missing","uploaded"] as const)("shows empty operation history for the selected store on %s",async initialStage=>{
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage={initialStage}/>);
 expect(await screen.findByText("当前批次在这家店铺还没有操作记录。")).toBeVisible();
 expect(screen.queryByText(/选择目标店铺后，可查看/)).toBeNull();
});
it("keeps history pagination on the selected batch and store",async()=>{
 const operation={id:source,input:{preparationId:prep,storeId:store,action:"adapt"},status:"completed",completed:1,count:1,createdAt:"2026-10-08T00:00:00Z"};
 state.history.mockResolvedValueOnce({items:[operation],nextCursor:source}).mockResolvedValueOnce({items:[]});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review"/>);
 const history=await screen.findByRole("combobox",{name:"历史操作"});
 expect(history).toHaveTextContent(/适配.*处理完成 1\/1/);
 const card=screen.getByRole("heading",{name:"操作进度"}).parentElement!;
 await userEvent.click(within(card).getByRole("button",{name:"下一页"}));
 expect(await screen.findByText("本页没有更多操作记录。")).toBeVisible();
 await userEvent.click(within(card).getByRole("button",{name:"回到首页"}));
 expect(await screen.findByText("当前批次在这家店铺还没有操作记录。")).toBeVisible();
 expect(state.history.mock.calls.map(([,batch,id,q])=>[batch,id,q.after])).toEqual([[prep,store,undefined],[prep,store,source],[prep,store,undefined]]);
});
it.each([
 ["AUTHENTICATION_REQUIRED",401,"登录"],
 ["ORGANIZATION_CONTEXT_CHANGED",409,"当前企业"],
 ["HISTORY_NOT_AVAILABLE",503,"刷新"],
] as const)("gives a safe next step for history errors such as %s",async(code,status,action)=>{
 state.history.mockRejectedValueOnce(new SupplyAPIError(code,status));
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review"/>);
 const alert=await screen.findByText(/操作历史读取失败/);
 expect(alert).not.toHaveTextContent(code);
 expect(alert).toHaveTextContent(action);
 expect(screen.queryByText(/还没有操作记录/)).toBeNull();
});
it("keeps pending and failed history distinct from empty results across store changes",async()=>{
 const old=Promise.withResolvers<{items:unknown[]}>();
 state.history.mockReturnValueOnce(old.promise).mockRejectedValueOnce(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502));
 render(<ListingPage initialPreparation={prep} initialStage="review"/>);
 const select=await screen.findByLabelText("目标店铺");
 await screen.findByRole("option",{name:/美国试用店铺/});
 expect(state.history).not.toHaveBeenCalled();
 await userEvent.selectOptions(select,store);
 expect(await screen.findByText("正在读取操作历史…")).toBeVisible();
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),"");
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
 expect(await screen.findByText(/操作历史读取失败/)).toBeVisible();
 await act(async()=>old.resolve({items:[]}));
 expect(screen.getByText(/操作历史读取失败/)).toBeVisible();
 expect(screen.queryByText(/还没有操作记录|选择目标店铺后，可查看/)).toBeNull();
 expect(state.write).not.toHaveBeenCalled();
});
it("previews the fixed draft with the existing media panel and no listing or store lists", async () => {
 state.context.collectionIntentReady=true;
 state.context.permissions=["workbench.supply.read","workbench.supply.manage","workbench.store.read"];
 vi.mocked(previewShopifyDraftMedia).mockReset().mockResolvedValue({
  sourceId:source,storeId:store,title:"同步测试草稿",
  adminUrl:`https://fixture-shop.myshopify.com/admin/products/${mediaTrialTarget.product}`,
  galleryCount:4,confirmationHash:"a".repeat(64),
  images:[{id:"asset",url:"https://fixture.test/cover.png",role:"main",state:"missing"}],
  variants:[{sku:"BLK-S",assetId:"asset",state:"different"}],
 });
 render(<ListingPage shopifyMediaTrial={mediaTrialTarget}/>);
 const field=screen.getByRole("textbox",{name:/商品编号/});
 expect(field).toHaveValue(mediaTrialTarget.product);
 expect(field).toHaveAttribute("readonly");
 await userEvent.click(screen.getByRole("button",{name:"预览图片"}));
 expect(await screen.findByText(/图库现有 4 项/)).toBeVisible();
 expect(previewShopifyDraftMedia).toHaveBeenCalledExactlyOnceWith(
  {userId:"actor-a",organizationId:"org-a"},mediaTrialTarget,expect.any(AbortSignal),
 );
 expect(screen.queryByRole("button",{name:"确认同步到 Shopify"})).not.toBeInTheDocument();
 expect(state.stores).not.toHaveBeenCalled();
 expect(state.preparations).not.toHaveBeenCalled();
 expect(state.write).not.toHaveBeenCalled();
});
it("keeps the fixed media panel behind existing permissions and disables it during an unresolved submission", () => {
 state.context.collectionIntentReady=true;
 state.context.permissions=["workbench.supply.read","workbench.supply.manage","workbench.listing.submit"];
 const view=render(<ListingPage shopifyMediaTrial={mediaTrialTarget}/>);
 expect(screen.queryByRole("button",{name:"预览图片"})).not.toBeInTheDocument();
 state.context.permissions=["workbench.supply.read","workbench.supply.manage","workbench.store.read"];
 state.context.pendingSupplyIntent={command:{}};
 view.rerender(<ListingPage shopifyMediaTrial={mediaTrialTarget}/>);
 expect(screen.getByRole("button",{name:"预览图片"})).toBeDisabled();
});

it("reads the exact historical record without loading a head, rules or execution and links to explicit report preview", async () => {
 const id="55555555-5555-4555-8555-555555555555";
 state.context.permissions=["workbench.supply.read","workbench.report.read","workbench.report.manage"];
 state.record.mockReset().mockResolvedValue({id,revision:2,source:{source:{productKey:"product-a"}},merchant:{store_id:store,site:"shein-us"},input:{draft:{product:{names:[],multi_language_name_list:[{language:"en",name:"历史标题"}],multi_language_desc_list:[]}}},result:{issues:[{field:"images",code:"missing",message:"历史缺图"}],ready_for_upload:false},createdAt:"2026-11-01T00:00:00Z"});
 const view=render(<ListingPage initialRecord={id} reportSourcesAvailable/>);
 await screen.findByText("历史标题");
 expect(state.record).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},id,expect.any(AbortSignal));
 expect(state.target).not.toHaveBeenCalled();expect(state.options).not.toHaveBeenCalled();expect(state.stores).not.toHaveBeenCalled();expect(state.write).not.toHaveBeenCalled();
 expect(screen.getByRole("link",{name:"保存报告"})).toHaveAttribute("href",`/workbench/ai/reports?sourceKind=SHEIN_TARGET_RECORD&sourceId=${id}`);
 state.context.permissions=["workbench.supply.read"];
 view.rerender(<ListingPage initialRecord={id} reportSourcesAvailable/>);
 expect(screen.queryByRole("link",{name:"保存报告"})).not.toBeInTheDocument();
});
it.each([["missing","待补全"],["uploaded","已上传"]] as const)("keeps platform context through the actual %s route",async(stage,label)=>{
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review"/>);
 const link=await screen.findByRole("link",{name:new RegExp(label)});
 const url=new URL(link.getAttribute("href")!,"https://test.invalid");
 expect(url.pathname).toBe(`/workbench/listing/${stage}`);
 expect(Object.fromEntries(url.searchParams)).toEqual({
  preparation:prep,
  store,
  ...(stage==="missing"?{mode:"platform"}:{}),
 });
});
it("lets the user switch to a readable batch after leaving a denied batch",async()=>{
 const other=crypto.randomUUID();
 state.preparations.mockResolvedValue({items:[{id:other,name:"可用批次",count:1,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 state.stages.mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403));
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await screen.findByText("当前权限不足。");
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"商品列表"}));
 await userEvent.click(screen.getByRole("button",{name:"更换批次"}));
 const pick=await screen.findByRole("button",{name:"选择商品"});
 expect(pick).toBeEnabled();
 state.preparation.mockResolvedValue({id:other,name:"可用批次",count:1,revision:1});
 await userEvent.click(pick);
 await userEvent.click(await screen.findByRole("button",{name:"选择批次"}));
 await waitFor(()=>expect(state.stages.mock.calls.at(-1)?.[1]).toBe(other));
 expect(screen.queryByText("当前权限不足。")).toBeNull();
 expect(state.write).not.toHaveBeenCalled();
});
it.each(["source","stage"])("drops a revoked %s choice even when the batch finishes loading later",async route=>{
 const row={id:source,preparationId:prep,collectionRevision:1,source:{kind:"own",publicationId:prep,productKey:"product",version:"1"}};
 state.sources.mockResolvedValue({items:[{id:source}],total:1});
 state.detail.mockResolvedValue({source:row,product:{title:"原权限商品"},images:[]});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary:{title:"原权限商品",source:row}}],total:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.target.mockResolvedValue(undefined);state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={route==="stage"?store:undefined}/>);
 await userEvent.click(await screen.findByLabelText("选择 原权限商品"));
 let finish!:()=>void;
 state.preparation.mockImplementationOnce(()=>new Promise(resolve=>{finish=()=>resolve({id:prep,name:"重新读取的批次",count:1,revision:1})}));
 (route==="stage"?state.stages:state.detail).mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403));
 await userEvent.click(screen.getByRole("button",{name:"刷新"}));
 await act(async()=>finish());
 expect(screen.queryByText(/原权限商品/)).toBeNull();
 expect(screen.getByText("当前权限不足。")).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"刷新"}));
 expect(await screen.findByLabelText("选择 原权限商品")).not.toBeChecked();
 expect(state.write).not.toHaveBeenCalled();
});
it.each(["same","changed","missing"])("rechecks the original selection when the first store is chosen (%s)",async scenario=>{
 const detail = (version:string)=>({source:{id:source,preparationId:prep,collectionRevision:1,source:{kind:"own",publicationId:prep,productKey:"product",version}},product:{title:"选中的商品"},images:[]});
 state.sources.mockResolvedValue({items:[{id:source}],total:1});
 state.stages.mockResolvedValue({items:scenario==="missing"?[]:[{sourceId:source,stage:"waiting",summary:{title:"选中的商品",source:detail(scenario==="changed"?"2":"1").source}}],total:scenario==="missing"?0:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue(detail("1"));
 state.target.mockResolvedValue(undefined);state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep}/>);
 await userEvent.click(await screen.findByLabelText("选择 选中的商品"));
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
 await waitFor(()=>expect(state.stages).toHaveBeenCalled());
 if(scenario==="same"){
   expect(await screen.findByLabelText("选择 选中的商品")).toBeChecked();
   expect(screen.getByText("已应用当前店铺的标准适配规则")).toBeVisible();
   await userEvent.click(screen.getByRole("button",{name:"查看规则"}));
   expect(screen.getByRole("dialog",{name:"标准适配规则"})).toBeVisible();
   await userEvent.keyboard("{Escape}");
   expect(state.write).not.toHaveBeenCalled();
   await userEvent.click(screen.getByRole("button",{name:"预览所选 1 件"}));
   await waitFor(()=>expect(state.write).toHaveBeenCalledOnce());
   expect(state.write.mock.calls[0][0]).toMatchObject({route:"create-upload-plan",command:{sourceIds:[source],storeId:store,rule:"standard",expectedRevision:1}});
 }else{
   expect(await screen.findByText(/本页无法核对.*选中的商品/)).toBeVisible();
   expect(screen.queryByRole("button",{name:"预览所选 1 件"})).toBeNull();
   expect(state.write).not.toHaveBeenCalled();
 }
});

function sourceSummary(title:string,id=source){
 return {source:{id,preparationId:prep,collectionRevision:1,source:{kind:"own",productKey:id,publicationId:prep,version:"1"}},title};
}

it.each([1,20])("reads %i stage summaries in one page without starting any detail reads",async(count)=>{
 state.detail.mockImplementation(async (_scope,id)=>({source:sourceSummary("",id).source,product:{title:"不应读取详情"},images:[]}));
 const items=Array.from({length:count},(_,index)=>{
  const id=crypto.randomUUID();
  return {sourceId:id,stage:"waiting",summary:sourceSummary("商品"+index,id)};
 });
 state.stages.mockResolvedValue({items,total:count,batchTotal:count,counts:{all:count,waiting:count,missing:0,ready:0,review:0,uploaded:0}});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 expect(await screen.findByLabelText("选择 商品"+(count-1))).toBeEnabled();
 expect(state.stages).toHaveBeenCalledTimes(1);
 for(const fn of [state.detail,state.target,state.publication,state.write]) expect(fn).not.toHaveBeenCalled();
});

it.each([["DEPENDENCY_UNAVAILABLE",503],["OUTCOME_UNKNOWN",409],["NOT_READY",409]] as const)("keeps good rows when a summary or detail is unavailable (%s) and reads only a requested item",async(code,status)=>{
 const other=crypto.randomUUID(),summary=sourceSummary("可读商品");
 state.stages.mockResolvedValue({items:[{sourceId:other,stage:"waiting",summary:null},{sourceId:source,stage:"waiting",summary}],total:2,batchTotal:2,counts:{all:2,waiting:2,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue({source:summary.source,product:{title:summary.title},images:[]});
 state.target.mockRejectedValue(new SupplyAPIError(code,status));
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 expect(await screen.findByText(/此商品资料暂不可读/)).toBeVisible();
 expect(screen.getAllByRole("checkbox",{name:/选择 /})).toHaveLength(1);
 await userEvent.click(screen.getByRole("button",{name:"查看 / 补全"}));
 expect(await screen.findByText(/无法读取此商品详情/)).toBeVisible();
 expect(screen.queryByRole("dialog")).toBeNull();
 expect(screen.getByText("可读商品")).toBeVisible();
 for(const fn of [state.detail,state.target,state.publication]){
  expect(fn).toHaveBeenCalledTimes(1);
  expect(fn.mock.calls[0][1]).toBe(source);
 }
 expect(state.write).not.toHaveBeenCalled();
});

it("reopens a cancelled detail after paging back and ignores the late first response",async()=>{
 const summary=sourceSummary("第一页商品"),other=crypto.randomUUID();
 state.stages.mockImplementation(async(_scope,_prep,_store,_stage,{after})=>({
  items:[{sourceId:after?other:source,stage:"waiting",summary:after?sourceSummary("第二页商品",other):summary}],
  total:2,batchTotal:2,counts:{all:2,waiting:2,missing:0,ready:0,review:0,uploaded:0},nextCursor:after?undefined:source,
 }));
 const finish:Array<()=>void>=[];
 state.detail.mockImplementation(()=>new Promise(resolve=>finish.push(()=>resolve({source:summary.source,product:{title:summary.title},images:[]}))));
 state.target.mockResolvedValue(undefined);
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 const detailButton=()=>screen.getByRole("button",{name:"查看资料与结果"});
 await screen.findByText("第一页商品");
 await userEvent.click(detailButton());
 expect(detailButton()).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"下一页"}));
 await screen.findByText("第二页商品");
 expect(state.detail.mock.calls[0][2].aborted).toBe(true);
 await userEvent.click(screen.getByRole("button",{name:"回到首页"}));
 await screen.findByText("第一页商品");
 expect(detailButton()).toBeEnabled();
 expect(screen.getByRole("button",{name:"查看 / 补全"})).toBeEnabled();
 await userEvent.click(detailButton());
 await act(async()=>finish[0]());
 expect(detailButton()).toBeDisabled();
 expect(screen.getByText(/正在核对商品资料/)).toBeVisible();
 await act(async()=>finish[1]());
 expect(await screen.findByText(/未查到已保存的平台资料或发布回执/)).toBeVisible();
 expect(state.detail).toHaveBeenCalledTimes(2);
 expect(state.write).not.toHaveBeenCalled();
});

it("distinguishes a verified empty result from a failed read",async()=>{
 const summary=sourceSummary("无回执商品");
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary}],total:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue({source:summary.source,product:{title:summary.title},images:[]});
 state.target.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await userEvent.click(await screen.findByRole("button",{name:"查看资料与结果"}));
 expect(await screen.findByText(/未查到已保存的平台资料或发布回执/)).toBeVisible();
 expect(screen.getByRole("button",{name:"查看 / 补全"})).toBeEnabled();
 expect(state.write).not.toHaveBeenCalled();
});

it("discards an earlier product label after a denied batch picker read even if detail reload is delayed",async()=>{
 state.preparation.mockResolvedValueOnce({id:prep,name:"原批次",count:1,product:{title:"旧商品",sku:"PRIVATE-02"}}).mockReturnValue(new Promise(()=>{}));
 state.preparations.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
 render(<ListingPage initialPreparation={prep} initialStage="waiting"/>);
 await screen.findAllByText(/PRIVATE-02/);
 await userEvent.click(screen.getByRole("button",{name:"更换商品批次"}));
 await screen.findByText("当前权限不足。");
 await userEvent.keyboard("{Escape}");
 expect(screen.queryAllByText(/PRIVATE-02/)).toHaveLength(0);
 expect(screen.getByRole("button",{name:/预览整批上传/})).toBeDisabled();
});

it("locks the whole page on permission loss during a detail read",async()=>{
 const summary=sourceSummary("旧商品");
 state.preparation.mockResolvedValue({id:prep,name:"原批次",count:1,product:{title:"旧商品",sku:"PRIVATE-01"}});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary}],total:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
 state.target.mockResolvedValue(undefined);
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await userEvent.click(await screen.findByLabelText("选择 旧商品"));
 await userEvent.click(screen.getByRole("button",{name:"查看 / 补全"}));
 await screen.findByText(/当前权限不足/);
 expect(screen.queryByText("旧商品")).toBeNull();
 expect(screen.queryByText(/PRIVATE-01/)).toBeNull();
 expect(screen.queryByRole("button",{name:"预览所选 1 件"})).toBeNull();
 expect(screen.getByRole("button",{name:/预览整批上传/})).toBeDisabled();
 expect(state.write).not.toHaveBeenCalled();
});

it.each(["selected","linked"])("keeps a %s store outside the current directory page for preview",async scenario=>{
 const other={id:crypto.randomUUID(),name:"其他店铺",platform:"temu",recordStatus:"active"};
 const original={id:store,name:"原目标",platform:"shein",recordStatus:"active"};
 state.stores.mockImplementation(async({page})=>({items:[page===1&&scenario==="selected"?original:other],pagination:{page,pageSize:100,total:101}}));
 state.storeById.mockResolvedValue(original);
 state.stages.mockResolvedValue({items:[],total:0,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 render(<ListingPage initialPreparation={prep} initialStore={scenario==="linked"?store:undefined} initialStage="waiting"/>);
 if(scenario==="selected"){
  await screen.findByRole("option",{name:/原目标/});
  await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
  await userEvent.click(screen.getByRole("button",{name:"下一页"}));
 }else{
  await waitFor(()=>expect(state.storeById).toHaveBeenCalledWith(store,"org-a"));
 }
 await screen.findByRole("option",{name:/其他店铺/});
 await waitFor(()=>expect(screen.getByLabelText("目标店铺")).toHaveValue(store));
 expect(screen.getByLabelText("当前目标平台")).toHaveTextContent("SHEIN");
 expect(state.storeById).toHaveBeenCalledTimes(scenario==="selected"?0:1);
 await userEvent.click(screen.getByRole("button",{name:"预览整批上传"}));
 await waitFor(()=>expect(state.write).toHaveBeenCalledOnce());
 expect(state.write.mock.calls[0][0].command.storeId).toBe(store);
});
it.each(["directory","target"])("retries the failed %s read on refresh without changing the linked target",async failure=>{
 const target={id:store,name:"恢复目标",platform:"shein",recordStatus:"active"};
 const page={items:failure==="directory"?[target]:[],pagination:{page:1,pageSize:100,total:101}};
 state.stores.mockResolvedValue(page);
 if(failure==="directory")state.stores.mockRejectedValueOnce(new Error("unavailable"));
 else state.storeById.mockRejectedValueOnce(new Error("unavailable")).mockResolvedValue(target);
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await screen.findByText(/无法核对目标店铺/);
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"刷新"}));
 await screen.findByRole("option",{name:/恢复目标/});
 expect(screen.getByLabelText("目标店铺")).toHaveValue(store);
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeEnabled();
 expect(screen.queryByText(/无法核对目标店铺/)).toBeNull();
 expect(state.stores).toHaveBeenCalledTimes(2);
 expect(state.storeById).toHaveBeenCalledTimes(failure==="directory"?0:2);
 expect(state.write).not.toHaveBeenCalled();
});
it("ignores an off-page target read that completes after switching stores",async()=>{
 const next=crypto.randomUUID();
 state.stores.mockResolvedValue({items:[{id:next,name:"新目标",platform:"temu",recordStatus:"active"}],pagination:{page:1,pageSize:100,total:1}});
 let finish!:()=>void;
 state.storeById.mockImplementationOnce(()=>new Promise(resolve=>{finish=()=>resolve({id:store,name:"旧目标",platform:"shopify",recordStatus:"active"})}));
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await waitFor(()=>expect(state.storeById).toHaveBeenCalledOnce());
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),next);
 await act(async()=>finish());
 expect(screen.getByLabelText("目标店铺")).toHaveValue(next);
 expect(screen.getByLabelText("当前目标平台")).toHaveTextContent("TEMU");
 expect(screen.queryByRole("option",{name:/旧目标/})).toBeNull();
 expect(state.write).not.toHaveBeenCalled();
});
it.each(["disabled","different","excluded","denied"])("does not preview an unavailable linked store (%s)",async scenario=>{
 const other=crypto.randomUUID();
 state.stores.mockResolvedValue({items:[],pagination:{page:1,pageSize:100,total:0}});
 if(scenario!=="denied")state.storeById.mockResolvedValue({id:scenario==="different"?other:store,name:"不可用目标",platform:scenario==="excluded"?"googlemerchant":"shein",recordStatus:scenario==="disabled"?"disabled":"active"});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 expect(await screen.findByText(/无法核对目标店铺/)).toBeVisible();
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
 expect(screen.queryByText(/不可用目标/)).toBeNull();
 expect(state.write).not.toHaveBeenCalled();
});
it("requires a fresh choice when switching from one selected store to another",async()=>{
 const other="44444444-4444-4444-8444-444444444444";
 state.stores.mockResolvedValue({items:[store,other].map(id=>({id,name:id,platform:"shein",recordStatus:"active"})),pagination:{page:1,pageSize:100,total:2}});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary:sourceSummary("原店商品")}],total:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue({source:{id:source,source:{kind:"own",productKey:"product",version:"1"}},product:{title:"原店商品"},images:[]});
 state.target.mockResolvedValue(undefined);state.publication.mockResolvedValue(undefined);
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await userEvent.click(await screen.findByLabelText("选择 原店商品"));
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),other);
 expect(await screen.findByLabelText("选择 原店商品")).not.toBeChecked();
 expect(screen.getByText(/目标店铺已更换/)).toBeInTheDocument();
 expect(state.write).not.toHaveBeenCalled();
});

it("opens existing unbound drafts from the listing tabs before a store is selected",async()=>{
 render(<ListingPage initialPreparation={prep} initialStage="waiting" completionAvailable/>);
 await screen.findByText("完整批次 205 件");
 const link=screen.getByRole("link",{name:"待补全"});
 const url=new URL(link.getAttribute("href")!,"https://test.invalid");
 expect(url.pathname).toBe("/workbench/listing/missing");
 expect(Object.fromEntries(url.searchParams)).toEqual({preparation:prep});
});
it("disables selected Walmart automatic adaptation and preserves manual editing",async()=>{
 state.stores.mockResolvedValue({items:[{id:store,name:"Walmart",platform:"walmart",recordStatus:"active"}],pagination:{page:1,pageSize:100,total:1}});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary:sourceSummary("Walmart 商品")}],total:1,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue({source:{id:source,source:{kind:"own",productKey:"product",version:1}},product:{title:"Walmart 商品"},images:[]});
 state.target.mockResolvedValue(undefined);state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await userEvent.click(await screen.findByLabelText("选择 Walmart 商品"));
 expect(screen.queryByRole("button",{name:"开始适配"})).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:"预览所选 1 件"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"查看 / 补全"})).toBeEnabled();expect(state.write).not.toHaveBeenCalled();
});
it("checks one Shopify draft and its exact shop, variations, price and images before sending", async () => {
 const second = "44444444-4444-4444-8444-444444444444";
 const record = "55555555-5555-4555-8555-555555555555";
 const planId = "66666666-6666-4666-8666-666666666666";
 const hash = "a".repeat(64);
 const createdAt = "2026-10-08T00:00:00Z";
 const input = {preparationId:prep,expectedRevision:1,storeId:store,sourceIds:[second],rule:"standard",publicationMode:"platform_draft"};
 const plan = {id:planId,input,storeBindingHash:hash,count:1,revision:1,createdAt};
 const shopifyConfirmation = {
  shopDomain:"trial-shop.myshopify.com",title:"正式核对的商品",description:"测试商品描述",currency:"USD",
  options:[{name:"颜色",values:["蓝色"]}],variants:[{sku:"BLUE-01",price:"12.50",values:["蓝色"]}],
  images:[{url:"https://example.com/approved.jpg",alt:"蓝色商品正面"}],
 };
 state.stores.mockResolvedValue({items:[{id:store,name:"Shopify 测试店",platform:"shopify",recordStatus:"active",connectionStatus:"connected",serviceStatus:"pending_activation"}],pagination:{page:1,pageSize:100,total:1}});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"waiting",summary:sourceSummary("第一件商品")},{sourceId:second,stage:"waiting",summary:sourceSummary("第二件商品",second)}],total:2,batchTotal:2,counts:{all:2,waiting:2,missing:0,ready:0,review:0,uploaded:0}});
 state.detail.mockImplementation(async (_auth,id)=>({source:{id,source:{kind:"own",productKey:id,version:1}},product:{title:id===source?"第一件商品":"第二件商品"},images:[]}));
 state.target.mockResolvedValue(undefined);
 state.publication.mockResolvedValue({storeId:store});
 state.write.mockResolvedValueOnce({plan,replayed:false}).mockResolvedValueOnce({planId,operationIds:[record],replayed:false});
 state.plan.mockResolvedValue(plan);
 state.preview.mockResolvedValue({plan,items:[{item:{sourceId:second,sourceVersion:"1",revision:1},step:"upload",facts:{hasTarget:true,ready:true,target:{sourceId:second,recordId:record,revision:3},publicationMode:"platform_draft",shopifyConfirmation}}],count:1,actionable:1,counts:{upload:1},hash});
 state.operation.mockResolvedValue({id:record,input:{action:"upload",preparationId:prep,storeId:store},status:"pending",completed:0,count:1});
 state.items.mockResolvedValue({items:[]});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);

 expect(await screen.findByRole("option",{name:"Shopify 测试店 · Shopify · 已连接"})).toBeInTheDocument();
 const first = await screen.findByRole("checkbox",{name:"选择 第一件商品"});
 const other = screen.getByRole("checkbox",{name:"选择 第二件商品"});
 await userEvent.click(first);
 await userEvent.click(other);
 expect(first).not.toBeChecked();
 expect(other).toBeChecked();
 expect(screen.queryByRole("button",{name:"预览整批上传"})).not.toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"核对 Shopify 上传资料"}));
 const confirm = await screen.findByRole("button",{name:"确认上传为草稿"});
 expect(screen.getByText(/Shopify 测试店（trial-shop.myshopify.com）/)).toBeInTheDocument();
 expect(screen.getByRole("heading",{name:"正式核对的商品"})).toBeInTheDocument();
 expect(screen.getByText(/颜色：蓝色 · SKU BLUE-01 · 12.50/)).toBeInTheDocument();
 expect(screen.getByRole("link",{name:"查看图片 1"})).toHaveAttribute("href","https://example.com/approved.jpg");
 expect(state.write).toHaveBeenCalledTimes(1);
 expect(state.write.mock.calls[0][0]).toMatchObject({route:"create-upload-plan",command:input});
 await userEvent.click(confirm);
 await waitFor(()=>expect(state.write).toHaveBeenCalledTimes(2));
 expect(state.write.mock.lastCall?.[0]).toMatchObject({route:"continue-upload-plan",command:{planId,expectedRevision:1,previewHash:hash}});
});
it("reaches Walmart repair from the listing menu and dispatches only after explicit plan approval", async () => {
 vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED","false");
 const receipt = "44444444-4444-4444-8444-444444444444";
 const repairRecord = "55555555-5555-4555-8555-555555555555";
 const planId = "66666666-6666-4666-8666-666666666666";
 const walmartDraft = {
  selection: {feedType: "MP_ITEM_MATCH", version: "5-official", productType: ""},
  skus: [{sourceSKUKey: "source-sku", identifier: {productIdType: "GTIN", productId: "12345678901234"}, condition: "New", price: "12.50", shippingWeight: "1"}],
 };
 state.stores.mockResolvedValue({items:[{id:store,name:"Walmart",platform:"walmart",recordStatus:"active"}],pagination:{page:1,pageSize:100,total:1}});
 let repaired=false;
 state.stages.mockImplementation(async (_scope,_preparation,_store,stage) => {
  const present=repaired?stage==="waiting":stage==="uploaded";
  return {items:present?[{sourceId:source,stage:repaired?"ready":"uploaded",summary:sourceSummary("Walmart 商品")}]:[],total:present?1:0,batchTotal:1,counts:{all:1,waiting:0,missing:0,ready:repaired?1:0,review:0,uploaded:repaired?0:1}};
 });
 state.detail.mockResolvedValue({source:sourceSummary("Walmart 商品").source,product:{title:"Walmart 商品",variants:[{source_id:"source-sku",sku:"sku",barcode:"12345678901234"}]},images:[]});
 const original = {id:source,source:sourceSummary("Walmart 商品").source,revision:1,input:{walmart:walmartDraft},walmart:{selection:walmartDraft.selection,skus:[{sourceSKUKey:"source-sku",sellerSKU:"seller-failed"}],wireHash:"c".repeat(64),payload:btoa("{}")}};
 state.target.mockResolvedValue(original);
 const result={id:receipt,receiptId:receipt,repairableSKUs:["seller-failed"],observation:{feedId:"feed-1",observedAt:"2026-10-30T00:00:00Z",feedStatus:"PROCESSED",items:[{sku:"seller-failed",ingestionStatus:"DATA_ERROR"}]}};
 const publication={sourceId:source,storeId:store,receiptId:receipt,recordId:source,walmart:{feedId:"feed-1"},walmartResults:[result]};
 state.publication.mockResolvedValue({...publication,walmartResults:[{...result,observation:{...result.observation,partial:true}}]});
 const plan = {id:planId,revision:1,count:1,storeBindingHash:"b".repeat(64),createdAt:"2026-10-30T00:00:00Z",input:{preparationId:prep,expectedRevision:1,storeId:store,sourceIds:[source],rule:"standard",publicationMode:"platform"}};
 const previewHash = "a".repeat(64);
 state.plan.mockResolvedValue(plan);
 state.preview.mockResolvedValue({plan,items:[{item:{sourceId:source},step:"upload",facts:{hasTarget:true,target:{recordId:repairRecord,revision:2},publicationSummary:["修复原 Walmart Feed feed-1"]}}],count:1,actionable:1,counts:{upload:1},hash:previewHash});
 state.write.mockImplementation(async intent => {
  if (intent.route === "save-target") {
   repaired=true;
   const saved = {...original,id:repairRecord,revision:2,input:{walmart:intent.command.walmart}};
   state.target.mockResolvedValue(saved);
   return {record:saved};
  }
  if (intent.route === "create-upload-plan") return {plan,replayed:false};
  return {planId,operationIds:[source],replayed:false};
 });
 state.operation.mockResolvedValue({id:source,input:{action:"upload",preparationId:prep,storeId:store},status:"pending",completed:0,count:1});
 state.items.mockResolvedValue({items:[]});
 const context = {preparation:prep,store};
 const waiting = `/workbench/listing/waiting?${new URLSearchParams(context)}`;
 await expect(ListingEntry({searchParams:Promise.resolve(context)})).rejects.toMatchObject({digest:expect.stringContaining(`;${waiting};`)});
 const view=render(null);
 async function navigate(href:string){
  const url=new URL(href,"https://test.invalid");
  await act(async()=>{
   view.rerender(await ListingStage({params:Promise.resolve({stage:url.pathname.split("/").at(-1)!}),searchParams:Promise.resolve(Object.fromEntries(url.searchParams))}));
  });
 }
 await navigate(waiting);
 const uploadedHref=screen.getByRole("link",{name:/^已上传/}).getAttribute("href")!;
 await navigate(uploadedHref);
 await userEvent.click(await screen.findByRole("button",{name:"查看发布结果"}));
 await screen.findByText("Walmart 已受理 Feed：feed-1");
 expect(screen.queryByRole("button",{name:"查看 / 补全"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:/预览.*上传/})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"修复失败 SKU"})).not.toBeInTheDocument();
 state.publication.mockResolvedValue(publication);
 await userEvent.click(screen.getByRole("button",{name:"刷新"}));
 await userEvent.click(await screen.findByRole("button",{name:"查看发布结果"}));
 await screen.findByRole("button",{name:"修复失败 SKU"});
 const operatorPermissions=state.context.permissions;
 state.context.permissions=["workbench.supply.read","workbench.store.read"];
 await navigate(uploadedHref);
 await userEvent.click(await screen.findByRole("button",{name:"查看发布结果"}));
 expect(screen.queryByRole("button",{name:"修复失败 SKU"})).not.toBeInTheDocument();
 state.context.permissions=operatorPermissions;
 await navigate(uploadedHref);
 await userEvent.click(await screen.findByRole("button",{name:"查看发布结果"}));
 await userEvent.click(await screen.findByRole("button",{name:"修复失败 SKU"}));
 expect(screen.getByRole("button",{name:"校验并保存 Walmart 草稿"})).toBeDisabled();
 await userEvent.click(screen.getByRole("checkbox",{name:/seller-failed/}));
 await userEvent.clear(screen.getByLabelText("首次报价（USD）"));
 await userEvent.type(screen.getByLabelText("首次报价（USD）"),"13.00");
 await userEvent.click(screen.getByRole("button",{name:"校验并保存 Walmart 草稿"}));
 await waitFor(()=>expect(state.write).toHaveBeenCalledTimes(1));
 expect(state.write.mock.lastCall?.[0]).toMatchObject({route:"save-target",command:{sourceId:source,storeId:store,expectedRevision:1,walmart:{repairFrom:receipt,repairSKUs:["seller-failed"]}}});
 const handoff=await screen.findByRole("link",{name:"去待上传核对修复版"});
 expect(handoff).toHaveAttribute("href",waiting);
 expect(state.write).toHaveBeenCalledTimes(1);
 await navigate(handoff.getAttribute("href")!);
 await userEvent.click(await screen.findByRole("button",{name:"查看资料与结果"}));
 expect(await screen.findByText("Walmart 已受理 Feed：feed-1")).toBeInTheDocument();
 await userEvent.click(await screen.findByRole("checkbox",{name:"选择 Walmart 商品"}));
 await userEvent.click(screen.getByRole("button",{name:"预览所选 1 件"}));
 const confirm = await screen.findByRole("button",{name:"确认继续 1 件"});
 expect(screen.getByText(`资料 ${repairRecord}`)).toBeInTheDocument();
 expect(state.write.mock.calls.map(([intent])=>intent.route)).toEqual(["save-target","create-upload-plan"]);
 await userEvent.click(confirm);
 await waitFor(()=>expect(state.write).toHaveBeenCalledTimes(3));
 expect(state.write.mock.lastCall?.[0]).toMatchObject({route:"continue-upload-plan",command:{planId,expectedRevision:1,previewHash}});
});
it.each(["waiting","review"] as const)("identifies same-named marketplace targets in the %s selector and confirmation",async(initialStage)=>{
 const temu="44444444-4444-4444-8444-444444444444";
 state.stores.mockResolvedValue({items:[{id:store,name:"同名店铺",platform:"shein",region:"US",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"},{id:temu,name:"同名店铺",platform:"temu",region:"GE",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"}],pagination:{page:1,pageSize:100,total:2}});
 render(<ListingPage initialPreparation={prep} initialStage={initialStage}/>);await screen.findByRole("option",{name:/同名店铺 · TEMU · GE/});
 expect(screen.getByRole("option",{name:/同名店铺 · SHEIN · US/})).toBeInTheDocument();
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),temu);
 if(initialStage==="waiting"){
  expect(screen.getByLabelText("当前目标平台")).toHaveTextContent("TEMU · GE");expect(screen.queryByText("美国站")).not.toBeInTheDocument();
 }else await userEvent.click(screen.getByRole("button",{name:"上传配置"}));
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeEnabled();
 expect(screen.getByText("同名店铺 · TEMU · GE",{selector:"p"})).toBeInTheDocument();
 expect(state.write).not.toHaveBeenCalled();
});
it("reopens a saved native TEMU record in its editor through the shared supply page",async()=>{
 state.stores.mockResolvedValue({items:[{id:store,name:"本土试用店铺",platform:"temu",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"}],pagination:{page:1,pageSize:100,total:1}});
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"missing",summary:sourceSummary("原生商品")}],total:1,batchTotal:1,counts:{all:1,waiting:0,missing:1,ready:0,review:0,uploaded:0}});
 state.detail.mockResolvedValue({source:sourceSummary("原生商品").source,product:{title:"原生商品"},images:[]});
 state.target.mockResolvedValue({id:source,source:sourceSummary("原生商品").source,revision:1,temu:{mode:"local",readyForUpload:false,issues:[{message:"规格待核实"}]}});state.publication.mockResolvedValue({sourceId:source,storeId:store});
 render(<ListingPage initialPreparation={prep} initialStore={store}/>);await screen.findByText("原生商品");await userEvent.click(screen.getByRole("button",{name:"查看 / 补全"}));expect(await screen.findByText("TEMU 原生资料 local")).toBeInTheDocument();expect(screen.queryByText("SHEIN / 美国站")).not.toBeInTheDocument();
 expect(state.stores).toHaveBeenCalledWith(expect.not.objectContaining({platform:"shein"}),"org-a",expect.any(AbortSignal));
});
it("filters and counts the complete batch through the projection rather than the visible page",async()=>{
 const view=render(<ListingPage initialPreparation={prep} initialStage="waiting"/>);await screen.findByText("完整批次");
 await userEvent.selectOptions(await screen.findByLabelText("目标店铺"),store);
 expect(await screen.findByRole("link",{name:"待上传 (205)"})).toHaveAttribute("aria-current","page");
 state.stages.mockResolvedValue({items:[],total:0,batchTotal:205,counts:{all:205,waiting:205,missing:0,ready:0,review:0,uploaded:0}});
 const href=screen.getByRole("link",{name:"待审核 (0)"}).getAttribute("href")!;
 const url=new URL(href,"https://test.invalid");
 expect(url.pathname).toBe("/workbench/listing/review");
 view.rerender(<ListingPage initialStage="review" initialPreparation={url.searchParams.get("preparation")??undefined} initialStore={url.searchParams.get("store")??undefined}/>);
 await waitFor(()=>expect(state.stages).toHaveBeenLastCalledWith({userId:"actor-a",organizationId:"org-a"},prep,store,"review",expect.objectContaining({limit:20}),expect.any(AbortSignal)));
});
it("reads a retained batch and starts a whole-batch action without truncating it to the displayed page",async()=>{
 render(<ListingPage initialPreparation={prep}/>);await screen.findByText("完整批次");
 await userEvent.selectOptions(await screen.findByLabelText("目标店铺"),store);
 await userEvent.click(screen.getByRole("button",{name:"预览整批上传"}));
 await waitFor(()=>expect(state.write).toHaveBeenCalledOnce());
 expect(state.write.mock.calls[0][0].command).toEqual({preparationId:prep,expectedRevision:1,storeId:store,rule:"standard",publicationMode:"platform"});
 expect(state.preparation).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},prep,expect.any(AbortSignal));
});
it("keeps supply writes unavailable without the management grant",async()=>{
 state.context.permissions=["workbench.supply.read","workbench.store.read"];
 render(<ListingPage initialPreparation={prep}/>);await screen.findByText("完整批次");
 await userEvent.selectOptions(await screen.findByLabelText("目标店铺"),store);
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
});

it("confirms full-batch retail points and pins the exact selected title template quote",async()=>{
 state.options.mockResolvedValue({titles:[{modelId:"listing-title",billingMode:"platform_points",agentId:"product.title.agent",modeRevision:"0",executionMode:"default",templateId:source,revision:"3",name:"美国站标题",quoteHash:"a".repeat(64),unitVersion:"ai-micropoint-v1",maximumPoints:"10000000",priceVersion:"price-1",maximumCostMicros:1000,currency:"USD"}]});
 render(<ListingPage initialPreparation={prep}/>);await screen.findByText("完整批次");
 await userEvent.selectOptions(await screen.findByLabelText("目标店铺"),store);
 await userEvent.click(screen.getByLabelText("开启智能体优化"));
 await userEvent.selectOptions(await screen.findByLabelText("标题优化模板"),`${source}:3`);
 expect(screen.getByText(/整批预算上限 2050 积分/)).toBeInTheDocument();
 expect(screen.getByText("listing-title")).toBeVisible();
 expect(screen.getByText(/平台模型.*当前企业.*AI 点数/)).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"预览整批上传"}));
 await waitFor(()=>expect(state.write).toHaveBeenCalledOnce());
 expect(state.write.mock.calls[0][0].command).toEqual({preparationId:prep,expectedRevision:1,storeId:store,rule:"standard",publicationMode:"platform",titleTemplateId:source,titleTemplateRevision:"3",titleQuoteHash:"a".repeat(64),titleModeRevision:"0"});
});
it("does not dispatch title optimization for a TEMU store with no native review consumer",async()=>{
 const temu="44444444-4444-4444-8444-444444444444";
 state.stores.mockResolvedValue({items:[{id:store,name:"SHEIN 店铺",platform:"shein",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"},{id:temu,name:"TEMU 店铺",platform:"temu",recordStatus:"active",connectionStatus:"connected",serviceStatus:"active"}],pagination:{page:1,pageSize:100,total:2}});
 state.options.mockResolvedValue({titles:[{modelId:"listing-title",billingMode:"platform_points",agentId:"product.title.agent",modeRevision:"0",executionMode:"default",templateId:source,revision:"3",name:"标题模板",quoteHash:"a".repeat(64),unitVersion:"ai-micropoint-v1",maximumPoints:"10000000",priceVersion:"price-1",maximumCostMicros:1000,currency:"USD"}]});
 render(<ListingPage initialPreparation={prep} initialStore={store}/>);await screen.findByText("完整批次");
 await userEvent.click(screen.getByLabelText("开启智能体优化"));
 await userEvent.selectOptions(await screen.findByLabelText("标题优化模板"),`${source}:3`);
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),temu);
 expect(screen.getByLabelText("开启智能体优化")).toBeDisabled();
 expect(screen.getByText(/TEMU 标题优化尚未开放/)).toBeInTheDocument();
 expect(screen.queryByText("listing-title")).toBeNull();
 expect(screen.queryByRole("button",{name:"重构整批"})).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeEnabled();
 expect(state.write).not.toHaveBeenCalled();
});

it("opens the four-entry waiting stage with its required standard rule",async()=>{
 render(<ListingPage initialPreparation={prep} initialStage="waiting"/>);await screen.findByText("完整批次");await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
 await waitFor(()=>expect(state.stages).toHaveBeenLastCalledWith(expect.anything(),prep,store,"waiting",expect.anything(),expect.any(AbortSignal)));
 expect(screen.getByRole("link",{name:/^待上传/})).toHaveAttribute("aria-current","page");expect(screen.getByRole("button",{name:"预览整批上传"})).toBeEnabled();
 expect(screen.queryByRole("switch",{name:"启用本次规则"})).not.toBeInTheDocument();expect(state.write).not.toHaveBeenCalled();
});
it("shows the requested review list without requiring the publishing configuration panel",async()=>{
 render(<ListingPage initialPreparation={prep} initialStage="review"/>);await screen.findByText("完整批次");await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
 await waitFor(()=>expect(state.stages).toHaveBeenLastCalledWith(expect.anything(),prep,store,"review",expect.anything(),expect.any(AbortSignal)));
 expect(screen.getByRole("link",{name:/^待审核/})).toHaveAttribute("aria-current","page");expect(screen.queryByText("发布配置流程")).not.toBeInTheDocument();
});

it("keeps new uploads accessible and only loads original plans on demand, with the exact store and frozen product",async()=>{
 const plan={id:source,input:{preparationId:prep,expectedRevision:1,storeId:store,rule:"standard",publicationMode:"platform"},
  product:{title:"蓝色水杯",sku:"BLUE-1"},count:1,revision:2,createdAt:"2026-10-08T00:00:00Z"};
 const nextPlan={...plan,id:prep,input:{...plan.input,storeId:source,publicationMode:"platform_draft"},cancelled:true};
 state.plans.mockResolvedValueOnce({items:[plan],nextCursor:source}).mockResolvedValueOnce({items:[nextPlan]}).mockResolvedValue({items:[plan]});
 state.plan.mockResolvedValue(plan);
 render(<ListingPage initialStage="waiting"/>);
 const toggle=screen.getByRole("button",{name:"继续原计划"});
 expect(toggle).toHaveAttribute("aria-expanded","false");
 expect(screen.getByRole("button",{name:"新建上传"})).toBeVisible();
 expect(state.plans).not.toHaveBeenCalled();
 await userEvent.click(toggle);
 expect(toggle).toHaveAttribute("aria-expanded","true");
 expect(await screen.findByText(/蓝色水杯.*BLUE-1/)).toBeVisible();
 expect(await screen.findByText(/美国试用店铺.*按平台原生方式提交/)).toBeVisible();
 expect(screen.getByText(new RegExp("计划 "+source))).not.toBeVisible();
 await userEvent.click(screen.getByText("查看编号"));
 expect(screen.getByText(new RegExp("计划 "+source))).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"下一页计划"}));
 expect(await screen.findByText(/店铺待核对.*平台草稿.*后续步骤已停止/)).toBeVisible();
 expect(screen.queryByText(/美国试用店铺.*按平台原生方式提交/)).toBeNull();
 await userEvent.click(screen.getByRole("button",{name:"返回第一页"}));
 await userEvent.click(await screen.findByRole("button",{name:/打开原计划/}));
 await waitFor(()=>expect(state.plan.mock.calls.at(-1)?.[1]).toBe(source));
 expect(state.plans.mock.calls.map(([,q])=>q.after)).toEqual([undefined,source,undefined]);
 expect(state.preview).not.toHaveBeenCalled();
 expect(state.write).not.toHaveBeenCalled();
});

it("only explains a fixed target while an existing plan locks the store",async()=>{
 const locked=/已保存计划固定目标店铺/;
 const fresh=render(<ListingPage initialStage="waiting"/>);
 expect(screen.getByLabelText("目标店铺")).toBeEnabled();
 expect(screen.queryByText(locked)).toBeNull();
 fresh.unmount();
 const plan={id:source,input:{preparationId:prep,storeId:store,publicationMode:"platform"},count:1,revision:77,createdAt:"2026-10-08T00:00:00Z"};
 state.plan.mockResolvedValue(plan);
 render(<ListingPage initialStage="waiting" initialPlan={source}/>);
 expect(screen.getByLabelText("目标店铺")).toBeDisabled();
 expect(screen.getByText(locked)).toBeVisible();
 await screen.findByText(/修订 77/);
 await userEvent.click(await screen.findByRole("button",{name:"新建计划"}));
 expect(screen.getByLabelText("目标店铺")).toBeEnabled();
 expect(screen.getByLabelText("目标店铺")).toHaveValue(store);
 expect(screen.queryByText(locked)).toBeNull();
 expect(state.write).not.toHaveBeenCalled();
});
it("rechecks a reopened plan and withholds old details and actions when the read is denied",async()=>{
 const plan={id:source,input:{preparationId:prep,storeId:store,publicationMode:"platform"},count:1,revision:77,createdAt:"2026-10-08T00:00:00Z"};
 state.plans.mockResolvedValue({items:[plan]});
 state.plan.mockResolvedValueOnce(plan).mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
 render(<ListingPage initialStage="waiting" initialPlan={source}/>);
 await screen.findByText(/修订 77/);
 await userEvent.click(await screen.findByRole("button",{name:"新建计划"}));
 await userEvent.click(screen.getByRole("button",{name:"继续原计划"}));
 await userEvent.click(await screen.findByRole("button",{name:"打开原计划"}));
 await screen.findByText(/无法读取本人当前企业的上传计划/);
 expect(screen.queryByText(/修订 77/)).toBeNull();
 expect(screen.queryByText("正在读取原计划…")).toBeNull();
 expect(screen.queryByRole("button",{name:"停止后续步骤"})).toBeNull();
 expect(screen.getByRole("button",{name:"检查进度并继续"})).toBeDisabled();
 expect(state.write).not.toHaveBeenCalled();
});

it("can read plan history even when the batch picker is temporarily unavailable",async()=>{
 state.preparations.mockRejectedValue(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",503));
 render(<ListingPage initialStage="waiting"/>);
 await waitFor(()=>expect(state.preparations).toHaveBeenCalled());
 await userEvent.click(screen.getByRole("button",{name:"继续原计划"}));
 expect(await screen.findByText("暂无已保存的上传计划。")).toBeVisible();
 expect(state.plans).toHaveBeenCalledTimes(1);
 expect(state.write).not.toHaveBeenCalled();
});

it("never reuses a previous batch title while loading a plan for another batch",async()=>{
 state.preparation.mockResolvedValueOnce({id:prep,name:"旧批次",count:1,product:{title:"旧标题"}}).mockReturnValue(new Promise(()=>{}));
 const plan={id:source,input:{preparationId:source,storeId:store,publicationMode:"platform"},count:1,revision:1,createdAt:"2026-10-08T00:00:00Z"};
 state.plans.mockResolvedValue({items:[plan]});
 state.plan.mockResolvedValue(plan);
 render(<ListingPage initialStage="waiting" initialPreparation={prep}/>);
 await screen.findAllByText(/旧标题/);
 await userEvent.click(screen.getByRole("button",{name:"继续原计划"}));
 await userEvent.click(await screen.findByRole("button",{name:/打开原计划/}));
 await waitFor(()=>expect(state.preparation.mock.calls.at(-1)?.[1]).toBe(source));
 expect(screen.queryAllByText(/旧标题/)).toHaveLength(0);
 expect(screen.queryByText("完整批次 0 件")).toBeNull();
});

it("can start a new upload from history without selecting or continuing a saved plan",async()=>{
 render(<ListingPage initialStage="waiting"/>);
 await userEvent.click(screen.getByRole("button",{name:"继续原计划"}));
 expect(await screen.findByText("暂无已保存的上传计划。")).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"新建上传"}));
 expect(await screen.findByRole("dialog",{name:"选择商品批次"})).toBeVisible();
 expect(screen.queryByText("暂无已保存的上传计划。")).toBeNull();
 expect(state.plan).not.toHaveBeenCalled();
 expect(state.write).not.toHaveBeenCalled();
});

it("distinguishes repeated product and SKU buttons by visible creation time even within the same second",async()=>{
 const base={name:"自有商品库",count:1,createdAt:"2026-10-08T00:00:00Z",sourceBatchId:source,revision:1,sourceRevision:1,product:{title:"蓝色水杯",sku:"BLUE-1"}};
 const later={...base,id:store,createdAt:"2026-10-08T00:01:00Z"};
 state.preparations.mockResolvedValue({items:[{...base,id:prep},{...base,id:source},later],total:3});
 render(<ListingPage initialStage="waiting"/>);
 await userEvent.click(screen.getByRole("button",{name:"选择商品"}));
 const buttons=await screen.findAllByRole("button",{name:/选择批次.*蓝色水杯.*BLUE-1/});
 expect(buttons).toHaveLength(3);
 for(const [i,item] of [base,base,later].entries()){
  const time=new Date(item.createdAt).toLocaleString("zh-CN");
  expect(buttons[i].getAttribute("aria-label")).toContain(time);
  expect(buttons[i].parentElement).toHaveTextContent(time);
 }
 expect(new Set(buttons.map(button=>button.getAttribute("aria-label"))).size).toBe(3);
 await userEvent.click(buttons[1]);
 await waitFor(()=>expect(state.preparation.mock.calls.at(-1)?.[1]).toBe(source));
 expect(state.detail).not.toHaveBeenCalled();
});
it("identifies same-name batches before selection and retains the chosen item's title without detail requests",async()=>{
 const base={name:"自有商品库",count:1,createdAt:"2026-10-08T00:00:00Z",sourceBatchId:source,revision:1,sourceRevision:1};
 const selected={...base,id:prep,product:{title:"蓝色水杯",sku:"BLUE-1"}};
 state.preparations.mockResolvedValue({items:[{...base,id:source,product:{title:"红色水杯"}},selected,
  {...base,id:store,product:{title:"",sku:"BAG-2"},count:3}],total:3});
 state.preparation.mockResolvedValue(selected);
 render(<ListingPage initialStage="waiting"/>);
 await userEvent.click(screen.getByRole("button",{name:"选择商品"}));
 expect(await screen.findByRole("heading",{name:"红色水杯"})).toBeVisible();
 expect(screen.getByRole("heading",{name:/BAG-2 等 3 件/})).toBeVisible();
 expect(state.detail).not.toHaveBeenCalled();
 expect(state.sources).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:/选择批次.*蓝色水杯.*BLUE-1/}));
 await waitFor(()=>expect(state.preparation.mock.calls.at(-1)?.[1]).toBe(prep));
 expect((await screen.findAllByText(/蓝色水杯/))[0]).toBeVisible();
 expect(screen.queryByText("红色水杯")).toBeNull();
});

it("does not show the previous page of product labels when a batch page fails",async()=>{
 state.preparations.mockResolvedValue({items:[{id:prep,name:"上一页商品",count:1,createdAt:"2026-10-08T00:00:00Z"}],total:2,nextCursor:prep});
 render(<ListingPage initialStage="uploaded"/>);
 await screen.findByText("上一页商品");
 state.preparations.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
 await userEvent.click(screen.getByRole("button",{name:"下一页"}));
 await screen.findByText("当前权限不足。");
 expect(screen.queryByText("上一页商品")).toBeNull();
 expect(screen.queryByText(/还没有商品批次/)).toBeNull();
});

it.each(["missing","review","uploaded"] as const)("waits for a target store before counting %s and discards the result on deselection",async stage=>{
 state.preparation.mockResolvedValue({id:prep,name:"完整批次",count:1});
 state.sources.mockResolvedValue({items:[],total:1});
 state.stages.mockResolvedValue({items:[],total:0,batchTotal:1,counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0}});
 render(<ListingPage initialPreparation={prep} initialStage={stage}/>);
 const prompt="请选择目标店铺后查看此阶段的商品。";
 const empty="完整批次中没有符合此阶段及搜索条件的商品。";
 await screen.findByText("完整批次 1 件");
 expect(screen.getByText(prompt)).toBeVisible();
 expect(screen.queryByText(/筛选结果/)).toBeNull();
 expect(screen.queryByText(empty)).toBeNull();
 expect(state.sources).not.toHaveBeenCalled();
 expect(state.stages).not.toHaveBeenCalled();
 await screen.findByRole("option",{name:/美国试用店铺/});
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),store);
 expect(await screen.findByText(empty)).toBeVisible();
 expect(screen.getByText("完整批次 1 件，筛选结果 0 件。")).toBeVisible();
 expect(state.stages.mock.calls[0].slice(1,4)).toEqual([prep,store,stage]);
 await userEvent.selectOptions(screen.getByLabelText("目标店铺"),"");
 expect(screen.getByText(prompt)).toBeVisible();
 expect(screen.queryByText(/筛选结果/)).toBeNull();
 expect(screen.queryByText(empty)).toBeNull();
 expect(state.sources).not.toHaveBeenCalled();
});

it("shows the current stage and returns to the same batch and store", async () => {
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review" />);
 await screen.findByText("完整批次");
 expect(screen.getByRole("heading", { name: "待审核", level: 1 })).toBeVisible();
 const waitingHref = `/workbench/listing/waiting?preparation=${prep}&store=${store}`;
 expect(screen.getByRole("link", { name: /^待上传/ })).toHaveAttribute("href", waitingHref);
 expect(screen.getByRole("link", { name: "刊登管理" })).toHaveAttribute("href", waitingHref);
});

const firstOperation="44444444-4444-4444-8444-444444444444",secondOperation="55555555-5555-4555-8555-555555555555";
function operationFixture(id:string){
 return {id,input:{preparationId:prep,storeId:store,action:"upload"},count:2,completed:0,status:"running",execution:"started",createdAt:"2026-10-08T00:00:00Z"};
}
async function renderHistory(initialPlan?:string,initialOperation=firstOperation){
 const user=userEvent.setup();
 state.history.mockResolvedValue({items:[operationFixture(firstOperation),operationFixture(secondOperation)],total:2});
 state.operation.mockReset().mockImplementation(async(_,id)=>operationFixture(id));
 state.items.mockReset().mockImplementation(async(_,id)=>id===firstOperation?{
  items:[{sourceId:source,recordId:prep,status:"unknown",resultReference:source,note:"第一条待核实"},
   {sourceId:store,recordId:source,status:"review",resultReference:prep}],nextCursor:source
 }:{items:[{sourceId:prep,status:"pending",note:"第二条明细"}]});
 state.control.mockReset();
 const {unmount}=render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review" initialOperation={initialOperation} initialPlan={initialPlan}/>);
 await screen.findByText(initialOperation===firstOperation?"第一条待核实":"第二条明细");
 const progress=within(screen.getByRole("heading",{name:"操作进度"}).parentElement!);
 return {user,progress,unmount,choose:(id:string)=>user.selectOptions(progress.getByRole("combobox",{name:"历史操作"}),id)};
}
function expectFirstHidden(progress:ReturnType<typeof within>){
 expect(progress.queryByText("操作编号："+firstOperation)).toBeNull();
 expect(progress.queryByText("第一条待核实")).toBeNull();
 expect(progress.queryByRole("button",{name:/取消未开始商品|确认原执行已启动|查看待核实结果|查看 \/ 审核|下一页/})).toBeNull();
}
it.each(["operation","items"] as const)("removes previous actions immediately on switching, failed %s read and clearing",async reader=>{
 const {progress,choose}=await renderHistory();
 const pending=Promise.withResolvers<never>();
 state[reader].mockReturnValueOnce(pending.promise);
 await choose(secondOperation);
 expectFirstHidden(progress);
 expect(progress.getByText("正在读取操作详情…")).toBeVisible();
 await act(async()=>pending.reject(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502)));
 expect(await progress.findByText(/操作详情读取失败/)).toBeVisible();
 expectFirstHidden(progress);
 await choose(firstOperation);
 await progress.findByText("第一条待核实");
 await choose("");
 expectFirstHidden(progress);
 expect(progress.queryByText(/正在读取操作详情|操作详情读取失败/)).toBeNull();
 expect(state.control).not.toHaveBeenCalled();
 expect(state.write).not.toHaveBeenCalled();
});
it.each(["cancel","ensure"])("targets only the selected operation for %s once its items arrive",async action=>{
 const {user,progress,choose}=await renderHistory();
 const page=Promise.withResolvers<{items:unknown[]}>();
 state.items.mockReturnValueOnce(page.promise);
 await choose(secondOperation);
 expectFirstHidden(progress);
 await act(async()=>page.resolve({items:[{sourceId:source,status:"pending",note:"第二条明细"}]}));
 await progress.findByText("第二条明细");
 state.control.mockResolvedValueOnce(operationFixture(secondOperation));
 await user.click(progress.getByRole("button",{name:action==="cancel"?"取消未开始商品":"确认原执行已启动"}));
 expect(state.control).toHaveBeenCalledExactlyOnceWith({userId:"actor-a",organizationId:"org-a"},secondOperation,action,expect.any(AbortSignal));
});
it.each(["success","failure"])("does not replace the selected operation on a late control %s",async outcome=>{
 const {user,progress,choose}=await renderHistory();
 const pending=Promise.withResolvers<ReturnType<typeof operationFixture>>();
 state.control.mockReturnValueOnce(pending.promise);
 await user.click(progress.getByRole("button",{name:"取消未开始商品"}));
 expect(state.control).toHaveBeenCalledExactlyOnceWith(expect.anything(),firstOperation,"cancel",expect.any(AbortSignal));
 await choose(secondOperation);
 await progress.findByText("第二条明细");
 const readCount=state.operation.mock.calls.length;
 await act(async()=>{
  if(outcome==="success")pending.resolve({...operationFixture(firstOperation),status:"cancelled"});
  else pending.reject(new SupplyAPIError("OUTCOME_UNKNOWN",503));
 });
 expect(progress.getByText("操作编号："+secondOperation)).toBeVisible();
 expect(progress.getByText("第二条明细")).toBeVisible();
 expect(state.operation).toHaveBeenCalledTimes(readCount);
 expect(progress.getByRole("button",{name:"取消未开始商品"})).toBeEnabled();
 if(outcome==="failure")expect(screen.getByText(/结果待核实/)).toHaveTextContent(firstOperation);
 expect(state.control).toHaveBeenCalledTimes(1);
});
it("drops late operation items, resets the cursor on a switch and rejects mismatched detail",async()=>{
 const {user,progress,choose}=await renderHistory();
 const old=Promise.withResolvers<{items:unknown[]}>();
 state.items.mockReturnValueOnce(old.promise);
 await user.click(progress.getByRole("button",{name:"下一页"}));
 expect(state.items.mock.calls.at(-1)?.[2].after).toBe(source);
 expectFirstHidden(progress);
 await choose(secondOperation);
 await progress.findByText("第二条明细");
 expect(state.items.mock.calls.at(-1)?.[2].after).toBeUndefined();
 await act(async()=>old.resolve({items:[{sourceId:source,note:"迟到明细"}]}));
 expect(progress.queryByText("迟到明细")).toBeNull();
 state.operation.mockResolvedValueOnce(operationFixture(secondOperation));
 await choose(firstOperation);
 expect(await progress.findByText(/操作详情读取失败/)).toBeVisible();
 expectFirstHidden(progress);
 expect(progress.queryByText("操作编号："+secondOperation)).toBeNull();
});

it("uses the same operation switch guard when opening the original operation from a saved plan",async()=>{
 const plan={id:source,input:{preparationId:prep,storeId:store,publicationMode:"platform"},count:1,revision:7,createdAt:"2026-10-08T00:00:00Z"};
 state.plan.mockResolvedValue(plan);
 state.preview.mockResolvedValue({plan,items:[{item:{sourceId:source,uploadOperationId:secondOperation},step:"unknown",facts:{}}],
  count:1,actionable:0,counts:{unknown:1},hash:"b".repeat(64)});
 const {user,progress}=await renderHistory(plan.id);
 await user.click(await screen.findByRole("button",{name:"检查进度并继续"}));
 const pending=Promise.withResolvers<ReturnType<typeof operationFixture>>();
 state.operation.mockReturnValueOnce(pending.promise);
 await user.click(await screen.findByRole("button",{name:"查看原操作"}));
 expectFirstHidden(progress);
 await act(async()=>pending.resolve(operationFixture(secondOperation)));
 expect(await progress.findByText("第二条明细")).toBeVisible();
 expect(progress.getByRole("combobox",{name:"历史操作"})).toHaveValue(secondOperation);
 expect(state.control).not.toHaveBeenCalled();
 expect(state.write).not.toHaveBeenCalled();
});
it("retains the selected operation on a linked page refresh and removes it when cleared",async()=>{
 const previous=window.location.href;
 try{
  window.history.replaceState(null,"","/workbench/listing/review?preparation="+prep+"&store="+store+"&operation="+firstOperation);
  const view=await renderHistory();
  await view.choose(secondOperation);
  await view.progress.findByText("第二条明细");
  const linked=new URL(window.location.href).searchParams.get("operation");
  expect(linked).toBe(secondOperation);
  view.unmount();
  const reopened=await renderHistory(undefined,linked!);
  expect(reopened.progress.getByText("操作编号："+secondOperation)).toBeVisible();
  await reopened.choose("");
  expect(Object.fromEntries(new URL(window.location.href).searchParams)).toEqual({preparation:prep,store});
 }finally{
  window.history.replaceState(null,"",previous);
 }
});
it.each(["uploaded","review"] as const)("shows an off-page operation without allowing controls on %s",async stage=>{
 if(stage==="review")state.context.permissions=["workbench.supply.read","workbench.store.read"];
 state.history.mockResolvedValue({items:[operationFixture(secondOperation)],total:2});
 state.operation.mockReset().mockResolvedValue(operationFixture(firstOperation));
 state.items.mockReset().mockResolvedValue({items:[]});
 state.control.mockReset();
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage={stage} initialOperation={firstOperation}/>);
 await screen.findByText("操作编号："+firstOperation);
 expect(screen.getByRole("combobox",{name:"历史操作"})).toHaveValue(firstOperation);
 for(const name of ["取消未开始商品","确认原执行已启动"]){
  const button=screen.queryByRole("button",{name});
  if(stage==="uploaded")expect(button).toBeNull();
  else expect(button).toBeDisabled();
 }
 expect(state.control).not.toHaveBeenCalled();
});
it("keeps the selected saved operation when changing a dedicated stage",async()=>{
 const operation="44444444-4444-4444-8444-444444444444";
 state.operation.mockReset().mockResolvedValue({id:operation,input:{preparationId:prep,expectedRevision:1,storeId:store,action:"adapt"},count:205,completed:0,status:"pending",execution:"started",createdAt:"2026-10-08T00:00:00Z"});
 state.items.mockReset().mockResolvedValue({items:[],total:0});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="review" initialOperation={operation}/>);
 await waitFor(()=>expect(state.operation).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},operation,expect.any(AbortSignal)));
 expect(screen.getByRole("link",{name:/待上传/})).toHaveAttribute("href",`/workbench/listing/waiting?preparation=${prep}&store=${store}&operation=${operation}`);
 expect(state.write).not.toHaveBeenCalled();
});

it("opens the batch review dialog with the selected actual review items",async()=>{
 state.context.permissions=[...(state.context.permissions as string[]),"listingkit.admin.write"];
 const review={sourceId:source,recordId:prep,recordRevision:1,status:"review",resultReference:store};
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"review",review,summary:sourceSummary("待审核商品")}],total:1,batchTotal:1,counts:{all:1,waiting:0,missing:0,ready:0,review:1,uploaded:0}});
 state.detail.mockResolvedValue({source:{id:source,source:{kind:"own",productKey:"product",version:1}},product:{title:"待审核商品"},images:[]});
 state.target.mockResolvedValue({revision:1,result:{issues:[],ready_for_upload:false}});
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 const page=<ListingPage initialPreparation={prep} initialStore={store} initialStage="review"/>;
 const view=render(page);
 await userEvent.click(await screen.findByLabelText("选择 待审核商品"));
 await userEvent.click(screen.getByRole("button",{name:"批量审核通过"}));
 expect(await screen.findByRole("dialog",{name:"批量审核通过"})).toBeInTheDocument();
 expect(screen.getByText("实际批量提案 1 件")).toBeInTheDocument();expect(state.write).not.toHaveBeenCalled();
 const pending={route:"review-decision",organizationId:"org-a",userId:"actor-a",key:prep,command:{proposalId:store,sourceId:source,recordId:prep,productKey:"product",baseVersion:"1",input:{action:"accept",expected_revision:"1"}}};
 state.context.pendingSupplyIntent=pending;
 view.rerender(<ListingPage {...page.props}/>);
 await userEvent.click(within(screen.getByRole("dialog",{name:"批量审核通过"})).getByRole("button",{name:"关闭弹窗"}));
 expect(screen.queryByRole("dialog",{name:"批量审核通过"})).toBeNull();
 expect(screen.getByRole("button",{name:"查看审核回执"})).toBeEnabled();
 expect(state.context.pendingSupplyIntent).toBe(pending);
 expect(state.write).not.toHaveBeenCalled();
});
it("reloads the full-batch projection when the source filter changes",async()=>{
 render(<ListingPage initialPreparation={prep} initialStore={store}/>);await screen.findByText("完整批次");
 await userEvent.selectOptions(screen.getByLabelText("商品来源"),"acquisition");
 await waitFor(()=>expect(state.stages).toHaveBeenLastCalledWith(expect.anything(),prep,store,"all",expect.objectContaining({sourceKind:"acquisition"}),expect.any(AbortSignal)));
});

it("retains confirmed UNKNOWN readback across progress refresh while other items remain pending verification",async()=>{
 const operation="44444444-4444-4444-8444-444444444444",attempt="55555555-5555-4555-8555-555555555555";
 const op={id:operation,input:{preparationId:prep,expectedRevision:1,storeId:store,action:"upload"},count:2,completed:2,status:"completed",execution:"started",createdAt:"2026-10-08T00:00:00Z"};
 const original={sourceId:source,recordId:prep,recordRevision:1,status:"unknown",resultReference:attempt,note:"原请求响应丢失"};
 const other={sourceId:store,recordId:source,recordRevision:1,status:"unknown",resultReference:operation};
 const product={spu_name:"confirmed-spu",skc_list:[{skc_name:"confirmed-skc",sku_list:[{sku_code:"confirmed-sku",supplier_sku:"sku-a"}]}]};
 state.operation.mockResolvedValue(op);state.history.mockResolvedValue({items:[op],total:1});state.items.mockResolvedValue({items:[original,other],total:2});
 state.attempt.mockResolvedValue({recordId:prep,attemptId:attempt,effectKind:"publish",status:"outcome_unknown",message:"请核实原商品"});
 state.write.mockImplementation(async()=>{state.items.mockResolvedValue({items:[{...original,confirmedProduct:product},other],total:2});return {recordId:prep,publishedRecordId:prep,attemptId:attempt,status:"succeeded",currentRecordUploaded:true,product,message:"原上传已核实"}});
 const view=render(<ListingPage initialPreparation={prep} initialStore={store} initialOperation={operation}/>);
 const buttons=await screen.findAllByRole("button",{name:"查看待核实结果"});await userEvent.click(buttons[0]);
 await userEvent.type(await screen.findByLabelText("原商品 SPU"),"confirmed-spu");await userEvent.click(screen.getByRole("button",{name:"从官方查询并核实"}));
 expect(await screen.findByText("原执行 UNKNOWN，已核实成功")).toBeInTheDocument();expect(screen.getByText("SPU：confirmed-spu")).toBeInTheDocument();expect(screen.getAllByRole("button",{name:"查看待核实结果"})).toHaveLength(1);
 view.unmount();render(<ListingPage initialPreparation={prep} initialStore={store} initialOperation={operation}/>);
 expect(await screen.findByText("原执行 UNKNOWN，已核实成功")).toBeInTheDocument();expect(screen.getByText("SPU：confirmed-spu")).toBeInTheDocument();expect(screen.getAllByRole("button",{name:"查看待核实结果"})).toHaveLength(1);expect(state.write).toHaveBeenCalledOnce();
});

it("shows four configuration steps before a batch is selected",async()=>{
 render(<ListingPage initialStage="waiting"/>);
 for(const name of ["1. 选择商品","2. 选择目标店铺","3. 适配规则与智能体","4. 确认提交"]){
  expect(screen.getByRole("heading",{name})).toBeInTheDocument();
 }
 expect(screen.getByRole("button",{name:"选择商品"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"选择商品"}));
 await userEvent.click(await screen.findByRole("button",{name:"选择批次"}));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 await screen.findByRole("button",{name:"更换商品批次"});
 expect(state.write).not.toHaveBeenCalled();
});

it("shows four configuration steps in product/store/rules/confirmation order",async()=>{
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="waiting"/>);
 await screen.findByText("完整批次");
 const titles=screen.getAllByRole("heading",{level:2}).map(v=>v.textContent);
 expect(titles).toContain("2. 选择目标店铺");
 expect(titles).toContain("3. 适配规则与智能体");
 expect(titles).toContain("4. 确认提交");
 expect(screen.queryByRole("tab",{name:/已适配/})).not.toBeInTheDocument();
});

it("allows a read-only user to select a batch without enabling upload commands",async()=>{
 state.context.permissions=["workbench.supply.read"];
 render(<ListingPage initialStage="waiting"/>);
 expect(screen.getByRole("button",{name:"选择商品"})).toBeEnabled();
 await userEvent.click(screen.getByRole("button",{name:"选择商品"}));
 await userEvent.click(await screen.findByRole("button",{name:"选择批次"}));
 expect(await screen.findByRole("button",{name:"更换商品批次"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"预览整批上传"})).toBeDisabled();
 expect(state.write).not.toHaveBeenCalled();
});

it("keeps uploaded records read-only while retaining the original product and verification entry",async()=>{
 state.plan.mockRejectedValue(new Error("uploaded must not mount execution plan"));
 state.stages.mockResolvedValue({items:[{sourceId:source,stage:"uploaded",summary:sourceSummary("原上传商品")}],total:1,batchTotal:1,counts:{all:1,waiting:0,missing:0,ready:0,review:0,uploaded:1}});
 state.detail.mockResolvedValue({source:sourceSummary("原上传商品").source,product:{title:"原上传商品"},images:[]});
 state.target.mockResolvedValue({id:source,source:sourceSummary("原上传商品").source,revision:1,result:{issues:[],ready_for_upload:true}});
 state.publication.mockResolvedValue({sourceId:source,storeId:store,recordId:source,receiptId:prep,product:{spu_name:"original-spu",skc_list:[]}});
 render(<ListingPage initialPreparation={prep} initialStore={store} initialStage="uploaded" initialPlan={prep}/>);
 await screen.findByText("原上传商品");
 expect(state.publication).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"查看发布结果"}));
 await screen.findByText(/original-spu/);
 for(const name of ["查看 / 补全","上传配置","配置所选商品上传","检查进度并继续","停止后续步骤","新建上传计划"])expect(screen.queryByRole("button",{name})).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:"查看商品"})).toBeEnabled();expect(state.write).not.toHaveBeenCalled();
});

it("opens the first SHEIN platform editor from the actual waiting route",async()=>{
 const fixture=sheinImportFixture();
 const detail={...fixture.detail,source:{...fixture.detail.source,id:source,preparationId:prep},product:{...fixture.detail.product,title:"合成首次建档商品"}};
 state.detail.mockResolvedValue(detail);
 state.stages.mockImplementation(async (_scope,_preparation,_store,stage)=>({
  items:stage==="waiting"?[{sourceId:source,stage:"waiting",summary:{source:detail.source,title:detail.product.title}}]:[],
  total:stage==="waiting"?1:0,batchTotal:1,
  counts:{all:1,waiting:1,missing:0,ready:0,review:0,uploaded:0},
 }));
 state.target.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 state.publication.mockResolvedValue({sourceId:source,storeId:store});
 state.rules.mockResolvedValue(fixture.rules);
 state.completion.mockResolvedValue({...fixture.candidate,source:detail.source});
 const page=await ListingStage({
  params:Promise.resolve({stage:"waiting"}),
  searchParams:Promise.resolve({preparation:prep,store}),
 });
 render(page);
 await userEvent.click(await screen.findByRole("button",{name:"查看 / 补全"}));
 const dialog=await screen.findByRole("dialog",{name:"商品资料与平台适配"});
 expect(dialog).toBeVisible();
 expect(await screen.findByLabelText("商品标题内容 1")).toHaveValue("合成首次建档商品");
 await waitFor(()=>expect(state.rules).toHaveBeenCalledWith(
  {userId:"actor-a",organizationId:"org-a"},
  expect.objectContaining({sourceId:source,storeId:store,expectedRevision:0}),
  expect.any(AbortSignal),
 ));
 expect(state.write).not.toHaveBeenCalled();
});
