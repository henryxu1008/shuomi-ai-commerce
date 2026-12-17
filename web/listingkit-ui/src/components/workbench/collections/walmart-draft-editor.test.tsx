import {cleanup,render,screen} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import type {WalmartTextPreview} from "@/lib/contracts/supply-chain";
import {WalmartDraftEditor} from "./walmart-draft-editor";

const a="550e8400-e29b-41d4-a716-446655440101",b="550e8400-e29b-41d4-a716-446655440102";
const itemId="550e8400-e29b-41d4-a716-446655440103",receiptId="550e8400-e29b-41d4-a716-446655440104";
const id="550e8400-e29b-41d4-a716-446655440105",proof="e".repeat(64);
vi.mock("@/lib/api/workbench-stores",()=>({
  listWorkbenchStores:async()=>({items:[{id:a,name:"海岸店",platform:"walmart",region:"US"},{id:b,name:"橡木店",platform:"walmart",region:"US"}],pagination:{page:1,pageSize:100,total:2}}),
}));
const scope={organizationId:"org-a",userId:"user-a"};
const original:WalmartTextPreview={itemId,originProof:proof,market:"walmart-us",language:"en-US",state:"pending_completion",
 source:{receiptId,observedAt:"2026-12-17T00:00:00Z",status:"DRAFT",version:"2",state:"available",
  title:"Oak case",description:"Solid oak.",language:"en-US",imageCount:0,sellingPoints:["Two compartments"]},
 content:{productName:"Oak case",shortDescription:"Solid oak."}};
const entry=(storeId:string)=>({itemId,storeId,market:"walmart-us",language:"en-US",targetProof:proof});
const saved=(title:string,revision=1)=>({id,receiptId,revision,sourceVersion:"2",sourceLanguage:"en-US",outdated:false,
 content:{title,description:"Solid oak."},state:"pending_completion",savedAt:"2026-12-17T00:00:00Z"});
const f=vi.fn<typeof fetch>();
beforeEach(()=>{f.mockReset();vi.stubGlobal("fetch",f)});
afterEach(()=>{cleanup();vi.unstubAllGlobals()});
function key(init?:RequestInit){return new Headers(init?.headers).get("Idempotency-Key")!}
async function choose(store:string,preview:WalmartTextPreview|undefined=original,canManage=true){
 const u=userEvent.setup();
 render(<WalmartDraftEditor scope={scope} itemId={itemId} preview={preview} canManage={canManage} close={()=>{}}/>);
 await screen.findByRole("option",{name:"海岸店"});
 await u.selectOptions(screen.getByLabelText("目标店铺"),store);
 return u;
}

it("saves the actual edits to a chosen store and does not carry them to the other store",async()=>{
 f.mockResolvedValueOnce(Response.json(entry(a)))
  .mockImplementationOnce(async(_,init)=>Response.json({...entry(a),commandKey:key(init),draft:saved("Edited case")}))
  .mockResolvedValueOnce(Response.json(entry(b)));
 const u=await choose(a);
 const input=await screen.findByLabelText("商品标题");
 await u.clear(input);await u.type(input,"Edited case");
 expect(f).toHaveBeenCalledTimes(1);
 await u.click(screen.getByRole("button",{name:"保存草稿"}));
 expect(await screen.findByText("已保存 · 第 1 版")).toBeVisible();
 const [path,init]=f.mock.calls[1]!;
 expect(path).toContain("/walmart-us-drafts/"+a);
 expect(init?.method).toBe("POST");
 expect(JSON.parse(String(init?.body))).toEqual({receiptId,originProof:proof,targetProof:proof,expectedRevision:0,content:{title:"Edited case",description:"Solid oak."}});
 await u.selectOptions(screen.getByLabelText("目标店铺"),b);
 expect(await screen.findByLabelText("商品标题")).toHaveValue("Oak case");
 expect(f.mock.calls[2]![1]?.method).toBe("GET");
});

it("keeps edited text and blocks replacement after the expected version is rejected",async()=>{
 f.mockResolvedValueOnce(Response.json({...entry(a),draft:saved("Already saved")}))
  .mockResolvedValueOnce(Response.json({code:"REVISION_CONFLICT"},{status:409}));
 const u=await choose(a);
 const input=await screen.findByLabelText("商品标题");
 await u.clear(input);await u.type(input,"My unsaved edit");
 await u.click(screen.getByRole("button",{name:"保存草稿"}));
 expect(await screen.findByRole("alert")).toHaveTextContent(/填写的文字还在/);
 expect(input).toHaveValue("My unsaved edit");
 expect(screen.getByRole("button",{name:"保存草稿"})).toBeDisabled();
 expect(JSON.parse(String(f.mock.calls[1]![1]?.body)).expectedRevision).toBe(1);
 expect(f).toHaveBeenCalledTimes(2);
});

it("checks a lost response using the exact key without another write",async()=>{
 let captured="";
 f.mockResolvedValueOnce(Response.json(entry(a))).mockImplementationOnce(async(_,init)=>{
   captured=key(init);throw new TypeError("lost");
 }).mockImplementationOnce(async()=>Response.json({...entry(a),commandKey:captured,draft:saved("Oak case")}));
 const u=await choose(a);
 await u.click(await screen.findByRole("button",{name:"保存草稿"}));
 await u.click(await screen.findByRole("button",{name:"查询保存结果"}));
 expect(await screen.findByText("已保存 · 第 1 版")).toBeVisible();
 expect(f.mock.calls.map(([,i])=>i?.method)).toEqual(["GET","POST","GET"]);
 expect(f.mock.calls[2]![0]).toBe(f.mock.calls[1]![0]+"/commands/"+captured);
});

it("removes the saved text if Store access is denied on write",async()=>{
 f.mockResolvedValueOnce(Response.json({...entry(a),draft:saved("Private saved copy")}))
  .mockResolvedValueOnce(Response.json({code:"PERMISSION_DENIED"},{status:403}));
 const u=await choose(a);
 const field=await screen.findByLabelText("商品标题");
 await u.type(field,"!");
 await u.click(screen.getByRole("button",{name:"保存草稿"}));
 expect(await screen.findByRole("alert")).toHaveTextContent(/权限/);
 expect(screen.queryByDisplayValue("Private saved copy!")).toBeNull();
});

it("views outdated saved content only and does not fetch a new approved original",async()=>{
 f.mockResolvedValueOnce(Response.json({...entry(a),draft:{...saved("Old copy"),outdated:true}}));
 const u=userEvent.setup();
 render(<WalmartDraftEditor scope={scope} itemId={itemId} canManage close={()=>{}}/>);
 await screen.findByRole("option",{name:"海岸店"});
 await u.selectOptions(screen.getByLabelText("目标店铺"),a);
 expect(await screen.findByText(/商品资料已更新/)).toBeVisible();
 expect(screen.getByText("Old copy")).toBeVisible();
 expect(screen.queryByRole("button",{name:"保存草稿"})).toBeNull();
 expect(f).toHaveBeenCalledTimes(1);
});
