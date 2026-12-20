import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {PlatformFixedMiniTest,describeMini} from "./platform-fixed-mini-test";
import {openAIQueryModel} from "@/lib/contracts/channel-credentials";

const props={scope:{organizationId:"org",userId:"actor"},member:"member",revision:"2",connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",disabled:false};
const frame={organizationId:"org",actorId:"actor",memberId:"member"};
const target={model:openAIQueryModel,modelVersion:"mini-test",credentialRevision:"2",connectionId:props.connectionId,miniProtocol:"openai-platform-fixed-mini-responses-v2"} as const;
const offer={modelVersion:"mini-test",credentialRevision:"2",id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",worstCaseUsdMicros:240,
 quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+45000).toISOString()};
afterEach(()=>{cleanup();localStorage.clear();vi.unstubAllGlobals();Reflect.deleteProperty(navigator,"locks")});
it("keeps one key with two windows and reads only the original after a lost POST",async()=>{
 let lock=false,release=()=>{};
 const pause=new Promise<void>(r=>{release=r});
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,fn:(l:object|null)=>Promise<void>)=>{
  if(lock)return fn(null);
  lock=true;try{await fn({name})}finally{lock=false}
 }}});
 const sent:string[]=[],read:string[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit)=>{
  if(init.method==="POST"){sent.push(new Headers(init.headers).get("Idempotency-Key")!);throw new Error("ack lost")}
  const key=new URL(url,"https://local.test").searchParams.get("requestKey");
  if(key){read.push(key);return Response.json({...frame,requestKey:key,result:{...target,status:"unknown",reason:"probe_permission"}})}
  await pause;return Response.json({...frame,result:{...target,status:"ready",offer}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<><PlatformFixedMiniTest {...props}/><PlatformFixedMiniTest {...props}/></>);
 const buttons=screen.getAllByRole("button");
 fireEvent.click(buttons[0]);fireEvent.click(buttons[1]);
 await act(async()=>{release()});
 await waitFor(()=>expect(read).toEqual([sent[0]]));
 expect(sent).toHaveLength(1);
 expect(localStorage.getItem(localStorage.key(0)!)).toBe(sent[0]);
 expect(await screen.findByText(/测试失败.*权限/)).toBeVisible();
 cleanup();render(<PlatformFixedMiniTest {...props}/>);
 fireEvent.click(screen.getByRole("button"));
 await waitFor(()=>expect(read).toEqual([sent[0],sent[0]]));
 expect(sent).toHaveLength(1);
});
it("distinguishes refusals, quota and an uncertain response",()=>{
 expect(describeMini({...target,status:"unknown",reason:"probe_authentication"})).toContain("密钥");
 expect(describeMini({...target,status:"unknown",reason:"probe_quota"})).toContain("额度不足");
 expect(describeMini({...target,status:"unknown",reason:"probe_unknown"})).toContain("没能确认");
 expect(describeMini({...target,status:"failed",reason:"input-count-exceeded"})).toContain("未发送生成");
});

it.each([200,403,404,409,503])("reads only the original Mini receipt without a send lock and distinguishes history errors (%i)",async status=>{
 const key=crypto.randomUUID();
 localStorage.setItem(JSON.stringify(["mini-test","org","actor","member",props.connectionId,"2",target.model]),key);
 const fetch=vi.fn(async()=>status===200?Response.json({...frame,requestKey:key,result:{...target,status:"verified",response:"OK",
   checkedAt:"2026-12-16T09:00:00Z",usage:{input:24,output:2,total:26}}}):Response.json({code:status===403?"FORBIDDEN":"NOT_FOUND"},{status}));
 vi.stubGlobal("fetch",fetch);
 render(<PlatformFixedMiniTest {...props} historyOnly/>);
 fireEvent.click(screen.getByRole("button",{name:/历史测试结果/}));
 const expected=status===200?/历史测试.*成功.*OK/:status===403?/没有.*权限/:status===404?/未找到.*历史/:status===409?/账号.*变化/:/暂时无法读取.*历史/;
 expect(await screen.findByText(expected)).toBeVisible();
 expect(fetch).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("requestKey="+key),expect.not.objectContaining({method:"POST"}));
 expect(screen.queryByText(/请查看原结果/)).not.toBeInTheDocument();
});
