import {beforeEach,expect,it,vi} from "vitest";
import {fireEvent,render,screen,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformOpenAITextProbe} from "./platform-openai-text-probe";
import type {z} from "zod";
import type {platformOpenAIProbeReply} from "@/lib/contracts/platform-openai-text-probe";

const calls=vi.hoisted(()=>({request:vi.fn()}));
vi.mock("@/lib/api/model-route-pricing",async src=>({...await src<object>(),modelRouteRequest:calls.request}));
const scope={organizationId:"operator-org",userId:"operator"},member="operator-member";
const a={scope,member,connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model:"fixture-model-exact",
 modelVersion:"model-r1",credentialRevision:"2",canStart:true};
const b={...a,connectionId:"uc-caff6319-fdb7-8c55-9fa6-c7c16c0048d1",model:"fixture-model-second"};
const offer={id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",modelVersion:a.modelVersion,
 credentialRevision:a.credentialRevision,worstCaseUsdMicros:128};
const verified={status:"verified" as const,response:"OK" as const,usage:{input:24,output:2,total:26},checkedAt:"2026-12-16T15:02:00Z"};
type Result=z.infer<typeof platformOpenAIProbeReply>["result"];
function reply(item= a,result:Partial<Result>={status:"ready",offer},requestKey?:string) {
 return {organizationId:scope.organizationId,actorId:scope.userId,memberId:member,requestKey,
  result:{connectionId:item.connectionId,model:item.model,modelVersion:item.modelVersion,
   credentialRevision:item.credentialRevision,...result}};
}
function mount(props:typeof a&{summaryOnly?:boolean}=a){
 const q=new QueryClient();
 return render(<QueryClientProvider client={q}><PlatformOpenAITextProbe key={props.connectionId} {...props}/></QueryClientProvider>);
}
const writes=()=>calls.request.mock.calls.filter(c=>c[3]?.method==="POST");
const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
const lockRequest=vi.fn();
beforeEach(()=>{
 localStorage.clear();sessionStorage.clear();calls.request.mockReset();
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:lockRequest}});
 lockRequest.mockReset().mockImplementation((name,_options,callback)=>callback({name}));
});

it("dates expired evidence for the same key and model without granting a retry",async()=>{
 calls.request.mockResolvedValue(reply(a,{status:"unavailable",reason:"previous-evidence-expired",checkedAt:verified.checkedAt}));
 const {container}=mount();
 expect(await screen.findByText(/密钥和型号未变.*不能再次测试.*不会自动撤回企业权限/)).toBeVisible();
 expect(container.querySelector("time")).toHaveAttribute("datetime",verified.checkedAt);
 expect(screen.queryByRole("button",{name:/测试能否使用|确认并测试|继续原测试/})).not.toBeInTheDocument();
 expect(writes()).toHaveLength(0);
});

it("requires explicit confirmation and shows narrow text and usage evidence with no enterprise changes",async()=>{
 calls.request.mockImplementation((_scope,_url,_schema,o)=>Promise.resolve(o.method==="POST"?reply(a,verified,o.headers["Idempotency-Key"]):reply()));
 mount();
 const launch=await screen.findByRole("button",{name:"测试能否使用"});
 expect(writes()).toHaveLength(0);
 fireEvent.click(launch);
 expect(screen.getByText(/固定短文本.*不改价格或企业开放/)).toBeVisible();
 click("取消");expect(writes()).toHaveLength(0);
 click("测试能否使用");
 const prompt=screen.getByText("将发 1 条固定短文本，不改价格或企业开放。");
 expect(prompt).not.toHaveTextContent(/费用|支付|US\$|¥/);
 click("确认并测试");
 expect(await screen.findByText("文字与用量已核验")).toBeVisible();
 expect(screen.getByText("测试回复：OK")).toBeVisible();
 expect(screen.getByText(/输入 24，输出 2，合计 26 token/)).toBeVisible();
 expect(writes()).toHaveLength(1);
 expect(JSON.parse(writes()[0][3].body)).toEqual({model:a.model,modelVersion:a.modelVersion,credentialRevision:"2",offerId:offer.id,expectedMemberId:member});
 expect(writes()[0][1]).toBe("/platform-channels/"+a.connectionId+"/openai-text-probe");
 expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument();
});

it("after a lost response only reads the original instead of sending again, even after remount",async()=>{
 let first=true;
 calls.request.mockImplementation((_s,_u,_z,o)=>{
  if(o.method==="POST"){first=false;return Promise.reject(Error("fixture connection lost"))}
  return Promise.resolve(first?reply():reply(a,{status:"unknown",reason:"probe_usage_unverified"}));
 });
 const initial=mount();
 fireEvent.click(await screen.findByRole("button",{name:"测试能否使用"}));
 click("确认并测试");
 expect(await screen.findByRole("alert")).toHaveTextContent("不会重新发送");
 expect(writes()).toHaveLength(1);
 initial.unmount();
 mount();
 fireEvent.click(await screen.findByRole("button",{name:"查看本次结果"}));
 expect(await screen.findByText("没有收到可信的输入、输出用量。")).toBeVisible();
 expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument();
 expect(writes()).toHaveLength(1);
});

it("the original command can resume by the same key only after a fresh read reports no record",async()=>{
 calls.request.mockImplementation((_s,_u,_z,o)=>{
  if(o.method!=="POST")return Promise.resolve(reply());
  if(writes().length===1)return Promise.reject(Error("fixture failed before reaching server"));
  return Promise.resolve(reply(a,verified,o.headers["Idempotency-Key"]));
 });
 const first=mount();
 fireEvent.click(await screen.findByRole("button",{name:"测试能否使用"}));
 click("确认并测试");
 expect(await screen.findByRole("alert")).toHaveTextContent("不会重新发送");
 expect(screen.queryByRole("button",{name:"继续原测试"})).not.toBeInTheDocument();
 first.unmount();
 mount();
 const original=await screen.findByRole("button",{name:"查看本次结果"});
 await waitFor(()=>expect(original).toBeEnabled());
 expect(screen.queryByRole("button",{name:"继续原测试"})).not.toBeInTheDocument();
 click("查看本次结果");
 expect(await screen.findByText("尚无本次提交记录")).toBeVisible();
 expect(writes()).toHaveLength(1);
 click("继续原测试");
 expect(await screen.findByText("文字与用量已核验")).toBeVisible();
 expect(writes()).toHaveLength(2);
 expect(writes()[0][3].headers["Idempotency-Key"]).toBe(writes()[1][3].headers["Idempotency-Key"]);
 expect(writes()[0][3].body).toBe(writes()[1][3].body);
});
it("cannot reuse a wrong account or credential result and does not send when approval is unavailable",async()=>{
 calls.request.mockResolvedValueOnce(reply(b));
 const mismatch=mount();
 expect(await screen.findByText("暂无法读取测试状态")).toBeVisible();
 expect(writes()).toHaveLength(0);
 mismatch.unmount();
 calls.request.mockResolvedValueOnce(reply(a,{status:"unavailable",reason:"no-priced-approval"}));
 mount();
 expect(await screen.findByText("当前账号和型号缺少有效的测试授权或服务商费率，不能发起新测试。")).toBeVisible();
 await waitFor(()=>expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument());
 expect(writes()).toHaveLength(0);
});

it("explains why Sol cannot offer a paid test without a reviewed input bound",async()=>{
 const sol={...a,model:"gpt-6.2-sol",showAvailability:true};
 calls.request.mockResolvedValueOnce(reply(sol,{status:"unavailable",reason:"unproven-input-bound"}));
 mount(sol);
 expect(await screen.findByRole("heading",{name:"Responses 文本核验"})).toBeVisible();
 expect(await screen.findByText("尚未核定该型号测试的输入与费用上限，不能发起新测试。")).toBeVisible();
 expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument();
 expect(writes()).toHaveLength(0);
});

it("reads concise status without showing or sending a test from the model header",async()=>{
 calls.request.mockResolvedValueOnce(reply(a,{status:"unavailable",reason:"no-priced-approval"}));
 mount({...a,summaryOnly:true});
 expect(await screen.findByText("Responses 文本：缺少有效测试授权或服务商费率。")).toBeVisible();
 expect(screen.queryByRole("button")).not.toBeInTheDocument();
 expect(calls.request).toHaveBeenCalledTimes(1);
 expect(writes()).toHaveLength(0);
});

it("does not present a ready offer as actionable when the exact selected account is gated",async()=>{
 calls.request.mockResolvedValueOnce(reply());
 mount({...a,canStart:false,summaryOnly:true});
 expect(await screen.findByText("Responses 文本：当前条件不允许发起测试。")).toBeVisible();
 expect(screen.queryByRole("button")).not.toBeInTheDocument();
 expect(writes()).toHaveLength(0);
});

it("shows the two test types independently without hiding ordinary Chat's pending result",async()=>{
 calls.request.mockImplementation((_scope,url)=>Promise.resolve(url.includes("verification")?
  reply(a,{status:"unknown",purpose:"ordinary-chat"}):reply(a,{status:"unavailable",reason:"no-priced-approval"})));
 const q=new QueryClient();
 render(<QueryClientProvider client={q}><PlatformOpenAITextProbe {...a} summaryOnly/><PlatformOpenAITextProbe {...a} summaryOnly ordinaryChat/></QueryClientProvider>);
 expect(await screen.findByText("Responses 文本：缺少有效测试授权或服务商费率。")).toBeVisible();
 expect(await screen.findByText("普通聊天：有原测试待核实，不会重复发送。")).toBeVisible();
 expect(writes()).toHaveLength(0);
});

it("keeps the Sol confirmation UUID across a credential change and reads only that historical receipt",async()=>{
 const sol={...a,model:"gpt-6.2-sol",showAvailability:true},rotated={...sol,credentialRevision:"3"};
 let key="";
 calls.request.mockImplementation((_scope,url,_schema,o)=>{
  if(o.method==="POST"){key=o.headers["Idempotency-Key"];return Promise.reject(new Error("lost acknowledgement"));}
  if(url.includes("/receipts/"))return Promise.resolve(reply(sol,{...verified,originalReceipt:true},key));
  if(key)return Promise.resolve(reply(rotated,{status:"unavailable",reason:"original-confirmation-required",originalReceipt:true}));
  return Promise.resolve(reply(sol,{status:"ready",offer,originalReceipt:true}));
 });
 const first=mount(sol);
 fireEvent.click(await screen.findByRole("button",{name:"测试能否使用"}));click("确认并测试");
 expect(await screen.findByRole("alert")).toHaveTextContent("不会重新发送");
 first.unmount();
 mount(rotated);
 const recover=await screen.findByRole("button",{name:"查看原确认回执"});
 await waitFor(()=>expect(recover).toBeEnabled());fireEvent.click(recover);
 expect(await screen.findByText("这是旧配置的原回执，不代表当前配置已核验。")).toBeVisible();
 expect(screen.getByText("测试回复：OK")).toBeVisible();
 expect(screen.getByText("原确认回执，仅代表当次测试结果。")).toBeVisible();
 expect(calls.request.mock.calls.at(-1)?.[1]).toBe("/platform-channels/"+sol.connectionId+"/openai-text-probe/receipts/"+key);
 expect(writes()).toHaveLength(1);
 expect(screen.queryByRole("button",{name:"继续原测试"})).not.toBeInTheDocument();
});

it("does not replace the original Sol UUID or POST while another tab owns confirmation",async()=>{
 const sol={...a,model:"gpt-6.2-sol",showAvailability:true};
 calls.request.mockResolvedValue(reply(sol,{status:"ready",offer,originalReceipt:true}));
 lockRequest.mockImplementationOnce((_name,_options,callback)=>callback(null));
 mount(sol);
 fireEvent.click(await screen.findByRole("button",{name:"测试能否使用"}));click("确认并测试");
 expect(await screen.findByRole("alert")).toHaveTextContent("另一标签页正在确认此型号");
 expect(localStorage.length).toBe(0);
 expect(writes()).toHaveLength(0);
});

it("does not accept a legacy Sol offer or POST without original-receipt support",async()=>{
 const sol={...a,model:"gpt-6.2-sol",showAvailability:true};
 calls.request.mockResolvedValue(reply(sol,{status:"ready",offer}));
 mount(sol);
 expect(await screen.findByRole("heading",{name:"Responses 文本核验"})).toBeVisible();
 expect(await screen.findByText("此部署未接入原确认回执，不能发起新测试。")).toBeVisible();
 expect(calls.request).toHaveBeenCalledTimes(1);
 expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"确认并测试"})).not.toBeInTheDocument();
 expect(writes()).toHaveLength(0);
});
