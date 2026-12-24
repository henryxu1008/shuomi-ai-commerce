import {beforeEach,afterEach,it,expect,vi} from "vitest";
import {render,screen,fireEvent,waitFor,cleanup} from "@testing-library/react";
import {readFileSync} from "node:fs";
import {webcrypto} from "node:crypto";
import {ResearchPanel} from "./research-panel";
import * as collection from "@/lib/api/product-collection";
import {ResearchError} from "@/lib/api/market-research";
import {researchPage} from "@/lib/contracts/market-research";
import {blankCostDraft} from "@/lib/workbench/research-cost-preview";
vi.mock("next/navigation",async original=>({...await original<object>(),useRouter:()=>({push:vi.fn()})}));

import {parseCollectionResponse,type CollectionItem} from "@/lib/contracts/product-collection";
const mock=vi.hoisted(()=>({read:vi.fn(),pickerItem:undefined as CollectionItem|undefined,context:{permissions:["workbench.collection.read","workbench.project.manage"],registerOrganizationSwitchGuard:()=>()=>{}}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>mock.context}));
vi.mock("@/lib/api/market-research",async original=>({...await original<object>(),researchRequest:mock.read}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:({onSelect,isEligible}:{onSelect:(i:unknown)=>void;isEligible:(i:unknown)=>boolean})=>{
 const item=mock.pickerItem??{id:"22222222-2222-4222-8222-222222222222",revision:1,source:{kind:"amazon_data",publicationId:id,version:"1"}};
 return isEligible(item)?<button onClick={()=>onSelect(item)}>{mock.pickerItem?.title??"核实插件来源"}</button>:<p>不支持来源已排除</p>;
}}));
vi.mock("./research-analysis-flow",async original=>({...await original<object>(),ResearchAnalysisFlow:()=> <h3>AI分析建议</h3>}));
vi.mock("./research-comparison",()=>({ResearchComparison:()=>null}));
const id="11111111-1111-4111-8111-111111111111";
const candidate={id,revision:2,state:"TO_RESEARCH",selectedLinkId:id,evidenceDigest:"a".repeat(64),observation:{title:"真实保存商品",site:"us",asin:"B000123456",sourceUrl:"https://www.amazon.com/dp/B000123456",capturedAt:"2026-11-02T00:00:00Z",parserVersion:"amazon-v1",missing:["rating"],ref:{checksum:"original",selection:{itemId:id,revision:1,publicationId:id,version:"1"}},item:{id,revision:1,source:{kind:"amazon_data",version:"1",publicationId:id}}},evidence:[],history:[]};
beforeEach(()=>{sessionStorage.clear();mock.pickerItem=undefined;mock.context.permissions=["workbench.collection.read","workbench.project.manage"];mock.read.mockReset().mockResolvedValue({items:[candidate],incomplete:false});});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.unstubAllEnvs();});

it("keeps the original human decision available while a supplier request is unresolved", async () => {
 const scope={userId:"researcher",organizationId:"organization"};
 const key="33333333-3333-4333-8333-333333333333";
 sessionStorage.setItem("resource.pending:"+JSON.stringify([scope.userId,scope.organizationId,"research-supplier-review",id,id]),JSON.stringify({key}));
 mock.read.mockImplementation(async (_scope,_project,_schema,_signal,options)=>{
  if(options?.supplier)return {items:[]};
  return {items:[{...candidate,supplierReview:true}],incomplete:false};
 });
 render(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"核对已保存货源"}));
 expect(await screen.findByRole("button",{name:"查询货源核对原请求"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"开始评估"})).toBeEnabled();
});

it.each([0,1])("preserves %i saved cards when viewing the original after one confirmed SHEIN submit", async (publishedCount) => {
 const receipt={approvalId:id,state:"CONFIRMED",requestId:"original-1",credits:5,reservedCredits:0};
 const fetcher=vi.fn().mockResolvedValueOnce(Response.json({approvalId:id,state:"NOT_STARTED"}))
  .mockResolvedValueOnce(Response.json({...receipt,publishedCount}))
  .mockResolvedValueOnce(Response.json(receipt));
 vi.stubGlobal("fetch",fetcher);
 mock.context.permissions.push("workbench.data-market.use");
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="research" showSheinTrial/>);
 fireEvent.click(await screen.findByRole("button",{name:"核对试取范围"}));
 expect(screen.getByText(/最多 20 张商品卡/)).toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"取消"}));
 expect(screen.getByRole("button",{name:"核对试取范围"})).toHaveFocus();
 expect(fetcher).toHaveBeenCalledTimes(1);
 fireEvent.click(screen.getByRole("button",{name:"核对试取范围"}));
 fireEvent.click(screen.getByRole("button",{name:"确认提交一次"}));
 expect(await screen.findByText(`实际用量 5 credits。已保存 ${publishedCount} 张商品卡。`)).toBeInTheDocument();
 expect(fetcher).toHaveBeenCalledTimes(2);
 expect(fetcher.mock.calls[1][0]).toMatch(/\/shein-us-trial\/submit$/);
 expect(new Headers(fetcher.mock.calls[1][1].headers).get("X-Expected-SHEIN-Trial-Approval-ID")).toBe(id);
 fireEvent.click(screen.getByRole("button",{name:"查看原单"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看原单"})).toBeEnabled());
 expect(screen.getByText(`实际用量 5 credits。已保存 ${publishedCount} 张商品卡。`)).toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"继续保存原单资料"})).not.toBeInTheDocument();
 expect(fetcher.mock.calls.map(([, init])=>init.method)).toEqual(["GET","POST","GET"]);
 expect(screen.getByRole("button",{name:"添加已有商品资料"})).toBeEnabled();
 expect(screen.getByRole("link",{name:"进入智能选品"})).toBeVisible();
});

it("keeps a lost submit on the original and reconciles only after checking its status", async () => {
 const fetcher=vi.fn().mockResolvedValueOnce(Response.json({approvalId:id,state:"NOT_STARTED"}))
  .mockRejectedValueOnce(new Error("connection closed"))
  .mockResolvedValueOnce(Response.json({approvalId:id,state:"UNKNOWN",requestId:"original-1",credits:null,reservedCredits:25}))
  .mockResolvedValueOnce(Response.json({approvalId:id,state:"CONFIRMED",requestId:"original-1",credits:0,reservedCredits:0}));
 vi.stubGlobal("fetch",fetcher);
 mock.context.permissions.push("workbench.data-market.use");
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="research" showSheinTrial/>);
 fireEvent.click(await screen.findByRole("button",{name:"核对试取范围"}));
 fireEvent.click(screen.getByRole("button",{name:"确认提交一次"}));
 expect(await screen.findByText(/还不能确认这次提交/)).toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"核对试取范围"})).not.toBeInTheDocument();
 expect(fetcher).toHaveBeenCalledTimes(2);
 fireEvent.click(screen.getByRole("button",{name:"查看原单"}));
 fireEvent.click(await screen.findByRole("button",{name:"核对原账"}));
 expect(await screen.findByText(/实际用量 0 credits/)).toBeInTheDocument();
 expect(fetcher.mock.calls.map(([path, init])=>[path.split("/").at(-1),init.method])).toEqual([
  ["shein-us-trial","GET"],["submit","POST"],["shein-us-trial","GET"],["reconcile","POST"],
 ]);
});

it("shows actual over-limit usage with only read access to the original", async () => {
 const fetcher=vi.fn().mockResolvedValue(Response.json({approvalId:id,state:"OVER_LIMIT",requestId:"original-1",credits:26,reservedCredits:0}));
 vi.stubGlobal("fetch",fetcher);
 mock.context.permissions.push("workbench.data-market.use");
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="research" showSheinTrial/>);
 expect(await screen.findByText(/实际用量 26 credits/)).toBeInTheDocument();
 expect(screen.getByRole("button",{name:"查看原单"})).toBeVisible();
 expect(screen.queryByRole("button",{name:/核对试取范围|继续保存原单资料|核对原账/})).not.toBeInTheDocument();
 expect(fetcher.mock.calls.map(([, init])=>init.method)).toEqual(["GET"]);
});

it("removes the entry and original receipt when a fresh read denies access", async () => {
 const fetcher=vi.fn().mockResolvedValueOnce(Response.json({approvalId:id,state:"UNKNOWN",requestId:"private-receipt",credits:null,reservedCredits:25}))
  .mockResolvedValueOnce(Response.json({code:"FORBIDDEN"},{status:403}));
 vi.stubGlobal("fetch",fetcher);
 mock.context.permissions.push("workbench.data-market.use");
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="research" showSheinTrial/>);
 expect(await screen.findByText(/private-receipt/)).toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"查看原单"}));
 await waitFor(()=>expect(screen.queryByRole("region",{name:"SHEIN 美国站首试"})).not.toBeInTheDocument());
 expect(screen.queryByText(/private-receipt/)).not.toBeInTheDocument();
 expect(fetcher.mock.calls.map(([, init])=>init.method)).toEqual(["GET","GET"]);
});
it("places optional analysis before the independent human decision in selection review",async()=>{
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 const decision=await screen.findByRole("button",{name:"开始评估"});
 expect(screen.getByRole("heading",{name:"AI分析建议"}).compareDocumentPosition(decision)&Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});
it("shows original missing facts without dispatching a command on open",async()=>{
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false}/>);
 expect(await screen.findByText("真实保存商品")).toBeInTheDocument();
 expect(screen.getByRole("heading",{name:"重点商品比较"})).toBeVisible();
 expect(screen.queryByText(/先确认分析设置和费用/)).toBeNull();
 fireEvent.click(screen.getByText("查看资料与缺项",{exact:true}));
 expect(screen.getByText("评分",{exact:true})).toBeVisible();
 expect(screen.queryByText(/rating/)).not.toBeInTheDocument();
 expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});
it("links and switches the original SHEIN evidence, then masks the withdrawn card and reason", async () => {
 const fixture=JSON.parse(readFileSync("../../docs/architecture/evidence/shein-us-data-v1-p1-p2.json", "utf8"));
 function original(name:"P1"|"P2") {
  const {selection,publication,job,observationUtf8}=fixture.publications[name];
  const card=JSON.parse(observationUtf8);
  const item={id:selection.itemId,batchId:id,title:card.title,source:publication.source,revision:selection.revision,createdAt:candidate.observation.capturedAt};
  return {selection,card,item,observation:{...candidate.observation,site:"",asin:"",title:card.title,sourceUrl:card.sourceUrl,capturedAt:"",parserVersion:card.parserVersion,missing:card.missing,
   shein:{market:card.market,nativeGoodsId:card.nativeGoodsId,price:card.price},query:{...job.query,asinCount:0,limit:0,fields:[]},
   batchId:id,item,ref:{selection,source:publication.source,jobId:job.jobId,queryRef:job.queryRef,checksum:publication.rawReference.checksum,observationVersion:"1",observationEncodingVersion:"shein-us-observation-json-v1"}}};
 }
 const p1=original("P1"),p2=original("P2"),otherLink="33333333-3333-4333-8333-333333333333";
 const {item,selection,card}=p1;
 const amazonItem={...item,id,title:"Amazon 样例",source:{...item.source,kind:"amazon_data"}};
 expect(parseCollectionResponse("items",{items:[amazonItem,item],total:2})).toMatchObject({items:[{source:{kind:"amazon_data"}},{source:{kind:"shein_us_data"}}]});
 expect(parseCollectionResponse("batches",{items:[{id,name:"Amazon 数据",kind:"amazon_data",revision:1,count:1,createdAt:item.createdAt,supplyTransferSupported:true},{id:selection.itemId,name:"SHEIN 数据",kind:"shein_us_data",revision:1,count:1,createdAt:item.createdAt,supplyTransferSupported:false}],total:2})).not.toBeNull();
 const reason="仅绑定 P1 的人工理由";
 const history={state:"APPROVED_FOR_TEST",reason,evidenceDigest:candidate.evidenceDigest,revision:1,at:item.createdAt};
 const evidence=[{id,observation:p1.observation},{id:otherLink,observation:p2.observation}];
 const first={...candidate,state:"APPROVED_FOR_TEST",observation:p1.observation,reason,history:[history],evidence};
 const switched={...first,state:"TO_RESEARCH",reason:undefined,revision:3,selectedLinkId:otherLink,observation:p2.observation};
 const capturedAt="2026-11-02T01:02:03,123Z";
 const timed=researchPage.parse({items:[{...first,observation:{...p1.observation,capturedAt}}],incomplete:false});
 expect(timed.items[0].observation?.capturedAt).toBe(capturedAt);
 let response=researchPage.parse({items:[first],incomplete:false});
 mock.pickerItem=item;
 mock.read.mockImplementation(async(_scope,_project,_schema,_signal,options)=>{
  if(options?.intent?.body.action==="select") response=researchPage.parse({items:[switched],incomplete:false});
  return response;
 });
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false}/>);
 expect(await screen.findByText("SHEIN 美国站商品卡片")).toBeInTheDocument();
 expect(screen.getByText(/USD 38\.88/)).toBeInTheDocument();
 expect(screen.getByRole("link",{name:/查看来源页面/})).toHaveAttribute("href",card.sourceUrl);
 expect(screen.getByRole("checkbox")).toBeDisabled();
 expect(screen.queryByRole("button",{name:"开始评估"})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"添加已有商品资料"}));
 fireEvent.click(screen.getByRole("button",{name:card.title}));
 await waitFor(()=>expect(mock.read.mock.calls.find(call=>call[4]?.intent)?.[4].intent.body).toEqual({action:"link",selections:[selection]}));
 fireEvent.click(await screen.findByText(/已收集的资料记录/));
 fireEvent.click(screen.getByRole("button",{name:"使用这份资料"}));
 expect(await screen.findByText(/USD 36\.50/)).toBeInTheDocument();
 expect(mock.read.mock.calls.map(call=>call[4]?.intent?.body)).toContainEqual({action:"select",candidateId:id,expectedRevision:2,linkId:otherLink});
 fireEvent.click(screen.getByText(/过往选择记录/));
 expect(screen.getByText(reason)).toBeVisible();
 response=researchPage.parse({items:[{...switched,evidence:[{id},evidence[1]],history:[{...history,reason:undefined,evidenceDigest:undefined}]}],incomplete:false});
 fireEvent.click(screen.getByRole("button",{name:"刷新商品资料"}));
 await screen.findByText(/USD 36\.50/);
 expect(screen.getByText("这份资料暂时无法查看")).toBeInTheDocument();
 expect(screen.queryByText(/USD 38\.88/)).not.toBeInTheDocument();
 expect(screen.queryByText(reason)).not.toBeInTheDocument();
});
it("focuses the requested function while keeping selected candidates and avoiding commands between steps",async()=>{
 const scope={userId:"u",organizationId:"o"};
 const view=render(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection" workflowStep="decisions"/>);
 await screen.findByRole("button",{name:"开始评估"});
 await waitFor(()=>expect(document.getElementById("research-decisions")).toHaveFocus());
 fireEvent.click(screen.getByRole("checkbox"));expect(screen.getByRole("checkbox")).toBeChecked();
 view.rerender(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection" workflowStep="transfer"/>);
 await waitFor(()=>expect(document.getElementById("research-transfer")).toHaveFocus());
 expect(screen.getByRole("checkbox")).toBeChecked();expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});
it("focuses the visible handoff sections without showing ordinary analysis",async()=>{
 const scope={userId:"u",organizationId:"o"};
 const view=render(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection" researchToken="token" workflowStep="decisions"/>);
 await waitFor(()=>expect(document.getElementById("research-decisions")).toHaveFocus());
 expect(document.getElementById("research-evidence")).toBeNull();
 expect(screen.queryByText("AI分析建议")).toBeNull();
 view.rerender(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection" researchToken="token" workflowStep="transfer"/>);
 await waitFor(()=>expect(document.getElementById("research-transfer")).toHaveFocus());
 expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});
it("keeps the original unknown write and recovers it by readonly key lookup",async()=>{mock.read.mockImplementation(async(_s,_p,_z,_a,options)=>{if(options?.intent)throw new ResearchError("OUTCOME_UNKNOWN");if(options?.lookup)return {key:options.lookup,candidateIds:[id],replayed:true};return {items:[candidate],incomplete:false};});render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false}/>);fireEvent.click(await screen.findByRole("button",{name:"开始评估"}));await screen.findByRole("button",{name:"查询操作结果"});const original=mock.read.mock.calls.find(c=>c[4]?.intent)?.[4].intent;fireEvent.click(screen.getByRole("button",{name:"查询操作结果"}));await waitFor(()=>expect(mock.read.mock.calls.some(c=>c[4]?.lookup===original.key)).toBe(true));expect(mock.read.mock.calls.filter(c=>c[4]?.intent)).toHaveLength(1);});
it("masks unavailable evidence and keeps archived projects readonly",async()=>{mock.read.mockResolvedValue({items:[{...candidate,observation:undefined,evidenceDigest:undefined}],incomplete:false});render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived/>);expect(await screen.findByText("这份资料暂时无法查看")).toBeInTheDocument();expect(screen.queryByText("真实保存商品")).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"开始评估"})).not.toBeInTheDocument();});

it("clears a definite unsupported-origin rejection and lets research continue",async()=>{
 mock.read.mockImplementation(async(_s,_p,_z,_a,options)=>{if(options?.intent)throw new ResearchError("SOURCE_NOT_SUPPORTED");return {items:[candidate],incomplete:false};});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false}/>);
 await screen.findByText("真实保存商品");fireEvent.click(screen.getByRole("button",{name:"添加已有商品资料"}));fireEvent.click(screen.getByRole("button",{name:"核实插件来源"}));
 await screen.findByText(/这份资料暂不能用于调研/);
 await waitFor(()=>expect(screen.queryByRole("button",{name:"查询操作结果"})).not.toBeInTheDocument());
 expect(screen.getByRole("button",{name:"开始评估"})).toBeEnabled();expect(screen.getByText("不支持来源已排除")).toBeInTheDocument();
});

it("carries five exact observations through a bounded URL and restores the complete comparison", async () => {
 vi.stubGlobal("crypto",webcrypto);
 const scope={userId:"u",organizationId:"o"};
 const ids=Array.from({length:5},(_,i)=>`11111111-1111-4111-8111-${String(i+1).padStart(12,"0")}`);
 const rows=ids.map((key,i)=>({
  ...candidate,id:key,selectedLinkId:key,evidenceDigest:(i+1).toString().repeat(64),
  observation:{...candidate.observation,title:`已保存观察 ${i+1}`,ref:{...candidate.observation.ref,selection:{...candidate.observation.ref.selection,itemId:key,publicationId:key}}},
 }));
 mock.read.mockResolvedValue({items:rows,incomplete:false});
 const before=render(<ResearchPanel scope={scope} projectId={id} archived={false} view="research"/>);
 await screen.findByRole("checkbox",{name:"已保存观察 5"});
 for(const box of screen.getAllByRole("checkbox")) fireEvent.click(box);
 const sample=await waitFor(()=>{
  const link=screen.getByRole("link",{name:"进入智能选品"});
  const value=new URL(link.getAttribute("href")!,"https://app.example").searchParams.get("sample");
  expect(value).toBeTruthy();
  return value!;
 });
 expect(sample.length).toBeLessThan(256);
 expect(sample).not.toContain("originalPublicationId");
 before.unmount();

 // The destination may return the same candidates in a different order.
 mock.read.mockResolvedValue({items:rows.toReversed(),incomplete:false});
 const after=render(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection" sample={sample}/>);
 await waitFor(()=>expect(screen.getAllByRole("checkbox",{checked:true})).toHaveLength(5));
 after.unmount();
 const variants=[
  {scope,projectId:id,items:[{...rows[0],revision:3},...rows.slice(1)]},
  {scope,projectId:id,items:[{...rows[0],selectedLinkId:ids[1]},...rows.slice(1)]},
  {scope,projectId:id,items:[{...rows[0],observation:{...rows[0].observation,ref:{...rows[0].observation.ref,selection:{...rows[0].observation.ref.selection,version:"2"}}}},...rows.slice(1)]},
  {scope,projectId:id,items:rows.slice(1)},
  {scope:{...scope,organizationId:"another-organization"},projectId:id,items:rows},
  {scope:{...scope,userId:"another-user"},projectId:id,items:rows},
  {scope,projectId:ids[1],items:rows},
 ];
 for(const variant of variants){
  mock.read.mockResolvedValue({items:variant.items,incomplete:false});
  const view=render(<ResearchPanel scope={variant.scope} projectId={variant.projectId} archived={false} view="selection" sample={sample}/>);
  expect(await screen.findByText("所选商品资料已更新或暂时无法查看，请重新选择。")).toBeVisible();
  expect(screen.queryAllByRole("checkbox",{checked:true})).toHaveLength(0);
  view.unmount();
 }
 expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});

it("keeps rejecting a stale comparison from previously generated links",async()=>{
 const other="33333333-3333-4333-8333-333333333333",second={...candidate,id:other,selectedLinkId:other,observation:{...candidate.observation,title:"第二项观察",ref:{...candidate.observation.ref,selection:{...candidate.observation.ref.selection,itemId:other}}}};
 mock.read.mockResolvedValue({items:[candidate,second],incomplete:false});
 const view=render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="research"/>);
 await screen.findByText("真实保存商品");for(const checkbox of screen.getAllByRole("checkbox"))fireEvent.click(checkbox);
 const sample=JSON.stringify([candidate,second].map(row=>({candidateId:row.id,expectedRevision:String(row.revision),linkId:row.selectedLinkId,evidenceDigest:row.evidenceDigest,selection:{itemId:row.observation.ref.selection.itemId,expectedRevision:String(row.observation.ref.selection.revision),originalPublicationId:row.observation.ref.selection.publicationId,originalVersion:row.observation.ref.selection.version}})));
 view.unmount();mock.read.mockResolvedValue({items:[{...candidate,revision:3},second],incomplete:false});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection" sample={sample}/>);
 await screen.findByText("所选商品资料已更新或暂时无法查看，请重新选择。");expect(screen.getAllByRole("checkbox").every(v=>!(v as HTMLInputElement).checked)).toBe(true);
});

it("hands only the selected approved observations to the original per-batch confirmation",async()=>{
 const secondId="33333333-3333-4333-8333-333333333333",pendingId="44444444-4444-4444-8444-444444444444";
 const batchA="55555555-5555-4555-8555-555555555555",batchB="66666666-6666-4666-8666-666666666666";
 const first={...candidate,state:"APPROVED_FOR_TEST",observation:{...candidate.observation,batchId:batchA}};
 const second={...candidate,id:secondId,state:"APPROVED_FOR_TEST",observation:{...candidate.observation,title:"另一批已批准样本",batchId:batchB,ref:{...candidate.observation.ref,selection:{...candidate.observation.ref.selection,itemId:secondId}}}};
 const pending={...candidate,id:pendingId,observation:{...candidate.observation,title:"尚未决定的样本",batchId:batchA,ref:{...candidate.observation.ref,selection:{...candidate.observation.ref.selection,itemId:pendingId}}}};
 mock.read.mockResolvedValue({items:[first,second,pending],incomplete:false});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection" workflowStep="transfer"/>);
 await screen.findByRole("heading",{name:"尚未决定的样本"});for(const checkbox of screen.getAllByRole("checkbox"))fireEvent.click(checkbox);
 const links=screen.getAllByRole("link",{name:/批次 \d+ · 核对 1 件商品/});expect(links).toHaveLength(2);
 const transfers=links.map(link=>new URL(link.getAttribute("href")!,"https://app.example"));
 expect(transfers.map(url=>url.pathname)).toEqual(["/workbench/data/mine","/workbench/data/mine"]);
 expect(transfers.map(url=>url.searchParams.get("batchId"))).toEqual([batchA,batchB]);
 expect(transfers.map(url=>JSON.parse(url.searchParams.get("transfer")!))).toEqual([[first.observation.ref.selection],[second.observation.ref.selection]]);
 expect(mock.read.mock.calls.every(call=>!call[4]?.intent)).toBe(true);
});

// The authoritative formula and source revalidation moved to Research's preview.
// The page still owns identity isolation and the original pending command.
function assessmentReads(value={...candidate,assessment:true,state:"PENDING_CONFIRMATION"},preview:()=>Promise<unknown>=async()=>({input:blankCostDraft(),result:{status:"INSUFFICIENT_INPUT",fields:["price"]},ruleVersion:"manual-unit-economics-v1"})) {
 mock.read.mockImplementation(async(_scope,_project,_schema,_signal,options)=>{
  if(options?.assessment?.preview)return preview();
  if(options?.assessment)return {items:[]};
  if(options?.intent)throw new ResearchError("OUTCOME_UNKNOWN");
  return {items:[value],incomplete:false};
 });
}
it("uses the server preview and keeps the unreferenced human decision available",async()=>{
 assessmentReads();
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));
 fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));
 expect(await screen.findByText("资料仍有缺项")).toBeVisible();
 expect(mock.read.mock.calls.filter(call=>call[4]?.assessment?.preview)).toHaveLength(1);
 expect(mock.read.mock.calls.some(call=>call[4]?.intent)).toBe(false);
 fireEvent.change(screen.getByRole("textbox",{name:"选择理由"}),{target:{value:"继续核对货源条件"}});
 fireEvent.click(screen.getByRole("button",{name:"批准测试"}));
 await waitFor(()=>expect(mock.read.mock.calls.find(call=>call[4]?.intent)?.[4].intent.body).toEqual({action:"decide",candidateId:id,expectedRevision:2,evidenceDigest:"a".repeat(64),state:"APPROVED_FOR_TEST",reason:"继续核对货源条件"}));
});
it("edits only one candidate at a time and never transfers private assumptions to another",async()=>{
 const other={...candidate,id:"22222222-2222-4222-8222-222222222222",assessment:true};
 mock.read.mockImplementation(async(_s,_p,_schema,_signal,options)=>options?.assessment?{items:[]}:{items:[{...candidate,assessment:true},other],incomplete:false});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 const open=await screen.findAllByRole("button",{name:"填写经营假设"});fireEvent.click(open[0]);fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"30"}});
 fireEvent.click(screen.getByRole("button",{name:"填写经营假设"}));
 expect(screen.getAllByRole("form",{name:"经营假设和参考试算"})).toHaveLength(1);expect(screen.getByLabelText("假设售价（USD/件）")).toHaveValue("");
});
it("carries the explicitly chosen immutable assessment into the original human decision",async()=>{
 const recordId="33333333-3333-4333-8333-333333333333";
 const ref={assessmentId:recordId,revision:1,contextHash:"c".repeat(64),inputHash:"d".repeat(64)};
 const record={id:recordId,candidateRevision:2,at:"2026-11-09T00:00:00Z",applicability:"CURRENT",detail:{ref,input:blankCostDraft(),result:{status:"INSUFFICIENT_INPUT",fields:["price"]},market:{itemId:id,revision:1,publicationId:id,version:"1"},supplierBinding:"UNKNOWN",ruleVersion:"manual-unit-economics-v1"}};
 mock.read.mockImplementation(async(_scope,_project,_schema,_signal,options)=>options?.assessment?.id?record:options?.assessment?{items:[record]}:options?.intent?{key:options.intent.key,candidateIds:[id],revisions:{[id]:3},replayed:false,assessmentRef:ref}:{items:[{...candidate,assessment:true,state:"PENDING_CONFIRMATION"}],incomplete:false});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"查看并使用此记录中的条件"}));
 await screen.findByText("本次明确引用经营评估："+recordId);
 fireEvent.change(screen.getByRole("textbox",{name:"选择理由"}),{target:{value:"已明确考虑待补费用"}});
 fireEvent.click(screen.getByRole("button",{name:"批准测试"}));
 await waitFor(()=>expect(mock.read.mock.calls.find(call=>call[4]?.intent)?.[4].intent.body.assessmentRef).toEqual(ref));
});
it.each(["account","organization","project","permission","archived"])("discards private unsaved conditions on %s changes",async change=>{
 assessmentReads();const scope={userId:"u",organizationId:"o"};
 const result=render(<ResearchPanel scope={scope} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));
 fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"30"}});
 if(change==="permission")mock.context.permissions=["workbench.collection.read"];
 const nextScope=change==="account"?{...scope,userId:"another"}:change==="organization"?{...scope,organizationId:"another"}:scope;
 result.rerender(<ResearchPanel scope={nextScope} projectId={change==="project"?"22222222-2222-4222-8222-222222222222":id} archived={change==="archived"} view="selection"/>);
 await waitFor(()=>expect(screen.queryByRole("form",{name:"经营假设和参考试算"})).not.toBeInTheDocument());
});
it.each(["AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","PERMISSION_DENIED","INVALID_UPSTREAM_RESPONSE","REVISION_CONFLICT"])("clears protected conditions after definite %s",async code=>{
 assessmentReads(undefined,async()=>{throw new ResearchError(code)});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));const price=screen.getByLabelText("假设售价（USD/件）");fireEvent.change(price,{target:{value:"30"}});
 fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));
 expect(await screen.findByText(/原商品资料已变化或暂不可读/)).toBeVisible();expect(price).toHaveValue("");
});
it.each(["DEPENDENCY_UNAVAILABLE","DEADLINE_EXCEEDED"])("retains unsaved conditions after transient %s",async code=>{
 assessmentReads(undefined,async()=>{throw new ResearchError(code)});
 render(<ResearchPanel scope={{userId:"u",organizationId:"o"}} projectId={id} archived={false} view="selection"/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));const price=screen.getByLabelText("假设售价（USD/件）");fireEvent.change(price,{target:{value:"30"}});
 fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));expect(await screen.findByText(/已保留输入/)).toBeVisible();expect(price).toHaveValue("30");
});
it("keeps a lost assessment save in the existing session journal and reconciles the same key after remount",async()=>{
 assessmentReads();const scope={userId:"u",organizationId:"o"};const props={scope,projectId:id,archived:false,view:"selection" as const};
 const view=render(<ResearchPanel {...props}/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"30"}});fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));await screen.findByText("资料仍有缺项");
 fireEvent.click(screen.getByRole("button",{name:"保存本次评估"}));await screen.findByText("上一次操作还没有确认结果。");
 const sent=mock.read.mock.calls.find(call=>call[4]?.intent)?.[4].intent;
 expect(sent.body.assessment.cost.price).toBe("30");
 const storageKey="resource.pending:"+JSON.stringify(["u","o","research",id]);expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(sent);expect(localStorage.getItem(storageKey)).toBeNull();
 view.unmount();
 mock.read.mockImplementation(async(_scope,_project,_schema,_signal,options)=>options?.lookup?{key:sent.key,candidateIds:[id],revisions:{[id]:3},replayed:true,assessmentRef:{assessmentId:sent.key,revision:1,inputHash:"a".repeat(64),contextHash:"b".repeat(64)}}:options?.assessment?{items:[]}:{items:[{...candidate,assessment:true}],incomplete:false});
 render(<ResearchPanel {...props}/>);fireEvent.click(await screen.findByRole("button",{name:"查询操作结果"}));
 await waitFor(()=>expect(sessionStorage.getItem(storageKey)).toBeNull());expect(mock.read.mock.calls.filter(call=>call[4]?.intent)).toHaveLength(1);expect(mock.read.mock.calls.find(call=>call[4]?.lookup)?.[4].lookup).toBe(sent.key);
});

it("shows the original assessment, price and currency before retrying the exact session command",async()=>{
 assessmentReads();const scope={userId:"u",organizationId:"o"};const props={scope,projectId:id,archived:false,view:"selection" as const};
 const view=render(<ResearchPanel {...props}/>);
 fireEvent.click(await screen.findByRole("button",{name:"填写经营假设"}));fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"30"}});fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));await screen.findByText("资料仍有缺项");
 fireEvent.click(screen.getByRole("button",{name:"保存本次评估"}));await screen.findByText("上一次操作还没有确认结果。");
 const sent=mock.read.mock.calls.find(call=>call[4]?.intent)?.[4].intent;
 expect(sent.body.assessment.cost.price).toBe("30");
 const storageKey="resource.pending:"+JSON.stringify(["u","o","research",id]);expect(JSON.parse(sessionStorage.getItem(storageKey)!)).toEqual(sent);expect(localStorage.getItem(storageKey)).toBeNull();
 view.unmount();

 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{if(o?.lookup)throw new ResearchError("NOT_FOUND",404);if(o?.intent)throw new ResearchError("OUTCOME_UNKNOWN",503);return o?.assessment?{items:[]}:{items:[candidate],incomplete:false}});
 render(<ResearchPanel {...props}/>);fireEvent.click(await screen.findByRole("button",{name:"查询操作结果"}));
 const retry=await screen.findByRole("button",{name:"按原内容重试"});const disclosure=screen.getByRole("region",{name:"核对原操作"});
 expect(disclosure).toHaveTextContent("保存本次评估");
 expect(disclosure).toHaveTextContent("真实保存商品");
 expect(disclosure).toHaveTextContent("假设售价 30 USD/件");
 expect(disclosure).toHaveTextContent("采购币种 "+sent.body.assessment.cost.purchaseCurrency);
 expect(disclosure).toHaveTextContent("商品版本 2");
 fireEvent.click(retry);await waitFor(()=>expect(mock.read.mock.calls.filter(c=>c[4]?.intent).map(c=>c[4].intent)).toEqual([sent,sent]));
});

const pendingScope={userId:"u",organizationId:"o"};
const pendingKey="resource.pending:"+JSON.stringify(["u","o","research",id]);
const pendingDecision={key:"22222222-2222-4222-8222-222222222222",body:{action:"decide",candidateId:id,expectedRevision:2,evidenceDigest:candidate.evidenceDigest,state:"REJECTED",reason:"运费超出目标"}};
it.each(["changed","hidden","unavailable","different page","denied"])("masks a pending decision and blocks replay on %s",async scenario=>{
 sessionStorage.setItem(pendingKey,JSON.stringify(pendingDecision));
 const item={...candidate,state:"PENDING_CONFIRMATION",revision:scenario==="changed"?3:2,observation:scenario==="hidden"?undefined:candidate.observation};
 if(scenario==="denied")mock.context.permissions=["workbench.project.manage"];
 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{
  if(o?.lookup)throw new ResearchError("NOT_FOUND",404);
  if(scenario==="unavailable")throw new ResearchError("DEPENDENCY_UNAVAILABLE",503);
  return {items:scenario==="different page"?[]:[item],incomplete:false};
 });
 render(<ResearchPanel scope={pendingScope} projectId={id} archived={false} view="selection"/>);
 const check=screen.getByRole("button",{name:"查询操作结果"});
 fireEvent.click(check);await waitFor(()=>expect(check).toBeEnabled());
 expect(screen.queryByText(/运费超出目标/)).toBeNull();
 expect(screen.queryByRole("button",{name:"按原内容重试"})).toBeNull();
 expect(sessionStorage.getItem(pendingKey)).toBeTruthy();
 expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});

it("reveals the original decision, reason and evidence and drops an old absence proof on a failed second lookup",async()=>{
 sessionStorage.setItem(pendingKey,JSON.stringify(pendingDecision));
 let found=false;
 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{
  if(o?.lookup)throw found?new ResearchError("FORBIDDEN",403):new ResearchError("NOT_FOUND",404);
  return {items:[{...candidate,state:"PENDING_CONFIRMATION"}],incomplete:false};
 });
 render(<ResearchPanel scope={pendingScope} projectId={id} archived={false} view="selection"/>);
 const check=screen.getByRole("button",{name:"查询操作结果"});
 fireEvent.click(check);
 const details=await screen.findByRole("region",{name:"核对原操作"});
 expect(details).toHaveTextContent("真实保存商品");
 expect(details).toHaveTextContent("放弃该商品");
 expect(details).toHaveTextContent("运费超出目标");
 expect(details).toHaveTextContent("未引用经营评估");
 found=true;fireEvent.click(check);
 await waitFor(()=>expect(check).toBeEnabled());
 expect(screen.queryByText(/运费超出目标/)).toBeNull();
 expect(screen.queryByRole("button",{name:"按原内容重试"})).toBeNull();
});

it.each(["select","unlink"])("discloses the exact alternative observation before a pending %s",async action=>{
 const linkId="33333333-3333-4333-8333-333333333333";
 const command={key:pendingDecision.key,body:{action,candidateId:id,expectedRevision:2,linkId}};
 sessionStorage.setItem(pendingKey,JSON.stringify(command));
 const evidence=[{id:linkId,observation:{...candidate.observation,title:"原先操作的资料"}}];
 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{
  if(o?.lookup)throw new ResearchError("NOT_FOUND",404);
  if(o?.intent)throw new ResearchError("OUTCOME_UNKNOWN",503);
  return {items:[{...candidate,evidence}],incomplete:false};
 });
 render(<ResearchPanel scope={pendingScope} projectId={id} archived={false}/>);
 fireEvent.click(screen.getByRole("button",{name:"查询操作结果"}));
 const details=await screen.findByRole("region",{name:"核对原操作"});
 expect(details).toHaveTextContent("原先操作的资料");
 expect(details).not.toHaveTextContent("真实保存商品");
 expect(details).toHaveTextContent(action==="select"?"使用这份资料":"从项目移除资料");
 fireEvent.click(screen.getByRole("button",{name:"按原内容重试"}));
 await waitFor(()=>expect(mock.read.mock.calls.find(c=>c[4]?.intent)?.[4].intent).toEqual(command));
});

it("checks collection ownership and the original item version before linking",async()=>{
 const item={...candidate.observation.item,title:"原商品",batchId:id,createdAt:"2026-11-02T00:00:00Z",source:{...candidate.observation.item.source,kind:"amazon_data" as const,productKey:id}};
 const readItem=vi.spyOn(collection,"readCollectionItem").mockResolvedValue({item,product:{}});
 const command={key:pendingDecision.key,body:{action:"link",selections:[candidate.observation.ref.selection]}};
 sessionStorage.setItem(pendingKey,JSON.stringify(command));
 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{
  if(o?.lookup)throw new ResearchError("NOT_FOUND",404);
  return {items:[],incomplete:false};
 });
 try{
  render(<ResearchPanel scope={pendingScope} projectId={id} archived={false}/>);
  const check=screen.getByRole("button",{name:"查询操作结果"});
  fireEvent.click(check);
  expect(await screen.findByRole("region",{name:"核对原操作"})).toHaveTextContent("原商品");
  readItem.mockResolvedValueOnce({item:{...item,revision:2},product:{}});
  fireEvent.click(check);
  await waitFor(()=>expect(check).toBeEnabled());
  expect(screen.queryByRole("button",{name:"按原内容重试"})).toBeNull();
  expect(mock.read.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
 }finally{readItem.mockRestore();}
});

it("does not disclose the decision reason when its exact assessment is no longer readable",async()=>{
 const assessmentRef={assessmentId:id,revision:1,inputHash:"a".repeat(64),contextHash:"b".repeat(64)};
 const command={...pendingDecision,body:{...pendingDecision.body,assessmentRef}};
 sessionStorage.setItem(pendingKey,JSON.stringify(command));
 mock.read.mockImplementation(async(_s,_p,_z,_a,o)=>{
  if(o?.lookup)throw new ResearchError("NOT_FOUND",404);
  if(o?.assessment)return {id,applicability:"DETAIL_UNAVAILABLE"};
  return {items:[candidate],incomplete:false};
 });
 render(<ResearchPanel scope={pendingScope} projectId={id} archived={false}/>);
 fireEvent.click(screen.getByRole("button",{name:"查询操作结果"}));
 await screen.findByText(/尚未核实原商品/);
 expect(mock.read.mock.calls.some(c=>c[4]?.assessment?.id===id)).toBe(true);
 expect(screen.queryByText(/运费超出目标/)).toBeNull();
 expect(screen.queryByRole("button",{name:"按原内容重试"})).toBeNull();
});
