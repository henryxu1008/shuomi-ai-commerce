import {z} from "zod";
import {isAcquisitionUUID} from "./product-acquisition";
import {managedImageSetOriginalPath,providerImageUsageUnit} from "./product-image-set";
import {aiPointUnit} from "./ai-points";

const uuid=z.string().refine(isAcquisitionUUID),positive=z.number().int().positive().safe();
const id=z.string().min(1).max(512),hash=z.string().regex(/^[a-f0-9]{64}$/);
const webImage=z.url({protocol:/^https?$/}).max(4096).refine(value=>{try{const uri=new URL(value);return !uri.username&&!uri.password}catch{return false}});
const originalURL=z.union([webImage,z.string().max(4096).refine(managedImageSetOriginalPath)]);
const quoteIdentity={runId:uuid,planRevision:positive,planDigest:hash,quoteDigest:hash};
const reviewIdentity={runId:uuid,planRevision:positive,resultDigest:hash,assetId:id,slotId:id,attempt:positive,
  actionId:uuid,expectedHead:z.strictObject({action_id:z.string().max(192),payload_hash:z.union([z.literal(""),hash])}),selectionDigest:hash};
const identity={itemVersion:positive,requestKey:uuid.optional()};
const reason={reason:z.string().max(600).optional()};
const approved=z.strictObject({...identity,state:z.literal("approved"),...reason});
const unknown=z.strictObject({...identity,requestKey:uuid,state:z.literal("unknown"),...reason});
const original=z.strictObject({id:id.max(192),label:id,url:originalURL});
export const goalOriginalInput=z.strictObject({itemVersion:positive,originalId:id.max(192),expectedSelectionDigest:hash});
export const originalSelectionRejected=z.strictObject({code:z.literal("ORIGINAL_SELECTION_STALE"),commandAccepted:z.literal(false),requestKey:uuid});
export const goalOriginalReceipt=z.discriminatedUnion("state",[approved,unknown]);
export const goalOriginalView=z.discriminatedUnion("state",[
  z.strictObject({...identity,state:z.literal("originals"),originals:z.array(original.extend({selectionDigest:hash})).max(1024)}),
  z.strictObject({...identity,state:z.literal("editing"),...reason}),
  z.strictObject({...identity,state:z.literal("blocked"),...reason}),approved,unknown
]);
export const goalImagePrepare=z.strictObject({itemVersion:positive,originalId:id.max(192),optionId:hash});
export const goalImageConfirm=z.strictObject({itemVersion:positive,...quoteIdentity});
export const goalImageApprove=z.strictObject({itemVersion:positive,...reviewIdentity});
export const goalImageView=z.discriminatedUnion("state",[
  z.strictObject({...identity,state:z.literal("choose"),...reason,
    originals:z.array(original).max(1024),
    options:z.array(z.strictObject({id:hash,label:id})).max(256)}),
  z.strictObject({...identity,state:z.literal("blocked"),...reason}),
  z.strictObject({...identity,state:z.literal("unknown"),...reason}),
  z.strictObject({...identity,state:z.literal("processing"),...reason}),
  z.strictObject({...identity,state:z.literal("quote"),...reason,quote:z.strictObject({...quoteIdentity,unit:z.union([aiPointUnit,z.literal(providerImageUsageUnit)]),
    providerLabel:id,images:z.literal(1),maxPoints:z.number().int().nonnegative().safe()})}),
  z.strictObject({...identity,state:z.literal("review"),...reason,review:z.strictObject({...reviewIdentity,itemVersion:positive.optional(),url:webImage})}),
  z.strictObject({...identity,state:z.literal("approved"),...reason}),
 ]).refine(v=>v.state!=="review"||v.review.itemVersion===undefined||v.review.itemVersion===v.itemVersion);
export type GoalImageView=z.infer<typeof goalImageView>;
