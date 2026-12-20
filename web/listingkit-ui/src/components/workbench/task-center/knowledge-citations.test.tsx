import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,fireEvent,render,screen} from "@testing-library/react";
import {KnowledgeCitations} from "./knowledge-citations";
import {productKnowledgeSchema} from "@/lib/contracts/product-knowledge";
const id="11111111-1111-4111-8111-111111111111";
const citation={id,sourceId:id,revisionId:id,name:"品牌表达",location:"text",excerpt:"<script>untrusted</script>",state:"PARTIAL" as const};
afterEach(cleanup);
it("separates original AI support from edited title and renders protected text as plain text",async()=>{
 const knowledge={status:"available" as const,originAgentRunId:id,citations:[citation]};
 render(<KnowledgeCitations knowledge={knowledge} read={async()=>knowledge} humanEdited/>);
 expect(screen.queryByText(/品牌表达/)).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"查看知识出处"}));
 expect(await screen.findByText(citation.excerpt)).toBeVisible();
 expect(screen.getByText("以下出处属于原 AI 建议，不能直接证明人工编辑后的内容。")).toBeInTheDocument();expect(screen.getByText("品牌表达 · 部分内容可用")).toBeInTheDocument();expect(screen.queryByText(id)).toBeNull();expect(document.querySelector("script")).toBeNull();
});
it("unavailable has no protected projection and unannotated output claims no citation",()=>{
 expect(productKnowledgeSchema.safeParse({status:"unavailable",originAgentRunId:id,citations:[citation]}).success).toBe(false);
 const view=render(<KnowledgeCitations knowledge={{status:"unavailable",originAgentRunId:id,citations:[]}}/>);expect(screen.getByText(/知识当前不可用/)).toBeInTheDocument();expect(screen.queryByText("品牌表达")).toBeNull();
 view.rerender(<KnowledgeCitations knowledge={{status:"uncited",originAgentRunId:id,citations:[]}}/>);expect(screen.getByText("本次采用企业知识上下文，模型未标注具体出处。")).toBeInTheDocument();
});

const available={status:"available" as const,originAgentRunId:id,citations:[citation]};
it("discards a late citation read after focus revalidation and hides while checking",async()=>{
 let release!:(value:typeof available)=>void;
 const read=vi.fn().mockResolvedValueOnce(available).mockImplementationOnce(()=>new Promise(r=>{release=r}))
   .mockResolvedValueOnce({...available,status:"unavailable",citations:[]});
 render(<KnowledgeCitations knowledge={available} read={read}/>);
 fireEvent.click(screen.getByRole("button",{name:"查看知识出处"}));
 await screen.findByText(citation.excerpt);
 fireEvent(window,new Event("focus"));
 expect(screen.queryByText(citation.excerpt)).toBeNull();
 fireEvent(document,new Event("visibilitychange"));
 await screen.findByText(/名称与摘录已隐藏/);
 expect(read.mock.calls[1][0].aborted).toBe(true);
 await act(async()=>release(available));
 expect(screen.queryByText(/品牌表达/)).toBeNull();
});
it("does not reuse a prior projection across opens or an origin change",async()=>{
 const read=vi.fn().mockResolvedValueOnce(available).mockResolvedValueOnce({...available,originAgentRunId:"other"});
 render(<KnowledgeCitations knowledge={available} read={read}/>);
 fireEvent.click(screen.getByRole("button",{name:"查看知识出处"}));
 await screen.findByText(citation.excerpt);
 fireEvent.click(screen.getByRole("button",{name:"收起知识出处"}));
 expect(screen.queryByText(citation.excerpt)).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"查看知识出处"}));
 await screen.findByText(/名称与摘录已隐藏/);
 expect(screen.queryByText(citation.excerpt)).toBeNull();
});

it("expires an open disclosure and keeps it hidden on a failed recheck", async () => {
  vi.useFakeTimers();
  try {
    const read = vi.fn().mockResolvedValueOnce(available).mockRejectedValueOnce(new Error("offline"));
    render(<KnowledgeCitations knowledge={available} read={read}/>);
    await act(async () => { fireEvent.click(screen.getByRole("button", {name:"查看知识出处"})); });
    expect(screen.getByText(citation.excerpt)).toBeVisible();
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    expect(read).toHaveBeenCalledTimes(2);
    expect(screen.getByText(/名称与摘录已隐藏/)).toBeVisible();
    expect(screen.queryByText(citation.excerpt)).toBeNull();
    expect(screen.queryByText(/品牌表达/)).toBeNull();
  } finally {
    vi.useRealTimers();
  }
});
