import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {DataRowPriceEditor} from "./data-row-pricing";
const offer={offer_id:"initial",product_kind:"DATA_ROW",resource_type:"data_row",currency:"CNY",unit_price_minor:"5",pricing_version:"initial",min_quantity:"1",max_quantity:"100000",settlement_mode:"WALLET"};
const scope = {userId:"maintainer", organizationId:"org-a"};
function mountEditor(identity = scope, canWrite = true) {
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}});
  const view = render(<QueryClientProvider client={client}>
    <DataRowPriceEditor scope={identity} canWrite={canWrite}/>
  </QueryClientProvider>);
  return () => { view.unmount(); client.clear(); };
}
afterEach(()=>{cleanup();vi.unstubAllGlobals();sessionStorage.clear()});
it("previews a zero price and reconciles a lost response using the original key",async()=>{
 let key="";let writes=0;const receipt={id:"receipt-1",actor_id:"maintainer",organization_id:"org-a",previous_offer_id:"initial",previous_version:"initial",offer:{...offer,offer_id:"zero",pricing_version:"zero-v1",unit_price_minor:"0",settlement_mode:"ZERO_PRICE"},reason:"isolated test",created_at:"2026-11-08T00:00:00Z"};
 const fetcher=vi.fn(async(url:string,init?:RequestInit)=>{if(init?.method==="POST"){writes++;key=new Headers(init.headers).get("Idempotency-Key")!;expect(JSON.parse(String(init.body))).toEqual({expected_version:"initial",unit_price_minor:"0",reason:"isolated test"});throw Error("synthetic response lost")};if(url.includes("/receipts/")){expect(url.endsWith(key)).toBe(true);return Response.json(receipt)};return Response.json(url.includes("/history")?{items:[],next_cursor:""}:offer)});vi.stubGlobal("fetch",fetcher);
 const c=new QueryClient({defaultOptions:{queries:{retry:false}}});render(<QueryClientProvider client={c}><DataRowPriceEditor scope={{userId:"maintainer",organizationId:"org-a"}} canWrite/></QueryClientProvider>);
 await screen.findByText("¥0.05 / 条");const user=userEvent.setup();await user.type(screen.getByLabelText("单价（人民币分）"),"0");await user.type(screen.getByLabelText("调整原因"),"isolated test");await user.click(screen.getByRole("button",{name:"预览价格调整"}));expect(screen.getByText(/零价发布后/)).toBeVisible();await user.click(screen.getByRole("button",{name:"确认发布价格"}));await screen.findByText(/发布结果尚未确认/);await user.click(screen.getByRole("button",{name:"核对原发布回执"}));await screen.findByText(/发布回执 receipt-1/);expect(writes).toBe(1);expect(sessionStorage.length).toBe(0);c.clear();
});

it.each([
  ["0", "¥0.00"],
  ["9223372036854775807", "¥92233720368547758.07"],
])("shows exactly the original %s-fen publication before retry, independently of the current price", async (price, amount) => {
  const reason = "调整标准数据单价";
  const writes: {key:string | null; body:unknown; actor:string | null; org:string | null}[] = [];
  const reads: string[] = [];
  const receipt = {
    id:"receipt-1", actor_id:scope.userId, organization_id:scope.organizationId, previous_offer_id:"initial",
    previous_version:"initial", reason, created_at:"2026-11-08T00:00:00Z",
    offer:{...offer,offer_id:"next",pricing_version:"next-v1",unit_price_minor:price,settlement_mode:price==="0"?"ZERO_PRICE":"WALLET"},
  };
  vi.stubGlobal("fetch", vi.fn(async (url:string, init:RequestInit) => {
    if (init.method === "POST") {
      const headers = new Headers(init.headers);
      writes.push({key:headers.get("Idempotency-Key"),body:JSON.parse(String(init.body)),
        actor:headers.get("X-Expected-User-ID"),org:headers.get("X-Expected-Organization-ID")});
      if (writes.length === 1) throw Error("synthetic response lost");
      return Response.json(receipt,{status:201});
    }
    if (url.includes("/receipts/")) {
      reads.push(url);
      return Response.json({...receipt,reason:"其他发布"});
    }
    return Response.json(url.includes("/history") ? {items:[],next_cursor:""} :
      writes.length ? {...offer,pricing_version:"current-v2",unit_price_minor:"8"} : offer);
  }));
  const user = userEvent.setup();
  const close = mountEditor();
  await screen.findByText("¥0.05 / 条");
  await user.type(screen.getByLabelText("单价（人民币分）"), price);
  await user.type(screen.getByLabelText("调整原因"), "  "+reason+"  ");
  await user.click(screen.getByRole("button", {name:"预览价格调整"}));
  const preview = screen.getByRole("region", {name:"价格调整预览"});
  expect(preview).toHaveTextContent(amount+" / 条");
  expect(preview).toHaveTextContent(reason);
  await user.click(screen.getByRole("button", {name:"确认发布价格"}));
  await screen.findByText(/发布结果尚未确认/);
  const pending = {...sessionStorage};
  close();

  for (const other of [{...scope,userId:"other"}, {...scope,organizationId:"org-b"}]) {
    const leave = mountEditor(other);
    await screen.findByText("¥0.08 / 条");
    expect(screen.queryByRole("button", {name:"按原请求重试"})).toBeNull();
    expect(screen.queryByText(reason)).toBeNull();
    leave();
  }
  const readOnly = mountEditor(scope,false);
  const lookup = await screen.findByRole("button", {name:"核对原发布回执"});
  expect(screen.getByRole("region", {name:"原发布待确认"})).toHaveTextContent(amount+" / 条");
  expect(lookup).toHaveAccessibleDescription(/只查询.*不会发布/);
  expect(screen.getByRole("button", {name:"按原请求重试"})).toBeDisabled();
  await user.click(lookup);
  await screen.findByText(/发布结果尚未确认/);
  expect(reads).toEqual(["/api/workbench/commercial/data-row-pricing/receipts/"+writes[0].key]);
  expect({...sessionStorage}).toEqual(pending);
  readOnly();

  const finish = mountEditor();
  await screen.findByText("¥0.08 / 条");
  const region = screen.getByRole("region", {name:"原发布待确认"});
  expect(region).toHaveTextContent(amount+" / 条");
  expect(region).toHaveTextContent("initial");
  expect(region).toHaveTextContent(reason);
  expect(region).toHaveTextContent(/本部署所有企业的新报价/);
  expect(region).not.toHaveTextContent("current-v2");
  expect(!!within(region).queryByText(/零价发布后/)).toBe(price === "0");
  const retry = within(region).getByRole("button", {name:"按原请求重试"});
  expect(retry).toHaveAccessibleDescription(/可能.*发布/);
  expect(writes).toHaveLength(1);
  await user.click(retry);
  await screen.findByText(/发布回执 receipt-1/);
  expect(writes).toHaveLength(2);
  expect(writes[1]).toEqual(writes[0]);
  expect(writes[0]).toEqual({key:expect.any(String),actor:scope.userId,org:scope.organizationId,
    body:{expected_version:"initial",unit_price_minor:price,reason}});
  expect(sessionStorage.length).toBe(0);
  finish();
});

it.each([
  ["price", "PERMISSION_DENIED", 403, /权限/],
  ["history", "PERMISSION_DENIED", 403, /权限/],
  ["receipt", "PERMISSION_DENIED", 403, /权限/],
  ["publish", "PERMISSION_DENIED", 403, /权限/],
  ["publish", "AUTHENTICATION_REQUIRED", 401, /登录/],
  ["price", "IDENTITY_CONTEXT_CHANGED", 409, /身份/],
  ["receipt", "ORGANIZATION_CONTEXT_CHANGED", 409, /企业/],
  ["publish", "ORGANIZATION_CONTEXT_CHANGED", 409, /企业/],
  ["publish", "IDENTITY_CONTEXT_CHANGED", 409, /身份/],
  ["publish", "ORGANIZATION_SELECTION_REQUIRED", 409, /企业/],
  ["publish", "ORGANIZATION_ACCESS_DENIED", 403, /企业/],
  ["publish", "ORGANIZATION_ACCESS_REVOKED", 403, /企业/],
  ["publish", "ORGANIZATION_SUSPENDED", 403, /企业/],
] as const)("blocks a denied %s operation (%s) until fresh access is confirmed without losing a pending key",async(target,code,status,message)=>{
  const intent={key:crypto.randomUUID(),input:{expected_version:"initial",unit_price_minor:"0",reason:"原发布原因"}};
  const storageKey='resource.pending:'+JSON.stringify([scope.userId,scope.organizationId,"data-row-price"]);
  sessionStorage.setItem(storageKey,JSON.stringify(intent));
  let blocked=true,offline=false,posts=0,receipts=0;
  const refresh=vi.fn(async()=>true);
  vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
    const readOnly=url.includes("/receipts/");
    const publish=init.method==="POST";
    if (publish) posts++;
    if (readOnly) receipts++;
    const kind=publish?"publish":readOnly?"receipt":url.includes("/history")?"history":"price";
    if(blocked && target===kind) {
      return Response.json({code,message:"server denial",requestId:"request",fieldErrors:[]},{status});
    }
    if(offline)throw Error("offline");
    if(publish||readOnly)return Response.json({id:"receipt-recovered",actor_id:scope.userId,organization_id:scope.organizationId,
      previous_offer_id:"initial",previous_version:"initial",offer:{...offer,offer_id:"zero",pricing_version:"zero-v1",unit_price_minor:"0",settlement_mode:"ZERO_PRICE"},
      reason:intent.input.reason,created_at:"2026-11-08T00:00:00Z"},{status:publish?201:200});
    return Response.json(kind==="history"?{items:[],next_cursor:""}:offer);
  }));
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><DataRowPriceEditor scope={scope} canWrite refreshPermissions={refresh}/></QueryClientProvider>);
  if(target==="receipt"||target==="publish"){
    const action=target==="receipt"?"核对原发布回执":"按原请求重试";
    fireEvent.click(await screen.findByRole("button",{name:action}));
  }
  const check=await screen.findByRole("button",{name:"重新核对权限"});
  expect(screen.getByRole("alert")).toHaveTextContent(message);
  expect(screen.queryByText(/发布结果尚未确认/)).toBeNull();
  expect(sessionStorage.getItem(storageKey)).toEqual(JSON.stringify(intent));
  if(target==="publish" && code==="PERMISSION_DENIED") {
    expect(screen.getByRole("button",{name:"按原请求重试"})).toBeDisabled();
    expect(screen.getByRole("button",{name:"核对原发布回执"})).toBeEnabled();
  }else{
    expect(screen.queryByRole("button",{name:"按原请求重试"})).toBeNull();
    expect(screen.queryByRole("button",{name:"核对原发布回执"})).toBeNull();
    expect(document.body.textContent).not.toContain(intent.input.reason);
  }
  blocked=false;offline=true;
  fireEvent.click(check);
  await waitFor(()=>expect(screen.getByRole("button",{name:"重新核对权限"})).toBeEnabled());
  expect(screen.queryByRole("button",{name:"按原请求重试"})).toBeNull();
  expect(sessionStorage.getItem(storageKey)).toEqual(JSON.stringify(intent));
  offline=false;
  fireEvent.click(screen.getByRole("button",{name:"重新核对权限"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"按原请求重试"})).toBeEnabled());
  expect(refresh).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button",{name:"核对原发布回执"}));
  await screen.findByText(/发布回执 receipt-recovered/);
  expect(posts).toBe(target==="publish"?1:0);
  expect(receipts).toBe(target==="receipt"?2:1);
  expect(sessionStorage.getItem(storageKey)).toBeNull();
  client.clear();
});

it("shows invalid-price feedback without preparing or sending a command, then previews zero and the int64 maximum",async()=>{
 const fetcher=vi.fn(async(url:string,init?:RequestInit)=>{expect(init?.method??"GET").toBe("GET");return Response.json(url.includes("/history")?{items:[],next_cursor:""}:offer)});
 vi.stubGlobal("fetch",fetcher);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}><DataRowPriceEditor scope={{userId:"maintainer",organizationId:"org-a"}} canWrite/></QueryClientProvider>);
 await screen.findByText("¥0.05 / 条");
 const user=userEvent.setup();
 await user.type(screen.getByLabelText("调整原因"),"isolated validation");
 const price=screen.getByLabelText("单价（人民币分）");
 for(const value of ["1.5","-","abc","","01","9223372036854775808"]){
   fireEvent.change(price,{target:{value}});
   await user.click(screen.getByRole("button",{name:"预览价格调整"}));
   expect(screen.getByText("请输入有效的非负整数分和调整原因。")).toBeVisible();
   expect(screen.queryByRole("button",{name:"确认发布价格"})).not.toBeInTheDocument();
   expect(sessionStorage.length).toBe(0);
 }
 for(const value of ["0","9223372036854775807"]){
   fireEvent.change(price,{target:{value}});
   await user.click(screen.getByRole("button",{name:"预览价格调整"}));
   expect(screen.getByRole("button",{name:"确认发布价格"})).toBeVisible();
   expect(screen.queryByText("请输入有效的非负整数分和调整原因。")).not.toBeInTheDocument();
 }
 expect(fetcher.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});
