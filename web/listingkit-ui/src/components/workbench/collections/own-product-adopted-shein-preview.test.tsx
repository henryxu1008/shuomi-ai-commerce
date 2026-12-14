import {fireEvent, render, screen, waitFor} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import {OwnProductAdoptedSheinPreview} from "./own-product-adopted-shein-preview";
import {CollectionAPIError} from "@/lib/api/product-collection";

const mock = vi.hoisted(() => ({preview:vi.fn(), draft:vi.fn()}));
vi.mock("@/lib/api/product-collection", async importOriginal => ({
  ...await importOriginal<typeof import("@/lib/api/product-collection")>(),
  readAdoptedSheinPreview:mock.preview,
  accessAdoptedSheinDraft:mock.draft,
}));

it("requires a read of the original draft after an unknown save even when the same version is previewed again", async () => {
  const scope = {userId:"actor",organizationId:"org"};
  const itemId = "550e8400-e29b-41d4-a716-446655440000";
  const preview = {itemId,version:"7",title:"Saved title",sellingPoints:[],skus:[],canOpenDraft:true,saveDigest:"a".repeat(64)};
  mock.preview.mockResolvedValue(preview);
  mock.draft.mockRejectedValueOnce(new CollectionAPIError("OUTCOME_UNKNOWN", 503))
    .mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));
  render(<OwnProductAdoptedSheinPreview scope={scope} itemId={itemId}/>);
  fireEvent.change(screen.getByLabelText("已采用的商品版本号"),{target:{value:"7"}});
  fireEvent.click(screen.getByRole("button",{name:"查看预览"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存本地草稿"}));
  await screen.findByText(/暂时无法确认是否保存成功/);
  fireEvent.click(screen.getByRole("button",{name:"查看预览"}));
  await screen.findByRole("region",{name:"已采用版本预览"});
  expect(screen.queryByRole("button",{name:"保存本地草稿"})).toBeNull();
  expect(mock.draft).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button",{name:"打开已保存草稿"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"保存本地草稿"})).toBeEnabled());
  expect(mock.draft).toHaveBeenLastCalledWith(scope,itemId,"7",expect.any(AbortSignal),undefined);
});

it("opens the exact adopted version selected in Review and reopens its original draft", async () => {
  mock.preview.mockReset();
  mock.draft.mockReset();
  const scope = {userId:"actor",organizationId:"org"};
  const itemId = "550e8400-e29b-41d4-a716-446655440000";
  const savedCopy = {itemId,version:"7",title:"Original version seven",sellingPoints:[],skus:[]};
  mock.preview.mockResolvedValue({...savedCopy,canOpenDraft:true});
  mock.draft.mockResolvedValue({draftId:"original-draft",preview:savedCopy});
  render(<OwnProductAdoptedSheinPreview scope={scope} itemId={itemId} initialVersion="7"/>);

  await screen.findByText("Original version seven");
  expect(mock.preview).toHaveBeenLastCalledWith(scope,itemId,"7",expect.any(AbortSignal));
  fireEvent.click(screen.getByRole("button",{name:"打开已保存草稿"}));
  await screen.findByText("已保存本地草稿 · original-draft");
  expect(mock.draft).toHaveBeenLastCalledWith(scope,itemId,"7",expect.any(AbortSignal),undefined);
});
