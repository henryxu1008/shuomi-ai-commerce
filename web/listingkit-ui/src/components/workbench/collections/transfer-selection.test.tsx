import {afterEach,beforeEach,it,expect,vi} from "vitest";
import {render,screen,fireEvent,waitFor,cleanup} from "@testing-library/react";
import {transferInputSchema} from "@/lib/contracts/supply-chain";
import {collectionBatchSchema} from "@/lib/contracts/product-collection";
import {TransferSelection} from "./transfer-selection";
const m=vi.hoisted(()=>({list:vi.fn(),read:vi.fn(),batch:vi.fn(),submit:vi.fn()}));
vi.mock("@/lib/api/product-collection",()=>({listCollectionItems:m.list,readCollectionItem:m.read,readCollectionBatch:m.batch}));
const ids=["11111111-1111-4111-8111-111111111111","22222222-2222-4222-8222-222222222222","33333333-3333-4333-8333-333333333333"],batch={id:ids[0],name:"Amazon 结果",revision:3,count:3,supplyTransferSupported:true,kind:"amazon_data" as const,createdAt:"2026-11-02T00:00:00Z"};
const items=ids.map((id,i)=>({id,batchId:batch.id,revision:1,title:"商品"+(i+1),createdAt:batch.createdAt,source:{kind:"amazon_data" as const,publicationId:id,version:"1",productKey:id}}));
beforeEach(()=>{m.list.mockReset().mockResolvedValue({items,total:3});m.read.mockReset().mockImplementation(async(_s,id)=>({item:items.find(v=>v.id===id)}));m.batch.mockReset().mockResolvedValue(batch);m.submit.mockReset();});afterEach(cleanup);
it("requires nonempty subset and submits exactly two of three",async()=>{render(<TransferSelection scope={{userId:"u",organizationId:"o"}} batch={batch} blocked={false} submit={m.submit}/>);fireEvent.click(screen.getByLabelText("选择本批商品"));expect(await screen.findByLabelText("选择商品1")).toBeInTheDocument();expect(screen.getByRole("button",{name:"确认加入所选商品"})).toBeDisabled();fireEvent.click(screen.getByLabelText("选择商品1"));fireEvent.click(screen.getByLabelText("选择商品3"));fireEvent.click(screen.getByRole("button",{name:"确认加入所选商品"}));await waitFor(()=>expect(m.submit).toHaveBeenCalledWith({batchId:batch.id,expectedRevision:3,itemIds:[ids[0],ids[2]]}));});
it("blocks stale research prefill without substituting current version",async()=>{render(<TransferSelection scope={{userId:"u",organizationId:"o"}} batch={batch} blocked={false} initialSelections={[{itemId:ids[0],revision:1,publicationId:ids[0],version:"2"}]} submit={m.submit}/>);expect(await screen.findByText(/研究预填的原始版本已变化/)).toBeInTheDocument();expect(screen.getByRole("button",{name:"确认加入所选商品"})).toBeDisabled();expect(m.submit).not.toHaveBeenCalled();});

it("shows the verified original title, synthetic marker, and version when the collection detail has no item title",async()=>{
 const item={...items[0],title:undefined,source:{...items[0].source,productKey:"research-fixture-v1-"+ids[0]}};
 m.read.mockResolvedValue({item,product:{title:"合成 · Adjustable under sink organizer"}});
 render(<TransferSelection scope={{userId:"u",organizationId:"o"}} batch={batch} blocked={false} fixedResearch
  initialSelections={[{itemId:item.id,revision:item.revision,publicationId:item.source.publicationId,version:item.source.version}]} submit={m.submit}/>);
 expect(await screen.findByText("已选：合成 · Adjustable under sink organizer")).toBeVisible();
 expect(screen.getByText("合成原件 · 原件版本 1")).toBeVisible();
 expect(screen.queryByText(new RegExp(item.source.productKey))).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"确认加入所选商品"}));
 await waitFor(()=>expect(m.submit).toHaveBeenCalledExactlyOnceWith({batchId:batch.id,expectedRevision:batch.revision,itemIds:[item.id]}));
});

const mixed={...batch,supplyTransferSupported:false,selectableSourceKinds:["amazon_data" as const]};
const template={...items[1],source:{...items[1].source,kind:"sds_template"}};

it("keeps the server choices and never expands empty item IDs to a whole batch",()=>{
 const command={batchId:batch.id,expectedRevision:3};
 expect(transferInputSchema.safeParse(command).success).toBe(true);
 for(const itemIds of [[],null])expect(transferInputSchema.safeParse({...command,itemIds}).success).toBe(false);
 expect(collectionBatchSchema.parse(mixed)).toEqual(mixed);
});

it("starts a mixed batch with no selection and only sends the eligible item",async()=>{
 m.list.mockResolvedValue({items:[items[0],template,items[2]],total:3});
 m.batch.mockResolvedValue(mixed);
 render(<TransferSelection scope={{userId:"u",organizationId:"o"}} batch={mixed} blocked={false} submit={m.submit}/>);
 expect(screen.getByLabelText(/整批转入/)).toBeDisabled();
 const choice=await screen.findByLabelText("选择商品1");
 expect(screen.getByLabelText("选择商品2")).toBeDisabled();
 const submit=screen.getByRole("button",{name:"确认加入所选商品"});
 expect(submit).toBeDisabled();
 fireEvent.click(choice);
 fireEvent.click(submit);
 await waitFor(()=>expect(m.submit).toHaveBeenCalledExactlyOnceWith({batchId:batch.id,expectedRevision:3,itemIds:[items[0].id]}));
});

it.each(["batch","moved","archived","kind","denied"])("does not transfer a stale selection after %s",async(change)=>{
 m.batch.mockResolvedValue(change==="batch"?{...mixed,revision:4}:mixed);
 const item=items[0];
 if(change==="denied")m.read.mockRejectedValue(new Error("permission"));
 else m.read.mockResolvedValue({item:{...item,...(change==="moved"?{batchId:ids[2]}:change==="archived"?{archivedAt:batch.createdAt}:change==="kind"?{source:{...item.source,kind:"sds_template"}}:{})}});
 render(<TransferSelection scope={{userId:"u",organizationId:"o"}} batch={mixed} blocked={false} submit={m.submit}/>);
 fireEvent.click(await screen.findByLabelText("选择商品1"));
 fireEvent.click(screen.getByRole("button",{name:"确认加入所选商品"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("未提交转入");
 expect(m.submit).not.toHaveBeenCalled();
});
