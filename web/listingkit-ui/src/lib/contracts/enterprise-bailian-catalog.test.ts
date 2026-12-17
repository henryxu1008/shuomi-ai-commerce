import {expect,it} from "vitest";
import {beijingBailianBase,beijingBailianBaseURL,enterpriseBailianCatalogTemplate} from "./enterprise-bailian-catalog";
import {createChannel} from "./managed-model-channels";

it("only accepts the dedicated Beijing workspace form on write and read",()=>{
 const valid="llm-synthetic01";
 const url=(id:string)=>"https://"+id+".cn-beijing.maas.aliyuncs.com/api/v1";
 const create=(workspace:string)=>createChannel.safeParse({expectedMemberId:"member",input:{
  name:"Synthetic",template:enterpriseBailianCatalogTemplate,apiKey:"synthetic-key",workspace,
 }}).success;
 expect(create(valid)).toBe(true);
 expect(beijingBailianBase(valid)).toBe(url(valid));
 expect(beijingBailianBaseURL.safeParse(url(valid)).success).toBe(true);
 for(const id of ["trial","public","dashscope","other","llm-","LLM-test","llm-example.test","llm-"+ "x".repeat(60),"llm-test\n",url(valid)]){
  expect(create(id)).toBe(false);
  expect(beijingBailianBase(id)).toBe("");
  expect(beijingBailianBaseURL.safeParse(url(id)).success).toBe(false);
 }
 expect(beijingBailianBaseURL.safeParse(url(valid)+"?other").success).toBe(false);
});
