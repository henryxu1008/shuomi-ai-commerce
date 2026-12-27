import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ResearchError} from "@/lib/api/market-research";
import {ResearchAssessments} from "./research-assessments";
import {blankCostDraft} from "@/lib/workbench/research-cost-preview";
import type {ResearchCandidate} from "@/lib/contracts/market-research";
import type {AssessmentView} from "@/lib/contracts/research-assessment";
const mocks=vi.hoisted(()=>({request:vi.fn()}));
vi.mock("@/lib/api/market-research",async importOriginal=>({...await importOriginal<object>(),researchRequest:mocks.request}));
afterEach(()=>{cleanup();vi.clearAllMocks()});
const id="11111111-1111-4111-8111-111111111111",savedId="22222222-2222-4222-8222-222222222222";
const ref={assessmentId:savedId,revision:1 as const,inputHash:"a".repeat(64),contextHash:"b".repeat(64)};
const candidate={id,revision:2,selectedLinkId:id,evidenceDigest:"c".repeat(64),assessment:true,observation:{site:"us"},history:[]} as unknown as ResearchCandidate;
const saved:AssessmentView={id:savedId,candidateRevision:3,at:"2026-11-09T00:00:00Z",applicability:"CURRENT",detail:{ref,input:blankCostDraft(),result:{status:"INSUFFICIENT_INPUT",fields:["price"]},market:{itemId:id,revision:1,publicationId:id,version:"1"},ruleVersion:"manual-unit-economics-v1",supplierBinding:"UNKNOWN"}};
const scope={userId:"user",organizationId:"org"};
it("previews on the server, saves through the original command owner and finds the same record after remount",async()=>{
 let rows:AssessmentView[]=[];
 mocks.request.mockImplementation(async(_s,_p,_schema,_signal,options)=>options?.assessment?.preview?{input:options.assessment.preview.assessment.cost,result:saved.detail!.result,ruleVersion:"manual-unit-economics-v1"}:options?.assessment?.id?saved:{items:rows});
 const save=vi.fn(async command=>{expect(command.assessment.cost.price).toBe("30");rows=[saved];return {key:savedId,candidateIds:[id],revisions:{[id]:3},replayed:false,assessmentRef:ref}});
 const choose=vi.fn();const props={scope,projectId:id,candidate,disabled:false,canWrite:true,onSave:save,onChoose:choose};
 const view=render(<ResearchAssessments {...props}/>);
 fireEvent.click(screen.getByRole("button",{name:"填写经营假设"}));
 fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"30"}});
 fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));
 expect(await screen.findByText("资料仍有缺项")).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"保存本次评估"}));
 await waitFor(()=>expect(save).toHaveBeenCalledOnce());
 view.unmount();render(<ResearchAssessments {...props}/>);
 expect(await screen.findByText(savedId)).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"查看并使用此记录中的条件"}));
 await waitFor(()=>expect(choose).toHaveBeenLastCalledWith(ref));
 expect(screen.getByText(/使用此记录中的条件/,{selector:"p"})).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"填写经营假设"}));
 fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"31"}});
 expect(choose).toHaveBeenLastCalledWith(undefined);
 fireEvent.click(screen.getByRole("button",{name:"查看并使用此记录中的条件"}));
 expect(screen.getByText(/有未保存的编辑/)).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"放弃编辑并使用原记录"}));
 await waitFor(()=>expect(choose).toHaveBeenLastCalledWith(ref));
});
it.each(["本次不引用经营评估","重新读取评估"])("invalidates completed and in-flight previews when %s replaces the draft",async label=>{
 let finish!:(value:unknown)=>void;
 const original={...saved,detail:{...saved.detail!,input:{...blankCostDraft(),price:"37"}}};
 const pending=new Promise(resolve=>{finish=resolve});
 let calls=0;
 mocks.request.mockImplementation(async(_s,_p,_schema,_signal,options)=>options?.assessment?.preview?
  (++calls===1?{result:saved.detail!.result}:pending):options?.assessment?.id?original:{items:[original]});
 const save=vi.fn();
 render(<ResearchAssessments scope={scope} projectId={id} candidate={candidate} disabled={false} canWrite onSave={save} onChoose={vi.fn()}/>);
 await screen.findByText(savedId);
 for(const complete of [true,false]){
  fireEvent.click(screen.getByRole("button",{name:"查看并使用此记录中的条件"}));
  await screen.findByRole("button",{name:"本次不引用经营评估"});
  fireEvent.click(screen.getByRole("button",{name:"填写经营假设"}));
  expect(screen.getByLabelText("假设售价（USD/件）")).toHaveValue("37");
  fireEvent.click(screen.getByRole("button",{name:"查看参考试算"}));
  if(complete)await waitFor(()=>expect(screen.getByRole("button",{name:"保存本次评估"})).toBeEnabled());
  const signal=mocks.request.mock.calls.filter(call=>call[4]?.assessment?.preview).at(-1)![3] as AbortSignal;
  fireEvent.click(screen.getByRole("button",{name:label}));
  expect(screen.getByLabelText("假设售价（USD/件）")).toHaveValue("");
  if(!complete){
   expect(signal.aborted).toBe(true);
   finish({result:saved.detail!.result});
  }
  await waitFor(()=>expect(screen.getByRole("button",{name:"查看参考试算"})).toBeEnabled());
  expect(screen.getByRole("button",{name:"保存本次评估"})).toBeDisabled();
  expect(screen.queryByText("资料仍有缺项")).toBeNull();
 }
 expect(save).not.toHaveBeenCalled();
});
it("clears protected results when the exact saved record becomes unreadable",async()=>{
 mocks.request.mockImplementation(async(_s,_p,_schema,_signal,options)=>options?.assessment?.id?{...saved,applicability:"DETAIL_UNAVAILABLE",detail:undefined}:{items:[saved]});
 const choose=vi.fn();render(<ResearchAssessments scope={scope} projectId={id} candidate={candidate} disabled={false} canWrite onSave={vi.fn()} onChoose={choose}/>);
 await screen.findByText(savedId);fireEvent.click(screen.getByRole("button",{name:"查看并使用此记录中的条件"}));
 expect(await screen.findByText(/原依据暂不可读，已遮蔽/)).toBeVisible();expect(choose).toHaveBeenLastCalledWith(undefined);
 expect(screen.queryByText("资料仍有缺项")).not.toBeInTheDocument();
});

it("revalidates the explicit record after a technical revision without replacing it with latest",async()=>{
 mocks.request.mockImplementation(async(_s,_p,_schema,_signal,options)=>options?.assessment?.id?saved:{items:[]});
 const choose=vi.fn();const props={scope,projectId:id,candidate,disabled:false,canWrite:true,onSave:vi.fn(),onChoose:choose,selectedRef:ref};
 const view=render(<ResearchAssessments {...props}/>);
 await waitFor(()=>expect(choose).toHaveBeenLastCalledWith(ref));
 expect(screen.getByText(/使用此记录中的条件/,{selector:"p"})).toBeVisible();
 view.rerender(<ResearchAssessments {...props} candidate={{...candidate,revision:4}}/>);
 await waitFor(()=>expect(mocks.request.mock.calls.filter(call=>call[4]?.assessment?.id)).toHaveLength(2));
 expect(mocks.request.mock.calls.filter(call=>call[4]?.assessment?.id).every(call=>call[4].assessment.id===savedId)).toBe(true);
});

const record={requestKey:id,candidateRevision:2},second={requestKey:savedId,candidateRevision:1};
async function editor(manual="",late?:Promise<unknown>){
 const save=vi.fn(),choose=vi.fn();
 const supplies=[{reference:record,detail:{skuLabel:"规格A",quantity:20,status:"CONFIRMED"}},{reference:second,detail:{skuLabel:"规格B",quantity:8,status:"PENDING_REVIEW"}}];
 const preview=vi.fn(async()=>late??{result:saved.detail!.result});
 mocks.request.mockImplementation(async(_s,_p,_schema,signal,options)=>options?.supplier?{items:supplies,nextBefore:1}:options?.assessment?.preview?preview():{items:[]});
 render(<ResearchAssessments scope={scope} projectId={id} candidate={{...candidate,supplierReview:true}} disabled={false} canWrite onSave={save} onChoose={choose}/>);
 fireEvent.click(screen.getByRole("button",{name:"填写经营假设"}));
 await screen.findByRole("option",{name:/规格A/});
 const quantity=()=>screen.getByLabelText("本次采购数量（件）");
 const select=(value:string)=>fireEvent.change(screen.getByLabelText(/本次明确引用的货源核对/),{target:{value}});
 const calculate=()=>screen.getByRole("button",{name:"查看参考试算"});
 const submit=()=>screen.getByRole("button",{name:"保存本次评估"});
 if(manual)fireEvent.change(quantity(),{target:{value:manual}});
 return {quantity,select,save,choose,preview,calculate,submit};
}
it("fills an empty quantity only after an explicit supply selection, preserving the manual unit prices",async()=>{
 const {quantity,select,save,choose,calculate,submit}=await editor();
 expect(quantity()).toHaveValue("");
 fireEvent.change(screen.getByLabelText("假设售价（USD/件）"),{target:{value:"29.95"}});
 select(id);
 expect(quantity()).toHaveValue("20");
 expect(screen.getByLabelText("假设售价（USD/件）")).toHaveValue("29.95");
 expect(screen.getByLabelText("正常成交 采购与包装消耗（USD/件）")).toHaveValue("");
 expect(choose).toHaveBeenLastCalledWith(undefined);
 fireEvent.click(calculate());
 await waitFor(()=>expect(submit()).toBeEnabled());
 select(savedId);
 expect(submit()).toBeDisabled();
 expect(screen.queryByText("资料仍有缺项")).toBeNull();
 expect(quantity()).toHaveValue("20");
 fireEvent.click(screen.getByRole("button",{name:"使用核对数量 8 件"}));
 expect(quantity()).toHaveValue("8");
 fireEvent.click(calculate());
 await waitFor(()=>expect(submit()).toBeEnabled());fireEvent.click(submit());
 expect(save.mock.calls[0][0].assessment).toEqual({cost:expect.objectContaining({quantity:"8",price:"29.95"}),supplierReview:second});
});
it("resolves a manual quantity conflict explicitly and saves a manual assumption without a supplier",async()=>{
 const {quantity,select,save,preview,calculate,submit}=await editor("30");
 select(id);
 expect(quantity()).toHaveValue("30");
 expect(calculate()).toBeDisabled();
 fireEvent.submit(screen.getByRole("form",{name:"经营假设和参考试算"}));
 expect(preview).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:"保留手填数量，不引用货源"}));
 expect(screen.getByLabelText(/本次明确引用的货源核对/)).toHaveValue("");
 expect(quantity()).toHaveValue("30");
 fireEvent.click(calculate());
 await waitFor(()=>expect(submit()).toBeEnabled());fireEvent.click(submit());
 expect(save.mock.calls[0][0].assessment).toEqual({cost:expect.objectContaining({quantity:"30"})});
});
it("invalidates a pending preview when selecting a source even if the quantity already matches",async()=>{
 let finish!:(value:unknown)=>void;
 const {select,calculate,submit,quantity}=await editor("20",new Promise(resolve=>{finish=resolve}));
 fireEvent.click(calculate());
 const signal=mocks.request.mock.calls.find(call=>call[4]?.assessment?.preview)![3] as AbortSignal;
 select(id);
 expect(signal.aborted).toBe(true);
 finish({result:saved.detail!.result});
 await waitFor(()=>expect(calculate()).toBeEnabled());
 expect(submit()).toBeDisabled();
 fireEvent.change(quantity(),{target:{value:"99"}});
 expect(calculate()).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"使用核对数量 20 件"}));
 expect(calculate()).toBeEnabled();
});
it.each(["重新读取评估","更早的货源核对"])("removes quoted quantity and save eligibility when %s loses access",async label=>{
 const {quantity,select,calculate,submit,save}=await editor();
 select(id);
 fireEvent.click(calculate());await waitFor(()=>expect(submit()).toBeEnabled());
 mocks.request.mockRejectedValueOnce(new ResearchError("FORBIDDEN",403));
 fireEvent.click(screen.getByRole("button",{name:label}));
 await waitFor(()=>expect(quantity()).toHaveValue(""));
 expect(screen.getByLabelText(/本次明确引用的货源核对/)).toHaveValue("");
 expect(screen.queryByText(/规格A|已引用的核对|资料仍有缺项/)).toBeNull();
 expect(submit()).toBeDisabled();
 expect(save).not.toHaveBeenCalled();
});
it("ignores an earlier supplier page if the assessment read subsequently loses access",async()=>{
 const {select,quantity}=await editor();
 select(id);
 let resolve!:(page:unknown)=>void;
 mocks.request.mockImplementationOnce(()=>new Promise(done=>{resolve=done}));
 fireEvent.click(screen.getByRole("button",{name:"更早的货源核对"}));
 await waitFor(()=>expect(resolve).toBeDefined());
 mocks.request.mockRejectedValueOnce(new ResearchError("FORBIDDEN",403));
 fireEvent.click(screen.getByRole("button",{name:"重新读取评估"}));
 await screen.findByText(/暂时无法读取经营评估|已变化或暂不可读/);
 await act(async()=>resolve({items:[{reference:record,detail:{skuLabel:"旧货源",quantity:20,status:"CONFIRMED"}}]}));
 expect(screen.queryByRole("option",{name:/旧货源/})).toBeNull();
 expect(quantity()).toHaveValue("");
});
it("retains manual assumptions when assessment history is temporarily unavailable",async()=>{
 const {quantity}=await editor("13");
 mocks.request.mockRejectedValueOnce(new ResearchError("DEPENDENCY_UNAVAILABLE",503));
 fireEvent.click(screen.getByRole("button",{name:"重新读取评估"}));
 await screen.findByText(/暂时无法读取经营评估/);
 expect(quantity()).toHaveValue("13");
});
it("drops the saved quantity and supplier details after losing the original evidence",async()=>{
 const {quantity,select,calculate,submit}=await editor();
 select(id);
 mocks.request.mockRejectedValueOnce(new Error("FORBIDDEN"));
 fireEvent.click(calculate());
 await screen.findByText(/原商品资料已变化或暂不可读/);
 expect(quantity()).toHaveValue("");
 expect(screen.getByLabelText(/本次明确引用的货源核对/)).toHaveValue("");
 expect(screen.queryByText(/规格A|使用核对数量/)).toBeNull();
 expect(submit()).toBeDisabled();
});
