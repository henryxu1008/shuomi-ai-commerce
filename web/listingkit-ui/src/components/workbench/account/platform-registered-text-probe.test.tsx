import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformChannelConfiguration} from "./model-channel-configuration";

afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});

it("keeps the original platform account and verifies an additional model only after a separate confirmation",async()=>{
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}}),user=userEvent.setup();
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="gpt-4.1-2025-04-14", member="member";
 const organizationId="platform-model-channel-owner",scope={organizationId:"maintainer-org",userId:"maintainer"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"fixture",
  baseUrl:"https://api.openai.com/v1",revision:"2",enabled:true,keyPresent:true,models:[],
  registration:{organizationId,connectionId,name:"现有 OpenAI 账号",template:"openai-mini-v1",revision:"1"}};
 const release={connectionId,priceId:"",organizations:[],textModels:[{model,priceId:"",organizations:[],version:"registered-rev",publicationVersion:"registered-rev"}]};
 const legacy={connectionId,priceId:"",organizations:[]};
 const offer={id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",modelVersion:"registered-rev",credentialRevision:"2",worstCaseUsdMicros:128};
 const writes:string[]=[];
 let added=false,verified=false;
 const path="/api/model-route-pricing/platform-channels/"+connectionId;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  const key=new Headers(init.headers).get("Idempotency-Key"),identity={organizationId:scope.organizationId,actorId:scope.userId};
  if(url===path+"/model-directory")return Response.json({...identity,connectionId,expectedRevision:"2",memberId:member,
   result:{status:"listed",checkedAt:"2026-12-16T00:00:00Z",models:[model]}});
  if(init.method==="POST")writes.push(url);
  if(url===path+"/publish"){
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:member,expectedRevision:"NONE",expectedConnectionRevision:"2",
    capabilityProfile:"openai-responses-v1",modelAction:"register",registeredText:true,channel:legacy,textModel:{model,priceId:"",organizations:[]}});
   added=true;
   return Response.json({...identity,requestKey:key,registeredText:true,credentialRevision:"2",revision:"registered-rev",result:release});
  }
  if(url.startsWith(path+"/openai-text-probe")){
   const expected={connectionId,model,modelVersion:"registered-rev",credentialRevision:"2"};
   if(init.method==="POST"){
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:member,model,modelVersion:"registered-rev",credentialRevision:"2",offerId:offer.id});
    verified=true;
   }else{
    expect(new URL(url,"http://fixture").searchParams.get("model")).toBe(model);
   }
   return Response.json({...identity,memberId:member,...(key?{requestKey:key}:{}),result:{...expected,...(verified?
    {status:"verified",response:"OK",usage:{input:24,output:2,total:26},checkedAt:"2026-12-16T15:02:00Z"}:{status:"ready",offer})}});
  }
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(url.endsWith("/platform-channels"))return Response.json({organizationId:scope.organizationId,canWrite:true,organizations:[],
   providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"2"}},channels:[{connection,publication:legacy,revision:"legacy-revision",
    registeredText:added?{revision:"registered-rev",models:release.textModels}:{revision:"NONE",models:[]},
    ...(verified?{verifiedOpenAITextProbes:[model]}:{})}]});
  return Response.json({code:"UNAVAILABLE"},{status:503});
 }));
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member={member} onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText(/gpt-5\.4-mini/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:/^添加型号$/}));
 await user.click(await screen.findByRole("button",{name:/^现有 OpenAI 账号$/}));
 const registration=await screen.findByRole("dialog",{name:"添加文本型号"});
 await user.click(await within(registration).findByRole("button",{name:"选择型号 "+model}));
 await user.click(within(registration).getByRole("button",{name:/^添加型号$/}));
 await user.click(await screen.findByRole("button",{name:"测试能否使用"}));
 expect(writes).toEqual([path+"/publish"]);
 await user.click(screen.getByRole("button",{name:"取消"}));
 expect(writes).toEqual([path+"/publish"]);
 await user.click(screen.getByRole("button",{name:"测试能否使用"}));
 await user.click(screen.getByRole("button",{name:"确认并测试"}));
 expect(await screen.findByText("文字与用量已核验")).toBeVisible();
 expect(screen.getByRole("button",{name:"选择开放企业"})).toBeDisabled();
 expect(writes).toEqual([path+"/publish",path+"/openai-text-probe"]);
 client.clear();
});
