import { installCreationLocks } from "../resources/creation-lock.fixture";
import {act,cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {OwnProductEntryPage} from "./own-product-entry-page";
import {OwnProductDetailPage} from "./own-product-detail-page";
import {OwnProductEditPage} from "./own-product-edit-page";
import {CollectionPage} from "./collection-page";
import {CollectionAPIError,type CollectionIntent} from "@/lib/api/product-collection";

const state=vi.hoisted(()=>({context:{} as Record<string,unknown>,mutate:vi.fn(),read:vi.fn(),item:vi.fn(),push:vi.fn(),replace:vi.fn(),upload:null as null|((url:string)=>void),block:null as null|((busy:boolean)=>void),allowUpload:true}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.context}));
vi.mock("next/navigation",()=>({useRouter:()=>({push:state.push,replace:state.replace})}));
vi.mock("./source-image-uploader",()=>({SourceImageUploader:({onImage,onBlocked,allowNewUpload}:{onImage:(url:string)=>void;onBlocked:(busy:boolean)=>void;allowNewUpload:boolean})=>{state.upload=onImage;state.block=onBlocked;state.allowUpload=allowNewUpload;return <label>图片文件<input type="file" /></label>}}));
vi.mock("@/lib/api/product-collection",async original=>({...await original<object>(),mutateCollection:state.mutate,readCollectionOperation:state.read,readCollectionItem:state.item,listOwnProducts:async()=>({items:[],total:0}),listCollectionBatches:async()=>({items:[],total:0})}));
// Set fixture values through React's change handler without simulating each keystroke.
function fillField(label: string, value: string) {
 fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

const itemId="550e8400-e29b-41d4-a716-446655440002";
it("continues an official product creation with the saved item receipt instead of returning to the library",async()=>{
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:false});
 render(<OwnProductEntryPage continuation="official"/>);
 await userEvent.type(screen.getByLabelText("商品名称"),"自营商品");
 await userEvent.click(screen.getByRole("button",{name:"保存并填写供货信息"}));
 await waitFor(()=>expect(state.push).toHaveBeenCalledWith(`/workbench/supply/official/new?item=${itemId}`));
});
it("keeps an unknown official product creation on the original operation and continues only after readback",async()=>{
 state.mutate.mockRejectedValue(new CollectionAPIError("OUTCOME_UNKNOWN",503));render(<OwnProductEntryPage continuation="official"/>);
 await userEvent.type(screen.getByLabelText("商品名称"),"待核实自营商品");await userEvent.click(screen.getByRole("button",{name:"保存并填写供货信息"}));
 await screen.findByText("结果待核实");expect(state.push).not.toHaveBeenCalled();
 const original=state.mutate.mock.calls[0][0];state.read.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:true});
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(state.push).toHaveBeenCalledWith(`/workbench/supply/official/new?item=${itemId}`));
 expect(state.read).toHaveBeenCalledWith(original,expect.any(AbortSignal));expect(state.mutate).toHaveBeenCalledTimes(1);
});
beforeEach(installCreationLocks);
beforeEach(()=>{state.mutate.mockReset();state.read.mockReset();state.item.mockReset();state.push.mockReset();state.context={user:{id:"actor-a"},effectiveOrganization:{id:"org-a"},permissions:["workbench.collection.read","workbench.collection.manage"],pendingCollectionIntent:null,collectionIntentReady:true,pendingSupplyIntent:null,supplyIntentReady:true,registerOrganizationSwitchGuard:()=>()=>{},setPendingCollectionIntent:(value:CollectionIntent|null)=>{state.context.pendingCollectionIntent=value;return true}}});
beforeEach(()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
});
afterEach(()=>vi.restoreAllMocks());
afterEach(cleanup);

const savedDetail={item:{id:itemId,batchId:itemId,revision:3,createdAt:"2026-10-14T01:00:00Z",source:{kind:"own" as const,productKey:"own-product",publicationId:itemId,version:"5"}},product:{title:"已有商品",brand:"原品牌",description:"原描述",attributes:[{name:"材质",value:"棉"}],images:[{url:"https://images.example.org/public.png"}],variants:[{source_id:"stable-sku",title:"原SKU标题",sku:"RED",attributes:[{name:"颜色",value:"红色"}],price:{amount:0,currency:"CNY"},stock:0,own_stock_declared:true,images:[{url:"https://images.example.org/red.png"},{url:"https://images.example.org/red-detail.png"}]}]}};
it("discards same-scope entry data when management is revoked and does not revive it on restoration",async()=>{
 const view=render(<OwnProductEntryPage/>);await userEvent.type(screen.getByLabelText("商品名称"),"私有未保存内容");
 state.context={...state.context,permissions:["workbench.collection.read"]};view.rerender(<OwnProductEntryPage/>);
 expect(screen.queryByLabelText("商品名称")).not.toBeInTheDocument();expect(screen.queryByDisplayValue("私有未保存内容")).not.toBeInTheDocument();
 state.context={...state.context,permissions:["workbench.collection.read","workbench.collection.manage"]};view.rerender(<OwnProductEntryPage/>);
 expect(screen.getByLabelText("商品名称")).toHaveValue("");
});
it("unmounts same-scope editor data on revocation and reads fresh facts after restoration",async()=>{
 state.item.mockResolvedValue(savedDetail);const view=render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");
 state.context={...state.context,permissions:[]};view.rerender(<OwnProductEditPage itemId={itemId}/>);
 expect(screen.queryByDisplayValue("已有商品")).not.toBeInTheDocument();expect(screen.queryByLabelText("商品名称")).not.toBeInTheDocument();
 state.item.mockResolvedValue({...savedDetail,product:{...savedDetail.product,title:"恢复后重新读取"}});
 state.context={...state.context,permissions:["workbench.collection.read","workbench.collection.manage"]};view.rerender(<OwnProductEditPage itemId={itemId}/>);
 await screen.findByDisplayValue("恢复后重新读取");expect(state.item).toHaveBeenCalledTimes(2);
});
it("hides the complete same-scope read view after read revocation and reloads on restoration",async()=>{
 state.item.mockResolvedValue({...savedDetail,adoptedSheinPreviewAvailable:true});const view=render(<OwnProductDetailPage itemId={itemId}/>);await screen.findByRole("heading",{name:"已有商品",level:1});
 expect(screen.queryByRole("heading",{name:"SHEIN 草稿预览"})).not.toBeInTheDocument();
 state.context={...state.context,permissions:[]};view.rerender(<OwnProductDetailPage itemId={itemId}/>);
 expect(screen.queryByRole("heading",{name:"已有商品",level:1})).not.toBeInTheDocument();expect(screen.queryByRole("region",{name:"选中SKU资料"})).not.toBeInTheDocument();
 state.item.mockResolvedValue({...savedDetail,product:{...savedDetail.product,title:"恢复读取的新版本"}});
 state.context={...state.context,permissions:["workbench.collection.read"]};view.rerender(<OwnProductDetailPage itemId={itemId}/>);
 await screen.findByRole("heading",{name:"恢复读取的新版本",level:1});expect(state.item).toHaveBeenCalledTimes(2);
});
it("keeps exact SKU packaging and zero stock in the original unknown command and retry key",async()=>{
 state.mutate.mockRejectedValueOnce(new CollectionAPIError("OUTCOME_UNKNOWN",503));
 render(<OwnProductEntryPage/>);fillField("商品名称","含包装商品");
 for(const [label,value] of [["SKU 1","RED"],["币种 1","CNY"],["价格 1","0"],["库存 1","0"],["含包装重量 g 1","125.5"],["含包装长 cm 1","10"]])fillField(label,value);
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));await screen.findByText("结果待核实");
 const original=state.mutate.mock.calls[0][0];expect(original.command.product.variants[0]).toMatchObject({stock:0,packaging:{weightGrams:125.5,lengthCm:10}});
 expect(screen.getByLabelText("含包装重量 g 1")).toBeDisabled();
 state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 state.mutate.mockResolvedValueOnce({operationId:itemId,itemId,revision:1,replayed:true});await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledTimes(2));expect(state.mutate.mock.calls[1][0]).toBe(original);expect(state.read.mock.calls[0][0]).toBe(original);
});
it("prefills a saved product and appends with exact base while preserving SKU facts",async()=>{
 state.item.mockResolvedValue(savedDetail);state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:4,replayed:false});
 render(<OwnProductEditPage itemId={itemId}/>);
 expect(await screen.findByDisplayValue("已有商品")).toBeInTheDocument();expect(screen.getByLabelText("库存 1")).toHaveValue(0);
 expect(screen.getByLabelText("公共图片 1")).toBeChecked();expect(screen.getAllByRole("checkbox")).toHaveLength(1);
 await userEvent.clear(screen.getByLabelText("商品名称"));await userEvent.type(screen.getByLabelText("商品名称"),"编辑后的商品");
 await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0].command).toMatchObject({action:"revise_product",itemId,expectedRevision:3,expectedSourceVersion:"5",expectedPublicationId:itemId,product:{title:"编辑后的商品",variants:[{sourceId:"stable-sku",title:"原SKU标题",price:0,stock:0,images:["https://images.example.org/red.png","https://images.example.org/red-detail.png"]}]}});
 expect(state.mutate.mock.calls[0][0].command.product.images).toEqual(["https://images.example.org/public.png"]);
 await waitFor(()=>expect(state.push).toHaveBeenCalledWith(`/workbench/data/mine/own/${itemId}`));expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("edits saved SKU images individually and preserves the exact product version",async()=>{
 state.item.mockResolvedValue(savedDetail);
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:4,replayed:false});
 render(<OwnProductEditPage itemId={itemId}/>);
 const selection=await screen.findByRole("list",{name:"第 1 个 SKU 的已选图片"});
 expect(within(selection).getAllByRole("listitem")).toHaveLength(2);
 await userEvent.selectOptions(screen.getByLabelText("变体图片 1"),"https://images.example.org/public.png");
 await userEvent.click(within(selection).getByRole("button",{name:"将图片 1 · 公共设为首图"}));
 expect(within(selection).getAllByRole("listitem")[0]).toHaveTextContent("图片 1 · 公共首图");
 await userEvent.click(within(selection).getByRole("button",{name:"移除原 SKU 图片 2"}));
 await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0].command).toMatchObject({
  action:"revise_product",expectedRevision:3,expectedSourceVersion:"5",expectedPublicationId:itemId,
  product:{images:["https://images.example.org/public.png"],variants:[{
   sourceId:"stable-sku",images:["https://images.example.org/public.png","https://images.example.org/red.png"],
  }]},
 });
});
it("restores an interrupted revision's ordered images and packaging from its original intent",async()=>{
 const product={title:"原待核实包装",description:"",images:[],variants:[{sourceId:"red",title:"红",sku:"RED",attributes:{},currency:"CNY",price:0,stock:0,images:["https://images.example.org/red-detail.png","https://images.example.org/red.png"],packaging:{weightGrams:125.5,lengthCm:10}}]};
 const pending:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"revise_product",itemId,expectedRevision:1,expectedSourceVersion:"1",expectedPublicationId:itemId,product}};
 state.context.pendingCollectionIntent=pending;state.item.mockResolvedValue(savedDetail);state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:2,replayed:true});
 render(<OwnProductEditPage itemId={itemId}/>);
 expect(await screen.findByLabelText("含包装重量 g 1")).toHaveValue(125.5);expect(screen.getByLabelText("含包装重量 g 1")).toBeDisabled();expect(screen.getByLabelText("含包装宽 cm 1")).toHaveValue(null);
 const images=within(screen.getByRole("list",{name:"第 1 个 SKU 的已选图片"}));
 expect(images.getAllByRole("listitem")).toHaveLength(2);
 expect(images.getAllByRole("listitem")[0]).toHaveTextContent("原 SKU 图片 1首图");
 expect(images.getByRole("button",{name:"移除原 SKU 图片 1"})).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledWith(pending,expect.any(AbortSignal)));expect(state.mutate.mock.calls[0][0]).toBe(pending);
});
it("restores a pending creation after refresh without replacing its original SKU or packaging",async()=>{
 const product={title:"原新增包装",description:"",images:[],variants:[{sourceId:"stable-red",title:"红",sku:"RED",attributes:{},currency:"CNY",price:0,stock:0,packaging:{weightGrams:125.5}}]};
 const pending:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product",product}};
 state.context.pendingCollectionIntent=pending;state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:true});
 render(<OwnProductEntryPage/>);expect(screen.getByLabelText("商品名称")).toHaveValue("原新增包装");expect(screen.getByLabelText("含包装重量 g 1")).toHaveValue(125.5);expect(screen.getByLabelText("库存 1")).toHaveValue(0);expect(screen.getByLabelText("含包装重量 g 1")).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledWith(pending,expect.any(AbortSignal)));expect(state.mutate.mock.calls[0][0]).toBe(pending);
});
it("offers a fresh read after a restored creation definitively fails and clears its pending key",async()=>{
 const product={title:"原新增包装",description:"",images:[],variants:[{sourceId:"red",title:"红",sku:"RED",attributes:{},currency:"CNY",price:0,stock:0,packaging:{weightGrams:125.5}}]};
 const pending:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product",product}};
 state.context.pendingCollectionIntent=pending;state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));state.mutate.mockRejectedValueOnce(new CollectionAPIError("INVALID_REQUEST",400));
 render(<OwnProductEntryPage/>);await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 expect(await screen.findByText("请检查填写内容。")).toBeInTheDocument();expect(state.context.pendingCollectionIntent).toBeNull();expect(screen.getByRole("button",{name:"重新读取最新资料"})).toBeInTheDocument();expect(screen.getByLabelText("含包装重量 g 1")).toBeDisabled();
});
it("hides the editable facts when a write is explicitly denied in the same scope",async()=>{
 state.item.mockResolvedValue(savedDetail);state.mutate.mockRejectedValue(new CollectionAPIError("PERMISSION_DENIED",403));
 render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 await screen.findByText("当前权限不足。");expect(screen.queryByDisplayValue("已有商品")).not.toBeInTheDocument();expect(screen.queryByLabelText("含包装重量 g 1")).not.toBeInTheDocument();expect(state.push).not.toHaveBeenCalled();
});
it("shows a read error instead of a blank editable form for another source",async()=>{
 state.item.mockResolvedValue({...savedDetail,item:{...savedDetail.item,source:{...savedDetail.item.source,kind:"acquisition"}}});
 render(<OwnProductEditPage itemId={itemId}/>);
 expect(await screen.findByText(/未找到当前身份下的记录/)).toBeInTheDocument();expect(screen.queryByRole("button",{name:"保存新版本"})).not.toBeInTheDocument();
});
it("keeps an existing SKU-only image exclusive when its URL is added to the picker pool again",async()=>{
 state.item.mockResolvedValue(savedDetail);state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:4,replayed:false});
 render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");
 fillField("图片链接","https://images.example.org/red.png");await userEvent.click(screen.getByRole("button",{name:"添加图片链接"}));
 expect(screen.getByLabelText("公共图片 2")).not.toBeChecked();
 await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0].command.product.images).toEqual(["https://images.example.org/public.png"]);
 expect(state.mutate.mock.calls[0][0].command.product.variants[0].images).toEqual(["https://images.example.org/red.png","https://images.example.org/red-detail.png"]);
});
it("keeps a pending revision's original content and key when current source has advanced",async()=>{
 const product={title:"原待核实资料",description:"",images:[]};
 const pending:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"revise_product",itemId,expectedRevision:1,expectedSourceVersion:"1",expectedPublicationId:itemId,product}};
 state.context.pendingCollectionIntent=pending;state.item.mockResolvedValue(savedDetail);state.read.mockRejectedValue(new CollectionAPIError("NOT_FOUND",404));state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:2,replayed:true});
 render(<OwnProductEditPage itemId={itemId}/>);
 expect(await screen.findByDisplayValue("原待核实资料")).toBeDisabled();expect(screen.getByText("基于资料版本 1")).toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledWith(pending,expect.any(AbortSignal)));
 expect(state.push).toHaveBeenCalledWith(`/workbench/data/mine/own/${itemId}`);
});
it("keeps local changes after a conflict and asks before abandoning them",async()=>{
 state.item.mockResolvedValue(savedDetail);state.mutate.mockRejectedValue(new CollectionAPIError("REVISION_CONFLICT",409));
 const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);render(<OwnProductEditPage itemId={itemId}/>);
 await screen.findByDisplayValue("已有商品");await userEvent.type(screen.getByLabelText("商品名称"),"修改");await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 expect(await screen.findByText("资料已发生变化，请刷新后重试。")).toBeInTheDocument();expect(state.push).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"取消并返回详情"}));
 const dialog=screen.getByRole("dialog",{name:"放弃未保存的修改？"});
 await userEvent.click(within(dialog).getByRole("button",{name:"继续编辑"}));
 expect(screen.getByLabelText("商品名称")).toHaveValue("已有商品修改");expect(state.push).not.toHaveBeenCalled();expect(confirm).not.toHaveBeenCalled();
 act(()=>state.block!(true));
 await userEvent.click(screen.getByRole("button",{name:"重新读取最新资料"}));
 expect(screen.getByRole("dialog",{name:"重新读取最新资料？"})).toBeInTheDocument();
 expect(screen.getByRole("button",{name:"放弃并重新读取"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"保留当前内容"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"关闭"})).toBeEnabled();
 await userEvent.click(screen.getByRole("button",{name:"保留当前内容"}));
 expect(screen.getByLabelText("商品名称")).toHaveValue("已有商品修改");expect(state.mutate).toHaveBeenCalledOnce();expect(confirm).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"重新读取最新资料"}));
 fireEvent(screen.getByRole("dialog",{name:"重新读取最新资料？"}),new Event("cancel",{cancelable:true}));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();expect(screen.getByLabelText("商品名称")).toHaveValue("已有商品修改");
});
it("keeps unsaved input until explicit discard and never saves on either choice",async()=>{
 const confirm=vi.spyOn(window,"confirm").mockReturnValue(false);state.item.mockResolvedValue(savedDetail);
 const view=render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");
 await userEvent.type(screen.getByLabelText("商品名称"),"未保存");
 const trigger=screen.getByRole("button",{name:"取消并返回详情"});await userEvent.click(trigger);
 expect(screen.getByRole("button",{name:"继续编辑"})).toHaveFocus();
 await userEvent.click(screen.getByRole("button",{name:"继续编辑"}));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();expect(trigger).toHaveFocus();expect(screen.getByLabelText("商品名称")).toHaveValue("已有商品未保存");expect(state.push).not.toHaveBeenCalled();
 await userEvent.click(trigger);await userEvent.click(screen.getByRole("button",{name:"放弃修改"}));
 expect(state.push).toHaveBeenCalledExactlyOnceWith(`/workbench/data/mine/own/${itemId}`);expect(state.mutate).not.toHaveBeenCalled();expect(confirm).not.toHaveBeenCalled();
 view.unmount();render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");expect(screen.getByLabelText("库存 1")).toHaveValue(0);
});
it("returns directly when the saved editor has no changes",async()=>{
 state.item.mockResolvedValue(savedDetail);render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("已有商品");
 await userEvent.click(screen.getByRole("button",{name:"取消并返回详情"}));
 expect(state.push).toHaveBeenCalledExactlyOnceWith(`/workbench/data/mine/own/${itemId}`);expect(screen.queryByRole("dialog")).not.toBeInTheDocument();expect(state.mutate).not.toHaveBeenCalled();
});
it("does not reuse a fresh base with stale restored content after original-key conflict",async()=>{
 const pending:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"revise_product",itemId,expectedRevision:1,expectedSourceVersion:"1",expectedPublicationId:itemId,product:{title:"旧版待核实内容",description:"",images:[]}}};
 state.context.pendingCollectionIntent=pending;state.item.mockResolvedValue(savedDetail);state.read.mockRejectedValue(new CollectionAPIError("NOT_FOUND",404));state.mutate.mockRejectedValue(new CollectionAPIError("REVISION_CONFLICT",409));
 render(<OwnProductEditPage itemId={itemId}/>);await screen.findByDisplayValue("旧版待核实内容");
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));await userEvent.click(await screen.findByRole("button",{name:"重试原请求"}));
 await screen.findByText("资料已发生变化，请刷新后重试。");
 expect(screen.getByRole("button",{name:"保存新版本"})).toBeDisabled();expect(screen.getByLabelText("商品名称")).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));expect(state.mutate).toHaveBeenCalledOnce();
 expect(state.mutate.mock.calls[0][0]).toEqual(pending);
});

it("adds a confirmed local upload to the gallery and inserts it into the description only on request", async () => {
 const url = "https://images.example.org/gallery.png";
 render(<OwnProductEntryPage />);
 const description = await screen.findByRole("textbox", { name: "商品描述" });
 act(() => state.upload!(url));
 expect(screen.getByAltText("商品图片 1")).toBeInTheDocument();
 expect(description.querySelector("img")).toBeNull();
 const gallery = screen.getByRole("region", { name: "商品图片" });
 expect(within(gallery).getByLabelText("图片文件")).toBeVisible();
 expect(screen.getAllByLabelText("图片文件")).toHaveLength(1);
 const toolbar = screen.getByRole("toolbar", { name: "商品描述排版" });
 await userEvent.click(within(toolbar).getByRole("button", { name: "插入图片" }));
 await userEvent.selectOptions(screen.getByRole("combobox", { name: "商品描述插图" }), url);
 expect(description.querySelector("img")).toBeNull();
 await userEvent.click(screen.getByRole("button", { name: "插入到正文" }));
 expect(description.querySelector("img")).toHaveAttribute("src", "/api/image-proxy?url=" + encodeURIComponent(url));
 expect(within(gallery).getAllByAltText(/商品图片 \d/)).toHaveLength(1);
 expect(state.mutate).not.toHaveBeenCalled();
});

it("merges delayed upload callbacks into current images and locks image editing during pending upload",async()=>{
 render(<OwnProductEntryPage/>);
 const delayed=state.upload!;
 fillField("图片链接","https://images.example.org/a.png");await userEvent.click(screen.getByRole("button",{name:"添加图片链接"}));
 fillField("图片链接","https://images.example.org/b.png");await userEvent.click(screen.getByRole("button",{name:"添加图片链接"}));
 await userEvent.click(screen.getByRole("button",{name:"移除图片 1"}));
 act(()=>state.block!(true));expect(screen.getByLabelText("图片链接")).toBeDisabled();expect(screen.getByRole("button",{name:"移除图片 1"})).toBeDisabled();
 act(()=>delayed("https://images.example.org/c.png"));
 expect(screen.getAllByAltText(/商品图片 \d/)).toHaveLength(2);expect(screen.getByAltText("商品图片 1")).toHaveAttribute("src",expect.stringContaining("b.png"));
 act(()=>state.block!(false));expect(screen.getByLabelText("图片链接")).toBeEnabled();
});
it("blocks new uploads at 40 public images without replacing the existing recovery component",()=>{
 render(<OwnProductEntryPage/>);
 act(() => {
  for (let i = 0; i < 40; i++) state.upload!(`https://images.example.org/${i}.png`);
 });
 expect(state.allowUpload).toBe(false);expect(screen.getAllByAltText(/商品图片 \d/)).toHaveLength(40);
});
it("links an unresolved upload to the original listing scope without sending it or disclosing a foreign target",async()=>{
 const store="22222222-2222-4222-8222-222222222222";
 const pending={userId:"actor-a",organizationId:"org-a",route:"create-upload-plan",key:itemId,command:{preparationId:itemId,storeId:store,rule:"standard"}};
 state.context={...state.context,permissions:["workbench.collection.manage","workbench.supply.read"],pendingSupplyIntent:pending};
 const view=render(<OwnProductEntryPage/>);
 expect(screen.getByRole("link",{name:"前往商品刊登处理原操作"})).toHaveAttribute("href",`/workbench/listing/waiting?preparation=${itemId}&store=${store}`);
 expect(screen.getByRole("button",{name:"保存商品"})).toBeDisabled();
 state.context={...state.context,permissions:["workbench.collection.manage"]};view.rerender(<OwnProductEntryPage/>);
 expect(screen.queryByRole("link",{name:/处理原操作/})).toBeNull();
 state.context={...state.context,permissions:["workbench.collection.manage","workbench.supply.read"],user:{id:"another"}};view.rerender(<OwnProductEntryPage/>);
 expect(screen.queryByRole("link",{name:/处理原操作/})).toBeNull();
 expect(view.container.innerHTML).not.toContain(store);
 expect(state.mutate).not.toHaveBeenCalled();
 expect(state.read).not.toHaveBeenCalled();
 expect(state.context.pendingSupplyIntent).toBe(pending);
});

it.each([
 ["transfer",{batchId:itemId},null,`/workbench/data/mine?batchId=${itemId}`],
 ["save-completion-draft",{sourceId:itemId},null,`/workbench/listing/missing/${itemId}`],
 ["save-target",{sourceId:itemId,localTrial:true},"local",`/workbench/listing/missing/${itemId}/shein?draftKind=local`],
 ["save-target",{sourceId:itemId,localTrial:true},null,`/workbench/listing/missing/${itemId}/shein`],
])("routes retained %s to the matching owner without auto-selecting an unknown draft purpose", (route,command,draftKind,href)=>{
 state.context={...state.context,permissions:["workbench.collection.manage","workbench.collection.read","workbench.supply.read"],
  pendingSupplyIntent:{userId:"actor-a",organizationId:"org-a",route,key:itemId,command,...draftKind?{draftKind}:{}}};
 render(<OwnProductEntryPage/>);
 expect(screen.getByRole("link",{name:/处理原操作/})).toHaveAttribute("href",href);
 expect(state.mutate).not.toHaveBeenCalled();
});
it("blocks save for a pending supply command but still allows scoped read-only recovery after write permission revocation",async()=>{
 const pending={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product" as const,product:{title:"已发请求",description:"",images:[]}}};
 state.context={...state.context,permissions:["workbench.collection.read"],pendingCollectionIntent:pending,pendingSupplyIntent:{key:itemId}};
 state.read.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:true});render(<OwnProductEntryPage/>);
 expect(screen.queryByRole("button",{name:"保存商品"})).not.toBeInTheDocument();expect(screen.queryByLabelText("商品名称")).not.toBeInTheDocument();await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(state.read).toHaveBeenCalledWith(pending,expect.any(AbortSignal)));expect(state.mutate).not.toHaveBeenCalled();
});

it("navigates from the library to a normal page instead of opening the old add dialog",async()=>{
 render(<CollectionPage initialView="own"/>);
 expect(await screen.findByRole("link",{name:"添加自有商品"})).toHaveAttribute("href","/workbench/data/mine/own/new");
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("saves ordered images for the same SKU in a single original intent",async()=>{
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:false});
 render(<OwnProductEntryPage/>);
 fillField("商品名称","多规格上衣");
 fireEvent.change(screen.getByLabelText("图片链接"),{target:{value:[
  "https://images.example.org/red.png","https://images.example.org/blue.png",
  "https://images.example.org/red-detail.png","https://images.example.org/blue-detail.png",
 ].join("\n")}});
 await userEvent.click(screen.getByRole("button",{name:"添加图片链接"}));
 await userEvent.click(screen.getByRole("radio",{name:"多规格商品"}));
 fillField("规格名称 1","颜色");fillField("规格值 1","红色,蓝色");
 await userEvent.click(screen.getByRole("button",{name:"添加规格"}));
 fillField("规格名称 2","尺码");fillField("规格值 2","S,M,L");
 await userEvent.click(screen.getByRole("button",{name:"生成变体组合"}));
 expect(screen.getByLabelText("SKU 6")).toBeVisible();
 fillField("SKU前缀","SHIRT");fillField("公共币种","CNY");fillField("公共价格","0");fillField("公共库存","0");
 await userEvent.click(screen.getByRole("button",{name:"应用到全部变体"}));
 await userEvent.selectOptions(screen.getByLabelText("变体图片 1"),"https://images.example.org/red.png");
 await userEvent.selectOptions(screen.getByLabelText("变体图片 1"),"https://images.example.org/red-detail.png");
 await userEvent.selectOptions(screen.getByLabelText("变体图片 4"),"https://images.example.org/blue.png");
 await userEvent.selectOptions(screen.getByLabelText("变体图片 4"),"https://images.example.org/blue-detail.png");
 expect(screen.getByLabelText("公共图片 1")).toBeChecked();expect(screen.getByLabelText("公共图片 2")).toBeChecked();
 await userEvent.click(screen.getByLabelText("公共图片 2"));
 await userEvent.click(screen.getByLabelText("公共图片 3"));
 await userEvent.click(screen.getByLabelText("公共图片 4"));
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 const intent=state.mutate.mock.calls[0][0] as CollectionIntent;
 if(intent.command.action!=="create_product")throw new Error("wrong command");
 const variants=intent.command.product.variants!;expect(variants).toHaveLength(6);expect(new Set(variants.map(v=>v.sourceId)).size).toBe(6);
 expect(intent.command.product.images).toEqual(["https://images.example.org/red.png"]);
 expect(variants[0]).toMatchObject({attributes:{颜色:"红色",尺码:"S"},price:0,stock:0,images:["https://images.example.org/red.png","https://images.example.org/red-detail.png"]});
 expect(variants[3].images).toEqual(["https://images.example.org/blue.png","https://images.example.org/blue-detail.png"]);
 expect(state.push).toHaveBeenCalledWith(`/workbench/data/mine?view=own&saved=${itemId}`);
});
it("hides the original save on login loss and keeps its key until freshly checked",async()=>{
 const original:CollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product",product:{title:"待核实私有资料",description:"",images:[]}}};
 state.context.pendingCollectionIntent=original;
 state.read.mockRejectedValueOnce(new CollectionAPIError("AUTHENTICATION_REQUIRED",401)).mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));
 render(<OwnProductEntryPage/>);
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await screen.findByRole("alert");
 expect(screen.queryByLabelText("商品名称")).toBeNull();
 expect(document.body.textContent).not.toContain("待核实私有资料");
 expect(screen.queryByRole("button",{name:"重试原请求"})).toBeNull();
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 expect(await screen.findByDisplayValue("待核实私有资料")).toBeDisabled();
 expect(screen.getByRole("button",{name:"重试原请求"})).toBeEnabled();
 expect(state.context.pendingCollectionIntent).toEqual(original);
 expect(state.mutate).not.toHaveBeenCalled();
});

it("waits for the original creation before opening its saved fields",async()=>{
 state.context.collectionIntentReady=false;
 const view=render(<OwnProductEntryPage/>);
 expect(screen.queryByLabelText("商品名称")).toBeNull();
 const product={title:"原商品资料",description:"",images:[]};
 state.context.pendingCollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product",product}};
 state.context.collectionIntentReady=true;
 view.rerender(<OwnProductEntryPage/>);
 expect(screen.getByDisplayValue(product.title)).toBeDisabled();
});

it("hides unrelated collection recovery while the editor read is explicitly denied",async()=>{
 state.context.pendingCollectionIntent={userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"archive_item",itemId,expectedRevision:3}};
 state.item.mockRejectedValueOnce(new CollectionAPIError("PERMISSION_DENIED",403));
 render(<OwnProductEditPage itemId={itemId}/>);
 await screen.findByRole("button",{name:"重试读取"});
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(document.body.textContent).not.toContain("归档商品");
 expect(state.mutate).not.toHaveBeenCalled();
});

it.each(["frozen","draft","completed elsewhere"] as const)("isolates a replaced same-title product from a %s editor",async mode=>{
 const pending=(sku:string):CollectionIntent=>({userId:"actor-a",organizationId:"org-a",key:crypto.randomUUID(),command:{action:"create_product",product:{title:"同名商品",description:"",images:[],variants:[{sourceId:sku,title:"原选择",sku,attributes:{},currency:"CNY",price:0,stock:0}]}}});
 const prior=pending("RED123"),next=pending("BLUE321");
 if(mode==="frozen")state.context.pendingCollectionIntent=prior;
 state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));
 const view=render(<OwnProductEntryPage/>);
 if(mode!=="frozen"){
   fillField("商品名称","同名商品");fillField("SKU 1","RED123");
 }
 expect(screen.getByLabelText("SKU 1")).toHaveValue("RED123");
 state.context.pendingCollectionIntent=next;
 view.rerender(<OwnProductEntryPage/>);
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 expect(state.read).toHaveBeenCalledExactlyOnceWith(next,expect.any(AbortSignal));
 expect(screen.queryByDisplayValue("RED123")).toBeNull();
 expect(document.body.textContent).toContain("BLUE321");
 expect(screen.queryByRole("button",{name:"重试原请求"})).toBeNull();
 expect(screen.getByRole("link",{name:"在新标签页查看原请求"})).toHaveAttribute("target","_blank");
 expect(state.mutate).not.toHaveBeenCalled();
 if(mode==="completed elsewhere"){
   state.read.mockResolvedValueOnce({operationId:itemId,itemId,revision:1,replayed:true});
   await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
   expect(state.push).not.toHaveBeenCalled();
   expect(state.context.pendingCollectionIntent).toBeNull();
 }else{
   state.context.pendingCollectionIntent=null;
   view.rerender(<OwnProductEntryPage/>);
 }
 expect(screen.getByLabelText("SKU 1")).toHaveValue("RED123");
 expect(screen.getByLabelText("商品名称")).toHaveValue("同名商品");
 if(mode==="frozen")expect(screen.getByLabelText("SKU 1")).toBeDisabled();
 else expect(screen.getByLabelText("SKU 1")).toBeEnabled();
});

it("keeps the exact unknown request locked and retries only its original key after NOT_FOUND",async()=>{
 state.mutate.mockRejectedValueOnce(new CollectionAPIError("OUTCOME_UNKNOWN",503));
 render(<OwnProductEntryPage/>);await userEvent.type(screen.getByLabelText("商品名称"),"原商品");await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 await screen.findByText("结果待核实");const original=state.mutate.mock.calls[0][0];expect(screen.getByLabelText("商品名称")).toBeDisabled();
 state.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await screen.findByRole("button",{name:"重试原请求"});state.mutate.mockResolvedValueOnce({operationId:itemId,itemId,revision:1,replayed:true});
 await userEvent.click(screen.getByRole("button",{name:"重试原请求"}));await waitFor(()=>expect(state.push).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[1][0]).toBe(original);expect(state.read.mock.calls[0][0]).toBe(original);
});
it("keeps partial single-SKU input local until SKU is completed, then submits the original zero values",async()=>{
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:false});
 render(<OwnProductEntryPage/>);
 await userEvent.type(screen.getByLabelText("商品名称"),"单规格商品");
 await userEvent.type(screen.getByLabelText("币种 1"),"CNY");
 await userEvent.type(screen.getByLabelText("价格 1"),"0");
 await userEvent.type(screen.getByLabelText("库存 1"),"0");
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("请填写SKU、币种和价格");
 expect(state.mutate).not.toHaveBeenCalled();expect(state.context.pendingCollectionIntent).toBeNull();expect(state.push).not.toHaveBeenCalled();
 expect(screen.getByLabelText("币种 1")).toHaveValue("CNY");expect(screen.getByLabelText("价格 1")).toHaveValue(0);expect(screen.getByLabelText("库存 1")).toHaveValue(0);
 await userEvent.type(screen.getByLabelText("SKU 1"),"SINGLE");
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0].command.product.variants).toEqual([expect.objectContaining({sku:"SINGLE",currency:"CNY",price:0,stock:0})]);
});
it("does not silently drop a single row's image-only selection",async()=>{
 render(<OwnProductEntryPage/>);
 await userEvent.type(screen.getByLabelText("商品名称"),"只选图片的商品");
 act(()=>state.upload!("https://images.example.org/red.png"));
 await userEvent.selectOptions(screen.getByLabelText("变体图片 1"),"https://images.example.org/red.png");
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("请填写SKU、币种和价格");
 expect(screen.getByRole("list",{name:"第 1 个 SKU 的已选图片"})).toHaveTextContent("图片 1 · 公共");
 expect(state.mutate).not.toHaveBeenCalled();expect(state.context.pendingCollectionIntent).toBeNull();expect(state.push).not.toHaveBeenCalled();
});
it("requires an explicit SKU binding for exclusive images and does not reclassify a duplicate upload",async()=>{
 render(<OwnProductEntryPage/>);await userEvent.type(screen.getByLabelText("商品名称"),"专属图片商品");
 const image="https://images.example.org/exclusive.png";act(()=>state.upload!(image));
 await userEvent.click(screen.getByLabelText("公共图片 1"));
 act(()=>state.upload!(image));expect(screen.getByLabelText("公共图片 1")).not.toBeChecked();
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("专属图片");expect(state.mutate).not.toHaveBeenCalled();expect(state.context.pendingCollectionIntent).toBeNull();
});
it("does not navigate if the confirmed intent cannot be cleared from browser storage",async()=>{
 state.context.setPendingCollectionIntent=(intent:CollectionIntent|null)=>{if(!intent)return false;state.context.pendingCollectionIntent=intent;return true};
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:false});render(<OwnProductEntryPage/>);
 await userEvent.type(screen.getByLabelText("商品名称"),"商品");await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("无法保存原请求");expect(state.push).not.toHaveBeenCalled();
});
it("discards unsubmitted old identity input and prevents a foreign pending operation",async()=>{
 const view=render(<OwnProductEntryPage/>);await userEvent.type(screen.getByLabelText("商品名称"),"私有资料");
 state.context={...state.context,user:{id:"actor-b"},effectiveOrganization:{id:"org-b"},pendingCollectionIntent:{userId:"actor-a",organizationId:"org-a",key:itemId,command:{action:"create_product",product:{title:"原商品",description:"",images:[]}}}};
 view.rerender(<OwnProductEntryPage/>);expect(screen.getByLabelText("商品名称")).toHaveValue("");expect(screen.getByRole("button",{name:"保存商品"})).toBeDisabled();expect(state.mutate).not.toHaveBeenCalled();
});
it("reads every own variant on the separate detail page, including zero values",async()=>{
 state.item.mockResolvedValue({item:{source:{kind:"own",version:"1",productKey:"own-fixture"}},product:{title:"商品",variants:[{source_id:"red",sku:"RED",attributes:[{name:"颜色",value:"红"}],price:{currency:"CNY",amount:0},stock:0,own_stock_declared:true},{source_id:"blue",sku:"BLUE",attributes:[{name:"颜色",value:"蓝"}],price:{currency:"CNY",amount:12},stock:9}]}});
 render(<OwnProductDetailPage itemId={itemId}/>);const table=await screen.findByRole("table");expect(within(table).getByText("RED")).toBeVisible();expect(within(table).getByText("BLUE")).toBeVisible();expect(within(table).getByText("颜色：红")).toBeVisible();expect(within(table).getAllByText("0")).toHaveLength(2);expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("submits common attributes through the original product request and blocks duplicate names",async()=>{
 state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:1,replayed:false});render(<OwnProductEntryPage/>);
 fillField("商品名称","上衣");fillField("属性名称 1","材质");fillField("属性值 1","棉");
 await userEvent.click(screen.getByRole("button",{name:"添加商品属性"}));fillField("属性名称 2","材质");fillField("属性值 2","麻");
 await userEvent.click(screen.getByRole("button",{name:"保存商品"}));expect(await screen.findByRole("alert")).toHaveTextContent("属性名称不能重复");expect(state.mutate).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"删除商品属性 2"}));await userEvent.click(screen.getByRole("button",{name:"保存商品"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());expect(state.mutate.mock.calls[0][0].command.product.attributes).toEqual({材质:"棉"});
});

it("preserves a saved rich description byte-for-byte while editing only its title",async()=>{
 const detail={...savedDetail,product:{...savedDetail.product,description:'<h2>材质</h2><p><strong>棉</strong><img src="https://images.example.org/public.png"></p>',description_format:"html-v1" as const}};
 state.item.mockResolvedValue(detail);state.mutate.mockResolvedValue({operationId:itemId,itemId,revision:4,replayed:false});
 render(<OwnProductEditPage itemId={itemId}/>);expect(await screen.findByRole("textbox",{name:"商品描述"})).toHaveTextContent("材质棉");
 await userEvent.clear(screen.getByLabelText("商品名称"));await userEvent.type(screen.getByLabelText("商品名称"),"只改名称");await userEvent.click(screen.getByRole("button",{name:"保存新版本"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0].command.product).toMatchObject({description:detail.product.description,descriptionFormat:"html-v1"});
});

it("shows intake for the canonical local Agent permission and hides it after revocation",()=>{
 state.context={...state.context,effectiveMemberId:"member-a",permissions:["workbench.collection.read","workbench.collection.manage","workbench.agent.use","local_agent.write"]};
 const view=render(<OwnProductEntryPage/>);
 expect(screen.getByRole("heading",{name:"AI 整理商品资料"})).toBeInTheDocument();
 state.context={...state.context,permissions:["workbench.collection.read","workbench.collection.manage","workbench.agent.use"]};
 view.rerender(<OwnProductEntryPage/>);
 expect(screen.queryByRole("heading",{name:"AI 整理商品资料"})).not.toBeInTheDocument();
});
