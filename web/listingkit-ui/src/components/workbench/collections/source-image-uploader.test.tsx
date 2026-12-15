// @vitest-environment jsdom
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {CollectionAPIError} from "@/lib/api/product-collection";
import {SourceImageUploader} from "./source-image-uploader";

const state=vi.hoisted(()=>({read:vi.fn(),upload:vi.fn(),context:{registerOrganizationSwitchGuard:vi.fn(()=>()=>{})}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.context}));
vi.mock("@/lib/api/product-collection",async()=>({...await vi.importActual("@/lib/api/product-collection"),readSourceImage:state.read,uploadSourceImage:state.upload}));
const intent={userId:"user",organizationId:"org",hash:"00".repeat(32),bytes:3};
const image={hash:intent.hash,bytes:3,url:"https://files.example.org/original.png",mediaType:"image/png",width:2,height:2};
beforeEach(()=>{
 localStorage.clear();localStorage.setItem("shuomi_source_media_intent",JSON.stringify(intent));
 state.read.mockReset().mockResolvedValue(image);state.upload.mockReset().mockResolvedValue(image);
 vi.stubGlobal("crypto",{subtle:{digest:vi.fn().mockResolvedValue(new Uint8Array(32).buffer)}});
});
afterEach(()=>{cleanup();localStorage.clear();vi.unstubAllGlobals();});
function originalFile(){const file=new File([new Uint8Array([1,2,3])],"original.png",{type:"image/png"});Object.defineProperty(file,"arrayBuffer",{value:async()=>new Uint8Array([1,2,3]).buffer});return file;}
it.each([false,true])("separates a reference before public upload (staged: %s)",async(staged)=>{
 const sheet=new File(["evidence"],"size.png",{type:"image/png"});
 const photo=originalFile(),receive=vi.fn().mockReturnValue(true);
 const files=[photo,sheet];
 render(<SourceImageUploader staged={staged?{files,onTaken:vi.fn()}:undefined} maxFiles={40} storageKey="card"
  scope={intent} disabled={false} onImage={vi.fn()} onBlocked={vi.fn()} onReference={receive}/>);
 if(!staged)fireEvent.change(screen.getByLabelText(/图片文件/),{target:{files}});
 expect(state.upload).not.toHaveBeenCalled();
 await userEvent.click(await screen.findByRole("button",{name:"仅作资料 size.png"}));
 expect(receive).toHaveBeenCalledWith(sheet);
 expect(state.upload).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"上传并添加图片链接"}));
 await waitFor(()=>expect(state.upload).toHaveBeenCalledOnce());
 expect(state.upload).toHaveBeenCalledWith(intent,expect.any(ArrayBuffer),expect.any(AbortSignal));
});
it("keeps a verified file pending until the same Upload confirms the original operation",async()=>{
 const onImage=vi.fn(),onMedia=vi.fn(),onBlocked=vi.fn();
 render(<SourceImageUploader scope={intent} disabled={false} onImage={onImage} onMedia={onMedia} onBlocked={onBlocked}/>);
 await userEvent.click(screen.getByRole("button",{name:"核实原图片"}));
 await waitFor(()=>expect(state.read).toHaveBeenCalledOnce());
 expect(localStorage.getItem("shuomi_source_media_intent")).toBe(JSON.stringify(intent));
 expect(onImage).not.toHaveBeenCalled();expect(onMedia).not.toHaveBeenCalled();expect(state.upload).not.toHaveBeenCalled();
 expect(screen.getByLabelText("图片文件")).not.toBeDisabled();
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile()]}});
 await waitFor(()=>expect(screen.getByRole("button",{name:"重试原文件"})).not.toBeDisabled());
 await userEvent.click(screen.getByRole("button",{name:"重试原文件"}));
 await waitFor(()=>expect(onImage).toHaveBeenCalledExactlyOnceWith(image.url));
 expect(state.upload).toHaveBeenCalledWith(intent,expect.any(ArrayBuffer),expect.any(AbortSignal));
 expect(onMedia).toHaveBeenCalledExactlyOnceWith(image);expect(localStorage.getItem("shuomi_source_media_intent")).toBeNull();
 await waitFor(()=>expect(onBlocked).toHaveBeenLastCalledWith(false));
});
it("retains the original intent if same-file replay is still unknown",async()=>{
 const onImage=vi.fn();state.upload.mockRejectedValue(new CollectionAPIError("OUTCOME_UNKNOWN",503));
 render(<SourceImageUploader scope={intent} disabled={false} onImage={onImage} onBlocked={()=>{}}/>);
 await userEvent.click(screen.getByRole("button",{name:"核实原图片"}));
 await waitFor(()=>expect(state.read).toHaveBeenCalledOnce());
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile()]}});
 await waitFor(()=>expect(screen.getByRole("button",{name:"重试原文件"})).not.toBeDisabled());
 await userEvent.click(screen.getByRole("button",{name:"重试原文件"}));
 await waitFor(()=>expect(state.upload).toHaveBeenCalledOnce());
 expect(localStorage.getItem("shuomi_source_media_intent")).toBe(JSON.stringify(intent));expect(onImage).not.toHaveBeenCalled();
});

it("retains a late confirmation for recovery when write permission changes in flight",async()=>{
 localStorage.clear();let finish!:(value:typeof image)=>void;
 state.upload.mockReturnValue(new Promise(resolve=>{finish=resolve}));
 const onImage=vi.fn(),onBlocked=vi.fn();
 const view=render(<SourceImageUploader scope={intent} disabled={false} onImage={onImage} onBlocked={onBlocked}/>);
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile()]}});
 await waitFor(()=>expect(screen.getByRole("button",{name:"上传并添加图片链接"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"上传并添加图片链接"}));await waitFor(()=>expect(state.upload).toHaveBeenCalledOnce());
 view.rerender(<SourceImageUploader scope={intent} disabled onImage={onImage} onBlocked={onBlocked}/>);
 finish(image);await screen.findByText(/身份或权限已变化/);
 expect(onImage).not.toHaveBeenCalled();expect(localStorage.getItem("shuomi_source_media_intent")).not.toBeNull();
});

it("does not consume a late upload after navigation and retains its same-file intent",async()=>{
 localStorage.clear();let finish!:(value:typeof image)=>void;state.upload.mockReturnValue(new Promise(resolve=>{finish=resolve}));
 const onImage=vi.fn();const view=render(<SourceImageUploader scope={intent} disabled={false} onImage={onImage} onBlocked={()=>{}}/>);
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile()]}});
 await waitFor(()=>expect(screen.getByRole("button",{name:"上传并添加图片链接"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"上传并添加图片链接"}));
 await waitFor(()=>expect(state.upload).toHaveBeenCalledOnce());view.unmount();await act(async()=>finish(image));
 expect(onImage).not.toHaveBeenCalled();expect(localStorage.getItem("shuomi_source_media_intent")).not.toBeNull();
});

it("uploads a dropped batch in order, stops at uncertainty and resumes only after verifying that file",async()=>{
 const onImage=vi.fn();
 const files=[originalFile(),originalFile(),originalFile()];
 state.upload.mockResolvedValueOnce({...image,url:"first"}).mockRejectedValueOnce(new CollectionAPIError("OUTCOME_UNKNOWN",503))
  .mockResolvedValueOnce({...image,url:"second"}).mockResolvedValueOnce({...image,url:"last"});
 render(<SourceImageUploader storageKey="batch" maxFiles={3} scope={intent} disabled={false} onImage={onImage} onBlocked={vi.fn()}/>);
 const input=screen.getByLabelText("图片文件");
 expect(input).toHaveAttribute("multiple");
 fireEvent.drop(input,{dataTransfer:{files}});
 await userEvent.click(await screen.findByRole("button",{name:/上传 3 张图片/}));
 await userEvent.click(await screen.findByRole("button",{name:"核实原图片"}));
 expect(state.upload).toHaveBeenCalledTimes(2);
 expect(onImage.mock.calls).toEqual([["first"]]);
 await userEvent.click(await screen.findByRole("button",{name:"重试原文件"}));
 await waitFor(()=>expect(onImage.mock.calls).toEqual([["first"],["second"],["last"]]));
 expect(state.upload).toHaveBeenCalledTimes(4);
 expect(localStorage.getItem("batch")).toBeNull();
});

it("discards the unsent queue when the active organization changes",async()=>{
 const props={storageKey:"batch",maxFiles:3,disabled:false,onImage:vi.fn(),onBlocked:vi.fn()};
 const page=render(<SourceImageUploader {...props} scope={intent}/>);
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile(),originalFile()]}});
 expect(screen.getByRole("button",{name:"上传 2 张图片"})).toBeEnabled();
 page.rerender(<SourceImageUploader {...props} scope={{...intent,organizationId:"new"}}/>);
 expect(screen.queryByText("original.png")).toBeNull();
 expect(state.upload).not.toHaveBeenCalled();
});

it("preserves a different file's pending proof when another tab starts before upload",async()=>{
 render(<SourceImageUploader storageKey="batch" maxFiles={3} scope={intent} disabled={false} onImage={vi.fn()} onBlocked={vi.fn()}/>);
 fireEvent.change(screen.getByLabelText("图片文件"),{target:{files:[originalFile(),originalFile()]}});
 const other=JSON.stringify({...intent,hash:"11".repeat(32)});
 localStorage.setItem("batch",other);
 await userEvent.click(screen.getByRole("button",{name:"上传 2 张图片"}));
 await screen.findByRole("alert");
 expect(localStorage.getItem("batch")).toBe(other);
 expect(state.upload).not.toHaveBeenCalled();
});
