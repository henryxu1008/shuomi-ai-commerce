import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {PlatformTestUsage,rememberPlatformTest} from "./platform-test-usage";

const scope={organizationId:"org-a",userId:"user-a"},member="member-a";
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",organizationId="platform-model-channel-owner";
const registration={organizationId,connectionId,template:"openai-mini-v1",name:"官方账号",revision:"1"};
const connection={organizationId,connectionId,account:"default",revision:"2",enabled:true,keyPresent:true,models:[],registration,
 provider:"openai",channel:"openai-direct",region:"global",baseUrl:"https://api.openai.com/v1"};
const model="image-2028",requestKey=crypto.randomUUID();
const result={connectionId,model,modelVersion:"original",credentialRevision:"2",ability:"generation",status:"verified",images:1,currency:"USD",costMicros:9000} as const;
const reply={organizationId:scope.organizationId,actorId:scope.userId,memberId:member,requestKey,result};
function registered(id=model,revision="2"){
 return platformChannelList.parse({organizationId:scope.organizationId,canWrite:true,organizations:[],channels:[{
  connection:{...connection,revision},revision:"channel-v1",registeredText:{revision:"head",models:[{model:id,version:"linked",priceId:"rate",publicationVersion:"p1",organizations:[]}]}
 }]}).channels;
}
const props={scope,member,connections:registered()};
function prepare(body:object=reply){
 rememberPlatformTest(scope,member,requestKey,result);
 const fetch=vi.fn<(url:string,init:RequestInit)=>Promise<Response>>(async()=>Response.json(body));
 vi.stubGlobal("fetch",fetch);
 return {user:userEvent.setup(),fetch};
}
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});

it("looks up only the original platform receipt on demand after price association advances the model version",async()=>{
 const {fetch,user}=prepare();
 render(<PlatformTestUsage {...props}/>);
 expect(screen.getByText(/本标签页.*完整账单/)).toBeVisible();
 expect(screen.getByText(/官方账号.*image-2028.*图片生成/)).toBeVisible();
 expect(fetch).not.toHaveBeenCalled();
 await user.click(screen.getByRole("button",{name:/查看用量/}));
 expect(await screen.findByText(/已生成 1 张图片.*参考费 US\$0\.009000/)).toBeVisible();
 expect(fetch).toHaveBeenCalledOnce();
 const [url,options]=fetch.mock.calls[0];
 expect(options.method??"GET").toBe("GET");
 expect(new Headers(options.headers).get("X-Expected-Member-ID")).toBe(member);
 const request=new URL(url,"https://example.invalid");
 expect(request.pathname).toBe("/api/model-route-pricing/platform-channels/"+connectionId+"/text-test");
 expect(Object.fromEntries(request.searchParams)).toEqual({model,ability:"generation",requestKey});
});

it("never displays or reads stale entries under a different actor, member, organization, credential or model",()=>{
 const {fetch}=prepare();
 const view=render(<PlatformTestUsage {...props}/>);
 for(const changed of [{member:"other"},{scope:{...scope,userId:"other"}},{scope:{...scope,organizationId:"other"}},
  {connections:registered(model,"3")},{connections:registered("other")},{connections:[]}]){
  view.rerender(<PlatformTestUsage {...props} {...changed}/>);
  expect(screen.queryByText(/image-2028/)).toBeNull();
  expect(screen.queryByRole("button")).toBeNull();
 }
 expect(fetch).not.toHaveBeenCalled();
});

it.each([{actorId:"other"},{organizationId:"other"},{memberId:"other"},{requestKey:crypto.randomUUID()},
 ...[{modelVersion:"linked"},{model:"other"},{credentialRevision:"3"},{connectionId:"uc-82ff6319-fdb7-8c55-9fa6-c7c16c0048d1"},{ability:"editing"}].map(change=>({result:{...result,...change}}))
])("rejects mismatched receipt %o",async change=>{
 const {fetch,user}=prepare({...reply,...change});
 render(<PlatformTestUsage {...props}/>);
 await user.click(screen.getByRole("button"));
 expect(await screen.findByText(/无法核对原测试/)).toBeVisible();
 expect(screen.queryByText(/0\.009/)).toBeNull();
 expect(fetch).toHaveBeenCalledOnce();
});

it("discards in-flight results on identity change",async()=>{
 const {fetch,user}=prepare();
 let finish!:(r:Response)=>void;
 fetch.mockImplementation(()=>new Promise(resolve=>{finish=resolve}));
 const view=render(<PlatformTestUsage {...props}/>);
 await user.click(screen.getByRole("button"));
 view.rerender(<PlatformTestUsage {...props} member="other"/>);
 expect(fetch.mock.calls[0][1].signal?.aborted).toBe(true);
 await act(async()=>finish(Response.json(reply)));
 expect(screen.queryByText(/image-2028|0\.009/)).toBeNull();
});

it("keeps uncertain usage distinct from zero",async()=>{
 const {user}=prepare({...reply,result:{...result,images:undefined,currency:undefined,costMicros:undefined,status:"unknown",reason:"probe_usage_unverified"}});
 render(<PlatformTestUsage {...props}/>);
 await user.click(screen.getByRole("button"));
 expect(await screen.findByText(/用量与费用待核实/)).toBeVisible();
 expect(screen.queryByText(/US\$|¥|0 token/)).toBeNull();
});

it("bounds and deduplicates the index and ignores corrupt or oversized storage without a read",()=>{
 const {fetch}=prepare();
 for(let i=0;i<11;i++)rememberPlatformTest(scope,member,crypto.randomUUID(),result);
 rememberPlatformTest(scope,member,requestKey,result);
 rememberPlatformTest(scope,member,requestKey,result);
 const slot=sessionStorage.key(0)!,items=JSON.parse(sessionStorage.getItem(slot)!);
 expect(items).toHaveLength(10);
 expect(items.filter((row:typeof reply)=>row.requestKey===requestKey)).toHaveLength(1);
 expect(items[0]).toEqual({connectionId,credentialRevision:"2",model,modelVersion:"original",ability:"generation",requestKey});
 for(const value of ["{",JSON.stringify([...items,items[0]]),JSON.stringify([{...items[0],model:"../invalid"}])," ".repeat(50000)+JSON.stringify(items)]){
  sessionStorage.setItem(slot,value);
  const view=render(<PlatformTestUsage {...props}/>);
  expect(screen.queryByRole("button")).toBeNull();
  view.unmount();
 }
 expect(fetch).not.toHaveBeenCalled();
});
