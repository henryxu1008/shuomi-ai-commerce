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
function mount(props=a){
 const q=new QueryClient();
 return render(<QueryClientProvider client={q}><PlatformOpenAITextProbe key={props.connectionId} {...props}/></QueryClientProvider>);
}
const writes=()=>calls.request.mock.calls.filter(c=>c[3]?.method==="POST");
const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
beforeEach(()=>{sessionStorage.clear();calls.request.mockReset()});

it("requires explicit confirmation and shows narrow text and usage evidence with no enterprise changes",async()=>{
 calls.request.mockImplementation((_scope,_url,_schema,o)=>Promise.resolve(o.method==="POST"?reply(a,verified,o.headers["Idempotency-Key"]):reply()));
 mount();
 const launch=await screen.findByRole("button",{name:"测试能否使用"});
 expect(writes()).toHaveLength(0);
 fireEvent.click(launch);
 expect(screen.getByText(/平台服务商账号承担.*不改价格或企业开放/)).toBeVisible();
 click("取消");expect(writes()).toHaveLength(0);
 click("测试能否使用");click("确认并测试");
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
 expect(await screen.findByText("当前型号尚未配置有效的测试额度与服务商参考费率。")).toBeVisible();
 await waitFor(()=>expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument());
 expect(writes()).toHaveLength(0);
});

it("does not offer a paid test without a reviewed input bound",async()=>{
 calls.request.mockResolvedValueOnce(reply(a,{status:"unavailable",reason:"unproven-input-bound"}));
 mount();
 expect(await screen.findByText("尚未确认该型号测试请求的最高输入用量，无法确定费用上限，未发送请求。")).toBeVisible();
 expect(screen.queryByRole("button",{name:"测试能否使用"})).not.toBeInTheDocument();
 expect(writes()).toHaveLength(0);
});
