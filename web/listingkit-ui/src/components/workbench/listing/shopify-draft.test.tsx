import mixedCarousel from "../../../../e2e/fixtures/listing-goal-mixed-carousel.json";
import {imageSetSourcesSchema} from "@/lib/contracts/product-image-set";
import {cleanup, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {afterEach, expect, it, vi} from "vitest";
import {confirmShopifyDraftMedia, previewShopifyDraftMedia, readSupplyPublicationStatus, shopifySupplyRules, supplyInventory} from "@/lib/api/supply-chain";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {inventorySchema, parseSupplyResponse, publicationSchema, type ShopifySupplyTarget, type SupplySourceDetail} from "@/lib/contracts/supply-chain";
import {ShopifyDraftEditor, ShopifyDraftResult} from "./shopify-draft";
import {ShopifyMediaPreviewPanel} from "./shopify-media-preview";
import {shopifyMediaPreviewSchema} from "@/lib/contracts/shopify-media-preview";
import type {ListingCommandState} from "./use-listing-command";

vi.mock("@/lib/api/supply-chain", () => ({
 confirmShopifyDraftMedia: vi.fn(),
 previewShopifyDraftMedia: vi.fn(),
 readSupplyPublicationStatus: vi.fn(),
 shopifySupplyRules: vi.fn(),
 supplyInventory: vi.fn(),
}));
const imagePanel=vi.hoisted(()=>vi.fn());
vi.mock("../acquisition/product-image-set-panel",()=>({ProductImageSetPanel:(props:unknown)=>{imagePanel(props);return null}}));
const approveUploaded = vi.hoisted(() => vi.fn());
vi.mock("@/components/providers/workbench-context-provider", () => ({
 useWorkbenchContext: () => ({user:{id:"user"}, effectiveOrganization:{id:"org"}, permissions:["workbench.supply.manage"]}),
}));
vi.mock("./use-listing-command", () => ({
 useListingCommand: (scope: {userId:string; organizationId:string}, onSaved:(value:unknown, intent:unknown)=>void) => ({
  pending:null, busy:false, error:null, foreign:false, ready:true, verify:vi.fn(),
  execute:(route:string, body:unknown) => {
   approveUploaded(route, body);
   onSaved({}, {...scope, route, command:body});
  },
 }),
}));
afterEach(() => {cleanup(); sessionStorage.clear(); vi.restoreAllMocks(); vi.resetAllMocks()});

const sourceId = "11111111-1111-4111-8111-111111111111";
const storeId = "22222222-2222-4222-8222-222222222222";
const productId = "gid://shopify/Product/12345";
const receipt = {
 sourceId, storeId, receiptId: "receipt-1", observedAt: "2026-11-24T02:00:00Z",
 shopify: {id: productId, status: "DRAFT" as const},
};
const readback = {...receipt, shopifyStatus: receipt.shopify};
const adminUrl = "https://fixture-shop.myshopify.com/admin/products/12345";

it("previews the original draft and six variants with shared color covers", async () => {
 const colors = ["黑色","灰色","白色"];
 const images = colors.flatMap((color, group) => [0,1,2,3].map(position => ({
  id: "fixture-"+group+"-"+position,
  url: "https://fixture-images.test/"+group+"-"+position+".png",
  color, role: position === 0 ? "main" : "gallery", state: "present",
 })));
 const variants = colors.flatMap((_, group) => ["S","M"].map(size => ({
  sku: "FIXTURE-"+group+"-"+size, state: "same",
  currentAssetId: images[group*4]?.id, assetId: images[group*4]?.id,
 })));
 const preview = shopifyMediaPreviewSchema.parse({sourceId,storeId,title:"测试外套",adminUrl,galleryCount:27,images,variants});
 const scope = {organizationId:"org",userId:"user"};
 vi.mocked(previewShopifyDraftMedia).mockResolvedValue(preview);
 render(<ShopifyMediaPreviewPanel scope={scope} sourceId={sourceId} storeId={storeId}
  storeName="开发店" disabled={false} canConfirm initialProduct="12345"/>);
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 expect(await screen.findByText(/已采用图片与 Shopify 图库、变体配图一致/)).toHaveTextContent("图库现有 27 项，工作台已采用 12 张");
 expect(screen.getAllByText("配图一致")).toHaveLength(6);
 expect(screen.queryByRole("button",{name:"确认同步到 Shopify"})).toBeNull();
 expect(screen.getByRole("link",{name:"在 Shopify 后台打开原草稿"})).toHaveAttribute("href",adminUrl);
 expect(previewShopifyDraftMedia).toHaveBeenCalledExactlyOnceWith(scope,{sourceId,storeId,product:"12345"},expect.any(AbortSignal));
});

const mediaScope = {organizationId:"org",userId:"user"};
const trialPreview = shopifyMediaPreviewSchema.parse({
 sourceId,storeId,title:"同步测试草稿",adminUrl,galleryCount:4,confirmationHash:"a".repeat(64),
 images:[{id:"fixture",url:"https://fixture-images.test/cover.png",role:"main",state:"missing"}],
 variants:[{sku:"FIXTURE-S",assetId:"fixture",state:"different"}],
});
const mediaPanel = (product = "12345") => <ShopifyMediaPreviewPanel scope={mediaScope}
 sourceId={sourceId} storeId={storeId} storeName="开发店" disabled={false} canConfirm initialProduct={product}/>;

it("continues the original Shopify operation after a lost response and panel reopen", async () => {
 const submit = vi.mocked(confirmShopifyDraftMedia);
 submit.mockRejectedValueOnce(new SupplyAPIError("OUTCOME_UNKNOWN",503))
  .mockImplementation(async (_scope,_input,key) => ({operationId:key,status:"complete"}));
 vi.mocked(previewShopifyDraftMedia).mockResolvedValueOnce(trialPreview)
  .mockResolvedValue({...trialPreview,confirmationHash:undefined});
 const pane = render(mediaPanel());
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认同步到 Shopify"}));
 await screen.findByText(/上次同步结果待核实/);
 expect(submit).toHaveBeenCalledOnce();
 pane.unmount();

 render(mediaPanel(adminUrl));
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 const resume = await screen.findByRole("button",{name:"继续原同步"});
 expect(submit).toHaveBeenCalledOnce();
 fireEvent.click(resume);
 await screen.findByText("Shopify 草稿的图片已同步。");
 expect(submit.mock.calls[1]?.slice(0,3)).toEqual(submit.mock.calls[0]?.slice(0,3));
 expect(submit.mock.calls[1]?.[1]).toEqual({sourceId,storeId,product:"12345",confirmationHash:"a".repeat(64)});
 fireEvent.click(screen.getByRole("button",{name:"再次核对原同步"}));
 await screen.findByText("Shopify 草稿的图片已同步。");
 expect(submit.mock.calls[2]?.slice(0,3)).toEqual(submit.mock.calls[0]?.slice(0,3));
});

it("does not send when it cannot save the original Shopify operation", async () => {
 vi.mocked(previewShopifyDraftMedia).mockResolvedValue(trialPreview);
 vi.spyOn(Storage.prototype,"setItem").mockImplementation(() => {throw new Error("storage full")});
 render(mediaPanel());
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认同步到 Shopify"}));
 expect(await screen.findByRole("alert")).toHaveTextContent(/无法保存同步记录/);
 expect(confirmShopifyDraftMedia).not.toHaveBeenCalled();
});

it("preserves an expired operation after reopening without offering a new send", async () => {
 const submit = vi.mocked(confirmShopifyDraftMedia);
 submit.mockImplementation(async (_scope,_input,key) => ({operationId:key,status:"expired"}));
 vi.mocked(previewShopifyDraftMedia).mockResolvedValue(trialPreview);
 const pane = render(mediaPanel());
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认同步到 Shopify"}));
 await screen.findByText(/原确认已过期/);
 pane.unmount();
 render(mediaPanel());
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 await screen.findByText(/原确认已过期/);
 expect(screen.queryByRole("button",{name:/同步/})).toBeNull();
 expect(submit).toHaveBeenCalledOnce();
});

it("shows the current permission error and keeps the original request available", async () => {
 const submit = vi.mocked(confirmShopifyDraftMedia);
 submit.mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403))
  .mockImplementation(async (_scope,_input,key) => ({operationId:key,status:"pending"}));
 vi.mocked(previewShopifyDraftMedia).mockResolvedValue(trialPreview);
 render(mediaPanel());
 fireEvent.click(screen.getByRole("button",{name:"预览图片"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认同步到 Shopify"}));
 expect(await screen.findByRole("alert")).toHaveTextContent(/当前没有同步图片的权限/);
 fireEvent.click(screen.getByRole("button",{name:"继续原同步"}));
 await screen.findByText(/Shopify 还在处理图片/);
 expect(submit.mock.calls[1]?.slice(0,3)).toEqual(submit.mock.calls[0]?.slice(0,3));
});

it.each([[undefined,false,undefined],[4,false,undefined],[undefined,true,undefined],[undefined,true,3]] as const)("submits Shopify prices at target revision %s using adoption %s and prior target %s", async (priorRevision, useAdopted, priorTargetRevision) => {
 const adopted = useAdopted ? {version:"2",applyReceiptId:"33333333-3333-4333-8333-333333333333",title:"Reviewed English travel pouch",description:"Approved description"} : undefined;
 vi.mocked(shopifySupplyRules).mockImplementation(async () => ({
  merchant: {store_id: storeId}, shopify: {currency: "USD", priorRevision, productCheck:{priceCount:1}},
 }) as Awaited<ReturnType<typeof shopifySupplyRules>>);
 vi.mocked(supplyInventory).mockResolvedValue({
  scope: {tenant_id: "org", product_key: "fixture", target_platform: "product", source_snapshot_version: adopted?.version ?? "1"},
  assets: [],
 });
 const source: SupplySourceDetail = {
  source: {
   id: sourceId, preparationId: sourceId, collectionItemId: sourceId, collectionRevision: 1,
   source: {productKey: "fixture", publicationId: sourceId, version: "1", kind: "own"},
  },
  adopted,
  product: {title: "Test travel pouch",description:"Original description", variants: [{sku: "SAMPLE"}]},
  images: [],
 };
 const execute = vi.fn<ListingCommandState["execute"]>();
 const command: ListingCommandState = {execute, busy: false, error: null, foreign: false, ready: true,
  pending: null, verify: vi.fn(), retry: vi.fn()};
 render(<ShopifyDraftEditor scope={{organizationId: "org", userId: "user"}} source={source}
  storeId={storeId} storeName="Fixture shop" imagesAvailable={useAdopted} priorTargetRevision={priorTargetRevision} command={command} disabled={false}/>);
 expect(screen.getByText(adopted?"Approved description":"Original description")).toBeInTheDocument();
 if(adopted)expect(screen.queryByText("Original description")).toBeNull();
 if(adopted)expect(imagePanel).toHaveBeenCalledWith(expect.objectContaining({
  kind:"supply",contextId:sourceId,effectiveVersion:adopted.version,applyReceiptId:adopted.applyReceiptId,
 }));
 else expect(imagePanel).not.toHaveBeenCalled();
 expect(screen.getByRole("heading",{name:adopted?.title ?? "Test travel pouch"})).toBeInTheDocument();
 expect(await screen.findByText("请补充售价（USD）：SAMPLE。")).toBeInTheDocument();
 expect(screen.getByRole("button", {name: "保存待上传资料"})).toBeDisabled();
 fireEvent.change(await screen.findByRole("textbox", {name: "SAMPLE"}), {target: {value: "12.50"}});
 expect(screen.queryByText("请补充售价（USD）：SAMPLE。")).toBeNull();
 fireEvent.click(screen.getByRole("button", {name: "保存待上传资料"}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target", {
  sourceId, storeId, expectedRevision: priorTargetRevision ?? priorRevision ?? 0, effectiveVersion: adopted?.version ?? "1",
  ...(adopted ? {applyReceiptId:adopted.applyReceiptId} : {}),
  shopify: {currency: "USD", prices: ["12.50"], imageIds: []},
 });
});

it("requires an explicit location and keeps declared zero separate from missing stock", async () => {
 const source:SupplySourceDetail={source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,
  source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Slippers",variants:[{sku:"S",source_id:"one"},{sku:"M",source_id:"two"}]},images:[]};
 const location={id:"gid://shopify/Location/7",name:"Main",city:"Paris",hash:"a".repeat(64)};
 vi.mocked(shopifySupplyRules).mockImplementation(async (_,inbound)=>({merchant:{store_id:storeId},
  shopify:{currency:"USD",productCheck:{priceCount:2},...(Object.hasOwn(inbound.shopify,"inventoryLocations")?
   {locations:[location],stock:[{sourceId:"two",sku:"M"},{sourceId:"one",sku:"S",declared:0}]}:{})}} as Awaited<ReturnType<typeof shopifySupplyRules>>));
 vi.mocked(supplyInventory).mockResolvedValue({scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"},assets:[]});
 const execute=vi.fn<ListingCommandState["execute"]>();
 render(<ShopifyDraftEditor chat scope={mediaScope} source={source} storeId={storeId} storeName="Fixture shop" command={{execute,busy:false}} disabled={false}/>);
 for(const name of ["S","M"]) fireEvent.change(await screen.findByRole("textbox",{name}),{target:{value:"9.90"}});
 expect(shopifySupplyRules).toHaveBeenCalledOnce();
 fireEvent.click(screen.getByRole("checkbox",{name:/设置首次库存/}));
 const select=await screen.findByRole("combobox",{name:"库存地点"});
 expect(select).toHaveValue("");
 expect(screen.getByRole("textbox",{name:"S 首次库存"})).toHaveValue("0");
 const missing=screen.getByRole("textbox",{name:"M 首次库存"});
 expect(missing).toHaveValue("");
 fireEvent.change(select,{target:{value:location.id}});
 const save=screen.getByRole("button",{name:/保存.*库存/});
 expect(save).toBeDisabled();
 fireEvent.change(missing,{target:{value:"3.5"}});
 expect(save).toBeDisabled();
 fireEvent.change(missing,{target:{value:"33"}});
 fireEvent.click(save);
 expect(execute).toHaveBeenCalledWith("save-target",expect.objectContaining({shopify:expect.objectContaining({
  initialInventory:{version:1,locationId:location.id,locationHash:location.hash,rows:expect.arrayContaining([{sourceId:"two",quantity:33},{sourceId:"one",quantity:0}])}})}));
});

function stockEditor(){
 const source:SupplySourceDetail={source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,
  source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Slippers",variants:[{sku:"S",source_id:"one"}]},images:[]};
 const location={id:"gid://shopify/Location/7",name:"Toronto",hash:"a".repeat(64)};
 const merchant:ShopifySupplyTarget["merchant"]={organization_id:"org",store_id:storeId,platform:"shopify",site:"shopify",
  store_version:1,connection_revision:1,application_revision:"1",application_id:"demo",application_type:"",
  supplier_identity_hash:location.hash,service_expires_at:"2027-01-01T00:00:00Z",shopify:{shopKey:storeId,currency:"USD"}};
 const rules=(locations:typeof location[])=>({merchant,
  shopify:{currency:"USD",productCheck:{priceCount:1},locations,stock:[{sourceId:"one",sku:"S",declared:0}]}
 } as Awaited<ReturnType<typeof shopifySupplyRules>>);
 vi.mocked(supplyInventory).mockResolvedValue({scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"},assets:[]});
 const execute=vi.fn<ListingCommandState["execute"]>();
 const existing:ShopifySupplyTarget={id:sourceId,targetId:sourceId,revision:2,source:source.source,merchant,effectiveVersion:"1",
  productHash:location.hash,inventoryHash:location.hash,rulesHash:location.hash,createdAt:"2026-12-01T00:00:00Z",
  shopify:{title:"Slippers",currency:"USD",variants:[{sku:"S",price:"9.90"}],initialInventory:{
   version:1,location:{id:location.id,name:location.name},rows:[{sourceId:"one",sku:"S",quantity:34}]}},
  input:{sourceId,storeId,effectiveVersion:"1",expectedRevision:1,shopify:{currency:"USD",prices:["9.90"],imageIds:[],initialInventory:{
   version:1,locationId:location.id,locationHash:location.hash,rows:[{sourceId:"one",quantity:34}]}}}};
 const editor=(rulesRevision=0)=><ShopifyDraftEditor chat scope={mediaScope} source={source} storeId={storeId}
  storeName="Fixture shop" command={{execute,busy:false}} existing={existing} disabled={false} rulesRevision={rulesRevision}/>;
 return {location,rules,execute,editor,existing,source};
}

it("keeps a price-only preview independent of location permission",async()=>{
 const {existing,source,rules}=stockEditor();
 vi.mocked(shopifySupplyRules).mockResolvedValue(rules([]));
 render(<ShopifyDraftEditor scope={mediaScope} source={source} storeId={storeId}
  storeName="Fixture shop" existing={existing} disabled={false} previewOnly/>);
 expect(await screen.findByRole("textbox",{name:"S"})).toHaveValue("9.90");
 expect(vi.mocked(shopifySupplyRules).mock.calls[0][1].shopify).not.toHaveProperty("inventoryLocations");
});

it("shows the saved location only with a fresh match and respects an explicit clear",async()=>{
 const {location,rules,execute,editor}=stockEditor();
 vi.mocked(shopifySupplyRules).mockResolvedValue(rules([{...location,id:location.id+"1"},location]));
 const pane=render(editor());
 const select=await screen.findByRole("combobox",{name:"库存地点"});
 expect(select).toHaveValue(location.id);
 expect(screen.getByRole("textbox",{name:"S 首次库存"})).toHaveValue("34");
 expect(screen.getByText(/配送/)).toBeVisible();
 const save=screen.getByRole("button",{name:/保存.*库存/});
 expect(save).toBeEnabled();
 fireEvent.change(select,{target:{value:""}});
 expect(select).toHaveValue("");
 expect(save).toBeDisabled();
 vi.mocked(shopifySupplyRules).mockResolvedValue(rules([{...location,hash:"b".repeat(64)}]));
 pane.rerender(editor(1));
 expect(await screen.findByRole("combobox",{name:"库存地点"})).toHaveValue("");
 expect(screen.getByText(/重新选择/)).toBeVisible();
 expect(save).toBeDisabled();
 expect(execute).not.toHaveBeenCalled();
});

it("offers one read-only retry for a combined lookup failure, distinct from an empty list",async()=>{
 const {location,rules,execute,editor}=stockEditor();
 vi.mocked(shopifySupplyRules).mockRejectedValueOnce(new Error("unavailable")).mockResolvedValueOnce(rules([])).mockResolvedValue(rules([location]));
 render(editor());
 const alert=await screen.findByRole("alert");
 expect(alert).toHaveTextContent(/地点/);
 expect(alert).not.toHaveTextContent(/无法读取店铺币种/);
 const retry=()=>screen.getByRole("button",{name:/重新读取/});
 fireEvent.click(retry());
 expect(await screen.findByText(/没有可选/)).toBeVisible();
 expect(screen.getByRole("button",{name:/保存.*库存/})).toBeDisabled();
 fireEvent.click(retry());
 expect(await screen.findByRole("combobox",{name:"库存地点"})).toHaveValue(location.id);
 expect(execute).not.toHaveBeenCalled();
});

it("refreshes the store currency without losing prices or submitting again", async () => {
 const source: SupplySourceDetail = {
  source: {id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,
   source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Travel pouch",variants:[{sku:"SAMPLE"}]},images:[],
 };
 const rules = (currency:string) => ({
  merchant:{store_id:storeId},shopify:{currency,productCheck:{priceCount:1}},
 }) as Awaited<ReturnType<typeof shopifySupplyRules>>;
 vi.mocked(shopifySupplyRules).mockResolvedValueOnce(rules("USD")).mockResolvedValueOnce(rules("CAD"));
 vi.mocked(supplyInventory).mockResolvedValue({
  scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"},assets:[],
 });
 const execute = vi.fn<ListingCommandState["execute"]>();
 const editor = (rulesRevision:number) => <ShopifyDraftEditor chat scope={mediaScope} source={source}
  storeId={storeId} storeName="Fixture shop" command={{execute,busy:false}} disabled={false} rulesRevision={rulesRevision}/>;
 const pane = render(editor(0));
 fireEvent.change(await screen.findByRole("textbox",{name:"SAMPLE"}),{target:{value:"12.50"}});
 pane.rerender(editor(1));
 expect(screen.getByRole("button",{name:"保存价格和图片"})).toBeDisabled();
 expect(await screen.findByRole("group",{name:"确认售价（CAD）"})).toBeVisible();
 expect(screen.getByRole("textbox",{name:"SAMPLE"})).toHaveValue("12.50");
 expect(execute).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target",expect.objectContaining({
  shopify:expect.objectContaining({currency:"CAD",prices:["12.50"]}),
 }));
});

it("shows the Shopify admin link after verifying the product", async () => {
 vi.mocked(readSupplyPublicationStatus).mockResolvedValue(publicationSchema.parse({...readback, shopifyAdminUrl: adminUrl}));
 render(<ShopifyDraftResult scope={{organizationId: "org", userId: "user"}} sourceId={sourceId} storeId={storeId} publication={receipt}/>);
 expect(screen.queryByRole("link", {name: "在 Shopify 后台打开商品"})).toBeNull();
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 await waitFor(() => expect(screen.getByRole("link", {name: "在 Shopify 后台打开商品"})).toHaveAttribute("href", adminUrl));
 expect(screen.getByText("商品编号 12345")).toBeTruthy();
});

it.each([true,false])("saves ordered images and maps the twelfth to a variant (chat=%s)", async chat => {
 const saveName = chat ? "保存价格和图片" : "保存待上传资料";
 vi.mocked(shopifySupplyRules).mockResolvedValue({
  merchant: {store_id: storeId}, shopify: {currency: "USD", productCheck:{priceCount:1}},
 } as Awaited<ReturnType<typeof shopifySupplyRules>>);
 const images = Array.from({length: 13}, (_, index) => ({
  id: `fixture-${index + 1}`, role: "gallery" as const, url: `https://fixture-images.test/${index + 1}.png`,
 }));
 vi.mocked(supplyInventory).mockResolvedValue({
  scope: {tenant_id: "org", product_key: "fixture", target_platform: "product", source_snapshot_version: "1"},
  assets: images,
 });
 const source: SupplySourceDetail = {
  source: {id: sourceId, preparationId: sourceId, collectionItemId: sourceId, collectionRevision: 1,
   source: {productKey: "fixture", publicationId: sourceId, version: "1", kind: "own"}},
  product: {title: "Test coat", variants: [{sku: "SAMPLE"}]}, images: [],
 };
 const execute = vi.fn<ListingCommandState["execute"]>();
 const command: ListingCommandState = {execute, busy: false, error: null, foreign: false, ready: true,
  pending: null, verify: vi.fn(), retry: vi.fn()};
 render(<ShopifyDraftEditor chat={chat} scope={mediaScope} source={source} storeId={storeId} storeName="开发店" command={command} disabled={false}/>);
 await screen.findByRole("checkbox", {name: "选择图片 12"});
 for (let index = 1; index <= 12; index++) fireEvent.click(screen.getByRole("checkbox", {name: `选择图片 ${index}`}));
 expect(screen.getByRole("checkbox", {name: "选择图片 13"})).toBeDisabled();
 expect(await screen.findByText("请补充售价（USD）：SAMPLE。")).toBeInTheDocument();
 expect(screen.getByRole("button", {name: saveName})).toBeDisabled();
 fireEvent.change(await screen.findByRole("textbox", {name: "SAMPLE"}), {target: {value: "12.50"}});
 expect(screen.queryByText("请补充售价（USD）：SAMPLE。")).toBeNull();
 if(chat) fireEvent.click(screen.getByRole("radio",{name:"图片 12"}));
 else fireEvent.change(screen.getByRole("combobox", {name: "SAMPLE"}), {target: {value: "fixture-12"}});
 fireEvent.click(screen.getByRole("button", {name: saveName}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target", {
  sourceId, storeId, expectedRevision: 0, effectiveVersion: "1",
  shopify: {currency: "USD", prices: ["12.50"], imageIds: images.slice(0, 12).map(image => image.id), variantImageIds: ["fixture-12"]},
 });
});

it("keeps the creation receipt visible until Shopify gallery verification succeeds", async () => {
 vi.mocked(readSupplyPublicationStatus)
  .mockResolvedValueOnce(publicationSchema.parse({...readback, shopifyMediaCheck: {status: "unverified"}}))
  .mockResolvedValueOnce(publicationSchema.parse({...readback, shopifyMediaCheck: {status: "verified", imageCount: 12, variants: 6}}));
 render(<ShopifyDraftResult scope={mediaScope} sourceId={sourceId} storeId={storeId} publication={receipt}/>);
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 await screen.findByText("草稿已创建，图片顺序或规格配图待核对。");
 expect(screen.getByText("商品编号 12345")).toBeTruthy();
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 await screen.findByText("已核对 12 张图片的顺序和 6 个规格的配图。");
});

it("clears a previously shown Shopify receipt when the server says it is no longer visible", async () => {
 vi.mocked(readSupplyPublicationStatus).mockRejectedValue(new SupplyAPIError("NOT_FOUND", 404));
 render(<ShopifyDraftResult scope={{organizationId: "org", userId: "user"}} sourceId={sourceId}
  storeId={storeId} publication={receipt}/>);
 expect(screen.getByText("商品编号 12345")).toBeTruthy();
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 expect(await screen.findByText("暂时没有可查看的 Shopify 结果。")).toBeTruthy();
 expect(screen.queryByText("商品编号 12345")).toBeNull();
});

it("rejects an admin link from an unverified readback or for a different product", () => {
 expect(publicationSchema.safeParse({...receipt, shopifyAdminUrl: adminUrl}).success).toBe(false);
 for (const href of [
  "https://fixture-shop.myshopify.com/admin/products/123456",
  "https://fixture-shop.myshopify.com.evil.example/admin/products/12345",
  "https://fixture-shop.myshopify.com@evil.example/admin/products/12345",
  "https://fixture-shop.myshopify.com/admin/products/12345?next=elsewhere",
 ]) {
  expect(publicationSchema.safeParse({...readback, shopifyAdminUrl: href}).success).toBe(false);
 }
});


it("removes the old admin link after a failed recheck and keeps the receipt", async () => {
 const read = vi.mocked(readSupplyPublicationStatus);
 read.mockResolvedValueOnce(publicationSchema.parse({...readback, shopifyAdminUrl: adminUrl}));
 read.mockRejectedValueOnce(new Error("authorization changed"));
 render(<ShopifyDraftResult scope={{organizationId: "org", userId: "user"}} sourceId={sourceId} storeId={storeId} publication={receipt}/>);
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 await screen.findByRole("link", {name: "在 Shopify 后台打开商品"});
 fireEvent.click(screen.getByRole("button", {name: "查看 Shopify 结果"}));
 await screen.findByRole("status");
 expect(screen.queryByRole("link", {name: "在 Shopify 后台打开商品"})).toBeNull();
 expect(screen.getByText("商品编号 12345")).toBeTruthy();
});

it("adopts a saved upload and refreshes the same version before selecting it for Shopify", async () => {
 const applyReceiptId = "33333333-3333-4333-8333-333333333333";
 const source:SupplySourceDetail = {
  source:{id:sourceId, preparationId:sourceId, collectionItemId:sourceId, collectionRevision:1,
   source:{productKey:"fixture", publicationId:sourceId, version:"1", kind:"own"}},
  adopted:{version:"2", title:"Reviewed tray", applyReceiptId},
  product:{title:"Tray", variants:[{sku:"INK"}]},
  images:[
   {id:sourceId, url:"https://localhost:36520/source-media-assets/source-media-trial/product-source/fixture", width:16, height:20, uploaded:true},
   {id:storeId, url:"https://untrusted.example/photo.jpg",width:16,height:20},
  ],
 };
 const inventoryScope = {tenant_id:"org",product_key:"fixture",target_platform:"product" as const,source_snapshot_version:"2"};
 vi.mocked(supplyInventory).mockResolvedValueOnce({scope:inventoryScope,assets:[]}).mockResolvedValue({
  scope:inventoryScope, assets:[{id:"approved-ink",role:"gallery",url:source.images[0].url}],
 });
 vi.mocked(shopifySupplyRules).mockResolvedValue({merchant:{store_id:storeId},shopify:{currency:"USD",productCheck:{priceCount:1}}} as Awaited<ReturnType<typeof shopifySupplyRules>>);
 const execute = vi.fn<ListingCommandState["execute"]>();
 const command:ListingCommandState = {execute,busy:false,error:null,foreign:false,ready:true,pending:null,verify:vi.fn(),retry:vi.fn()};
 render(<ShopifyDraftEditor scope={mediaScope} source={source} storeId={storeId} storeName="开发店" command={command} disabled={false}/>);
 const image = await screen.findByRole("checkbox",{name:"使用来源图 1"});
 expect(screen.queryByRole("checkbox",{name:"使用来源图 2"})).toBeNull();
 expect(screen.getByRole("button",{name:"确认采用所选图片"})).toBeDisabled();
 fireEvent.click(image);
 fireEvent.click(screen.getByRole("button",{name:"确认采用所选图片"}));
 const selection = {itemId:sourceId, originalPublicationId:sourceId, originalSnapshotVersion:"1", effectiveCatalogVersion:"2", applyReceiptId, targetPlatform:"product"};
 expect(approveUploaded).toHaveBeenCalledExactlyOnceWith("approve",{selection,uploadedOriginals:true,images:[{id:sourceId,role:"gallery"}],approved:[]});
 fireEvent.click(await screen.findByRole("checkbox",{name:"选择图片 1"}));
 expect(supplyInventory).toHaveBeenLastCalledWith(mediaScope,selection,expect.any(AbortSignal));
 expect(screen.queryByRole("button",{name:"确认采用所选图片"})).toBeNull();
 expect(execute).not.toHaveBeenCalled();
});
it("reloads the same product version when the general recovery confirms adoption", async () => {
 const source:SupplySourceDetail = {
  source:{id:sourceId, preparationId:sourceId, collectionItemId:sourceId, collectionRevision:1,
   source:{productKey:"fixture", publicationId:sourceId, version:"1", kind:"own"}},
  product:{title:"Tray", variants:[{sku:"INK"}]},
  images:[],
 };
 const scope = {tenant_id:"org",product_key:"fixture",target_platform:"product" as const,source_snapshot_version:"1"};
 vi.mocked(supplyInventory).mockResolvedValueOnce({scope,assets:[]}).mockResolvedValueOnce({
  scope,assets:[{id:"confirmed",role:"gallery",url:"https://fixture-images.test/confirmed.png"}],
 });
 vi.mocked(shopifySupplyRules).mockResolvedValue({merchant:{store_id:storeId},shopify:{currency:"USD",productCheck:{priceCount:1}}} as Awaited<ReturnType<typeof shopifySupplyRules>>);
 const command:ListingCommandState={execute:vi.fn(),busy:false,error:null,foreign:false,ready:true,pending:null,verify:vi.fn(),retry:vi.fn()};
 const editor=(inventoryRevision:number)=><ShopifyDraftEditor scope={mediaScope} source={source}
  storeId={storeId} storeName="开发店" command={command} disabled={false} inventoryRevision={inventoryRevision}/>;
 const {rerender}=render(editor(0));
 await waitFor(()=>expect(supplyInventory).toHaveBeenCalledTimes(1));
 expect(screen.queryByRole("checkbox",{name:"选择图片 1"})).not.toBeInTheDocument();
 rerender(editor(1));
 expect(await screen.findByRole("checkbox",{name:"选择图片 1"})).toBeEnabled();
 expect(supplyInventory).toHaveBeenCalledTimes(2);
 expect(supplyInventory).toHaveBeenLastCalledWith(mediaScope,{
  itemId:sourceId,originalPublicationId:sourceId,originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"product",
 },expect.any(AbortSignal));
 expect(command.execute).not.toHaveBeenCalled();
});


it("shows the missing option from the authorized product instead of asking for generic product facts", async () => {
 const source: SupplySourceDetail = {
  source: {
   id: sourceId, preparationId: sourceId, collectionItemId: sourceId, collectionRevision: 1,
   source: {productKey: "fixture", publicationId: sourceId, version: "1", kind: "own"},
  },
  product: {title: "Travel mug", variants: [{sku: "black-m"}, {sku: "white-m"}]},
  images: [],
 };
 vi.mocked(shopifySupplyRules).mockResolvedValue({
  merchant: {store_id: storeId},
  shopify: {currency:"USD", productCheck:{priceCount:2,problem:{field:"variantOptionMissing",variant:2,option:"Size"}}},
 } as Awaited<ReturnType<typeof shopifySupplyRules>>);
 vi.mocked(supplyInventory).mockResolvedValue({
  scope: {tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"}, assets:[],
 });
 const command = {execute:vi.fn<ListingCommandState["execute"]>(),busy:false};
 render(<ShopifyDraftEditor scope={{organizationId:"org",userId:"user"}} source={source}
  storeId={storeId} storeName="Fixture shop" command={command} disabled={false}/>);
 expect(await screen.findByText("white-m：请补充「Size」。")).toBeInTheDocument();
 expect(screen.getByRole("button",{name:"保存待上传资料"})).toBeDisabled();
 expect(command.execute).not.toHaveBeenCalled();
});

it.each(["different currency","ambiguous image","manual","wrong order","different SKU"])("keeps the reviewed gallery editable and blocks implicit no-image submits for %s",async reason=>{
 const url="https://cdn.example.org/item.jpg";
 const source:SupplySourceDetail={
  source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Slippers",variants:[{sku:"A",price:{amount:9.9,currency:"USD"}}]},
  images:[{id:sourceId,url,width:16,height:20,uploaded:true}],
 };
 const reviewed={images:[reason==="wrong order"?url+"2":url],auto:reason!=="manual",variants:[{
  sku:reason==="different SKU"?"B":"A",price:"9.90",currency:reason==="different currency"?"EUR":"USD",
  images:reason==="ambiguous image"?[url,url+"2"]:[url],
 }]};
 vi.mocked(supplyInventory).mockResolvedValue({scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"},assets:[]});
 vi.mocked(shopifySupplyRules).mockResolvedValue({merchant:{store_id:storeId},shopify:{currency:"USD",productCheck:{priceCount:1}}} as Awaited<ReturnType<typeof shopifySupplyRules>>);
 const execute=vi.fn(),takeApproval=vi.fn(()=>true);
 render(<ShopifyDraftEditor chat scope={mediaScope} source={source} storeId={storeId} storeName="开发店" command={{execute,busy:false}}
   reviewed={reviewed} takeApproval={takeApproval} disabled={false}/>);
 await screen.findByRole("region",{name:"采用已上传原图"});
 const input=await screen.findByDisplayValue("9.90");
 fireEvent.submit(input.closest("form")!);
 expect(takeApproval).not.toHaveBeenCalled();
 expect(approveUploaded).not.toHaveBeenCalled();
 expect(execute).not.toHaveBeenCalled();
});


function chatGallery(count=8) {
 const originalURLs=[1,2,3].map(n=>"https://fixture-images.test/real-"+n+".jpg");
 const urls=[originalURLs[1],originalURLs[2],...Array.from({length:count-3},(_,i)=>"https://fixture-images.test/scene-"+i+".jpg"),originalURLs[0]];
 const source:SupplySourceDetail={
  source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,
   source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Slippers",variants:[{sku:"S",price:{amount:9.9,currency:"USD"}}]},
  images:originalURLs.map((url,i)=>({id:String(i),url,width:16,height:20,uploaded:true})),
 };
 const assets=urls.map((url,i)=>({id:"photo-"+(i+1),role:i===count-1?"main":"gallery",url,
  presentation:{group:"carousel",order:i+1} as {group:string;order:number;color?:string;variant_id?:string}}));
 const projection={contextKind:"own_product",contextId:sourceId,manualReplacementAvailable:false,originals:[],evidence:{},
  source:{ContextKind:"own_product",OperationID:sourceId,ProductID:"fixture",OriginalPublicationID:sourceId,OriginalVersion:"1",EffectiveVersion:"1"},
  selectedGallery:urls.map(url=>({url,generated:!originalURLs.includes(url)}))};
 const read=vi.spyOn(globalThis,"fetch").mockImplementation(async()=>Response.json(projection));
 const merchant:ShopifySupplyTarget["merchant"]={organization_id:"org",store_id:storeId,platform:"shopify",site:"shopify",
  store_version:1,connection_revision:1,application_revision:"1",application_id:"demo",application_type:"",
  supplier_identity_hash:"a".repeat(64),service_expires_at:"2027-01-01T00:00:00Z",shopify:{shopKey:storeId,currency:"USD"}};
 const execute=vi.fn();
 function open({existing,priorRevision,requiredMainImageId,chat=true}:{existing?:ShopifySupplyTarget;priorRevision?:number;requiredMainImageId?:string;chat?:boolean}={}){
  vi.mocked(shopifySupplyRules).mockResolvedValue({merchant,shopify:{currency:"USD",priorRevision,productCheck:{priceCount:1}}} as Awaited<ReturnType<typeof shopifySupplyRules>>);
  vi.mocked(supplyInventory).mockResolvedValue(inventorySchema.parse({
   scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:source.adopted?.version??"1"},
   assets:[...assets].reverse(),
  }));
  return render(<ShopifyDraftEditor chat={chat} scope={mediaScope} source={source} storeId={storeId} storeName="开发店"
   existing={existing} requiredMainImageId={requiredMainImageId} priorTargetRevision={requiredMainImageId?2:undefined} command={{execute,busy:false}} disabled={false}/>);
 }
 return {open,assets,projection,source,merchant,execute,read};
}

it.each([3,8,12])("preselects the complete confirmed own carousel in Chat presentation order (%i photos)",async count=>{
 const {open,assets,execute,read}=chatGallery(count);
 open();
 const boxes=await screen.findAllByRole("checkbox",{name:/选择图片/});
 expect(boxes.filter(box=>(box as HTMLInputElement).checked)).toHaveLength(count);
 expect(read).toHaveBeenCalledTimes(1);
 expect(execute).not.toHaveBeenCalled();
 expect(screen.getByText(/已带入自有商品的.*张图片/)).toBeVisible();
 expect(screen.getByText("主图").closest("label")!.querySelector("img")).toHaveAttribute("src",assets[0].url);
 fireEvent.click(screen.getByRole("radio",{name:"图片 2"}));
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target",{sourceId,storeId,expectedRevision:0,effectiveVersion:"1",
  shopify:{currency:"USD",prices:["9.90"],imageIds:assets.map(a=>a.id),variantImageIds:[assets[1].id]}});
});

it.each(["current","old receipt","old version","different order","variant"])("requires the adopted product's own gallery before bulk selection (%s)",async reason=>{
 const {open,source,projection,assets,read,execute}=chatGallery();
 source.adopted={version:"2",applyReceiptId:storeId,title:"Reviewed tray"};
 projection.source.EffectiveVersion=reason==="old version"?"1":"2";
 Object.assign(projection.source,{ApplyReceiptID:reason==="old receipt"?sourceId:storeId});
 if(reason==="different order")projection.selectedGallery.reverse();
 if(reason==="variant")assets[0].presentation.variant_id="A";
 open();
 await screen.findByRole("checkbox",{name:"选择图片 1"});
 expect(screen.queryAllByRole("checkbox",{name:/选择图片/,checked:true})).toHaveLength(0);
 expect(supplyInventory).toHaveBeenCalledWith(mediaScope,expect.objectContaining({effectiveCatalogVersion:"2",applyReceiptId:storeId}),expect.any(AbortSignal));
 if(reason!=="current"){
  expect(screen.queryByRole("button",{name:/使用已采用套图/})).toBeNull();
  expect(screen.getByText(/未自动选图/)).toBeVisible();
  expect(execute).not.toHaveBeenCalled();
  return;
 }
 expect(read).toHaveBeenCalledWith(expect.stringContaining("effectiveCatalogVersion=2&applyReceiptId="+storeId),expect.anything());
 fireEvent.click(screen.getByRole("button",{name:/使用已采用套图/}));
 expect(screen.getByText("主图").closest("label")!.querySelector("img")).toHaveAttribute("src",assets[0].url);
 fireEvent.click(screen.getByRole("radio",{name:"图片 2"}));
 expect(execute).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target",expect.objectContaining({
  effectiveVersion:"2",applyReceiptId:storeId,
  shopify:expect.objectContaining({imageIds:assets.map(a=>a.id),variantImageIds:[assets[1].id]}),
 }));
});

it("keeps manual deselection and SKU mapping ahead of the default Chat gallery",async()=>{
 const {open,assets,execute}=chatGallery();
 open();
 await screen.findByText(/已带入自有商品的.*张图片/);
 fireEvent.click(screen.getByRole("radio",{name:"图片 2"}));
 fireEvent.click(screen.getByText("主图").closest("label")!.querySelector("input")!);
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute.mock.calls[0][1].shopify).toEqual({currency:"USD",prices:["9.90"],imageIds:assets.slice(1).map(a=>a.id),variantImageIds:[assets[1].id]});
});

it.each(["wrong publication","wrong version","missing","different order","variant","color","detail","duplicate position","duplicate ID","duplicate URL","insecure","design","too many","read denied"])("does not silently use part of a Chat carousel on %s",async reason=>{
 const {assets,projection,open,read,execute}=chatGallery(reason==="too many"?13:8);
 if(reason==="wrong publication")projection.source.OriginalPublicationID=storeId;
 if(reason==="wrong version")projection.source.EffectiveVersion="2";
 if(reason==="missing")projection.selectedGallery.pop();
 if(reason==="different order")projection.selectedGallery.reverse();
 if(reason==="variant")assets[2].presentation.variant_id="M";
 if(reason==="color")assets[2].presentation.color="Blue";
 if(reason==="detail")assets[2].presentation.group="detail";
 if(reason==="duplicate position")assets[2].presentation.order=1;
 if(reason==="duplicate ID")assets[2].id=assets[0].id;
 if(reason==="duplicate URL")projection.selectedGallery[2].url=assets[2].url=assets[0].url;
 if(reason==="insecure")assets[2].url="http://fixture-images.test/scene.jpg";
 if(reason==="design")assets[2].role="design";
 if(reason==="read denied")read.mockResolvedValue(Response.json({}, {status:403}));
 open();
 await screen.findAllByRole("checkbox",{name:/选择图片/});
 expect(screen.queryAllByRole("checkbox",{name:/选择图片/,checked:true})).toHaveLength(0);
 expect(screen.getByText(/未自动选图/)).toBeVisible();
 expect(execute).not.toHaveBeenCalled();
});

it("does not infer upload order for a reordered original-only carousel missing its selection record",async()=>{
 const {open,projection,assets,execute}=chatGallery(3);
 assets.forEach(a=>{a.role="gallery"});
 Reflect.deleteProperty(projection,"selectedGallery");
 open();
 await screen.findAllByRole("checkbox",{name:/选择图片/});
 expect(screen.queryAllByRole("checkbox",{name:/选择图片/,checked:true})).toHaveLength(0);
 expect(screen.getByText(/未自动选图/)).toBeVisible();
 expect(execute).not.toHaveBeenCalled();
});

it("honors a separately chosen main for ordinary uploaded originals without an own gallery",async()=>{
 const {open,projection,execute,assets}=chatGallery(3);
 Reflect.deleteProperty(projection,"selectedGallery");
 open();
 await screen.findByText(/张采用的原图/);
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute.mock.calls[0][1].shopify.imageIds).toEqual([assets[2].id,assets[0].id,assets[1].id]);
});

it.each(["saved","prior","required","outside Chat"])("preserves %s image selection instead of applying carousel defaults",async mode=>{
 const {open,assets,merchant,source,execute}=chatGallery();
 const existing:ShopifySupplyTarget={id:sourceId,targetId:sourceId,revision:2,source:source.source,merchant,effectiveVersion:"1",
  productHash:"a".repeat(64),inventoryHash:"a".repeat(64),rulesHash:"a".repeat(64),createdAt:"2026-12-01T00:00:00Z",
  shopify:{title:"Slippers",currency:"USD",variants:[{sku:"S",price:"9.90"}]},
  input:{sourceId,storeId,effectiveVersion:"1",expectedRevision:1,shopify:{currency:"USD",prices:["9.90"],imageIds:[assets[3].id]}}};
 open({chat:mode!=="outside Chat",existing:mode==="saved"?existing:undefined,priorRevision:mode==="prior"?2:undefined,requiredMainImageId:mode==="required"?assets[4].id:undefined});
 await screen.findByRole("textbox");
 await screen.findAllByRole("checkbox",{name:/选择图片/});
 if(mode==="required")expect(screen.getByRole("textbox")).toHaveValue("9.90");
 const checked=screen.queryAllByRole("checkbox",{name:/选择图片/,checked:true});
 expect(checked.map(box=>box.closest("label")!.querySelector("img")!.getAttribute("src"))).toEqual(mode==="saved"?[assets[3].url]:mode==="required"?[assets[4].url]:[]);
 expect(execute).not.toHaveBeenCalled();
});

it("prepares matching own prices and approved originals for Chat without sending or overwriting changes",async()=>{
 const url="https://cdn.example.org/item.jpg";
 const source:SupplySourceDetail={
  source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
  product:{title:"Slippers",variants:[{sku:"A",price:{amount:9.9,currency:"USD"}},{sku:"B",price:{amount:12,currency:"EUR"}}]},
  images:[{id:sourceId,url,width:16,height:20,uploaded:true}],
 };
 vi.mocked(supplyInventory).mockResolvedValue({scope:{tenant_id:"org",product_key:"fixture",target_platform:"product",source_snapshot_version:"1"},assets:[{id:"approved",role:"gallery",url},{id:"other",role:"main",url:url+"2"}]});
 vi.mocked(shopifySupplyRules).mockResolvedValue({merchant:{store_id:storeId},shopify:{currency:"USD",productCheck:{priceCount:2}}} as Awaited<ReturnType<typeof shopifySupplyRules>>);
 const execute=vi.fn();
 const editor=<ShopifyDraftEditor chat scope={mediaScope} source={source} storeId={storeId} storeName="开发店" command={{execute,busy:false}} disabled={false}/>;
 const page=render(editor);
 const fields=await screen.findAllByRole("textbox");
 expect(Number((fields[0] as HTMLInputElement).value)).toBe(9.9);
 expect(fields[1]).toHaveValue("");
 const main=await screen.findByRole("checkbox",{name:"选择图片 1"});
 expect(main).toBeChecked();
 expect(screen.getByRole("checkbox",{name:"选择图片 2"})).not.toBeChecked();
 fireEvent.click(main);
 fireEvent.change(fields[0],{target:{value:"11.25"}});
 page.rerender(editor);
 expect(fields[0]).toHaveValue("11.25");
 expect(main).not.toBeChecked();
 expect(execute).not.toHaveBeenCalled();
});

it("requires a decision for a new Chat target with declared stock, including zero, before reading locations",async()=>{
 const {open,source,execute}=chatGallery();
 Object.assign(source.product.variants![0],{stock:0,own_stock_declared:true,source_id:"one"});
 open();
 const save=await screen.findByRole("button",{name:"保存价格和图片"});
 const skip=screen.getByRole("radio",{name:"本次不设置库存"});
 expect(skip).not.toBeChecked();
 expect(screen.getByRole("radio",{name:/选择发货地点/})).not.toBeChecked();
 expect(save).toBeDisabled();
 fireEvent.click(skip);
 await waitFor(()=>expect(save).toBeEnabled());
 expect(shopifySupplyRules).toHaveBeenCalledOnce();
 expect(vi.mocked(shopifySupplyRules).mock.calls[0][1].shopify).not.toHaveProperty("inventoryLocations");
 fireEvent.click(save);
 expect(execute).toHaveBeenCalledOnce();
 expect(execute.mock.calls[0][1].shopify).not.toHaveProperty("initialInventory");
});

it("rejects a matching SKU with another source row when restoring an existing draft",async()=>{
 const {location,editor,rules}=stockEditor();
 const value=rules([location]);
 value.shopify.stock![0].sourceId="another";
 vi.mocked(shopifySupplyRules).mockResolvedValue(value);
 render(editor());
 expect(await screen.findByText(/库存规格与商品不一致/)).toBeVisible();
 expect(screen.getByRole("button",{name:/保存.*库存/})).toBeDisabled();
});
it("accepts the same captured Go responses through the BFF source, record, plan and preview contracts",()=>{
 const {source,sourceDetail,record,planBeforeConfirm:plan,preview}=mixedCarousel;
 expect(parseSupplyResponse("source",sourceDetail,source)).not.toBeNull();
 expect(parseSupplyResponse("record",record,record.id)).not.toBeNull();
 expect(parseSupplyResponse("upload-plan",plan,plan.id)).not.toBeNull();
 expect(parseSupplyResponse("upload-plan-preview",preview,plan.id)).not.toBeNull();
 expect(parseSupplyResponse("upload-plan-preview",preview,record.id)).toBeNull();
 expect(preview.items[0].facts.shopifyConfirmation.images.map(image=>image.url)).toEqual(mixedCarousel.sources.selectedGallery.map(image=>image.url));
});

it.each(["authorized","wrong-organization","wrong-version","different-order","variant-locked"])("only prefills all three mixed main/gallery assets from an exact authorized projection (%s)",async state=>{
 const inventory=inventorySchema.parse(mixedCarousel.inventory),projection=imageSetSourcesSchema.parse(mixedCarousel.sources),ref=projection.source,approved=[...inventory.assets].sort((a,b)=>a.presentation!.order-b.presentation!.order);
 expect(approved.map(a=>a.role)).toEqual(["main","gallery","gallery"]);
 expect(approved.map(a=>a.url)).toEqual(projection.selectedGallery?.map(r=>r.url));
 const owner={organizationId:inventory.scope.tenant_id,userId:"user"},s:SupplySourceDetail={source:{id:sourceId,preparationId:sourceId,collectionItemId:projection.contextId,collectionRevision:1,source:{kind:"own",productKey:ref.ProductID,publicationId:ref.OriginalPublicationID,version:ref.OriginalVersion}},
   ...(ref.ApplyReceiptID?{adopted:{version:ref.EffectiveVersion,applyReceiptId:ref.ApplyReceiptID,title:"Fixture"}}:{}),product:{title:"Fixture",variants:[{sku:"ONE",price:{amount:12.5,currency:"USD"}}]},images:[]};
 const rules={merchant:{store_id:storeId},shopify:{currency:"USD",productCheck:{priceCount:1}}};
 vi.mocked(shopifySupplyRules).mockResolvedValue(rules as Awaited<ReturnType<typeof shopifySupplyRules>>);
 vi.mocked(supplyInventory).mockResolvedValue(state==="wrong-organization"?{...inventory,scope:{...inventory.scope,tenant_id:"not-this-tenant"}}:state==="variant-locked"?{...inventory,assets:approved.map((a,i)=>i?a:{...a,presentation:{...a.presentation!,variant_id:"SKU-X"}})}:inventory);
 const read=vi.spyOn(globalThis,"fetch").mockImplementation(async()=>Response.json(state==="wrong-version"?{...projection,source:{...ref,EffectiveVersion:String(Number(ref.EffectiveVersion)+1)}}:
   state==="different-order"?{...projection,selectedGallery:[...projection.selectedGallery!].reverse()}:projection));
 const execute=vi.fn();
 render(<ShopifyDraftEditor chat scope={owner} source={s} storeId={storeId} storeName="合成测试店" disabled={false} command={{busy:false,execute}}/>);
 if(state==="wrong-organization"){
   await waitFor(()=>expect(supplyInventory).toHaveBeenCalled());expect(screen.queryByRole("checkbox",{name:/选择图片/})).toBeNull();
   expect(read).not.toHaveBeenCalled();expect(execute).not.toHaveBeenCalled();return;
 }
 const boxes=await screen.findAllByRole("checkbox",{name:/选择图片/});
 if(state!=="authorized"){expect(boxes).toHaveLength(3);for(const box of boxes)expect(box).not.toBeChecked();expect(execute).not.toHaveBeenCalled();return;}
 if(ref.ApplyReceiptID)fireEvent.click(screen.getByRole("button",{name:/使用已采用套图/}));
 for(const box of boxes)expect(box).toBeChecked();expect(execute).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"保存价格和图片"}));
 expect(execute).toHaveBeenCalledExactlyOnceWith("save-target",expect.objectContaining({shopify:{currency:"USD",prices:["12.50"],imageIds:approved.map(a=>a.id)}}));
});

it("never offers the original as current when the adopted Shopify draft content cannot be verified",()=>{
 const execute=vi.fn();
 render(<ShopifyDraftEditor scope={{organizationId:"org",userId:"user"}} storeId={storeId} storeName="Fixture shop"
  command={{execute,busy:false}} disabled={false}
  source={{source:{id:sourceId,preparationId:sourceId,collectionItemId:sourceId,collectionRevision:1,
    source:{productKey:"fixture",publicationId:sourceId,version:"1",kind:"own"}},
    product:{title:"Stale title",description:"Stale description"},images:[],contentChanged:true}}/>);
 expect(screen.getByRole("status")).toHaveTextContent("重新选择当前版本");
 expect(screen.queryByText("Stale description")).toBeNull();
 expect(screen.queryByRole("button",{name:"保存待上传资料"})).toBeNull();
 expect(shopifySupplyRules).not.toHaveBeenCalled();
 expect(supplyInventory).not.toHaveBeenCalled();
 expect(execute).not.toHaveBeenCalled();
});
