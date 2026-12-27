import { afterEach,beforeEach,expect,it,vi } from "vitest";
import { cleanup,fireEvent,render,screen,waitFor } from "@testing-library/react";
import { TitleAgentConfirmation } from "./title-agent-confirmation";
import { KnowledgeError } from "@/lib/api/knowledge";
import {skillRequest} from "@/lib/api/skill";
vi.mock("@/lib/api/skill",()=>({skillRequest:vi.fn(),skillError:()=>"技能不可用"}));
const fixture=vi.hoisted(()=>({request:vi.fn()}));
vi.mock("@/lib/api/knowledge",async original=>({...await original<typeof import("@/lib/api/knowledge")>(),knowledgeRequest:fixture.request}));
const base="11111111-1111-4111-8111-111111111111",revision="22222222-2222-4222-8222-222222222222";
const props={modelPreview:{modelId:"text",billingMode:"usage_only" as const,digest:"d".repeat(64)},onRetryModel:vi.fn(),scope:{userId:"actor",organizationId:"B"},organization:"企业 B",platform:"shein",knowledgeAvailable:true,onConfirm:vi.fn(),onCancel:vi.fn()};
const executionMode={subject:{kind:"registered_agent" as const,id:"product.title.agent"},definition:{id:"product.title.agent",version:"v1.0.0"},mode:"default" as const,revision:"0",policyVersion:"agent-execution-policy-v1" as const,canConfigure:false,updatedAt:"2026-10-12T00:00:00Z",updatedBy:""};
beforeEach(()=>{vi.clearAllMocks();fixture.request.mockReset();Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}})});
afterEach(cleanup);
it("carries the library exact version through the existing explicit confirmation",async()=>{
 const selection={skillId:base,version:1,digest:"a".repeat(64)};vi.mocked(skillRequest).mockResolvedValue({items:[{skill:{id:base,owner:{kind:"PLATFORM"}},version:1,package:{name:"商品标题整理",digest:selection.digest}}]});
 render(<TitleAgentConfirmation {...props} initialSkill={selection} contentSelection={{targetLanguage:"zh-CN",title:true}} executionMode={executionMode}/>);
 expect(screen.getByText("确认生成")).toBeDisabled();expect(props.onConfirm).not.toHaveBeenCalled();await waitFor(()=>expect(screen.getByText("确认生成")).toBeEnabled());fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(undefined,selection);
});
it("requires a readable mode revision before confirming and exposes full policy semantics",()=>{
 const view=render(<TitleAgentConfirmation {...props} executionMode={undefined}/>);
 expect(screen.getByText("确认生成")).toBeDisabled();expect(props.onConfirm).not.toHaveBeenCalled();
 view.rerender(<TitleAgentConfirmation {...props} executionMode={{...executionMode,mode:"full_access",revision:"2"}}/>);
 expect(screen.getByText(/未经逐项人工审阅/)).toBeInTheDocument();expect(screen.queryByText(/成员可用点数/)).toBeNull();expect(screen.getByText("确认生成")).toBeEnabled();
});
it("prefills exact-template Knowledge and keeps explicit opt-out cleared",async()=>{
 fixture.request.mockResolvedValueOnce({id:base,name:"默认知识",state:"ACTIVE"}).mockResolvedValueOnce({items:[{id:base,knowledgeBaseId:base,name:"默认来源",state:"ACTIVE",currentReadableRevision:{id:revision,number:3,state:"AVAILABLE"}}]});
 const template={templateId:base,agentId:"product.title.agent" as const,lifecycle:"ACTIVE" as const,revision:"2",version:"1",schemaVersion:"title-config-v1" as const,name:"原版本模板",targetPlatform:"amazon" as const,defaultKnowledgeBaseId:base,createdAt:"2026-09-29T00:00:00Z"};
 render(<TitleAgentConfirmation {...props} executionMode={executionMode} template={template}/>);await screen.findByText("默认来源 · v3 · 可读");expect(screen.getByLabelText("使用企业知识（可选）")).toBeChecked();expect(screen.getByText(/采用模板：原版本模板 · v1/)).toBeInTheDocument();
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(undefined);expect(fixture.request).toHaveBeenCalledTimes(2);
});
it("requires explicit no-Knowledge choice when template default is protected",()=>{
 const template={templateId:base,agentId:"product.title.agent" as const,lifecycle:"ACTIVE" as const,revision:"1",version:"1",schemaVersion:"title-config-v1" as const,name:"模板",targetPlatform:"shein" as const,knowledgeAvailability:"UNAVAILABLE" as const,createdAt:"2026-09-29T00:00:00Z"};
 render(<TitleAgentConfirmation {...props} executionMode={executionMode} template={template} knowledgeAvailable={false}/>);expect(screen.getByText("确认生成")).toBeDisabled();fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(undefined);expect(fixture.request).not.toHaveBeenCalled();
});
it("loads selected current readable versions and passes only a base ID after explicit confirmation",async()=>{
 fixture.request.mockResolvedValueOnce({items:[{id:base,name:"品牌规范",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}}).mockResolvedValueOnce({items:[{id:base,knowledgeBaseId:base,name:"表达规范",state:"ACTIVE",currentReadableRevision:{id:revision,number:3,state:"PARTIAL"}}]});
 render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);
 expect(fixture.request).not.toHaveBeenCalled();expect(props.onConfirm).not.toHaveBeenCalled();
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));
 expect(screen.getByText("确认生成")).toBeDisabled();
 await screen.findByText("品牌规范");fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:base}});
 await screen.findByText("表达规范 · v3 · 部分解析可用");
 expect(fixture.request.mock.calls[1].slice(0,2)).toEqual([props.scope,`knowledge-bases/${base}/sources`]);
 fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(base);
});
it("blocks unreadable/denied Knowledge and requires explicit opt-out before ordinary generation",async()=>{
 fixture.request.mockRejectedValueOnce(new KnowledgeError("KNOWLEDGE_FORBIDDEN",403));render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));await screen.findByRole("alert");expect(screen.getByText("确认生成")).toBeDisabled();
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(undefined);
});
it("cancel aborts pending protected reads and never generates",async()=>{
 let resolve!:(v:unknown)=>void;fixture.request.mockImplementation(()=>new Promise(r=>{resolve=r}));const view=render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));const signal=fixture.request.mock.calls[0][3].signal as AbortSignal;fireEvent.click(screen.getByText("取消"));expect(props.onCancel).toHaveBeenCalledOnce();view.unmount();expect(signal.aborted).toBe(true);
 resolve({items:[{id:base,name:"旧企业资料",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}});await waitFor(()=>expect(props.onConfirm).not.toHaveBeenCalled());
});
it("removes earlier protected base names when the following source read loses permission",async()=>{
 fixture.request.mockResolvedValueOnce({items:[{id:base,name:"Private base name",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}}).mockRejectedValueOnce(new KnowledgeError("KNOWLEDGE_FORBIDDEN",403));render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);
 fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));await screen.findByText("Private base name");fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:base}});await screen.findByRole("alert");expect(screen.queryByText("Private base name")).toBeNull();expect(screen.getByText("确认生成")).toBeDisabled();expect(props.onConfirm).not.toHaveBeenCalled();
});
it("reaches later Knowledge pages and clears the previous selection before generation",async()=>{
 const later="33333333-3333-4333-8333-333333333333";
 const first=Array.from({length:100},(_,i)=>({id:i===0?base:`10000000-0000-4000-8000-${String(i).padStart(12,"0")}`,name:`知识库 ${i+1}`,state:"ACTIVE"}));
 const sources={items:[{id:base,knowledgeBaseId:base,name:"表达规范",state:"ACTIVE",currentReadableRevision:{id:revision,number:3,state:"AVAILABLE"}}]};
 fixture.request.mockResolvedValueOnce({items:first,pagination:{page:1,pageSize:100,total:101}}).mockResolvedValueOnce(sources)
  .mockResolvedValueOnce({items:[{id:later,name:"第 101 个知识库",state:"ACTIVE"}],pagination:{page:2,pageSize:100,total:101}}).mockResolvedValueOnce({items:[{...sources.items[0],knowledgeBaseId:later}]});
 render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));
 await screen.findByText("知识库 1");expect(fixture.request).toHaveBeenCalledTimes(1);
 fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:base}});await waitFor(()=>expect(screen.getByText("确认生成")).toBeEnabled());
 fireEvent.click(screen.getByText("下一页"));expect(screen.getByText("确认生成")).toBeDisabled();expect(screen.getByLabelText("企业知识库")).toHaveValue("");
 await screen.findByText("第 101 个知识库");expect(fixture.request.mock.calls[2].slice(0,2)).toEqual([props.scope,"knowledge-bases?page=2&pageSize=100"]);
 expect(screen.queryByText("知识库 1")).toBeNull();expect(screen.getByText("下一页")).toBeDisabled();expect(screen.getByText("上一页")).toBeEnabled();
 expect(props.onConfirm).not.toHaveBeenCalled();fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:later}});
 await waitFor(()=>expect(screen.getByText("确认生成")).toBeEnabled());fireEvent.click(screen.getByText("确认生成"));expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(later);
});
it("clears protected names and selection when a later Knowledge page loses permission",async()=>{
 fixture.request.mockResolvedValueOnce({items:[{id:base,name:"Private page name",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:101}})
  .mockRejectedValueOnce(new KnowledgeError("KNOWLEDGE_FORBIDDEN",403));
 render(<TitleAgentConfirmation {...props} executionMode={executionMode}/>);fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));await screen.findByText("Private page name");
 fireEvent.click(screen.getByText("下一页"));await screen.findByRole("alert");expect(screen.queryByText("Private page name")).toBeNull();
 expect(screen.getByLabelText("企业知识库")).toHaveValue("");expect(screen.getByText("确认生成")).toBeDisabled();expect(props.onConfirm).not.toHaveBeenCalled();
});
it("locks Chat's exact version, blocks a disappeared version, and leaves changes to Chat",async()=>{
 const selection={skillId:base,version:1,digest:"a".repeat(64)};vi.mocked(skillRequest).mockResolvedValue({items:[{skill:{id:base,owner:{kind:"USER"}},version:1,package:{name:"我的标题规则",digest:selection.digest}}]});
 render(<TitleAgentConfirmation {...props} initialSkill={selection} lockSkill contentSelection={{targetLanguage:"zh-CN",title:true}} executionMode={executionMode}/>);
 await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成"})).toBeEnabled());expect(screen.getByLabelText("准确技能版本")).toBeDisabled();expect(screen.getByLabelText("使用技能 / 方法")).toBeDisabled();
 vi.mocked(skillRequest).mockResolvedValue({items:[{skill:{id:base,owner:{kind:"USER"}},version:2,package:{name:"新版本",digest:"b".repeat(64)}}]});fireEvent.click(screen.getByRole("button",{name:"刷新技能版本"}));await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成"})).toBeDisabled());expect(props.onConfirm).not.toHaveBeenCalled();
});

const otherBase="33333333-3333-4333-8333-333333333333";
const standardTemplate={templateId:base,agentId:"product.title.agent" as const,lifecycle:"ACTIVE" as const,revision:"2",version:"1",schemaVersion:"title-config-v1" as const,name:"默认知识模板",targetPlatform:"amazon" as const,defaultKnowledgeBaseId:base,createdAt:"2026-09-29T00:00:00Z"};
const alternatives={items:[{id:otherBase,name:"备选知识",state:"ACTIVE"},{id:base,name:"已停用知识",state:"DISABLED"}],pagination:{page:1,pageSize:100,total:2}};
const availableSources=(name:string,knowledgeBaseId=base)=>({items:[{id:base,knowledgeBaseId,name,state:"ACTIVE",currentReadableRevision:{id:revision,number:3,state:"AVAILABLE"}}]});
it.each(["ready","hidden","failure","slow","empty"])("changes the %s default in place without dropping the knowledge requirement",async state=>{
 let finish!:(value:unknown)=>void;
 const first=state==="slow"?new Promise(resolve=>{finish=resolve}):{id:base,name:"默认知识",state:"ACTIVE"};
 fixture.request.mockImplementation(async(_scope,path)=>{
  if(path==="knowledge-bases/"+base){
   if(state==="failure")throw new KnowledgeError("KNOWLEDGE_FORBIDDEN",403);
   return first;
  }
  if(path==="knowledge-bases/"+base+"/sources")return availableSources("旧资料");
  if(path==="knowledge-bases?page=1&pageSize=100")return alternatives;
  if(path==="knowledge-bases/"+otherBase+"/sources")return state==="empty"?{items:[]}:availableSources("新资料",otherBase);
  throw Error("unexpected read");
 });
 const template=state==="hidden"?{...standardTemplate,defaultKnowledgeBaseId:undefined,knowledgeAvailability:"UNAVAILABLE" as const}:standardTemplate;
 render(<TitleAgentConfirmation {...props} executionMode={executionMode} template={template}/>);
 if(state==="ready"||state==="empty")await screen.findByText("旧资料 · v3 · 可读");
 if(state==="failure"||state==="hidden")await screen.findByRole("alert");
 fireEvent.click(screen.getByRole("button",{name:"更换知识库"}));
 expect(screen.getByText("确认生成")).toBeDisabled();
 expect(screen.getByLabelText("使用企业知识（可选）")).toBeChecked();
 await screen.findByText("备选知识");
 expect(screen.queryByText("已停用知识")).toBeNull();
 fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:otherBase}});
 if(state==="empty"){
  await screen.findByText(/所选知识库当前未就绪/);
  expect(screen.getByText("确认生成")).toBeDisabled();
  expect(props.onConfirm).not.toHaveBeenCalled();
  return;
 }
 await screen.findByText("新资料 · v3 · 可读");
 if(state==="slow"){
  expect(fixture.request.mock.calls[0][3].signal.aborted).toBe(true);
  finish({id:base,name:"晚到的默认知识",state:"ACTIVE"});
  await first;
 }
 expect(screen.queryByText(/旧资料|晚到的默认知识/)).toBeNull();
 expect(screen.getByLabelText("企业知识库")).toHaveValue(otherBase);
 fireEvent.click(screen.getByText("确认生成"));
 expect(props.onConfirm).toHaveBeenCalledExactlyOnceWith(otherBase);
});
it("does not label another base's sources as the selected default",async()=>{
 fixture.request.mockResolvedValueOnce({id:base,name:"默认知识",state:"ACTIVE"}).mockResolvedValueOnce(availableSources("错误资料",otherBase));
 render(<TitleAgentConfirmation {...props} template={standardTemplate} executionMode={executionMode}/>);
 await screen.findByRole("alert");
 expect(screen.queryByText(/错误资料/)).toBeNull();
 expect(screen.getByText("确认生成")).toBeDisabled();
});
it("removes the selected default and the change entry when knowledge permission is lost",async()=>{
 fixture.request.mockResolvedValueOnce({id:base,name:"默认知识",state:"ACTIVE"}).mockResolvedValueOnce(availableSources("旧资料"));
 const dialog=(readable:boolean)=><TitleAgentConfirmation {...props} template={standardTemplate} executionMode={executionMode} knowledgeReadable={readable}/>;
 const page=render(dialog(true));
 await screen.findByText("旧资料 · v3 · 可读");
 page.rerender(dialog(false));
 expect(screen.queryByText(/旧资料|^默认知识$/)).toBeNull();
 expect(screen.queryByRole("button",{name:"更换知识库"})).toBeNull();
 expect(screen.getByText("确认生成")).toBeDisabled();
 expect(fixture.request).toHaveBeenCalledTimes(2);
});
