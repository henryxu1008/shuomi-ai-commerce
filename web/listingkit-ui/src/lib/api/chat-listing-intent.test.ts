// @vitest-environment jsdom
import {beforeEach,describe,expect,it} from "vitest";
import {listTargetIntents,removeTargetIntent,saveTargetIntent} from "./chat-listing-intent";

const id=(n:number)=>`983b4bfd-4541-4e71-bb2a-${String(n).padStart(12,"0")}`;
const owner={organizationId:"merchant",userId:"operator",memberId:"member",conversation:id(1),message:id(2)};
const command={sourceId:id(3),storeId:id(4),expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}};
const intent=(key:string)=>({version:1 as const,...owner,key,command});

beforeEach(()=>localStorage.clear());

describe("message target recovery records",()=>{
  it("keeps concurrent requests separately and removes only the exact record",()=>{
    const first=intent(id(5)),second=intent(id(6));
    saveTargetIntent(first);saveTargetIntent(second);
    expect(listTargetIntents(owner)).toEqual([first,second]);
    removeTargetIntent(first);
    expect(listTargetIntents(owner)).toEqual([second]);
    expect(listTargetIntents({...owner,memberId:"other"})).toEqual([]);
  });
  it("fails closed on an unreadable record and retains it",()=>{
    saveTargetIntent(intent(id(5)));
    const key=localStorage.key(0)!;localStorage.setItem(key,"{");
    expect(()=>listTargetIntents(owner)).toThrow();
    expect(localStorage.getItem(key)).toBe("{");
  });
  it("refuses to overwrite an existing key with different input",()=>{
    const first=intent(id(5));saveTargetIntent(first);
    expect(()=>saveTargetIntent({...first,command:{...command,expectedRevision:1}})).toThrow();
    expect(listTargetIntents(owner)).toEqual([first]);
  });
});
