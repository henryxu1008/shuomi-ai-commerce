"use client";

// Candidate only. Copy to a disposable checkout as described in README.
// The SDK's catalog owns layout, not review facts or authorization.
import {useEffect, useState} from "react";
import {A2uiSurface, createComponentImplementation, type ReactCatalogComponent} from "@a2ui/react";
import {Catalog, MessageProcessor, basicCatalog, injectBasicCatalogStyles} from "@a2ui/web_core/v1_0";
import {z} from "zod"; // use the SDK-compatible Zod 3 inside the isolated bridge
import {Button} from "@/components/ui/button";
import {TitleComparison} from "@/components/workbench/task-center/title-review-presentation";
import {TitleReviewControls} from "@/components/workbench/task-center/title-review-detail";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {parseProductTitleProposal} from "@/lib/api/product-title-review";
import {LOCAL, surfaceFor} from "./fixtures.mjs";

type Scene = "review" | "clarification";
const proposal = parseProductTitleProposal(titleProposalFixture());
if (!proposal || proposal.policy !== "title-review-v1") throw new Error("Invalid offline title fixture");
const p = proposal;

// The same whitelist is used by both scenes. No model-generated props can
// change the product, permissions, version or action payload. These callbacks
// record local observations only; they never call Review/BFF or mutate facts.
const LocalSlot = createComponentImplementation({
  name: "LocalSlot",
  schema: z.object({slot: z.enum(["note", "comparison", "review", "choice"])}),
}, ({props}) => {
  const [message, setMessage] = useState("");
  switch (props.slot) {
    case "note": return <p>离线交互验证，不会修改商品或调用模型。</p>;
    case "comparison": return <TitleComparison before={p.before} after={p.after} originalTitle={p.original_title}/>;
    case "review": return <><TitleReviewControls proposal={p} roles={[]} permissions={["listingkit.admin.write"]} userId={p.owner} pending={false}
      decide={(action) => setMessage("仅记录本地审核意图：" + action)} apply={() => setMessage("仅记录本地应用意图")}/>
      <p role="status">{message}</p></>;
    case "choice": return <><fieldset><legend>希望优先改善哪类图片？</legend>
      <Button onClick={() => setMessage("已选主图（仅模拟）")}>主图</Button>
      <Button variant="outline" onClick={() => setMessage("已选细节图（仅模拟）")}>细节图</Button>
      </fieldset><p role="status">{message}</p></>;
    default: return null;
  }
});
const catalog = new Catalog(LOCAL, "1.0", [LocalSlot]);

export default function A2ui1863Probe() {
  const [scene, setScene] = useState<Scene>("review");
  const [rendered, setRendered] = useState<{scene: Scene; processor: MessageProcessor<ReactCatalogComponent>}>();
  const [failure, setFailure] = useState(false);
  useEffect(() => {
    let active = true;
    setFailure(false);
    setRendered(undefined);
    injectBasicCatalogStyles();
    // No onAction / transport / RPC is registered. Only local fixture messages.
    const processor = new MessageProcessor<ReactCatalogComponent>([basicCatalog, catalog]);
    const wire = JSON.parse(JSON.stringify(surfaceFor(scene)));
    void processor.processMessagesAsync(wire).then(() => {
      if (!active) return;
      if (!processor.getSurfaces().size) { setFailure(true); return; }
      setRendered({scene, processor});
    }).catch(() => { if (active) setFailure(true); });
    return () => { active = false; };
  }, [scene]);
  return <main className="space-y-4 p-4">
    <h1>生成式交互离线验证</h1>
    <div className="flex flex-wrap gap-2">
      <Button onClick={() => setScene("review")}>标题审核</Button>
      <Button onClick={() => setScene("clarification")}>图片需求澄清</Button>
    </div>
    {scene === "review" && <section aria-label="原组件对照">
      <h2>原有标题对比</h2><TitleComparison before={p.before} after={p.after} originalTitle={p.original_title}/>
    </section>}
    {failure ? <p role="alert">动态界面不可用，保留上方原组件；未提交操作。</p> :
      rendered?.scene === scene ? Array.from(rendered.processor.getSurfaces().values()).map(surface => <A2uiSurface key={surface.id} surface={surface}/>) :
      <p role="status">正在加载离线界面。</p>}
  </main>;
}
