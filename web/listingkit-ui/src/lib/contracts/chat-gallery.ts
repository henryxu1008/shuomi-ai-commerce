import { z } from "zod";

export const galleryRoles = ["main", "scene", "benefits", "detail", "specifications"] as const;
export const galleryRole = z.enum(galleryRoles);
export type GalleryRole = z.infer<typeof galleryRole>;
export const galleryDigest = z.string().regex(/^[a-f0-9]{64}$/);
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
export type GalleryConfirm = z.infer<typeof galleryConfirm>;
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
  renderer:z.literal("shuomi-gallery-layout-en-v1"),fontDigest:galleryDigest,slots:reviewed,
  manifest:z.strictObject({sha256:galleryDigest,bytes:z.number().int().min(1).max(galleryZipLimit),
    entries:z.array(manifestEntry).length(5).refine(entries=>entries.every((entry,i)=>entry.slot===galleryRoles[i]))}),
});
export type GalleryReceipt = z.infer<typeof galleryReceipt>;
const fact=z.strictObject({label:plain(24).min(1),value:plain(43).min(1)});
const galleryOverview=z.strictObject({
  basis:z.strictObject({digest:galleryDigest,slots:z.array(z.strictObject({
    role:galleryRole,available:z.boolean(),facts:z.array(fact).max(3).nullable(),
  })).length(5).refine(fixedRoles)}).optional(),receipt:galleryReceipt.optional(),
}).refine(value=>Boolean(value.basis||value.receipt));
export type GalleryOverview=z.infer<typeof galleryOverview>;
export const galleryResponses = {
  "chat-gallery-overview":galleryOverview,"chat-gallery-status":galleryReceipt,"chat-gallery-confirm":galleryReceipt,"chat-gallery-recover":galleryReceipt,
  "chat-gallery-preview":z.never(),"chat-gallery-image":z.never(),"chat-gallery-zip":z.never(),
} as const;
export type GalleryRoute=keyof typeof galleryResponses;
