import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {PODShopifyPreparationCard} from "./shopify-preparation";
import {confirmPODShopifyPreparation,previewPODShopifyPreparation,readPODShopifyPrepared} from "@/lib/api/pod";
import {MarketAPIError} from "@/lib/api/supply-market";

vi.mock("@/lib/api/pod",()=>({confirmPODShopifyPreparation:vi.fn(),previewPODShopifyPreparation:vi.fn(),readPODShopifyPrepared:vi.fn()}));
afterEach(()=>{cleanup();localStorage.clear();vi.resetAllMocks()});
const id="12752596-6056-4316-9f2f-380c97df9675";
const scope={organizationId:"org-a",userId:"user-a"};
function mount(operation=id){
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 return render(<QueryClientProvider client={client}><PODShopifyPreparationCard id={operation} scope={scope}/></QueryClientProvider>);
}
it("keeps a sent confirmation read-only after refresh and ambiguous 404",async()=>{
 vi.mocked(readPODShopifyPrepared).mockRejectedValue(new MarketAPIError("NOT_FOUND",404));
 vi.mocked(previewPODShopifyPreparation).mockResolvedValue({id,status:"READY_TO_CONFIRM",previewHash:"a".repeat(64)});
 vi.mocked(confirmPODShopifyPreparation).mockImplementation(async()=>{
  expect(localStorage.getItem("pod-save-check:"+JSON.stringify(["org-a","user-a",id]))).toBe("pending");
  throw new MarketAPIError("NOT_FOUND",404);
 });
 const page=mount();
 for(const [name,value] of [["商品 SKU","TEE-M"],["颜色","Black"],["尺码","M"],["售价（USD）","19.95"]]){
  fireEvent.change(await screen.findByRole("textbox",{name}),{target:{value}});
 }
 fireEvent.click(await screen.findByRole("button",{name:"核对商品资料"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认并保存资料"}));
 expect(await screen.findByRole("button",{name:"读取原保存结果"})).toBeEnabled();
 page.unmount();
 mount();
 const read=await screen.findByRole("button",{name:"读取原保存结果"});
 expect(screen.queryByRole("button",{name:"核对商品资料"})).toBeNull();
 fireEvent.click(read);
 await waitFor(()=>expect(readPODShopifyPrepared).toHaveBeenCalledTimes(3));
 expect(confirmPODShopifyPreparation).toHaveBeenCalledTimes(1);
});
