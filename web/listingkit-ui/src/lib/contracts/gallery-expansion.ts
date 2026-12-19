import {z} from "zod";

const frame=z.strictObject({
 purpose:z.enum(["usage_scene","structure","product_overview","key_benefits","detail_closeup"]),
 value:z.string().min(1).max(512),
});
export const galleryExpansion=z.strictObject({
 total:z.number().int().min(2).max(12),
 style:z.string().min(1).max(160),
 frames:z.array(frame).min(1).max(11),
});
export const suggestedExpansion=galleryExpansion.extend({
 text:z.string().min(1).max(512),
 styleText:z.string().min(1).max(512),
 frames:z.array(frame.extend({id:z.string().regex(/^[a-f0-9]{64}$/)})).min(1).max(11),
});
