import {z} from "zod";
import {collectionID} from "@/lib/contracts/product-collection";
import {shopifyTargetInputSchema} from "@/lib/contracts/supply-chain";

const ownerSchema=z.strictObject({organizationId:z.string().min(1),userId:z.string().min(1),memberId:z.string().min(1),conversation:collectionID,message:collectionID});
const intentSchema=ownerSchema.extend({version:z.literal(1),key:collectionID,command:shopifyTargetInputSchema});
export type TargetIntent=z.infer<typeof intentSchema>;
export type TargetIntentOwner=z.infer<typeof ownerSchema>;
const prefix=(owner:TargetIntentOwner)=>"listingkit.chat-target.v1:"+encodeURIComponent(JSON.stringify(ownerSchema.parse(owner)))+":";
const slot=({organizationId,userId,memberId,conversation,message,key}:TargetIntent)=>prefix({organizationId,userId,memberId,conversation,message})+key;

export function listTargetIntents(owner:TargetIntentOwner):TargetIntent[]{
  const base=prefix(owner),result:TargetIntent[]=[];
  for(let index=0;index<localStorage.length;index++){
    const key=localStorage.key(index);
    if(!key?.startsWith(base))continue;
    const raw=localStorage.getItem(key);
    if(raw===null)throw new Error("missing recovery record");
    const value=intentSchema.parse(JSON.parse(raw));
    if(slot(value)!==key)throw new Error("invalid recovery identity");
    result.push(value);
  }
  return result;
}

export function saveTargetIntent(value:TargetIntent):TargetIntent{
  const intent=intentSchema.parse(value),key=slot(intent),raw=JSON.stringify(intent);
  const previous=localStorage.getItem(key);
  if(previous!==null && previous!==raw)throw new Error("recovery record conflict");
  localStorage.setItem(key,raw);
  if(localStorage.getItem(key)!==raw)throw new Error("recovery record not saved");
  return intent;
}

export function removeTargetIntent(intent:TargetIntent):void{
  const normalized=intentSchema.parse(intent),key=slot(normalized),raw=JSON.stringify(normalized);
  if(localStorage.getItem(key)!==raw)throw new Error("recovery record changed");
  localStorage.removeItem(key);
  if(localStorage.getItem(key)!==null)throw new Error("recovery record not removed");
}
