import {afterEach,expect,it,vi} from "vitest";
import Page from "./page";
import DesignPage from "./design/page";
import OperationPage from "./operations/[id]/page";
import {PODCatalogPage,PODPreparationPage} from "@/components/workbench/pod/catalog";
const gates=vi.hoisted(()=>({connection:vi.fn(),notFound:vi.fn(()=>{throw Error("NOT_FOUND")})}));
vi.mock("next/server",()=>({connection:gates.connection}));
vi.mock("next/navigation",()=>({notFound:gates.notFound}));
afterEach(()=>{vi.unstubAllEnvs();vi.clearAllMocks()});
it("uses the existing authorized supply market for preparation but keeps SDS execution pages closed",async()=>{
 vi.stubEnv("LISTINGKIT_SUPPLY_MARKET_ENABLED","true");vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED","false");vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","true");
 const page=await Page();expect(page.type).toBe(PODPreparationPage);expect(page.props.collectionsAvailable).toBe(true);
 await expect(DesignPage({searchParams:Promise.resolve({})})).rejects.toThrow("NOT_FOUND");
 await expect(OperationPage({params:Promise.resolve({id:"d6f6ca0a-27e2-4c4a-b1aa-4505110ae635"})})).rejects.toThrow("NOT_FOUND");
});
it("runs the original catalog route only when the actual SDS installation flag is enabled",async()=>{
 vi.stubEnv("LISTINGKIT_SUPPLY_MARKET_ENABLED","true");vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED","true");
 expect((await Page()).type).toBe(PODCatalogPage);
});
it("keeps all SDS entry paths closed when supply market is unavailable",async()=>{
 vi.stubEnv("LISTINGKIT_SUPPLY_MARKET_ENABLED","false");vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED","false");
 await expect(Page()).rejects.toThrow("NOT_FOUND");
});
