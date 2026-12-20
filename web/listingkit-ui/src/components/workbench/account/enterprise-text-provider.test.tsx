import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {ManagedModelChannels} from "./managed-model-channels";
import {managedChannels} from "@/lib/contracts/managed-model-channels";

const scope={organizationId:"org-a",userId:"operator"},memberId="member";
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",organizationId=scope.organizationId;
const registration={organizationId,connectionId,template:"openai-mini-v1",name:"OpenAI 官方",revision:"1"};
const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
 revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
const model="gpt-4.1-2025-04-14",entry={model,version:"version-1",credentialRevision:"1",ready:false};
const provider={currency:"USD",maxCostMicros:10000,revision:entry.version,canRegister:true,models:[entry]};
const list={organizationId,channels:[connection],bindings:[],bindingTemplates:[],
 canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders:{[connectionId]:provider}};
const clients:QueryClient[]=[];
beforeEach(()=>{
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,run:(lock:object)=>Promise<void>)=>run({name})}});
});
afterEach(()=>{
 cleanup();clients.splice(0).forEach(client=>client.clear());localStorage.clear();sessionStorage.clear();
 Reflect.deleteProperty(navigator,"locks");vi.unstubAllGlobals();
});
it("keeps the draft version on rotation and uses current proof only on an enabled managed account",()=>{
 expect(managedChannels.safeParse(list).success).toBe(true);
 const rotated={...list,channels:[{...connection,revision:"2"}],textProviders:{[connectionId]:{...provider,models:[{...entry,ready:true}]}}};
 expect(managedChannels.safeParse(rotated).success).toBe(true);
 for(const invalid of [{...list,channels:[]},{...list,channels:[{...connection,registration:{...registration,template:"openai-compatible-mini-v1"}}]},
  ...[{...entry,credentialRevision:"2"},{...entry,model:"a b"}].map(item=>({...list,textProviders:{[connectionId]:{...provider,models:[item]}}})),
  {...rotated,channels:[{...connection,revision:"2",enabled:false}]}
 ])expect(managedChannels.safeParse(invalid).success).toBe(false);
});

function setup({create=false,permitted=true,unknown=false,vision=false}={}){
 const client=new QueryClient();clients.push(client);
 let saved=!create,added=!create,ready=false;
 const context={organizationId,actorId:scope.userId,memberId};
 const path="/api/model-route-pricing/managed-channels",base=path+"/"+connectionId;
 const calls:string[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const requestKey=new Headers(init.headers).get("Idempotency-Key")??undefined;
  const body=init.body?JSON.parse(String(init.body)):undefined;
  if(url===path)return Response.json(saved?{...list,textProviders:{[connectionId]:{...provider,
   revision:added?entry.version:"NONE",models:added?[{...entry,ready}]:[]}}}:{...list,channels:[],textProviders:undefined});
  if(url===base+"/abilities?model="+model){
   expect(init.method??"GET").toBe("GET");
   expect(new Headers(init.headers).get("X-Expected-Member-ID")).toBe(memberId);
   return Response.json({...context,connectionId,model,modelVersion:entry.version,credentialRevision:"1",revision:"NONE",text:!vision,
    abilities:vision?[{ability:"vision",verified:ready,organizations:[],currency:"USD",inputText:800000,outputText:1200000}]:[]});
  }
  calls.push(url);
  if(url===path+"/create"){
   saved=true;return Response.json({...context,requestKey,result:{registration,connection}});
  }
  if(url===base+"/text-directory"){
   expect(body).toEqual({expectedMemberId:memberId,expectedRevision:"1"});
   return Response.json({...context,connectionId,expectedRevision:"1",result:{status:"listed",checkedAt:new Date().toISOString(),
    models:[{model,rate:{currency:"USD",inputText:1000000,outputText:4000000}}]}});
  }
  if(url===base+"/text-drafts"){
   expect(body).toEqual({model,expectedMemberId:memberId,expectedCredentialRevision:"1",expectedRevision:"NONE"});
   added=true;return Response.json({...context,requestKey,result:{connectionId,model,version:entry.version,credentialRevision:"1"}});
  }
  if(!url.startsWith(base+"/text-test"))throw new Error("unexpected request");
  const target={...(vision?{ability:"vision"}:{}),model,connectionId,modelVersion:entry.version,credentialRevision:"1"};
  const query=new URL(url,"https://example.invalid").searchParams;
  if(vision)expect(body?.ability??query.get("ability")).toBe("vision");
  if(query.has("offerKey"))return Response.json({...context,result:{...target,status:"ready",offer:{modelVersion:entry.version,
   id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()}}});
  if(unknown&&requestKey)return Response.json({...context,requestKey,result:{...target,status:"unknown"}});
  ready=true;
  return Response.json({...context,requestKey:requestKey??query.get("requestKey"),result:{...target,status:"verified",currency:"USD",costMicros:20,usage:{input:12,output:2,total:14}}});
 });
 vi.stubGlobal("fetch",fetch);
 const user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={permitted?memberId:undefined}
  blocked={false} onSaved={()=>client.invalidateQueries({queryKey:["model-services"]})} onSelect={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 return {user,calls,client,base};
}
it("reads rates only once after the original save, then registers without auto testing or selecting",async()=>{
 const {user,calls,client,base}=setup({create:true});
 await user.click(await screen.findByRole("button",{name:"添加提供方"}));
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-private-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await user.click(await screen.findByRole("button",{name:"选择型号 "+model}));
 expect(screen.getByText(/USD \/ 百万 token/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
 await client.invalidateQueries({queryKey:["model-services"]});
 expect(calls.slice(1)).toEqual([base+"/text-directory",base+"/text-drafts"]);
 expect(screen.queryByRole("link",{name:"按业务选用"})).toBeNull();
 await user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(await screen.findByRole("link",{name:"按业务选用"})).toHaveAttribute("href",expect.stringContaining("view=purposes"));
 expect(calls.at(-1)).toBe(base+"/text-test");
 expect(calls).toHaveLength(5);
});
it("recovers an enterprise test by its own UUID without reading another owner's receipt or re-sending",async()=>{
 const {user,calls,base}=setup({unknown:true});
 const other=JSON.stringify(["platform-text-test",scope.organizationId,scope.userId,memberId,connectionId,"1",model,entry.version]);
 localStorage.setItem(other,crypto.randomUUID());
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 expect(calls).toHaveLength(0);
 await user.click(await screen.findByRole("button",{name:"测试模型"}));
 await user.click(await screen.findByRole("button",{name:"查看测试结果"}));
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(calls.filter(url=>url===base+"/text-test")).toHaveLength(1);
 expect(calls.at(-1)).toContain("requestKey=");
 expect(localStorage.getItem(other)).not.toBeNull();
});
it("does not offer enterprise paid testing to an operator without the connection test permission",async()=>{
 const {user,calls}=setup({permitted:false});
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 expect(calls).toHaveLength(0);
});
it("uses a dedicated vision receipt on the enterprise account, without any platform grant",async()=>{
 const {user,calls,base}=setup({vision:true,unknown:true});
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 const test=await screen.findByRole("button",{name:"测试看图理解"});
 expect(test).toHaveAccessibleDescription(/企业直接付费.*US\$0\.01/);
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 await user.click(test);
 await user.click(await screen.findByRole("button",{name:"查看看图理解测试结果"}));
 expect(await screen.findByText(/测试成功.*看图理解/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(calls.filter(url=>url===base+"/text-test")).toHaveLength(1);
 expect(calls.at(-1)).toContain("ability=vision");
});
