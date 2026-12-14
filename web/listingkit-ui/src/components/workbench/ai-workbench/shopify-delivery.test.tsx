import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ShopifyDelivery} from "./shopify-delivery";

const query=vi.hoisted(()=>vi.fn());
vi.mock("@/lib/api/supply-chain",()=>({readShopifyDelivery:query}));
afterEach(()=>{cleanup();query.mockReset()});
const target={marketId:"gid://shopify/Market/1",country:"US"};
const id="550e8400-e29b-41d4-a716-446655440000";
const receipt={sourceId:id,storeId:id,receiptId:id};
const markets=[{id:target.marketId,name:"United States",countries:["US"],shipping:"enabled"}];
const offered={...receipt,enabled:true,location:"Toronto",markets};
const check={destination:target,checkout:"not_tested",status:"blocked",digest:"a".repeat(64),
 rows:["36-37","38-39","40-41"].map((sku,i)=>({sku,available:i===0?34:33,status:"blocked",reason:"collection_missing"}))};
it("chooses a destination explicitly and checks coverage without sending a repair or release",async()=>{
 const next=vi.fn();
 query.mockResolvedValueOnce(offered).mockResolvedValueOnce({...offered,check});
 render(<ShopifyDelivery scope={Object.create(null)} draft={receipt} disabled={false} onReady={next}/>);
 fireEvent.click(screen.getByRole("button",{name:"核对发布信息"}));
 const select=await screen.findByRole("combobox");
 expect(query).toHaveBeenCalledTimes(1);
 fireEvent.change(select,{target:{value:"0"}});
 await screen.findByText("36-37");
 expect(screen.getByText("40-41")).toBeTruthy();
 expect(next).not.toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:/确认加入/})).toBeNull();
 const publicationProof={...target,version:2,digest:"c".repeat(64)};
 query.mockResolvedValueOnce({...offered,check:{...check,status:"matched",publicationProof,rows:check.rows.map(row=>({...row,status:"matched",reason:undefined}))}});
 fireEvent.click(screen.getByRole("button",{name:"重新检查"}));
 fireEvent.click(await screen.findByRole("button",{name:"继续核对发布信息"}));
 await waitFor(()=>expect(next).toHaveBeenCalledWith(publicationProof));
});
it("explains a shared source without offering a write or hiding the SKU failures",async()=>{
 const approve=vi.fn(),publish=vi.fn();
 query.mockResolvedValueOnce(offered).mockResolvedValueOnce({...offered,check:{...check,reason:"collection_shared"}});
 render(<ShopifyDelivery scope={Object.create(null)} draft={receipt} disabled={false} onReady={publish} messagePath="message" onRepair={approve}/>);
 fireEvent.click(screen.getByRole("button",{name:"核对发布信息"}));
 fireEvent.change(await screen.findByRole("combobox"),{target:{value:"0"}});
 await screen.findByText("36-37");
 expect(screen.getByRole("status")).toHaveTextContent(/共享/);
 expect(screen.getByRole("status")).not.toHaveTextContent("collection_shared");
 expect(screen.queryByRole("button",{name:/确认加入|继续核对发布/})).toBeNull();
 expect(approve).not.toHaveBeenCalled();
 expect(publish).not.toHaveBeenCalled();
});
it("does not let an unavailable check proceed",async()=>{
 const next=vi.fn();
 query.mockRejectedValueOnce(new Error("private"));
 render(<ShopifyDelivery scope={Object.create(null)} draft={receipt} disabled={false} onReady={next}/>);
 fireEvent.click(screen.getByRole("button",{name:"核对发布信息"}));
 await screen.findByRole("alert");expect(next).not.toHaveBeenCalled();
 expect(screen.queryByText(/private/)).toBeNull();
});


it("only sends the exact addition after explicit confirmation, independently of publication",async()=>{
 const approve=vi.fn(),publish=vi.fn();
 const input={...receipt,delivery:{...target,version:1,digest:check.digest},expiresAt:"2026-12-14T12:00:00Z",previewHash:"b".repeat(64),collectionId:"gid://shopify/Collection/2",collectionSourceId:"gid://shopify/CollectionConditionsSource/4"};
 const proposal={input,title:"Test slippers",collection:"Toronto US",domain:"example.myshopify.com"};
 const groups=[{id:"g",optionId:"a",option:"Standard",collections:[input.collectionId],origins:["L"],rates:[{currency:"USD",price:"8",min:"0"}]}];
 query.mockResolvedValueOnce(offered).mockResolvedValueOnce({...offered,check:{...check,groups},proposal});
 render(<ShopifyDelivery scope={Object.create(null)} draft={receipt} disabled={false} onReady={publish} messagePath="message" onRepair={approve}/>);
 fireEvent.click(screen.getByRole("button",{name:"核对发布信息"}));
 fireEvent.change(await screen.findByRole("combobox"),{target:{value:"0"}});
 const consent=await screen.findByRole("button",{name:"确认加入此系列"});
 expect(screen.getByText(/Toronto US/)).toBeInTheDocument();
 expect(approve).not.toHaveBeenCalled();
 fireEvent.click(consent);
 expect(approve).toHaveBeenCalledWith(input);
 expect(publish).not.toHaveBeenCalled();
});
