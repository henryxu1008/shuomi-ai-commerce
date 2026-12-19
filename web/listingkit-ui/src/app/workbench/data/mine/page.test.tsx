import {beforeEach,expect,it,vi} from "vitest";
vi.mock("next/server",()=>({connection:vi.fn()}));
vi.mock("next/navigation",()=>({notFound:()=>{throw new Error("not found")}}));
vi.mock("@/components/workbench/collections/collection-page",()=>({CollectionPage:()=>null}));
import Page from "./page";
beforeEach(()=>{process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED="true"});
it("passes the existing item deep link to the scoped collection reader",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440002";
 const result=await Page({searchParams:Promise.resolve({item:id})});
 expect(result.props.initialItemId).toBe(id);
});
it.each(["bad",["550e8400-e29b-41d4-a716-446655440002"]])("rejects an invalid or repeated item selector (%s)",async item=>{
 const result=await Page({searchParams:Promise.resolve({item})});
 expect(result.props.initialItemId).toBeUndefined();
});
const savedId="550e8400-e29b-41d4-a716-446655440002";
it("uses the saved selector for the no-media chooser and detail, not for default mode",async()=>{
 const normal=await Page({searchParams:Promise.resolve({item:savedId})});
 expect(normal.props.savedOnly).toBeUndefined();
 const chooser=await Page({searchParams:Promise.resolve({saved:"1"})});
 expect(chooser.props.savedOnly).toBe(true);
 expect(chooser.props.initialItemId).toBeUndefined();
 const detail=await Page({searchParams:Promise.resolve({saved:"1",batchId:savedId,item:savedId})});
 expect(detail.props).toMatchObject({savedOnly:true,initialBatchId:savedId,initialItemId:savedId});
});
it.each([{saved:"0"},{saved:["1","1"]},{saved:"1",view:"own"},{saved:"1",transfer:"[]"},{saved:"1",item:[savedId,savedId]},{saved:"1",batchId:"bad"}])("fails closed for conflicting saved query %o",async query=>{
 await expect(Page({searchParams:Promise.resolve(query)})).rejects.toThrow("not found");
});
