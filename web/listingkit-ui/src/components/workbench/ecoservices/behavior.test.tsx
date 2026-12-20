import {act,cleanup,fireEvent,render,renderHook,screen,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import type {ReactNode} from "react";
import {ecoPolicy,ecoRequest,EcoservicesError,type EcoRequest} from "@/lib/api/ecoservices";
import {RequestDetail} from "./request-detail";
import {EcoservicesJoin} from "./join";
import {useEcoCommands} from "./shared";

const context=vi.hoisted(()=>({user:{id:"actor"},effectiveOrganization:{id:"org"},permissions:["workbench.ecoservices.purchase"],isLoading:false,isSwitching:false,error:null,blockingError:null,registerOrganizationSwitchGuard:vi.fn(()=>()=>undefined)}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>context}));
vi.mock("@/components/workbench/resources/resource-dialog",()=>({ResourceDialog:({children}:{children:ReactNode})=><div>{children}</div>}));
vi.mock("@/lib/api/ecoservices",async original=>({...await original<typeof import("@/lib/api/ecoservices")>(),ecoRequest:vi.fn()}));
beforeEach(()=>{localStorage.clear();Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(_name:string,_options:unknown,run:(lock:unknown)=>Promise<unknown>)=>run({})}})});
afterEach(()=>{cleanup();localStorage.clear();vi.clearAllMocks();context.isSwitching=false;context.permissions=["workbench.ecoservices.purchase"]});
const scope={userId:"actor",organizationId:"org"},id="4841d296-ef14-4c16-8d25-a7667e534feb";
function request():EcoRequest{return {id,listingId:id,listingVersion:"1",title:"原服务",category:"STORE_OPENING",description:"原需求",fileIds:[],state:"AWAITING_ACCEPTANCE",version:"8",quote:{commissionBps:1000,allocationBasis:"CUMULATIVE_NET_FLOOR_V1",policyVersion:ecoPolicy,amountMinor:"10000",scope:"交付店铺",acceptanceCriteria:"可登录",deliveryDays:7,version:"1"},delivery:{content:"原交付",fileIds:[],version:"1",submittedAt:"2026-10-08T00:00:00Z"},acceptedDeliveryVersion:"0",financialHold:false,financialState:"PAID",financialReason:"",createdAt:"2026-10-08T00:00:00Z",updatedAt:"2026-10-08T00:00:00Z",side:"buyer"}}
function harness(){const client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});const wrapper=({children}:{children:ReactNode})=><QueryClientProvider client={client}>{children}</QueryClientProvider>;return {client,wrapper}}
it("lets platform reject an unagreed exact refund proposal while approval stays disabled",async()=>{
 const {client,wrapper}=harness();context.permissions=["platform.ecoservices.review"];
 const r={...request(),state:"ACCEPTED",financialHold:true,refund:{version:"3",amountMinor:"2000",reason:"单方退款提案",buyerConfirmed:true,providerConfirmed:false,state:"NEGOTIATING"}};
 vi.mocked(ecoRequest).mockResolvedValue({requests:[r],total:"1"});render(<RequestDetail scope={scope} id={id} admin onClose={()=>undefined}/>,{wrapper});
 const reject=await screen.findByRole("button",{name:"拒绝此退款申请"});expect(reject).toBeDisabled();expect(screen.getByRole("button",{name:"批准原退款金额"})).toBeDisabled();
 fireEvent.change(screen.getByLabelText("平台审核理由"),{target:{value:"双方未达成一致，解除此提议暂停"}});expect(reject).toBeEnabled();expect(screen.getByRole("button",{name:"批准原退款金额"})).toBeDisabled();fireEvent.click(reject);
 await waitFor(()=>expect(vi.mocked(ecoRequest).mock.calls.some(v=>v[3]?.method==="POST")).toBe(true));const sent=vi.mocked(ecoRequest).mock.calls.find(v=>v[3]?.method==="POST")!;
 expect(sent[1]).toBe("requests/"+id+"/refund-reject");expect(sent[4]).toBe(true);expect(new Headers(sent[3]!.headers).get("If-Match")).toBe('"8"');expect(JSON.parse(sent[3]!.body as string)).toEqual({refundVersion:"3",reason:"双方未达成一致，解除此提议暂停"});client.clear();
});
it("limits the reviewed original license upload to channel compatible images",async()=>{
 const {client,wrapper}=harness();context.permissions=["workbench.ecoservices.join"];vi.mocked(ecoRequest).mockResolvedValue({total:"0"});render(<EcoservicesJoin/>,{wrapper});
 const open=screen.getByRole("button",{name:"提交机构入驻申请 →"});await waitFor(()=>expect(open).toBeEnabled());fireEvent.click(open);
 const input=screen.getByLabelText(/私有材料/);expect(input).toHaveAttribute("accept",".png,.jpg,.jpeg");
 fireEvent.change(input,{target:{files:[new File([new Uint8Array(2*1024*1024+1)],"oversized.png",{type:"image/png"})]}});
 expect(await screen.findAllByText("每份材料不能超过2 MiB")).not.toHaveLength(0);expect(vi.mocked(ecoRequest).mock.calls.every(v=>!v[3]?.method)).toBe(true);client.clear();
});
it("lets a rejected provider correct the original version and returns to review",async()=>{
 const {client,wrapper}=harness();context.permissions=["workbench.ecoservices.join"];
 const rejected={id,companyName:"原机构",registrationNumber:"original-registration",categories:["COMPANY_REGISTRATION"],regions:["中国"],fileIds:[id],state:"REJECTED",version:"2",agreementVersion:ecoPolicy,agreementAccepted:false,onboardingState:"NOT_STARTED",reviewReason:"请更正登记号",updatedAt:"2026-10-08T00:00:00Z"};
 let submitted=false;vi.mocked(ecoRequest).mockImplementation(async(_scope,_path,_schema,init)=>{if(init?.method){submitted=true;return {application:{...rejected,registrationNumber:"corrected-registration",state:"SUBMITTED",version:"3",reviewReason:""}}}return {applications:[submitted?{...rejected,state:"SUBMITTED",version:"3",reviewReason:""}:rejected],total:"1"}});
 render(<EcoservicesJoin/>,{wrapper});const open=await screen.findByRole("button",{name:"修正资料并重新提交 →"});expect(open).toBeEnabled();fireEvent.click(open);
 expect(screen.getByLabelText("机构法定名称")).toHaveValue("原机构");fireEvent.change(screen.getByLabelText("统一社会信用代码或登记号"),{target:{value:"corrected-registration"}});fireEvent.click(screen.getByRole("button",{name:"提交更正版本"}));
 await waitFor(()=>expect(vi.mocked(ecoRequest).mock.calls.some(v=>v[3]?.method==="POST")).toBe(true));const sent=vi.mocked(ecoRequest).mock.calls.find(v=>v[3]?.method==="POST")!;expect(sent[1]).toBe("applications");expect(new Headers(sent[3]!.headers).get("If-Match")).toBe('"2"');expect(JSON.parse(sent[3]!.body as string)).toMatchObject({registrationNumber:"corrected-registration",fileIds:[id]});
 await waitFor(()=>expect(screen.queryByRole("button",{name:"提交更正版本"})).not.toBeInTheDocument());expect(screen.getByRole("button",{name:"提交机构入驻申请 →"})).toBeDisabled();client.clear();
});
it("shows the durable rejection reason to the correcting provider",async()=>{
 const {client,wrapper}=harness(),r=request();context.permissions=["workbench.ecoservices.manage"];
 const corrected={...r,state:"SERVICING",side:"provider",delivery:{...r.delivery!,rejection:{deliveryVersion:"1",reason:"缺少注册证明",actorId:"buyer-user",rejectedAt:"2026-10-08T01:00:00Z"}}};
 vi.mocked(ecoRequest).mockResolvedValue({requests:[corrected],total:"1"});render(<RequestDetail scope={scope} id={id} onClose={()=>undefined}/>,{wrapper});
 expect(await screen.findByText("缺少注册证明")).toBeVisible();expect(screen.getByText(/客户拒收交付版本 1/)).toBeVisible();client.clear();
});
it("requires fresh customer consent when the original delivery version changes",async()=>{
 const {client,wrapper}=harness(),r=request();vi.mocked(ecoRequest).mockResolvedValue({requests:[r],total:"1"});render(<RequestDetail scope={scope} id={id} onClose={()=>undefined}/>,{wrapper});
 const consent=await screen.findByRole("checkbox",{name:/已检查并确认交付版本 1/});fireEvent.click(consent);expect(screen.getByRole("button",{name:"确认验收并结算"})).toBeEnabled();
 act(()=>client.setQueryData(["ecoservices",scope.userId,scope.organizationId,"request",id,false,context.permissions.join("|")],{requests:[{...r,version:"9",delivery:{...r.delivery!,version:"2"}}],total:"1"}));
 await waitFor(()=>expect(screen.getByRole("checkbox",{name:/已检查并确认交付版本 2/})).not.toBeChecked());expect(screen.getByRole("button",{name:"确认验收并结算"})).toBeDisabled();expect(vi.mocked(ecoRequest).mock.calls.every(v=>!v[3]?.method)).toBe(true);client.clear();
});
it("keeps the same key, exact body and CAS after an unknown write and refuses a new intent",async()=>{
 const {client,wrapper}=harness();vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN"));const {result}=renderHook(()=>useEcoCommands(scope),{wrapper});
 await act(async()=>{await result.current.json("requests/"+id+"/accept",{deliveryVersion:"3"},"7").catch(()=>undefined)});
 const original=result.current.intent!;expect(original).toBeTruthy();const sent=vi.mocked(ecoRequest).mock.calls[0][3]!;const key=new Headers(sent.headers).get("Idempotency-Key");
 await expect(result.current.json("requests/"+id+"/accept",{deliveryVersion:"4"},"8")).rejects.toMatchObject({code:"ECOSERVICES_CONFLICT"});expect(ecoRequest).toHaveBeenCalledTimes(1);
 vi.mocked(ecoRequest).mockResolvedValueOnce({request:{...request(),state:"ACCEPTED",acceptedDeliveryVersion:"3",delivery:{...request().delivery,version:"3"}}});await act(async()=>{await result.current.execute(original)});
 const retried=vi.mocked(ecoRequest).mock.calls[1][3]!;expect(new Headers(retried.headers).get("Idempotency-Key")).toBe(key);expect(new Headers(retried.headers).get("If-Match")).toBe('"7"');expect(retried.body).toBe(sent.body);expect(result.current.intent).toBeNull();client.clear();
});


it("never confirms request A from B or another side, shows the exact delivery and consequence on A",async()=>{
 const {wrapper,client}=harness();
 const other="22222222-2222-4222-8222-222222222222";
 vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN",503));
 const original=renderHook(()=>useEcoCommands(scope),{wrapper});
 await act(async()=>{await original.result.current.json("requests/"+id+"/accept",{deliveryVersion:"4"},"9").catch(()=>undefined)});
 original.unmount();client.clear();
 for(const r of [{...request(),id:other},{...request(),side:"provider"}]){
  vi.mocked(ecoRequest).mockResolvedValue({requests:[r],total:"1"});
  const v=render(<RequestDetail scope={scope} id={r.id} onClose={()=>undefined}/>,{wrapper});
  await screen.findByText("原需求");
  expect(screen.queryByRole("button",{name:"重试原操作"})).not.toBeInTheDocument();
  v.unmount();client.clear();
 }
 vi.mocked(ecoRequest).mockResolvedValue({requests:[request()],total:"1"});
 render(<RequestDetail scope={scope} id={id} onClose={()=>undefined}/>,{wrapper});
 const retry=await screen.findByRole("button",{name:"重试原操作"});
 const text=retry.closest('[role="status"]');
 expect(text).toHaveTextContent(/验收.*交付版本 4/);
 expect(text).toHaveTextContent("分账");
 expect(text).toHaveTextContent("原服务");
 expect(text).toHaveTextContent("版本 9");
 expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(1);
 client.clear();
});

it("shows the original provider quote with exact cents, scope and terms",async()=>{
 const {wrapper,client}=harness();
 context.permissions=["workbench.ecoservices.manage"];
 vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN",503));
 const original=renderHook(()=>useEcoCommands(scope),{wrapper});
 const quote={amountMinor:"9007199254740993",scope:"本次服务范围",acceptanceCriteria:"以登记结果为准",deliveryDays:9};
 await act(async()=>{await original.result.current.json("provider/requests/"+id+"/quote",quote,"2").catch(()=>undefined)});
 original.unmount();client.clear();
 vi.mocked(ecoRequest).mockResolvedValue({requests:[{...request(),side:"provider"}],total:"1"});
 render(<RequestDetail scope={scope} id={id} onClose={()=>undefined}/>,{wrapper});
 const notice=(await screen.findByRole("button",{name:"重试原操作"})).closest('[role="status"]');
 expect(notice).toHaveTextContent("¥90071992547409.93");
 expect(notice).toHaveTextContent("本次服务范围");
 expect(notice).toHaveTextContent("以登记结果为准");
 expect(notice).toHaveTextContent("9 天");
 client.clear();
});

it("does not attribute the current refund amount to a different reviewed revision",async()=>{
 const {wrapper,client}=harness(),adminScope={...scope,organizationId:""};
 context.permissions=["platform.ecoservices.review"];
 vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN",503));
 const original=renderHook(()=>useEcoCommands(adminScope),{wrapper});
 await act(async()=>{await original.result.current.json("requests/"+id+"/refund-reject",{refundVersion:"2",reason:"原审核意见"},"6",true).catch(()=>undefined)});
 original.unmount();client.clear();
 const r={...request(),refund:{version:"3",amountMinor:"2000",reason:"新退款",buyerConfirmed:true,providerConfirmed:false,state:"NEGOTIATING"}};
 vi.mocked(ecoRequest).mockResolvedValue({requests:[r],total:"1"});
 render(<RequestDetail admin scope={adminScope} id={id} onClose={()=>undefined}/>,{wrapper});
 const notice=(await screen.findByRole("button",{name:"重试原操作"})).closest('[role="status"]');
 expect(notice).toHaveTextContent("拒绝退款提案版本 2");
 expect(notice).toHaveTextContent("原审核意见");
 expect(notice).not.toHaveTextContent("¥20.00");
 client.clear();
});

it("only recovers a license inside the application form which receives the upload",async()=>{
 const {wrapper,client}=harness();context.permissions=["workbench.ecoservices.join"];
 vi.mocked(ecoRequest).mockResolvedValue({total:"0"});
 const v=render(<EcoservicesJoin/>,{wrapper});
 const open=screen.getByRole("button",{name:"提交机构入驻申请 →"});
 await waitFor(()=>expect(open).toBeEnabled());fireEvent.click(open);
 vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN",503));
 fireEvent.change(screen.getByLabelText(/私有材料/),{target:{files:[new File(["file"],"执照.png")]}});
 await screen.findByRole("button",{name:"重试原操作"});
 v.unmount();render(<EcoservicesJoin/>,{wrapper});
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 const reopen=screen.getByRole("button",{name:/入驻申请 →/});
 await waitFor(()=>expect(reopen).toBeEnabled());fireEvent.click(reopen);
 vi.mocked(ecoRequest).mockResolvedValueOnce({id,parentId:"",parentKind:"APPLICATION",filename:"执照.png",contentType:"image/png",sizeBytes:"4",state:"CONFIRMED"});
 fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));
 expect(await screen.findByText("已确认保存 1 份材料")).toBeVisible();
 expect(screen.getByLabelText("机构法定名称")).toBeEnabled();
 expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(2);
 client.clear();
});

it.each(["pending","unrelated","wrong request"])("keeps the original pending after a %s receipt",async kind=>{
 const {wrapper,client}=harness();
 const original=renderHook(()=>useEcoCommands(scope),{wrapper});
 const other="22222222-2222-4222-8222-222222222222";
 const form=new FormData();form.set("file",new File(["file"],"执照.png"));
 const mismatch=kind==="wrong request";
 const receipt=mismatch?{request:{...request(),id:other}}:{id,parentId:kind==="unrelated"?other:"",parentKind:"APPLICATION",filename:"执照.png",contentType:"image/png",sizeBytes:"4",state:kind==="pending"?"PENDING":"CONFIRMED"};
 vi.mocked(ecoRequest).mockResolvedValueOnce(receipt);
 await act(async()=>{await (mismatch?original.result.current.json("requests/"+id+"/accept",{deliveryVersion:"1"},"8"):
  original.result.current.execute({path:"applications/files",body:form,key:crypto.randomUUID(),output:"file"})).catch(()=>undefined)});
 expect(original.result.current.intent).toBeTruthy();
 expect(original.result.current.resolved).toBeNull();
 client.clear();
});
it("keeps the same upload available to all mounted consumers until it resolves",async()=>{
 const {wrapper,client}=harness();
 const a=renderHook(()=>useEcoCommands(scope),{wrapper});
 const b=renderHook(()=>useEcoCommands(scope),{wrapper});
 const form=new FormData();form.set("file",new File(["file"],"执照.png"));
 const key=crypto.randomUUID();
 vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("OUTCOME_UNKNOWN",503));
 await act(async()=>{await a.result.current.execute({path:"applications/files",body:form,key,output:"file"}).catch(()=>undefined)});
 await waitFor(()=>expect(b.result.current.intent?.key).toBe(key));
 expect(localStorage.length).toBe(0);
 vi.mocked(ecoRequest).mockResolvedValueOnce({id,parentId:"",parentKind:"APPLICATION",filename:"执照.png",contentType:"image/png",sizeBytes:"4",state:"CONFIRMED"});
 await act(async()=>{await b.result.current.execute(b.result.current.intent!,true)});
 await waitFor(()=>expect(a.result.current.intent).toBeNull());
 client.clear();
});

it.each(["wrong action","wrong version","wrong acceptance"])("does not clear acceptance on the same service with %s",async kind=>{
 const {wrapper,client}=harness();
 const original=renderHook(()=>useEcoCommands(scope),{wrapper});
 const r=request();
 vi.mocked(ecoRequest).mockResolvedValueOnce({request:{...r,version:kind==="wrong version"?"8":"9",state:kind==="wrong action"?"AWAITING_ACCEPTANCE":"ACCEPTED",acceptedDeliveryVersion:kind==="wrong acceptance"?"0":"1"}});
 await act(async()=>{await original.result.current.json("requests/"+id+"/accept",{deliveryVersion:"1"},"8").catch(()=>undefined)});
 expect(original.result.current.intent).toBeTruthy();
 expect(original.result.current.resolved).toBeNull();
 client.clear();
});
