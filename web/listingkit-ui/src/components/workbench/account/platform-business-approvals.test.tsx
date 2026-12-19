import {afterEach, expect, it, vi} from "vitest";
import {cleanup, render, screen, within} from "@testing-library/react";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {PlatformPurposeApproval} from "./platform-business-approvals";

const props={scope:{organizationId:"fixture-org",userId:"fixture-actor"},member:"fixture-member",
 organizationName:"隔离企业",canPublish:true,disabled:false};
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});

it("explains each missing purpose without a fake refresh or publish action",async()=>{
 const fetch=vi.fn(async(input:RequestInfo|URL)=>Response.json({
  organizationId:props.scope.organizationId, revision:"NONE", target:null,
  result:String(input).endsWith("/platform-acquisition-title")?{enabled:false,organizationId:""}:{enabled:false},
 }));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={new QueryClient()}>
  <PlatformPurposeApproval {...props} kind="store"/>
  <PlatformPurposeApproval {...props} kind="title"/>
 </QueryClientProvider>);
 const store=within(screen.getByRole("region",{name:"聊天中识别店铺"}));
 const title=within(screen.getByRole("region",{name:"聊天中生成英文商品标题"}));
 expect(await store.findByText(/缺少可发布的店铺识别配置/)).toBeVisible();
 expect(await title.findByText(/缺少可发布的英文标题配置/)).toBeVisible();
 expect(store.queryAllByRole("button")).toHaveLength(0);
 expect(title.queryAllByRole("button")).toHaveLength(0);
 expect(fetch.mock.calls).toHaveLength(2);
});

it("does not reveal a publish action to a viewing-only maintainer",async()=>{
 const fetch=vi.fn(async()=>Response.json({organizationId:props.scope.organizationId, revision:"NONE",
  result:{enabled:false,organizationId:""},
  target:{version:"a".repeat(64),approval:{enabled:true,organizationId:props.scope.organizationId,
   validUntil:"2027-05-01T00:00:00Z",priceVersion:"fixture-price"}},
 }));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={new QueryClient()}>
  <PlatformPurposeApproval {...props} kind="title" canPublish={false}/>
 </QueryClientProvider>);
 expect(await screen.findByText(/当前权限只能查看/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"发布标题批准"})).not.toBeInTheDocument();
 expect(fetch.mock.calls).toHaveLength(1);
});
