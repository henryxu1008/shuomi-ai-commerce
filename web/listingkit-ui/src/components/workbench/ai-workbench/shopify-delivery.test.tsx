import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ShopifyDelivery} from "./shopify-delivery";

const query=vi.hoisted(()=>vi.fn());
vi.mock("@/lib/api/supply-chain",()=>({readShopifyDelivery:query}));
afterEach(()=>{cleanup();query.mockReset()});
const target={marketId:"gid://shopify/Market/1",country:"US"};
const receipt={sourceId:"src",storeId:"st",receiptId:"r"};
const markets=[{id:target.marketId,name:"United States",countries:["US"]}];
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
 query.mockResolvedValueOnce({...offered,check:{...check,status:"matched",rows:check.rows.map(row=>({...row,status:"matched",reason:undefined}))}});
 fireEvent.click(screen.getByRole("button",{name:"重新检查"}));
 fireEvent.click(await screen.findByRole("button",{name:"继续核对发布信息"}));
 await waitFor(()=>expect(next).toHaveBeenCalledWith({...target,digest:check.digest,version:1}));
});
it("does not let an unavailable check proceed",async()=>{
 const next=vi.fn();
 query.mockRejectedValueOnce(new Error("private"));
 render(<ShopifyDelivery scope={Object.create(null)} draft={receipt} disabled={false} onReady={next}/>);
 fireEvent.click(screen.getByRole("button",{name:"核对发布信息"}));
 await screen.findByRole("alert");expect(next).not.toHaveBeenCalled();
 expect(screen.queryByText(/private/)).toBeNull();
});
