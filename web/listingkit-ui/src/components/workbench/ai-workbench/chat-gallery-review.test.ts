import { describe,expect,it } from "vitest";
import type { GalleryOverview,GalleryReceipt } from "@/lib/contracts/chat-gallery";
import { galleryReviewGuide,previewCopyChange,readySingleCopy,singleCopyRequest } from "./chat-gallery-review";

const id=(value:string)=>`${value.repeat(8)}-${value.repeat(4)}-4${value.repeat(3)}-8${value.repeat(3)}-${value.repeat(12)}`;
const dig=(value:string)=>value.repeat(64);
const roles=["main","scene","benefits","detail","specifications"] as const;
function fixture(planned:boolean):GalleryOverview {
 const selected=planned?roles.slice(0,3):roles;
 const basis={digest:dig("a"),...planned?{storyboardIdentity:dig("b")}:{},slots:roles.map(role=>({role,available:selected.includes(role),facts:null}))};
 const receipt={state:"ready",actionId:id("1"),revision:1,basisDigest:basis.digest,renderer:"shuomi-gallery-layout-en-v1",fontDigest:dig("c"),
  ...planned?{storyboardApproval:{mode:"product-gallery-storyboard-archive-v1",identity:dig("b"),missing:["detail","specifications"]}}:{},
  slots:selected.map((role,i)=>({role,copy:role==="benefits"?{title:"Old",lines:[{text:"Old text",x:320,y:285}]}:{title:""},digest:dig(String(i+1))})),
  manifest:{sha256:dig("d"),bytes:8000,entries:selected.map((slot,i)=>({slot,sha256:dig(String(i+1)),bytes:1200}))},
 } as GalleryReceipt;
 return {basis,receipt};
}
describe("quick copy correction keeps the approved pack boundary",()=>{
 it.each([false,true])("only replaces one proof in the existing mode (storyboard: %s)",planned=>{
  const start=fixture(planned);
  const edit=readySingleCopy(start,"benefits")!;
  expect(edit).toBeDefined();
  const copy={title:"Changed",lines:[{text:"Accurate text",x:320,y:285}]};
  expect(previewCopyChange(start,edit,copy)).toBe(true);
  const ret=singleCopyRequest(start,edit,id("8"),copy,dig("e"))!;
  expect(ret).toMatchObject({parentActionId:start.receipt!.actionId,basisDigest:start.basis!.digest});
  expect(ret.slots[2]).toEqual({role:"benefits",copy,digest:dig("e")});
  expect(ret.slots.filter(s=>s.role!=="benefits")).toEqual(start.receipt!.slots.filter(s=>s.role!=="benefits"));
  expect("storyboardApproval" in ret).toBe(planned);
 });
 it("blocks wrong versions, missing imagery, changed facts and moving/removing arrows",()=>{
  const start=fixture(true),edit=readySingleCopy(start,"benefits")!;
  const altered={title:"Changed",lines:[{text:"Accurate text",x:640,y:285}]};
  expect(readySingleCopy(start,"main")).toBeUndefined();
  expect(readySingleCopy(start,"detail")).toBeUndefined();
  expect(readySingleCopy({...start,receipt:undefined},"benefits")).toBeUndefined();
  expect(readySingleCopy({...start,basis:{...start.basis!,digest:dig("f")}},"benefits")).toBeUndefined();
  expect(readySingleCopy({...start,basis:{...start.basis!,storyboardIdentity:undefined}},"benefits")).toBeUndefined();
  expect(previewCopyChange(start,edit,altered)).toBe(false);
  expect(previewCopyChange(start,edit,{title:"Changed",lines:[]})).toBe(false);
  expect(singleCopyRequest({...start,receipt:{...start.receipt!,actionId:id("2"),revision:2}},edit,id("8"),start.receipt!.slots[2].copy,dig("e"))).toBeUndefined();
  expect(singleCopyRequest(start,edit,start.receipt!.actionId,start.receipt!.slots[2].copy,dig("e"))).toBeUndefined();
 });
});
describe("manual selling-photo guide does not silently apply a category or grade",()=>{
 it("differs by confirmed category and purpose; a logo or wrong material never counts as a text fix",()=>{
  const shoe=galleryReviewGuide("apparel","main");
  const box=galleryReviewGuide("storage","scene");
  const part=galleryReviewGuide("accessory","detail");
  const uncertain=galleryReviewGuide(undefined,"specifications");
  expect(shoe.subject).toContain("包头"); expect(box.subject).toContain("开合"); expect(part.subject).toContain("接口");
  expect(uncertain.subject).not.toContain("拖鞋"); expect(uncertain.purpose).toContain("规格");
  expect(shoe.reasons.some(x=>x.key==="overlay")).toBe(false);
  expect(box.reasons.find(x=>x.key==="subject")?.level).toBe("blocking");
  expect(box.reasons.find(x=>x.key==="marks")?.correction).toBe("source");
  expect(part.reasons.find(x=>x.key==="overlay")?.correction).toBe("copy");
  expect(uncertain.reasons.find(x=>x.key==="unsupported")?.correction).toBe("source");
 });
});
