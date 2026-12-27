import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen,waitFor} from "@testing-library/react";
import {QueryProvider} from "@/components/providers/query-provider";
import type {CatalogEntry} from "@/lib/contracts/agent-configuration";
import {ProductSelectionFlow} from "./product-selection-flow";
import {ShopDiagnosisFlow} from "./shop-diagnosis-flow";

const authority=vi.hoisted(()=>({
  effectiveMemberId:"member-a", roles:["operator"], permissions:[] as string[],
  registerOrganizationSwitchGuard:()=>()=>{},
}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>authority}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:()=>null}));

afterEach(()=>{
  cleanup();
  localStorage.clear();
  vi.unstubAllGlobals();
});

const scope={userId:"actor",organizationId:"org"};
const key="11111111-1111-4111-8111-111111111111";
const contextId="22222222-2222-4222-8222-222222222222";
const configurationSnapshotRef={Kind:"agent-configuration-v1",ID:key,Digest:"a".repeat(64)};
const goalSummary="上次授权的原目标";
const original={
  runId:key,contextId,requestKey:key,goalSummary,phase:"stopped",revision:"2",configurationSnapshotRef,
  modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:contextId,Digest:"b".repeat(64)},
  executionMode:"read_only",modeRevision:"0",validated:false,unresolved:["受保护的来源信息"],
  usageStatus:"observed",tokens:10,costMicros:40,currency:"CNY",
};

it.each([
  ["product-selection","start"],["product-selection","resume"],
  ["shop-diagnosis","start"],["shop-diagnosis","resume"],
] as const)("only discloses a freshly authorized %s %s after access changes",async(module,kind)=>{
  const selection=module==="product-selection";
  const Flow=selection?ProductSelectionFlow:ShopDiagnosisFlow;
  const permissions=["workbench.agent.use","local_agent.write",...(selection?
    ["workbench.collection.read"]:["workbench.cockpit.stores.read","workbench.cockpit.advice.read"])];
  authority.permissions=permissions;
  authority.effectiveMemberId="member-a";
  authority.roles=["operator"];
  const agentId=selection?"product.selection.agent":"shop.operations-diagnosis.agent";
  const entry:CatalogEntry={
    agent:{agentId,activation:"NOT_ENABLED",revision:"0",activationEpoch:"0",defaultTemplate:null,updatedAt:"2026-10-14T00:00:00Z"},
    name:"原执行",description:"",definitionVersion:"v1.0.0",
    parameterSchema:selection?"product-selection-config-v1":"shop-operations-diagnosis-config-v1",
    canConfigure:false,canUse:false,canReadRuns:false,capabilities:[],
  };
  const slot="resource.pending:"+JSON.stringify([scope.userId,scope.organizationId,module]);
  const pending=JSON.stringify({kind,key,contextId,body:{configurationSnapshotRef,...(kind==="resume"?{revision:"1",feedback:goalSummary}:{})}});
  localStorage.setItem(slot,pending);
  const late=Promise.withResolvers<Response>();
  const receipt={...original,...(selection?{billingMode:"platform_points"}:{})};
  const reads=vi.fn().mockResolvedValueOnce(Response.json(receipt)).mockReturnValueOnce(late.promise)
    .mockResolvedValueOnce(Response.json({...receipt,goalSummary:"恢复读权后的原目标"}))
    .mockResolvedValueOnce(Response.json({...receipt,goalSummary:"重新核实的原目标"}));
  const requests=vi.fn(async(url:RequestInfo|URL)=>{
    if(String(url).endsWith("/contexts/"+contextId+"/runs/"+key))return reads();
    if(String(url).endsWith("/operations-cockpit/capabilities?storePage=1"))return Response.json({
      access:{goalsRead:false,goalsCreate:false,goalsManage:false,storesRead:true,factsWrite:false,alertsRead:false,adviceRead:true},
      today:"2026-10-14",stores:[],
    });
    throw new Error("Unexpected request "+url);
  });
  vi.stubGlobal("fetch",requests);
  // AgentPage remounts the detail while retaining its enclosing QueryProvider.
  const page=()=> <QueryProvider><Flow key={JSON.stringify(authority)} scope={scope} entry={entry} nonce={0}/></QueryProvider>;
  const view=render(page());
  await screen.findByText(/受保护的来源信息/);
  expect(document.body).toHaveTextContent(goalSummary);
  authority.roles=["reviewer"];
  view.rerender(page());
  await waitFor(()=>expect(reads).toHaveBeenCalledTimes(2));
  expect(document.body).not.toHaveTextContent(goalSummary);
  expect(document.body).not.toHaveTextContent("受保护的来源信息");
  await act(async()=>late.resolve(Response.json({code:"FORBIDDEN"},{status:403})));
  expect(document.body).not.toHaveTextContent(goalSummary);

  authority.permissions=permissions.slice(0,-1);
  view.rerender(page());
  expect(screen.getByRole("status")).toHaveTextContent("请确认当前身份");
  expect(reads).toHaveBeenCalledTimes(2);
  expect(document.body).not.toHaveTextContent(goalSummary);
  authority.permissions=permissions;
  // Source access may be restored without changing role or member. A cached
  // denial must not prevent a fresh owner read on returning to the detail.
  view.rerender(page());
  await screen.findByText(/恢复读权后的原目标/);
  expect(reads).toHaveBeenCalledTimes(3);
  authority.effectiveMemberId="member-b";
  view.rerender(page());
  await screen.findByText(/重新核实的原目标/);
  expect(reads).toHaveBeenCalledTimes(4);
  expect(localStorage.getItem(slot)).toBe(pending);
  for(const [url,init] of vi.mocked(fetch).mock.calls){
    expect(String(url)).not.toContain("recent-runs");
    expect(init?.method??"GET").toBe("GET");
  }
});

it.each([["prepare",false],["saved",false],["prepare",true],["saved",true]] as const)(
  "rechecks the exact store before revealing a diagnosis %s (off page %s)",async (state,offPage)=>{
  authority.effectiveMemberId="member-a";
  authority.roles=["operator"];
  authority.permissions=["workbench.agent.use","local_agent.write","workbench.cockpit.stores.read","workbench.cockpit.advice.read"];
  const entry:CatalogEntry={
    agent:{agentId:"shop.operations-diagnosis.agent",activation:"NOT_ENABLED",revision:"1",activationEpoch:"1",defaultTemplate:null,updatedAt:"2026-10-14T00:00:00Z"},
    name:"经营诊断",description:"",definitionVersion:"v1.0.0",parameterSchema:"shop-operations-diagnosis-config-v1",
    canConfigure:false,canUse:false,canReadRuns:false,capabilities:[],
  };
  const input={contextId,requestKey:key,storeId:key,startDate:"2026-10-01",endDate:"2026-10-07",goalSummary,expectedModeRevision:"0"};
  const prepared={contextId,requestKey:key,configurationSnapshotRef,modeSnapshotRef:original.modeSnapshotRef,modeRevision:"0",
    inspectionRef:{StoreID:key,StartDate:input.startDate,EndDate:input.endDate,EvidenceDigest:"c".repeat(64)},
    maximumTokens:100,maximumCostMicros:10000,maximumCallCostMicros:10000,currency:"CNY"};
  const slot=state==="prepare"?"resource.pending:"+JSON.stringify([scope.userId,scope.organizationId,"shop-diagnosis"]):
    "shop.operations-diagnosis.prepared:"+JSON.stringify([scope.userId,scope.organizationId]);
  const record=JSON.stringify(state==="prepare"?{kind:"prepare",key,body:input}:{input,prepared});
  localStorage.setItem(slot,record);
  const delayed=Promise.withResolvers<Response>();
  const capabilities=vi.fn().mockResolvedValueOnce(Response.json({
    access:{goalsRead:false,goalsCreate:false,goalsManage:false,storesRead:true,factsWrite:false,alertsRead:false,adviceRead:true},
    today:"2026-10-14",stores:[{id:key,name:"原店铺名称",platform:"temu",region:"US",status:"active"}],
  })).mockReturnValueOnce(delayed.promise);
  vi.stubGlobal("fetch",vi.fn(async(url:RequestInfo|URL)=>{
    if(String(url).endsWith("/operations-cockpit/capabilities?storePage=1")){
      if(!offPage)return capabilities();
      return Response.json({
        access:{goalsRead:false,goalsCreate:false,goalsManage:false,storesRead:true,factsWrite:false,alertsRead:false,adviceRead:true},
        today:"2026-10-14",stores:[],
      });
    }
    if(offPage&&String(url).endsWith("/operations-cockpit/capabilities?storeId="+key))return capabilities();
    if(String(url).endsWith("/contexts/"+contextId+"/runs/"+key))return Response.json({code:"NOT_FOUND"},{status:404});
    throw new Error("Unexpected request "+url);
  }));
  const page=()=> <QueryProvider><ShopDiagnosisFlow key={JSON.stringify(authority)} scope={scope} entry={entry} nonce={0}/></QueryProvider>;
  const view=render(page());
  await screen.findByText(/原店铺名称/);
  expect(document.body).toHaveTextContent(goalSummary);
  authority.roles=["reviewer"];
  view.rerender(page());
  expect(document.body).not.toHaveTextContent("原店铺名称");
  expect(document.body).not.toHaveTextContent(goalSummary);
  await waitFor(()=>expect(capabilities).toHaveBeenCalledTimes(2));
  await act(async()=>delayed.resolve(Response.json({code:"FORBIDDEN"},{status:403})));
  expect(document.body).not.toHaveTextContent(goalSummary);
  expect(localStorage.getItem(slot)).toBe(record);
  expect(vi.mocked(fetch).mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});
