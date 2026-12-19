import {afterEach,describe,expect,it,vi} from "vitest";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {inspectSelectedModel,selectedModelOrigin} from "./platform-selected-model-check";

const a="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",b="uc-12ff6319-fdb7-8c55-9fa6-c7c16c0048d1",owner="platform-model-channel-owner";
const scope={userId:"operator",organizationId:"maintainer"},member="member",model="gpt-5.6-sol";
function fixture(connectionId=a,revision="1",version="enrollment",models=[{model,priceId:"",organizations:[],version,publicationVersion:version}]){
 return {connection:{organizationId:owner,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"A",revision,enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",registration:{organizationId:owner,connectionId,name:"A",template:"openai-mini-v1" as const,revision:"1"}},
  registeredText:{revision:models.length?version:"NONE",models},revision:"NONE"};
}
const channels=(rows=[fixture()])=>Response.json(platformChannelList.parse({organizationId:scope.organizationId,providerOperations:{directoryTemplates:[]},canWrite:true,channels:rows,organizations:[]}));
const check=(connectionId=a)=>Response.json({connectionId,organizationId:scope.organizationId,actorId:scope.userId,memberId:member,expectedRevision:"1",result:{status:"metadata-only",checkedAt:"2026-12-18T00:00:00Z"}});
const options={scope,connectionId:a,member,revision:"1",model,originKey:selectedModelOrigin(fixture(),model)!.key};

afterEach(()=>vi.unstubAllGlobals());
describe("read-only selected model check",()=>{
 it("uses fresh exact registration on both sides of the existing account configuration check",async()=>{
  const fetch=vi.fn().mockResolvedValueOnce(channels()).mockResolvedValueOnce(check()).mockResolvedValueOnce(channels());
  vi.stubGlobal("fetch",fetch);
  await expect(inspectSelectedModel(options,new AbortController().signal)).resolves.toBe("metadata-only");
  expect(fetch.mock.calls.map(x=>x[0])).toEqual([
   "/api/model-route-pricing/platform-channels",
   "/api/model-route-pricing/platform-channels/"+a+"/configuration-check",
   "/api/model-route-pricing/platform-channels",
  ]);
  expect(JSON.parse(fetch.mock.calls[1][1].body)).toEqual({expectedMemberId:member,expectedRevision:"1"});
 });
 it("never checks an account when the same name is merely in another account or absent",async()=>{
  const fetch=vi.fn().mockResolvedValueOnce(channels([fixture(a,"1","none",[]),fixture(b)]));
  vi.stubGlobal("fetch",fetch);
  await expect(inspectSelectedModel(options,new AbortController().signal)).rejects.toMatchObject({status:409});
  expect(fetch).toHaveBeenCalledTimes(1);
 });
 it.each([["rotation",fixture(a,"2")],["re-registration",fixture(a,"1","new-enrollment")]])("does not show a stale result after %s",async(_reason,current)=>{
  const fetch=vi.fn().mockResolvedValueOnce(channels()).mockResolvedValueOnce(check()).mockResolvedValueOnce(channels([current]));
  vi.stubGlobal("fetch",fetch);
  await expect(inspectSelectedModel(options,new AbortController().signal)).rejects.toMatchObject({status:409});
 });
 it("rejects an acknowledgement for a different account",async()=>{
  const fetch=vi.fn().mockResolvedValueOnce(channels()).mockResolvedValueOnce(check(b));
  vi.stubGlobal("fetch",fetch);
  await expect(inspectSelectedModel(options,new AbortController().signal)).rejects.toMatchObject({status:409});
  expect(fetch).toHaveBeenCalledTimes(2);
 });
});


describe("formal Responses precheck",()=>{
 const selected={...options,responses:{modelVersion:"enrollment",registrationRevision:"1"}};
 const result={connectionId:a,model,modelVersion:"enrollment",credentialRevision:"1",registrationRevision:"1",
  modelRegistration:"registered",localContract:"official-responses",account:"configured",authorization:"not-active",tariffEvidence:"unproven"};
 const wire={organizationId:scope.organizationId,actorId:scope.userId,memberId:member,result};
 it("uses exactly one local GET scoped to the displayed model generation; it never invokes the older POST",async()=>{
  const fetch=vi.fn().mockResolvedValueOnce(Response.json(wire));
  vi.stubGlobal("fetch",fetch);
  await expect(inspectSelectedModel(selected,new AbortController().signal)).resolves.toEqual(result);
  expect(fetch).toHaveBeenCalledTimes(1);
  const [path,options]=fetch.mock.calls[0];
  expect(path).toBe("/api/model-route-pricing/platform-channels/"+a+"/openai-responses-precheck?model="+model+"&credentialRevision=1&modelVersion=enrollment&registrationRevision=1");
  expect(options.method??"GET").toBe("GET");
  expect(options.body).toBeUndefined();
  expect(new Headers(options.headers).get("X-Expected-Member-ID")).toBe(member);
 });
 it("rejects valid-looking data from another actor or registration generation",async()=>{
  for(const reply of [{...wire,actorId:"other"},{...wire,result:{...result,registrationRevision:"2"}}]){
   vi.stubGlobal("fetch",vi.fn().mockResolvedValueOnce(Response.json(reply)));
   await expect(inspectSelectedModel(selected,new AbortController().signal)).rejects.toMatchObject({status:409});
  }
 });
});
