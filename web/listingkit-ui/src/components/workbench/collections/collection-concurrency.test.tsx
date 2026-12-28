import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {act,cleanup,renderHook,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {WorkbenchContextProvider} from "@/components/providers/workbench-context-provider";
import {collectionIntentStorageKey as slot,loadCollectionIntent,saveCollectionIntent} from "@/lib/api/collection-intent";
import {CollectionAPIError,type CollectionIntent} from "@/lib/api/product-collection";
import {installCreationLocks} from "../resources/creation-lock.fixture";
import {useCollectionCommand} from "./use-collection-command";

const api=vi.hoisted(()=>({read:vi.fn(),write:vi.fn()}));
vi.mock("@/lib/api/product-collection",async original=>({...await original<object>(),mutateCollection:api.write,readCollectionOperation:api.read}));
const scope={userId:"actor-a",organizationId:"org-a"};
const create={action:"create_batch",name:"本周上新"} as const;
const original:CollectionIntent={...scope,key:"550e8400-e29b-41d4-a716-446655440001",command:create};
const receipt={batchId:"550e8400-e29b-41d4-a716-446655440002",operationId:"550e8400-e29b-41d4-a716-446655440003",revision:1,replayed:true};
const priorLocks=Object.getOwnPropertyDescriptor(navigator,"locks");
beforeEach(()=>{
  installCreationLocks();
  api.read.mockReset().mockResolvedValue(receipt);
  api.write.mockReset().mockRejectedValue(new CollectionAPIError("OUTCOME_UNKNOWN",503));
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json({user:{id:scope.userId},homeOrganizationId:scope.organizationId,
    effectiveOrganizationId:scope.organizationId,effectiveMemberId:"member-a",selectionRequired:false,
    organizations:[{id:scope.organizationId,name:"工作区",roles:[],permissions:["workbench.collection.read","workbench.collection.manage"]}]})));
});
afterEach(()=>{
  cleanup();vi.restoreAllMocks();vi.unstubAllGlobals();localStorage.clear();
  if(priorLocks)Object.defineProperty(navigator,"locks",priorLocks);else Reflect.deleteProperty(navigator,"locks");
});

async function tab(){
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  const saved=vi.fn();
  const hook=renderHook(({blocked})=>useCollectionCommand(scope,saved,blocked),{
    initialProps:{blocked:false},
    wrapper:({children})=><QueryClientProvider client={client}><WorkbenchContextProvider>{children}</WorkbenchContextProvider></QueryClientProvider>
  });
  await waitFor(()=>expect(hook.result.current.canCheck).toBe(true));
  return {...hook,saved,submit:()=>hook.result.current.run(create),
    verify:()=>hook.result.current.run(create,hook.result.current.pending!,true),
    retry:()=>hook.result.current.run(create,hook.result.current.pending!)};
}

it("does not let a competing tab write between reading the empty slot and saving the first key",async()=>{
  const a=await tab(),b=await tab();
  const read=Storage.prototype.getItem;
  let overlap:ReturnType<typeof b.submit>|undefined,entered=false;
  vi.spyOn(Storage.prototype,"getItem").mockImplementation(function(this:Storage,key){
    const value=read.call(this,key);
    if(this===localStorage&&key===slot&&!entered){
      entered=true;
      overlap=b.submit();
    }
    return value;
  });
  await act(async()=>{await a.submit();await overlap});
  expect(entered).toBe(true);
  expect(api.write).toHaveBeenCalledTimes(1);
  expect(loadCollectionIntent()).toEqual(api.write.mock.calls[0][0]);
  expect(b.result.current.error).toBe("COLLECTION_BUSY");
  expect(b.result.current.busy).toBe(false);
});

it("excludes both a second lookup and a third-page submit while finishing the old receipt",async()=>{
  const next=await tab();
  expect(saveCollectionIntent(original,null)).toBe(true);
  const first=await tab(),other=await tab();
  const remove=Storage.prototype.removeItem;
  const competing:Promise<unknown>[]=[];
  vi.spyOn(Storage.prototype,"removeItem").mockImplementation(function(this:Storage,key){
    if(this===localStorage&&key===slot&&!competing.length){
      competing.push(other.verify(),next.submit());
    }
    remove.call(this,key);
  });
  await act(async()=>{await first.verify();await Promise.all(competing)});
  expect(competing).toHaveLength(2);
  expect(api.read).toHaveBeenCalledTimes(1);expect(api.write).not.toHaveBeenCalled();
  expect(first.saved).toHaveBeenCalledExactlyOnceWith(receipt,original);
  expect(other.result.current.error).toBe("COLLECTION_BUSY");
  expect(next.result.current.error).toBe("COLLECTION_BUSY");
  await act(async()=>{await next.submit()});
  expect(api.write).toHaveBeenCalledTimes(1);
  expect(loadCollectionIntent()).toEqual(api.write.mock.calls[0][0]);
  expect(loadCollectionIntent()?.key).not.toBe(original.key);
});

it.each(["first","lookup","retry"] as const)("refuses a queued %s and requires an explicit action once the slot is free",async kind=>{
  if(kind!=="first")expect(saveCollectionIntent(original,null)).toBe(true);
  const page=await tab();
  if(kind==="retry"){
    api.read.mockRejectedValueOnce(new CollectionAPIError("NOT_FOUND",404));
    await act(async()=>{await page.verify()});
    expect(page.result.current.canRetry).toBe(true);
  }
  const before=localStorage.getItem(slot);
  await navigator.locks.request(slot,{ifAvailable:true},async lock=>{
    expect(lock).not.toBeNull();
    await act(async()=>{await (kind==="first"?page.submit():kind==="lookup"?page.verify():page.retry())});
  });
  expect(page.result.current.error).toBe("COLLECTION_BUSY");
  expect(api.write).not.toHaveBeenCalled();expect(api.read).toHaveBeenCalledTimes(kind==="retry"?1:0);
  expect(localStorage.getItem(slot)).toBe(before);
  if(kind!=="first"){
    await act(async()=>{await page.verify()});
    expect(page.saved).toHaveBeenCalledExactlyOnceWith(receipt,original);
    expect(api.write).not.toHaveBeenCalled();
  }else{
    await act(async()=>{await page.submit()});
    expect(api.write).toHaveBeenCalledTimes(1);
  }
});

it.each(["missing","denied"] as const)("fails closed when locks are %s without discarding a recoverable marker",async reason=>{
  const writer=await tab();
  if(reason==="missing")Reflect.deleteProperty(navigator,"locks");
  else vi.spyOn(navigator.locks,"request").mockRejectedValue(new DOMException("disabled","SecurityError"));
  await act(async()=>{await writer.submit()});
  expect(api.write).not.toHaveBeenCalled();expect(loadCollectionIntent()).toBeNull();
  expect(saveCollectionIntent(original,null)).toBe(true);
  const reader=await tab();
  await act(async()=>{await reader.verify()});
  expect(loadCollectionIntent()).toEqual(original);expect(reader.saved).not.toHaveBeenCalled();
  installCreationLocks();
  await act(async()=>{await reader.verify()});
  expect(reader.saved).toHaveBeenCalledExactlyOnceWith(receipt,original);
  expect(loadCollectionIntent()).toBeNull();
});

it("rechecks the live page before a delayed grant, including replacement and unmount",async()=>{
  for(const change of ["blocked","unmounted","replacement"]){
    localStorage.clear();
    const page=await tab(),grant=Promise.withResolvers<void>();
    vi.spyOn(navigator.locks,"request").mockImplementationOnce(async(name,_options,callback)=>{
      await grant.promise;
      return callback!({name,mode:"exclusive"});
    });
    let run:ReturnType<typeof page.submit>;
    act(()=>{run=page.submit()});
    if(change==="unmounted")page.unmount();
    else if(change==="blocked")page.rerender({blocked:true});
    else expect(saveCollectionIntent(original,null)).toBe(true);
    await act(async()=>{grant.resolve();await run});
    expect(api.write).not.toHaveBeenCalled();
    expect(loadCollectionIntent()).toEqual(change==="replacement"?original:null);
    page.unmount();
  }
});

it.each(["write","read"] as const)("keeps the original key and ignores a late %s after losing the lock",async kind=>{
  if(kind==="read")expect(saveCollectionIntent(original,null)).toBe(true);
  const first=await tab(),lost=Promise.withResolvers<never>(),late=Promise.withResolvers<typeof receipt>();
  const source=kind==="write"?api.write:api.read;
  source.mockReturnValueOnce(late.promise);
  vi.spyOn(navigator.locks,"request").mockImplementationOnce((name,_options,callback)=>
    Promise.race([lost.promise,callback!({name,mode:"exclusive"})]));
  let request:ReturnType<typeof first.submit>;
  act(()=>{request=kind==="write"?first.submit():first.verify()});
  const prior=loadCollectionIntent()!;
  expect(prior).not.toBeNull();expect(source).toHaveBeenCalledTimes(1);
  expect(navigator.locks.request).toHaveBeenCalledWith(slot,{ifAvailable:true},expect.any(Function));
  await act(async()=>{lost.reject(new DOMException("lock stolen","AbortError"));await Promise.resolve()});
  expect(source.mock.calls[0][1].aborted).toBe(true);
  await act(async()=>{await request});
  expect(loadCollectionIntent()).toEqual(prior);
  const other=await tab();
  await act(async()=>{await other.verify()});
  expect(other.saved).toHaveBeenCalledExactlyOnceWith(receipt,prior);
  const next=await tab();
  await act(async()=>{await next.submit()});
  const replacement=loadCollectionIntent();
  expect(replacement?.key).not.toBe(prior.key);
  expect(replacement).not.toBeNull();
  await act(async()=>{late.resolve(receipt)});
  expect(first.saved).not.toHaveBeenCalled();
  expect(loadCollectionIntent()).toEqual(replacement);
  expect(api.write).toHaveBeenCalledTimes(kind==="write"?2:1);
});
