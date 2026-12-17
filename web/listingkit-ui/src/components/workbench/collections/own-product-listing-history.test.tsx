import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { OwnProductDetailPage } from "./own-product-detail-page";

const ctx = vi.hoisted(() => ({
  user: {id:"user-a"}, effectiveOrganization: {id:"org-a"},
  permissions: ["workbench.collection.read","workbench.supply.read","workbench.supply.manage"],
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => ctx }));
vi.mock("@/lib/api/product-collection", async original => ({
  ...await original<object>(),
  readCollectionItem: async (_: unknown, id: string) => ({
    item:{id,source:{kind:"own",version:"1",productKey:"own-item"}}, product:{title:"自有商品",variants:[],images:[]},
  }),
}));

const itemId = "550e8400-e29b-41d4-a716-446655440001";
const receiptId = "550e8400-e29b-41d4-a716-446655440002";
const source = {
  receiptId, status: "DRAFT", observedAt: "2026-12-17T00:00:00Z", version: "3",
  title: "Oak case", description: "Solid oak.", language: "en-US", imageCount: 0, state: "available",
};
const history = { itemId, drafts:[source] };
const preview = {
  itemId, source, market:"walmart-us", language:"en-US", state:"pending_completion",
  content:{productName:source.title,shortDescription:source.description},
};
const list = `/api/workbench/supply-preparations/collection-items/${itemId}/shopify-drafts`;
const selected = `${list}/${receiptId}/walmart-us-preview`;
const get = vi.fn<typeof fetch>();

beforeEach(() => {
  get.mockReset();
  vi.stubGlobal("fetch",get);
  ctx.effectiveOrganization.id = "org-a";
  ctx.permissions = ["workbench.collection.read","workbench.supply.read","workbench.supply.manage"];
});
afterEach(() => {cleanup();vi.unstubAllGlobals()});

async function open(){
  const user = userEvent.setup();
  const view = render(<OwnProductDetailPage itemId={itemId} listingHistoryAvailable/>);
  const button = await screen.findByRole("button",{name:"刊登记录"});
  expect(get).not.toHaveBeenCalled();
  await user.click(button);
  return {user, view};
}

it("opens a named receipt in place, edits only the preview and discards on cancel",async()=>{
  get.mockResolvedValueOnce(Response.json(history)).mockResolvedValueOnce(Response.json(preview))
    .mockResolvedValueOnce(Response.json(preview));
  const {user} = await open();
  expect(await screen.findByText("Shopify 草稿")).toBeVisible();
  expect(screen.queryByText("已发布")).toBeNull();
  const choose = await screen.findByRole("button",{name:"用于 Walmart 美国站"});
  await user.click(choose);
  const title = await screen.findByLabelText("商品标题");
  expect(title).toHaveValue(source.title);
  expect(screen.getByLabelText("商品描述")).toHaveValue(source.description);
  expect(screen.getByText(/预览，未保存/)).toBeVisible();
  await user.clear(title);
  await user.type(title,"Edited");
  await user.click(screen.getByRole("button",{name:"取消预览"}));
  expect(screen.queryByLabelText("商品标题")).toBeNull();
  expect(screen.getByText(source.title)).toBeVisible();
  const again = screen.getByRole("button",{name:"用于 Walmart 美国站"});
  expect(again).toHaveFocus();
  await user.click(again);
  expect(await screen.findByLabelText("商品标题")).toHaveValue(source.title);
  expect(get.mock.calls.map(([url,init]) => [url,init?.method])).toEqual([[list,"GET"],[selected,"GET"],[selected,"GET"]]);
});

it("keeps a French original visible without silently translating it or filling target fields",async()=>{
  const french = {...source,title:"Boîte en chêne",description:"Chêne massif.",language:"fr-FR"};
  get.mockResolvedValueOnce(Response.json({itemId,drafts:[french]})).mockResolvedValueOnce(Response.json({
    ...preview,source:french,state:"pending_localization",content:{productName:"",shortDescription:""},
  }));
  const {user}=await open();
  await user.click(await screen.findByRole("button",{name:"用于 Walmart 美国站"}));
  expect(await screen.findByText("待本地化")).toBeVisible();
  expect(screen.getByText(french.description)).toBeVisible();
  expect(screen.getByLabelText("商品标题")).toHaveValue("");
  expect(screen.getByLabelText("商品描述")).toHaveValue("");
});

it("uses the selected earlier receipt rather than a newer one", async () => {
  const drafts = Array.from({length:5}, (_, i) => ({
    ...source, receiptId: receiptId.slice(0, -1) + (i+3), title: `Another draft ${i}`,
  }));
  const next = drafts[4]!.receiptId;
  get.mockResolvedValueOnce(Response.json({itemId,drafts,next}))
    .mockResolvedValueOnce(Response.json(history)).mockResolvedValueOnce(Response.json(preview));
  const {user} = await open();
  await user.click(await screen.findByRole("button", {name:"更早的记录"}));
  expect(await screen.findByText(source.title)).toBeVisible();
  await user.click(screen.getByRole("button", {name:"用于 Walmart 美国站"}));
  expect(await screen.findByLabelText("商品标题")).toHaveValue(source.title);
  expect(get.mock.calls.map(([url]) => url)).toEqual([list, `${list}?after=${next}`, selected]);
});

it("discards a changed original even when the server returns the same receipt identifier", async () => {
  get.mockResolvedValueOnce(Response.json(history)).mockResolvedValueOnce(Response.json({
    ...preview, source: {...source,title:"Latest"}, content: {...preview.content,productName:"Latest"},
  }));
  const {user} = await open();
  await user.click(await screen.findByRole("button", {name:"用于 Walmart 美国站"}));
  expect(await screen.findByRole("alert")).toHaveTextContent(/原稿已变更/);
  expect(screen.queryByText(source.title)).toBeNull();
  expect(screen.queryByLabelText("商品标题")).toBeNull();
});

it("shows no fallback when this product has no saved receipts", async () => {
  get.mockResolvedValueOnce(Response.json({itemId,drafts:[]}));
  await open();
  expect(await screen.findByText(/还没有找到这件商品的 Shopify 草稿/)).toBeVisible();
  expect(screen.queryByRole("button", {name:"用于 Walmart 美国站"})).toBeNull();
  expect(get).toHaveBeenCalledTimes(1);
});

it("never offers an unapproved or older version as the current one",async()=>{
  const receipt={receiptId,status:"DRAFT",observedAt:source.observedAt,version:"2",title:"Old",imageCount:0};
  get.mockResolvedValueOnce(Response.json({itemId,drafts:[
    {...receipt,state:"changed"},{...receipt,receiptId:itemId,title:"No review",state:"unconfirmed"},
  ]}));
  await open();
  expect(await screen.findByText(/商品资料已更新/)).toBeVisible();
  expect(screen.getByText(/没有完整的已审文案/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"用于 Walmart 美国站"})).toBeNull();
});

it("does not retain private text on revoked access or use a cached preview",async()=>{
  get.mockResolvedValueOnce(Response.json(history)).mockResolvedValueOnce(Response.json({code:"PERMISSION_DENIED"},{status:403}));
  const {user}=await open();
  await user.click(await screen.findByRole("button",{name:"用于 Walmart 美国站"}));
  expect(await screen.findByRole("alert")).toHaveTextContent(/权限/);
  expect(screen.queryByText(source.title)).toBeNull();
  expect(screen.queryByLabelText("商品标题")).toBeNull();
});

it("invalidates a late preview when the organization changes",async()=>{
  let finish!: (r: Response) => void;
  get.mockResolvedValueOnce(Response.json(history)).mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}));
  const {user,view}=await open();
  await user.click(await screen.findByRole("button",{name:"用于 Walmart 美国站"}));
  ctx.effectiveOrganization.id="org-b";
  view.rerender(<OwnProductDetailPage itemId={itemId} listingHistoryAvailable/>);
  expect(get.mock.calls[1]![1]?.signal?.aborted).toBe(true);
  finish(Response.json(preview));
  expect(await screen.findByRole("button",{name:"刊登记录"})).toHaveAttribute("aria-expanded","false");
  expect(screen.queryByText(source.title)).toBeNull();
});

it("allows private read without granting preview, and hides history without supply read",async()=>{
  ctx.permissions=["workbench.collection.read","workbench.supply.read"];
  get.mockResolvedValueOnce(Response.json(history));
  const {view}=await open();
  expect(await screen.findByText(source.title)).toBeVisible();
  expect(screen.queryByRole("button",{name:"用于 Walmart 美国站"})).toBeNull();
  ctx.permissions=["workbench.collection.read"];
  view.rerender(<OwnProductDetailPage itemId={itemId} listingHistoryAvailable/>);
  expect(screen.queryByRole("button",{name:"刊登记录"})).toBeNull();
});
