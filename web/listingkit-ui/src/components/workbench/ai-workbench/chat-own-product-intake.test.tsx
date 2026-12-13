import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {ChatOwnProductIntake} from "./chat-own-product-intake";
import type {OwnIntakeBody} from "@/lib/contracts/ai-workbench";

const fixture=vi.hoisted(()=>({request:vi.fn()}));
vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:fixture.request}));
vi.mock("../collections/own-product-entry-page",()=>({OwnProductForm:({inChat}:{inChat:{save:(body:OwnIntakeBody)=>void}})=>
  <button onClick={()=>inChat.save({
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
