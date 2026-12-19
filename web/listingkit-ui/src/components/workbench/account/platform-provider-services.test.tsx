import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {SearchServiceSettings} from "./search-service-settings";
import {platformProviderImageServices} from "./platform-image-settings-entries";
import type {z} from "zod";
import type {platformChannelList} from "@/lib/contracts/platform-model-channels";

const scope={organizationId:"fixture-maintainer",userId:"operator"},member="member";
const signed={organizationId:scope.organizationId,actorId:scope.userId,memberId:member,requestKey:""};
const id="uc-90000000-0000-8000-8000-000000000001",owner="platform-model-channel-owner";
const credentialPath="/api/model-route-pricing/search/platform-key";
const policyPath="/api/model-route-pricing/search/platform";
const publication={revision:1,name:"平台搜索",country:"US",language:"en",maxUsdMicros:5000,totalLimit:2,tenantLimit:1,organizations:["org-a"],published:false};
const bearerKey="synthetic-search-fixture-only";
function mount(mode:"credential"|"policy"){
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 return render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member={member}
  configure={false} owned={false} platform canWrite platformView={mode}/></QueryClientProvider>);
}
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});
it("projects only exact platform accounts and never infers cross-credential image support",()=>{
 type Connection=z.infer<typeof platformChannelList>["channels"][number]["connection"];
 const base:Connection={organizationId:owner,connectionId:id,provider:"openai",channel:"openai-direct",
  region:"global",account:"fixture",baseUrl:"https://api.openai.com/v1",revision:"2",enabled:true,keyPresent:true,models:[],
  registration:{organizationId:owner,connectionId:id,template:"openai-mini-v1",name:"primary",revision:"1"}};
 const account=(template:NonNullable<Connection["registration"]>["template"],fields:Partial<Connection>={})=>({...base,...fields,registration:{...base.registration!,template}});
 expect(platformProviderImageServices(base)).toEqual(["planning","openai"]);
 expect(platformProviderImageServices(account("openai-responses-v1"))).toEqual([]);
 expect(platformProviderImageServices(account("openai-mini-v1",{baseUrl:"https://example.invalid/v1"}))).toEqual([]);
 expect(platformProviderImageServices(account("openai-mini-v1",{organizationId:"fixture-enterprise"}))).toEqual([]);
 expect(platformProviderImageServices(account("grsai-responses-v1",{provider:"grsai",channel:"grsai-responses",baseUrl:"https://grsaiapi.com/v1"}))).toEqual(["planning"]);
 expect(platformProviderImageServices(account("platform-grsai-product-image-v1",{provider:"grsai",channel:"grsai-platform-product-image",baseUrl:"https://grsaiapi.com/v1"}))).toEqual([]);
 expect(platformProviderImageServices(account("platform-grsai-product-image-v1",{provider:"grsai",channel:"grsai-platform-product-image",region:"cn",baseUrl:"https://grsai.dakka.com.cn"}))).toEqual(["grsai"]);
 expect(platformProviderImageServices(account("bailian-responses-v1",{provider:"bailian",channel:"bailian-responses",region:"cn-beijing",baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}))).toEqual(["planning"]);
 expect(platformProviderImageServices(account("platform-bailian-text-setup-v1",{provider:"bailian",channel:"bailian-responses",region:"cn-beijing",baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}))).toEqual([]);
 expect(platformProviderImageServices(account("openai-compatible-mini-v1",{provider:"bailian",channel:"bailian-responses",region:"cn-beijing",baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}))).toEqual([]);
});

it("moves Brave key writes and original-key recovery to the provider and leaves publication exclusively on the policy page",async()=>{
 const user=userEvent.setup();
 let key="",updated=false,writeCount=0;
 const log:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  log.push((init.method??"GET")+" "+url);
  if(url===credentialPath&&init.method==="POST"){
   writeCount++;
   key=new Headers(init.headers).get("Idempotency-Key")!;
   expect(JSON.parse(String(init.body))).toEqual({revision:0,enabled:true,apiKey:bearerKey,expectedMemberId:member});
   updated=true;
   return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
  }
  if(url===credentialPath+"/receipts/"+key)return Response.json({...signed,requestKey:key,result:{revision:1,enabled:true,keyPresent:true,updatedAt:null}});
  if(url===credentialPath)return Response.json({...signed,result:{revision:updated?1:0,enabled:updated,keyPresent:updated,updatedAt:null}});
  if(url===policyPath)return Response.json({...signed,canWrite:true,organizations:["org-a"],result:publication});
  return Response.json({code:"UNAVAILABLE"},{status:503});
 }));
 const provider=mount("credential");
 await user.type(await screen.findByLabelText("Brave 搜索密钥"),bearerKey);
 await user.click(screen.getByRole("button",{name:"保存密钥"}));
 await screen.findByText("操作结果待核实，请查看原操作。");
 expect(log.some(line=>line.endsWith(" "+policyPath))).toBe(false);
 expect(JSON.stringify({...sessionStorage})).not.toContain(bearerKey);
 provider.unmount();
 const policy=mount("policy");
 expect(await screen.findByRole("link",{name:"到提供方核对原操作"})).toHaveAttribute("href",
  "/workbench/account/organization/platform-models?section=providers&providerStep=brave-search&serviceType=search");
 expect(screen.queryByLabelText("Brave 搜索密钥")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"核对原操作"})).not.toBeInTheDocument();
 expect(await screen.findByRole("button",{name:"保存草稿"})).toBeDisabled();
 expect(log.some(line=>line.endsWith("/receipts/"+key))).toBe(false);
 policy.unmount();
 mount("credential");
 await user.click(await screen.findByRole("button",{name:"核对原操作"}));
 await screen.findByText("已保存，当前配置已重新读取。");
 expect(screen.getByLabelText("Brave 搜索密钥")).toHaveValue("");
 expect(log.filter(line=>line.endsWith("/receipts/"+key))).toHaveLength(1);
 expect(writeCount).toBe(1);
});

it.each([{status:503,code:"SEARCH_NOT_ENABLED"},{status:503,code:"UNAVAILABLE"},{status:403,code:"FORBIDDEN"}])(
 "cannot edit unavailable or unauthorized Brave accounts ($code)",async({status,code})=>{
 const fetch=vi.fn(async(_url:string)=>Response.json({code},{status}));
 vi.stubGlobal("fetch",fetch);
 mount("credential");
 await waitFor(()=>expect(fetch).toHaveBeenCalledTimes(1));
 expect(await screen.findByText(code==="SEARCH_NOT_ENABLED"?"当前环境还没开通联网搜索。":"暂时无法查看搜索账号，恢复后才能填写密钥。")).toBeVisible();
 expect(screen.queryByLabelText("Brave 搜索密钥")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"保存密钥"})).not.toBeInTheDocument();
 expect(fetch.mock.calls[0]?.[0]).toBe(credentialPath);
});
