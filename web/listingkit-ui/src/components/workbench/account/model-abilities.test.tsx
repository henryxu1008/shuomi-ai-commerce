import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,within} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {ModelAbilities} from "./model-abilities";

const scope={organizationId:"org-a",userId:"operator"};
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
const model="vision-example";
const vision={ability:"vision",currency:"USD",inputText:100000,outputText:500000,verified:true,proof:"proof-vision",organizations:[]};
const clients:QueryClient[]=[];
afterEach(()=>{cleanup();clients.splice(0).forEach(client=>client.clear());vi.unstubAllGlobals()});

function show(owner:"enterprise"|"platform",data:Record<string,unknown>,verified=owner==="enterprise"){
 const client=new QueryClient();clients.push(client);
 const read=vi.fn(async()=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,
  memberId:"member",revision:"NONE",credentialRevision:"1",connectionId,model,modelVersion:"v1",text:true,abilities:[vision],...data}));
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ModelAbilities scope={scope} owner={owner}
  member="member" connectionId={connectionId} model={model} modelVersion="v1" revision="1"
  currency="USD" maxCostMicros={10000} textStep={{terms:"仅测试文字",verified}}
  canChooseVision renderAccess={()=>null} disabled={false} refreshModel={async()=>true}>
  <button type="button">配置文字用途</button>
 </ModelAbilities></QueryClientProvider>);
 return read;
}

it.each([true,false])("separates owned text and vision pricing and actions even if only one rate exists (text=%s)",async priced=>{
 const read=show("enterprise",priced?{textRate:{currency:"CNY",inputText:1500000,outputText:6000000}}:{});
 const text=within(await screen.findByRole("region",{name:"文本生成"}));
 expect(text.getByRole("heading",{name:"文本生成"})).toBeVisible();
 expect(text.getByText("已验证")).toBeVisible();
 expect(text.getByText(priced?/CNY.*输入 1[.]5.*输出 6/:/文字参考价待确认.*刷新.*无需重复测试/)).toBeVisible();
 expect(text.queryByText(/US[$]0[.]1/)).toBeNull();
 expect(text.getByRole("button",{name:"配置文字用途"})).toBeVisible();
 const image=within(screen.getByRole("region",{name:"看图理解"}));
 expect(image.getByText("测试通过")).toBeVisible();
 expect(image.getByText(/输入 US[$]0[.]1.*输出 US[$]0[.]5/)).toBeVisible();
 expect(image.getByRole("link",{name:"设为默认图片理解模型"})).toBeVisible();
 expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
 expect(read).toHaveBeenCalledTimes(1);
});

it("does not promise price recovery or certification for an untested owned model",async()=>{
 const read=show("enterprise",{},false);
 const text=within(await screen.findByRole("region",{name:"文本生成"}));
 expect(text.getByText("待测试")).toBeVisible();
 expect(text.getByText("暂未提供文字参考价")).toBeVisible();
 expect(text.queryByText(/待更新|无需重复测试/)).toBeNull();
 expect(read).toHaveBeenCalledTimes(1);
});

it("separates a pending platform price link from an already verified text response",async()=>{
 const read=show("platform",{},true);
 const text=within(await screen.findByRole("region",{name:"文本生成"}));
 expect(text.getByText("已验证")).toBeVisible();
 expect(text.getByText(/文字参考价待确认/)).toBeVisible();
 expect(text.queryByText(/US[$]0[.]1/)).toBeNull();
 expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(read).toHaveBeenCalledTimes(1);
});

it("keeps platform image access separate from the pending text check",async()=>{
 const read=show("platform",{availableOrganizations:["company"]});
 const text=within(await screen.findByRole("region",{name:"文本生成"}));
 expect(text.getByText("待测试")).toBeVisible();
 expect(text.queryByRole("button",{name:/开放企业/})).toBeNull();
 const image=within(screen.getByRole("region",{name:"看图理解"}));
 expect(image.getByRole("button",{name:/设置开放企业/})).toBeEnabled();
 expect(image.queryByRole("link",{name:/设为默认/})).toBeNull();
 expect(screen.getByRole("button",{name:"测试模型"})).toHaveAccessibleDescription(/仅测试文字/);
 expect(read).toHaveBeenCalledTimes(1);
});
