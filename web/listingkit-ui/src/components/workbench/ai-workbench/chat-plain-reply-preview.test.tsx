import {act,renderHook} from "@testing-library/react";
import {beforeEach,expect,it,vi} from "vitest";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import {usePlainReplyPreview} from "./chat-plain-reply-preview";

const fixture=vi.hoisted(()=>({post:vi.fn(),read:vi.fn()}));
vi.mock("@/lib/api/ai-workbench",async importOriginal=>{
  const actual=await importOriginal<typeof import("@/lib/api/ai-workbench")>();
  return {...actual,requestPlainReplyStream:fixture.post,requestAIWorkbench:fixture.read};
});
beforeEach(()=>{fixture.post.mockReset();fixture.read.mockReset();});

const scope={organizationId:"synthetic-org",userId:"synthetic-actor"};
const conversation="synthetic-conversation",key="synthetic-message-key",input="需要一句建议";
const receipt={state:"COMPLETE",plainReply:"chat-plain-reply-v2",assistantMessageId:"saved-assistant"};
const receiptPath="chat/conversations/"+conversation+"/plain-replies/"+key;

function deferred<T>() {
  let resolve!:(value:T)=>void, reject!:(reason:unknown)=>void;
  const promise=new Promise<T>((done,failed)=>{resolve=done;reject=failed;});
  return {promise,resolve,reject};
}

it("shows incremental text until the same persisted assistant reply replaces it",async()=>{
  const wire=deferred<typeof receipt>();
  fixture.post.mockReturnValue(wire.promise);
  fixture.read.mockResolvedValue(receipt);
  const {result}=renderHook(()=>usePlainReplyPreview("ordinary-chat"));
  const controller=new AbortController();
  let send!:ReturnType<typeof result.current.send>;
  act(()=>{send=result.current.send(scope,conversation,key,input,controller);});
  expect(fixture.post).toHaveBeenCalledTimes(1);
  expect(fixture.post).toHaveBeenCalledWith(expect.objectContaining({scope,conversationId:conversation,key,body:{content:input,plainReply:"chat-plain-reply-v2"}}));
  act(()=>{fixture.post.mock.calls[0][0].onPreview("临时");});
  expect(result.current.text()).toBe("临时");
  act(()=>{fixture.post.mock.calls[0][0].onPreview("回复");});
  expect(result.current.text()).toBe("临时回复");
  expect(fixture.read).not.toHaveBeenCalled();
  await act(async()=>{wire.resolve(receipt);expect(await send).toEqual(receipt);});
  expect(fixture.read).toHaveBeenCalledTimes(1);
  expect(fixture.read).toHaveBeenCalledWith(expect.objectContaining({route:"plain-reply-read",method:"GET",path:receiptPath,scope}));
  expect(result.current.text(id=>id==="another-assistant")).toBe("临时回复");
  expect(result.current.text(id=>id===receipt.assistantMessageId)).toBe("");
  act(()=>{result.current.finish(controller);});
  expect(result.current.text()).toBe("");
});

it("discards a broken stream and reads the original key without posting again",async()=>{
  const wire=deferred<typeof receipt>();
  fixture.post.mockReturnValue(wire.promise);
  fixture.read.mockRejectedValue(new AIWorkbenchError("NOT_FOUND"));
  const {result}=renderHook(()=>usePlainReplyPreview("ordinary-chat"));
  let send!:Promise<unknown>;
  act(()=>{send=result.current.send(scope,conversation,key,input,new AbortController()).catch((error:unknown)=>error);});
  act(()=>{fixture.post.mock.calls[0][0].onPreview("不保留的片段");});
  expect(result.current.text()).toBe("不保留的片段");
  await act(async()=>{wire.reject(new Error("disconnected"));expect(await send).toMatchObject({code:"NOT_FOUND"});});
  expect(result.current.text()).toBe("");
  expect(fixture.post).toHaveBeenCalledTimes(1);
  expect(fixture.read).toHaveBeenCalledTimes(1);
  expect(fixture.read).toHaveBeenCalledWith(expect.objectContaining({method:"GET",path:receiptPath}));
});

it("aborts observation and drops partial text when the conversation owner changes",async()=>{
  const wire=deferred<typeof receipt>();
  fixture.post.mockReturnValue(wire.promise);
  const {result,rerender}=renderHook(({identity}:{identity:string|null})=>usePlainReplyPreview(identity),{initialProps:{identity:"org-A"}});
  const controller=new AbortController();
  let send!:Promise<unknown>;
  act(()=>{send=result.current.send(scope,conversation,key,input,controller).catch((error:unknown)=>error);});
  act(()=>{fixture.post.mock.calls[0][0].onPreview("旧企业片段");});
  expect(result.current.text()).toBe("旧企业片段");
  rerender({identity:"org-B"});
  expect(controller.signal.aborted).toBe(true);
  expect(result.current.text()).toBe("");
  await act(async()=>{
    fixture.post.mock.calls[0][0].onPreview("迟到的片段");
    wire.resolve(receipt);
    expect(await send).toHaveProperty("name","AbortError");
  });
  expect(result.current.text()).toBe("");
  expect(fixture.post).toHaveBeenCalledTimes(1);
  expect(fixture.read).not.toHaveBeenCalled();
});

it("keeps unsupported or rejected input off the stream and does not attempt recovery",async()=>{
  const disabled=renderHook(()=>usePlainReplyPreview(null));
  await expect(disabled.result.current.send(scope,conversation,key,input,new AbortController())).rejects.toHaveProperty("name","AbortError");
  expect(fixture.post).not.toHaveBeenCalled();
  fixture.post.mockRejectedValue(new AIWorkbenchError("INVALID_REQUEST",false));
  const {result}=renderHook(()=>usePlainReplyPreview("ordinary-chat"));
  await act(async()=>{
    await expect(result.current.send(scope,conversation,key,input,new AbortController())).rejects.toHaveProperty("code","INVALID_REQUEST");
  });
  expect(result.current.text()).toBe("");
  expect(fixture.post).toHaveBeenCalledTimes(1);
  expect(fixture.read).not.toHaveBeenCalled();
});
