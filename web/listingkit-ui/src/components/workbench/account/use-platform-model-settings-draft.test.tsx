import {act,renderHook,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import type {ReactNode} from "react";
import {usePlatformModelSettingsDraft} from "./use-platform-model-settings-draft";
const a="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",b="uc-12ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="gpt-5.4-mini-2026-03-17";
const scope={userId:"user",organizationId:"org"},target={model,source:"fixed-mini",originVersion:"ms-origin-514bb271-9a3c-8ac4-baea-23cc7e3008d0",settings:{},revision:"NONE"};
const result=(conn:string,changes:Record<string,unknown>={},key?:string)=>Response.json({actorId:"user",memberId:"member",organizationId:"org",...(key?{requestKey:key}:{}),result:{...target,connectionId:conn,...changes}});
const epoch={registrationRevision:"1",credentialRevision:"1",generation:"fixed-mini-v1"};
function mount(conn=a){const client=new QueryClient({defaultOptions:{queries:{retry:false}}});const wrapper=({children}:{children:ReactNode})=><QueryClientProvider client={client}>{children}</QueryClientProvider>;
 return renderHook(({id,revision})=>usePlatformModelSettingsDraft(scope,"member",id,"fixed-mini",model,true,{...epoch,credentialRevision:revision}),{initialProps:{id:conn,revision:"1"},wrapper});}
beforeEach(()=>sessionStorage.clear());afterEach(()=>vi.unstubAllGlobals());
it("restores only the original receipt of this account; lost response cannot redispatch or leak on account switch",async()=>{
 let writes=0,saved=false,key="";
 const f=vi.fn(async(url:string,init:RequestInit)=>{const id=url.includes(a)?a:b;if(init.method==="POST"){writes++;key=new Headers(init.headers).get("Idempotency-Key")!;throw new Error("lost");}if(url.includes("/receipts/")){expect(id).toBe(a);expect(url.endsWith(key)).toBe(true);saved=true;return result(a,{settings:{tools:"deny"},revision:"R1"},key)}return result(id,saved&&id===a?{settings:{tools:"deny"},revision:"R1"}:{});});vi.stubGlobal("fetch",f);
 const v=mount();await waitFor(()=>expect(v.result.current.view?.revision).toBe("NONE"));
 await act(async()=>{await expect(v.result.current.save({tools:"deny"})).rejects.toThrow()});expect(v.result.current.pending).toBe(true);v.rerender({id:b,revision:"1"});
 await waitFor(()=>expect(v.result.current.view?.connectionId).toBe(b));expect(v.result.current.pending).toBe(false);
 v.rerender({id:a,revision:"1"});await waitFor(()=>expect(v.result.current.pending).toBe(true));await act(async()=>{await v.result.current.recover()});
 expect(v.result.current.view?.settings.tools).toBe("deny");expect(v.result.current.pending).toBe(false);expect(writes).toBe(1);
});
it("an explicit missing receipt may stop waiting only after a fresh successful read; never resends",async()=>{
 let writes=0,reads=0;const f=vi.fn(async(url:string,init:RequestInit)=>{if(init.method==="POST"){writes++;throw new Error("lost")}if(url.includes("/receipts/"))return Response.json({code:"NOT_FOUND"},{status:404});reads++;return result(a);});vi.stubGlobal("fetch",f);
 const v=mount();await waitFor(()=>expect(v.result.current.view?.revision).toBe("NONE"));
 await act(async()=>{await expect(v.result.current.save({tools:"deny"})).rejects.toThrow()});
 expect(v.result.current.canStopWaiting).toBe(false);await act(async()=>{await expect(v.result.current.recover()).rejects.toThrow()});
 expect(v.result.current.canStopWaiting).toBe(true);const before=reads;await act(async()=>{await v.result.current.stopWaiting()});expect(reads).toBeGreaterThan(before);expect(v.result.current.pending).toBe(false);expect(writes).toBe(1);
});
it("re-reads each credential generation; an old save callback cannot send against a rotated account",async()=>{
 const f=vi.fn(async(url:string,init:RequestInit)=>{expect(init.method).not.toBe("POST");const revision=new URL(url,"https://local.test").searchParams.get("credentialRevision");return result(a,{revision:revision==="2"?"new":"old"});});vi.stubGlobal("fetch",f);
 const v=mount();await waitFor(()=>expect(v.result.current.view?.revision).toBe("old"));const oldSave=v.result.current.save;
 v.rerender({id:a,revision:"2"});await waitFor(()=>expect(v.result.current.view?.revision).toBe("new"));
 await act(async()=>{await expect(oldSave({json:"allow"})).rejects.toThrow()});expect(f).toHaveBeenCalledTimes(2);
});
it("an ambiguous intermediary 409 retains the original recovery record",async()=>{
 vi.stubGlobal("fetch",vi.fn(async(_url:string,init:RequestInit)=>init.method==="POST"?Response.json({code:"OUTCOME_UNKNOWN"},{status:409}):result(a)));
 const v=mount();await waitFor(()=>expect(v.result.current.view).toBeDefined());
 await act(async()=>{await expect(v.result.current.save({json:"deny"})).rejects.toThrow()});
 expect(v.result.current.pending).toBe(true);
});
