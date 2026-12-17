import { z } from "zod";
import {mediaImageSchema} from "./product-collection";

export const galleryRoles = ["main", "scene", "benefits", "detail", "specifications"] as const;
export const galleryRole = z.enum(galleryRoles);
export type GalleryRole = z.infer<typeof galleryRole>;
export const galleryDigest = z.string().regex(/^[a-f0-9]{64}$/);
// PNG from the delivery renderer is always square; the fitted photo frame is
// calculated from the authorized source on the server, not from CSS.
export const galleryCanvasSide = 1024;
export const galleryPhotoFrameHeader = "X-Chat-Gallery-Photo-Frame";
export const galleryPhotoFrame = z.string().regex(/^\d{1,4},\d{1,4},\d{1,4},\d{1,4}$/)
  .transform(value=>{
    const [x,y,width,height]=value.split(",").map(Number);
    return {x,y,width,height};
  }).refine(({x,y,width,height})=>width>0&&height>0&&x+width<=galleryCanvasSide&&y+height<=galleryCanvasSide);
export type GalleryPhotoFrame = z.infer<typeof galleryPhotoFrame>;
export const galleryFileLimit = 3 * 1024 * 1024;
export const galleryZipLimit = 5 * galleryFileLimit + 64 * 1024;
const plain = (max:number) => z.string().max(max).regex(/^[ -~]*$/);
const anchor = z.number().int().min(0).max(1000).optional();
const galleryCopy = z.strictObject({
  title:plain(53), lines:z.array(z.strictObject({text:plain(41).min(1), x:anchor, y:anchor})).max(2).optional(),
});
export type GalleryCopy = z.infer<typeof galleryCopy>;
const galleryEdit = z.strictObject({role:galleryRole,copy:galleryCopy});
const parent = {basisDigest:galleryDigest,parentActionId:z.uuid().optional()};
export const galleryPreview = z.strictObject({...parent,edit:galleryEdit});
const galleryReviewSlot = galleryEdit.extend({digest:galleryDigest});
export type GalleryReviewSlot = z.infer<typeof galleryReviewSlot>;
const fixedRoles = (slots:{role:GalleryRole}[]) => slots.length===5&&slots.every((entry,i)=>entry.role===galleryRoles[i]);
const reviewed = z.array(galleryReviewSlot).length(5).refine(fixedRoles);
export const galleryConfirm = z.strictObject({...parent,actionId:z.uuid(),slots:reviewed});
const orderedRoles=(roles:GalleryRole[])=>roles.every((role,i)=>i===0||galleryRoles.indexOf(roles[i-1])<galleryRoles.indexOf(role));
const approvedSlots=z.array(galleryReviewSlot).min(1).max(5).refine(slots=>orderedRoles(slots.map(slot=>slot.role)));
const storyboardApproval=z.strictObject({mode:z.literal("product-gallery-storyboard-archive-v1"),identity:galleryDigest,missing:z.array(galleryRole).max(4).refine(orderedRoles)});
function exactStoryboardSelection(v:{slots:{role:GalleryRole}[];storyboardApproval:{missing:GalleryRole[]}}) {
  const absent=galleryRoles.filter(role=>!v.slots.some(slot=>slot.role===role));
  return absent.length===v.storyboardApproval.missing.length&&absent.every((role,i)=>role===v.storyboardApproval.missing[i]);
}
export const galleryStoryboardConfirm=z.strictObject({...parent,actionId:z.uuid(),slots:approvedSlots,storyboardApproval}).refine(exactStoryboardSelection);
export const gallerySave=z.union([galleryConfirm,galleryStoryboardConfirm]);
export type GallerySave=z.infer<typeof gallerySave>;
const galleryFilename = (role:GalleryRole) => String(galleryRoles.indexOf(role)+1).padStart(2,"0")+"-"+role+".png";
export function gallerySelection(value:string|null): GalleryRole[] | null {
  if(!value || value.length>80)return null;
  const slots:GalleryRole[]=[];
  for(const name of value.split(",")){
    const s=galleryRole.safeParse(name);
    if(!s.success || slots.length && galleryRoles.indexOf(s.data)<=galleryRoles.indexOf(slots[slots.length-1]!))return null;
    slots.push(s.data);
  }
  return slots;
}
export const galleryArchiveName = "product-gallery.zip";
export {galleryFilename};
const manifestEntry = z.strictObject({slot:galleryRole,sha256:galleryDigest,bytes:z.number().int().min(1).max(galleryFileLimit)});
const galleryReceipt = z.strictObject({
  ...parent,actionId:z.uuid(),revision:z.number().int().positive(),state:z.enum(["pending","ready","quota_rejected","source_changed","closed"]),
  recoveryAllowed:z.literal(true).optional(),
  renderer:z.enum(["shuomi-gallery-layout-en-v1","shuomi-gallery-layout-en-v2-outlined-callouts"]),fontDigest:galleryDigest,slots:reviewed,
  manifest:z.strictObject({sha256:galleryDigest,bytes:z.number().int().min(1).max(galleryZipLimit),
    entries:z.array(manifestEntry).length(5).refine(entries=>entries.every((entry,i)=>entry.slot===galleryRoles[i]))}),
});
const storyboardReceipt=galleryReceipt.extend({
  slots:approvedSlots,storyboardApproval,
  manifest:galleryReceipt.shape.manifest.extend({entries:z.array(manifestEntry).min(1).max(5)}),
}).refine(exactStoryboardSelection).refine(value=>value.manifest.entries.length===value.slots.length&&
  value.manifest.entries.every((entry,i)=>entry.slot===value.slots[i].role));
const readableGalleryReceipt=z.union([galleryReceipt,storyboardReceipt]);
export type GalleryReceipt = z.infer<typeof readableGalleryReceipt>;
export function galleryReceiptStoryboard(value?:GalleryReceipt) {
  if(!value||!("storyboardApproval" in value))return undefined;
  const checked=storyboardApproval.safeParse(value.storyboardApproval);
  return checked.success?checked.data:undefined;
}
const fact=z.strictObject({label:plain(24).min(1),value:plain(43).min(1)});
const detailChoice=z.strictObject({digest:galleryDigest,image:mediaImageSchema.shape.url,number:z.int().min(1).max(40)});
const galleryOverview=z.strictObject({
  basis:z.strictObject({digest:galleryDigest,outlineReviewActionId:z.uuid().optional(),storyboardIdentity:galleryDigest.optional(),slots:z.array(z.strictObject({
    role:galleryRole,available:z.boolean(),facts:z.array(fact).max(3).nullable(),
  })).length(5).refine(fixedRoles),detailChoices:z.array(detailChoice).min(1).max(40).optional()})
    .refine(b=>!b.detailChoices||Boolean(b.storyboardIdentity&&!b.slots[3].available&&
      b.detailChoices.every(x=>x.digest!==b.digest)&&new Set(b.detailChoices.map(x=>x.digest)).size===b.detailChoices.length&&
      new Set(b.detailChoices.map(x=>x.number)).size===b.detailChoices.length)).optional(),receipt:readableGalleryReceipt.optional(),
}).refine(value=>Boolean(value.basis||value.receipt))
  .refine(({basis,receipt})=>{
    const action=basis?.outlineReviewActionId;
    if(!action)return true;
    if(!receipt||basis?.storyboardIdentity)return false;
    if(receipt.state==="ready")return receipt.actionId===action&&
      receipt.renderer==="shuomi-gallery-layout-en-v1"&&!galleryReceiptStoryboard(receipt);
    return (receipt.state==="quota_rejected"||receipt.state==="source_changed"||receipt.state==="closed")&&
      receipt.parentActionId===action&&receipt.actionId!==action&&!galleryReceiptStoryboard(receipt);
  });
export type GalleryOverview=z.infer<typeof galleryOverview>;
const originBinding={actionId:z.uuid(),role:galleryRole,basisDigest:galleryDigest,revision:z.number().int().positive()};
const originWithVersion={...originBinding,sourceVersion:z.string().regex(/^[1-9][0-9]{0,19}$/)};
const galleryOrigin=z.discriminatedUnion("kind",[
  z.strictObject({...originWithVersion,kind:z.literal("original")}),
  z.strictObject({...originWithVersion,kind:z.literal("original_crop")}),
  z.strictObject({...originWithVersion,kind:z.literal("generated_candidate"),attempt:z.number().int().positive()}),
  z.strictObject({...originBinding,kind:z.literal("unavailable")}),
]);
export type GalleryOrigin=z.infer<typeof galleryOrigin>;
export const galleryResponses = {
  "chat-gallery-origin":galleryOrigin,
  "chat-gallery-overview":galleryOverview,"chat-gallery-status":readableGalleryReceipt,"chat-gallery-confirm":galleryReceipt,
  "chat-gallery-storyboard-confirm":storyboardReceipt,"chat-gallery-recover":readableGalleryReceipt,
  "chat-gallery-retire-outline":z.strictObject({actionId:z.uuid(),basisDigest:galleryDigest,disposition:z.literal("retired")}),
  "chat-gallery-preview":z.never(),"chat-gallery-image":z.never(),"chat-gallery-zip":z.never(),
} as const;
export type GalleryRoute=keyof typeof galleryResponses;
