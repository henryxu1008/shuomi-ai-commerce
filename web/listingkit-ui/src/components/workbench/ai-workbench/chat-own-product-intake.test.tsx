import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {ChatProductPhotos,ChatOwnProductStart,useProductPhotos,ChatOwnProductIntake} from "./chat-own-product-intake";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import type {OwnIntakeBody} from "@/lib/contracts/ai-workbench";

const fixture=vi.hoisted(()=>({request:vi.fn()}));
vi.mock("@/lib/api/ai-workbench",async original=>({...await original<object>(),requestAIWorkbench:fixture.request}));
vi.mock("./chat-product-summary",()=>({ChatProductSummary:({save}:{save:(body:OwnIntakeBody)=>void})=>
  <button onClick={()=>save({
    command:{action:"create_product",product:{title:"Desk tray",description:"",images:["https://product.example.test/one.png"]}},
    images:[{hash:"a".repeat(64),bytes:42,url:"https://product.example.test/one.png"}],
  })}>保存为自有商品</button>,
}));

const scope={userId:"actor",organizationId:"org"};
const conversation="f1bdcd4a-6875-470a-824e-9eff5d5da816";
const message="f1bdcd4a-6875-470a-824e-9eff5d5da817";
const itemId="f1bdcd4a-6875-470a-824e-9eff5d5da818";
const member="member";
const saved={state:"saved",messageId:message,itemId,title:"Desk tray"};

beforeEach(()=>{localStorage.clear();fixture.request.mockReset()});
afterEach(cleanup);

it("keeps the product photo picker available without the removed hint",()=>{
 function Picker(){const photos=useProductPhotos();return <ChatProductPhotos photos={photos} disabled={false}/>;}
 render(<Picker/>);
 expect(screen.getByRole("button",{name:"商品图片"})).toBeEnabled();
 expect(screen.queryByText("商品图上传后可通过链接访问。")).toBeNull();
 expect(screen.getByLabelText("选择商品照片")).toBeEnabled();
});

it("recovers only an unfrozen save overtaken by a newer server revision",async()=>{
 const store="shuomi_chat_own_intake:"+JSON.stringify([scope.userId,scope.organizationId,member,conversation,message]);
 const url="https://product.example.test/one.png";
 localStorage.setItem(store,JSON.stringify({key:itemId,body:{draftRevision:2,command:{action:"create_product",product:{title:"old",description:"",images:[url]}},images:[{url,hash:"a".repeat(64),bytes:42}]}}));
 fixture.request.mockResolvedValueOnce({state:"editing",messageId:message,draft:{revision:2}})
  .mockResolvedValueOnce({state:"editing",messageId:message,draft:{revision:3}});
 const a=render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(1));
 expect(localStorage.getItem(store)).not.toBeNull();a.unmount();
 render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
 await waitFor(()=>expect(localStorage.getItem(store)).toBeNull());
 expect(fixture.request.mock.calls.map(([r])=>r.method)).toEqual(["GET","GET"]);
});

it("links only an exact published item to the conversation result without reopening the old binding",async()=>{
  fixture.request.mockResolvedValue(saved);
  const onListing=vi.fn();
  const props={scope,member,conversation,message,onListing,canSave:true};
  const view=render(<ChatOwnProductIntake {...props} publishedItemId={itemId}/>);
  expect(await screen.findByRole("link",{name:"查看发布结果"})).toHaveAttribute("href","#chat-published-result");
  expect(screen.queryByRole("button",{name:"继续刊登到 Shopify"})).toBeNull();
  view.rerender(<ChatOwnProductIntake {...props} publishedItemId={message}/>);
  expect(screen.queryByRole("link",{name:"查看发布结果"})).toBeNull();
  expect(screen.getByRole("button",{name:"继续刊登到 Shopify"})).toBeVisible();
  expect(onListing).not.toHaveBeenCalled();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("recovers a saved product after a lost response and passes only that item to Listing",async()=>{
  let posted=false;
  fixture.request.mockImplementation(async ({method}:{method:string})=>{
    if(method==="POST"){
      posted=true;
      throw new Error("lost response");
    }
    return posted?saved:{state:"editing",messageId:message};
  });
  const onListing=vi.fn();
  const view=render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSave/>);
  fireEvent.click(await screen.findByRole("button",{name:"保存为自有商品"}));
  expect(await screen.findByText("商品保存结果待核实。")).toBeVisible();
  view.unmount();
  render(<ChatOwnProductIntake {...{scope,member,conversation,message,onListing}} canSave/>);
  fireEvent.click(await screen.findByRole("button",{name:"继续刊登到 Shopify"}));
  expect(screen.getByRole("link",{name:"查看自有商品"})).toHaveAttribute("href","/workbench/data/mine/own/"+itemId);
  expect(onListing).toHaveBeenCalledExactlyOnceWith({id:itemId,title:"Desk tray"});
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET","POST","GET"]);
});

it("does not send a write when the original save cannot be retained",async()=>{
  fixture.request.mockResolvedValue({state:"editing",messageId:message});
  const storage=vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("blocked")});
  try{
    render(<ChatOwnProductIntake {...{scope,member,conversation,message}} canSave/>);
    fireEvent.click(await screen.findByRole("button",{name:"保存为自有商品"}));
    await waitFor(()=>expect(screen.getByRole("alert")).toBeVisible());
    expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
  }finally{
    storage.mockRestore();
  }
});

it("restores editing after a definite input rejection and never resends the rejected command",async()=>{
  const editing={state:"editing",messageId:message};
  fixture.request.mockResolvedValueOnce(editing)
    .mockRejectedValueOnce(new AIWorkbenchError("INVALID_REQUEST",undefined,undefined,false))
    .mockResolvedValueOnce(editing)
    .mockResolvedValueOnce(saved);
  const props={scope,member,conversation,message,canSave:true};
  const view=render(<ChatOwnProductIntake {...props}/>);
  fireEvent.click(await screen.findByRole("button",{name:"保存为自有商品"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("请检查商品资料和图片");
  expect(screen.getByRole("button",{name:"保存为自有商品"})).toBeVisible();
  view.unmount();

  render(<ChatOwnProductIntake {...props}/>);
  fireEvent.click(await screen.findByRole("button",{name:"保存为自有商品"}));
  expect(await screen.findByText("已保存「Desk tray」")).toBeVisible();
  const requests=fixture.request.mock.calls.map(([request])=>request);
  expect(requests.map(request=>request.method)).toEqual(["GET","POST","GET","POST"]);
  expect(requests[1].key).not.toBe(requests[3].key);
});

it("keeps an unproven rejection on the original command after reopening",async()=>{
  const editing={state:"editing",messageId:message};
  fixture.request.mockResolvedValueOnce(editing)
    .mockRejectedValueOnce(new AIWorkbenchError("INVALID_REQUEST"))
    .mockResolvedValueOnce(editing);
  const props={scope,member,conversation,message,canSave:true};
  const view=render(<ChatOwnProductIntake {...props}/>);
  fireEvent.click(await screen.findByRole("button",{name:"保存为自有商品"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("暂时无法核对");
  view.unmount();
  render(<ChatOwnProductIntake {...props}/>);
  expect(await screen.findByRole("button",{name:"继续原保存"})).toBeVisible();
  expect(screen.queryByRole("button",{name:"保存为自有商品"})).not.toBeInTheDocument();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET","POST","GET"]);
});

function PhotoHarness({visible=true}:{visible?:boolean}){
  const photos=useProductPhotos();
  return <>
    {visible&&<ChatProductPhotos photos={photos} disabled={false} onOpened={()=>{}}/>}
    {visible&&<ChatOwnProductStart photos={photos} disabled={false} scope={scope} member={member} conversation={conversation} onOpened={()=>{}}/>}
    <output aria-label="待转交">{photos.target}</output>
  </>;
}

it("keeps staged images local across interrupted opens and never transfers them to a recovered message from another window",async()=>{
  const preview=vi.spyOn(URL,"createObjectURL").mockReturnValue("blob:local-image");
  try{
    const key="shuomi_chat_own_intake:"+JSON.stringify([scope.userId,scope.organizationId,member,conversation,"open"]);
    const view=render(<PhotoHarness/>);
    const input=screen.getByLabelText("选择商品照片");
    fireEvent.change(input,{target:{files:[new File(["x"],"1.txt",{type:"text/plain"})]}});
    expect(screen.getByRole("alert")).toBeVisible();
    fireEvent.change(input,{target:{files:[new File(["x"],"1.png",{type:"image/png"})]}});
    expect(await screen.findByRole("img")).toBeVisible();
    expect(fixture.request).not.toHaveBeenCalled();
    fixture.request.mockImplementationOnce(()=>new Promise(()=>{}));
    fireEvent.click(screen.getByRole("button",{name:"添加自有商品"}));
    expect(localStorage.getItem(key)).not.toBeNull();
    view.rerender(<PhotoHarness visible={false}/>);
    view.rerender(<PhotoHarness/>);
    const open=screen.getByRole("button",{name:"添加自有商品"});
    expect(open).toBeEnabled();
    localStorage.setItem(key,message);
    fixture.request.mockResolvedValueOnce({messageId:message,state:"editing"});
    fireEvent.click(open);
    await waitFor(()=>expect(localStorage.getItem(key)).toBeNull());
    expect(screen.getByLabelText("待转交")).toBeEmptyDOMElement();
    expect(screen.getByRole("img")).toBeVisible();
    expect(fixture.request.mock.calls.map(([r])=>r.route)).toEqual(["own-intake-open","own-intake-open"]);
  }finally{preview.mockRestore()}
});
