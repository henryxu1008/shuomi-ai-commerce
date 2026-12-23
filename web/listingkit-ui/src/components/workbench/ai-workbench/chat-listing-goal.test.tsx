import {QueryClient,QueryClientProvider,QueryObserver} from "@tanstack/react-query";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatListingGoal,refreshReviewedListingGoals} from "./chat-listing-goal";

afterEach(()=>{cleanup();vi.unstubAllGlobals();});
for(const change of ["another tab selected","permission withdrawn","history selected","unavailable"])it("does not enter manual listing when "+change+" while checking",async()=>{
 const later:{resolve?:(response:Response)=>void}={};
 let reads=0;const open=vi.fn(),history=vi.fn();
 vi.stubGlobal("fetch",async(url:string,init:RequestInit)=>{
   expect(init.method??"GET").toBe("GET");
   if(!url.endsWith("/selection"))return Response.json({items:[],pagination:{page:1,pageSize:100,total:0}});
   if(++reads===1)return Response.json({selected:false});
   return new Promise<Response>(res=>{later.resolve=res});
 });
 const id="550e8400-e29b-41d4-a716-446655440000";
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const view=(manual:(()=>void)|undefined,selectedInHistory=false)=><QueryClientProvider client={client}><ChatListingGoal
   scope={{userId:"user",organizationId:"org"}} access="auth" conversation={id} message={id} selectedInHistory={selectedInHistory}
   available={{title:true,description:true,sellingPoints:true}} canChoose={false} canFill={false} canBind={false}
   visibleMessages={new Map()} onChoose={vi.fn()} onBound={vi.fn()} onReadHistory={history} onManual={manual}/></QueryClientProvider>;
 const ui=render(view(open));
 await screen.findByRole("button",{name:"直接核对刊登"});fireEvent.click(screen.getByRole("button",{name:"直接核对刊登"}));
 await waitFor(()=>expect(reads).toBe(2));expect(open).not.toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:"直接核对刊登"})).toBeNull();
 if(change==="permission withdrawn")ui.rerender(view(undefined));
 if(change==="history selected")ui.rerender(view(open,true));
 await act(async()=>later.resolve?.(change==="unavailable"?Response.json({code:"FORBIDDEN"},{status:403}):
   change==="another tab selected"?Response.json({selected:true,itemId:id,storeId:id,itemVersion:2,childMessageIds:[],mainImageApproved:true,mainImageState:"approved"}):
   Response.json({selected:false})));
 await waitFor(()=>expect(history).toHaveBeenCalled());expect(open).not.toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:"直接核对刊登"})).toBeNull();
});

it.each(["rejected","applied"])("rechecks only the reviewed product on %s, not pending edits or acceptance",async state=>{
 const client=new QueryClient(),scope={userId:"user",organizationId:"org"};
 const prefix=["listing-goal","user","org","access","conversation"];
 let held=true;const counts={selectionA:0,factsA:0,selectionB:0,factsB:0,other:0};
 const observe=(queryKey:string[],which:keyof typeof counts,value:()=>object)=>{
   const observer=new QueryObserver(client,{queryKey,queryFn:async()=>{counts[which]++;return value()},staleTime:Infinity});
   return observer.subscribe(()=>{});
 };
 const readA=()=>({selected:true,itemId:"product-a",itemVersion:2});
 const observed=[
   observe([...prefix,"message-a"],"selectionA",readA),
   observe([...prefix,"message-a","facts","product-a","2"],"factsA",()=>({workState:held?"outstanding":"clear",catalogVersion:"2"})),
   observe([...prefix,"message-b"],"selectionB",()=>({selected:true,itemId:"product-b",itemVersion:2})),
   observe([...prefix,"message-b","facts","product-b","2"],"factsB",()=>({workState:"clear"})),
   observe(["listing-goal","user","org","access","other-conversation","message-a"],"other",readA)
 ];
 try{
   await waitFor(()=>expect(client.isFetching()).toBe(0));const before={...counts};
   refreshReviewedListingGoals(client,scope,"access","conversation","product-a","pending");
   refreshReviewedListingGoals(client,scope,"access","conversation","product-a","accepted");
   expect(counts).toEqual(before);
   held=false;refreshReviewedListingGoals(client,scope,"access","conversation","product-a",state);
   await waitFor(()=>expect(client.isFetching()).toBe(0));
   expect(counts).toEqual({...before,selectionA:before.selectionA+1,factsA:before.factsA+1});
   expect(client.getQueryData([...prefix,"message-a","facts","product-a","2"])).toEqual({workState:"clear",catalogVersion:"2"});
   expect(client.getMutationCache().getAll()).toHaveLength(0);
 }finally{for(const stop of observed)stop();client.clear();}
});
