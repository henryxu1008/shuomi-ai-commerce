import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ConsoleNavigation } from "../console/console-navigation";
import { FulfillmentNavigation } from "./fulfillment-navigation";

vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams() }));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it.each([[true, false], [false, true], [false, false], [true, true]])(
  "keeps observation=%s and fulfillment=%s independently advertised through normal capability discovery",
  async (observation, fulfillment) => {
    const fetch = vi.fn(async () => Response.json({ available: fulfillment, addressConfigured: true, realPlatformValidation: "NOT_RUN" }));
    vi.stubGlobal("fetch", fetch);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <FulfillmentNavigation enabled scope={{ organizationId: "org", userId: "user" }} permissions={["workbench.fulfillment.read"]}>
        <ConsoleNavigation pathname="/workbench/store-orders" ariaLabel="主导航" storeObservationsAvailable={observation} permissions={["workbench.fulfillment.read", "workbench.store.read", "workbench.store.orders.read"]} />
      </FulfillmentNavigation>
    </QueryClientProvider>);
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
    if (fulfillment) expect(await screen.findByRole("link", { name: "采购管理" })).toBeVisible();
    else expect(screen.queryByRole("link", { name: "采购管理" })).not.toBeInTheDocument();
    expect(!!screen.queryByRole("link", { name: "订单履约" })).toBe(observation || fulfillment);
  },
);

it.each([true,false])("offers only preparation after a successful unconfigured capability read, member=%s",async(readable)=>{
 const fetch=vi.fn(async()=>Response.json({available:false,addressConfigured:false,realPlatformValidation:"NOT_RUN"}));
 vi.stubGlobal("fetch",fetch);
 const permissions=readable?["workbench.fulfillment.read"]:[];
 render(<QueryClientProvider client={new QueryClient()}>
  <FulfillmentNavigation enabled scope={{organizationId:"org",userId:"user"}} permissions={permissions}>
   <ConsoleNavigation pathname="/workbench/store-orders" ariaLabel="主导航" permissions={permissions}/>
  </FulfillmentNavigation>
 </QueryClientProvider>);
 if(readable)expect(await screen.findByRole("link",{name:"履约管理 · 待配置"})).toHaveAttribute("href","/workbench/store-orders");
 else expect(screen.queryByRole("link",{name:"履约管理 · 待配置"})).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"采购管理"})).not.toBeInTheDocument();
 expect(fetch).toHaveBeenCalledTimes(readable?1:0);
});
it("does not advertise preparation for a pending or failed capability read",async()=>{
 let fail!:(reason:Error)=>void;
 const fetch=vi.fn(()=>new Promise<Response>((_,reject)=>{fail=reject}));
 vi.stubGlobal("fetch",fetch);
 const permissions=["workbench.fulfillment.read"];
 render(<QueryClientProvider client={new QueryClient()}>
  <FulfillmentNavigation enabled scope={{organizationId:"org",userId:"user"}} permissions={permissions}>
   <ConsoleNavigation pathname="/workbench/store-orders" ariaLabel="主导航" permissions={permissions}/>
  </FulfillmentNavigation>
 </QueryClientProvider>);
 await waitFor(()=>expect(fetch).toHaveBeenCalledTimes(1));
 expect(screen.queryByRole("link",{name:/履约管理|订单履约|采购管理/})).not.toBeInTheDocument();
 fail(Error("unavailable"));
 await waitFor(()=>expect(screen.queryByRole("link",{name:/履约管理|订单履约|采购管理/})).not.toBeInTheDocument());
});

it("does not use a stale full capability to open procurement while awaiting current configuration",async()=>{
 const permissions=["workbench.fulfillment.read"];
 const client=new QueryClient({defaultOptions:{queries:{staleTime:Infinity}}});
 client.setQueryData(["fulfillment","org","user","entry",permissions],{available:true,addressConfigured:true,realPlatformValidation:"NOT_RUN"});
 let finish!:(result:Response)=>void;
 const fetch=vi.fn(()=>new Promise<Response>(resolve=>{finish=resolve}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><FulfillmentNavigation enabled scope={{organizationId:"org",userId:"user"}} permissions={permissions}><ConsoleNavigation pathname="/workbench/store-orders" ariaLabel="主导航" permissions={permissions}/></FulfillmentNavigation></QueryClientProvider>);
 await waitFor(()=>expect(fetch).toHaveBeenCalledTimes(1));
 expect(screen.queryByRole("link",{name:"采购管理"})).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"订单履约"})).not.toBeInTheDocument();
 finish(Response.json({available:false,addressConfigured:false,realPlatformValidation:"NOT_RUN"}));
 expect(await screen.findByRole("link",{name:"履约管理 · 待配置"})).toBeVisible();
 expect(screen.queryByRole("link",{name:"采购管理"})).not.toBeInTheDocument();
});
