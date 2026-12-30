import { z } from "zod";
import { collectionID } from "../contracts/product-collection";
import { colorSplitPlanSchema,SUPPLY_MAX_BYTES } from "../contracts/supply-chain";
import { supplyIntentRequestSchema } from "./supply-chain";
import type { SupplyIntent } from "./supply-chain";

const storageKey="listingkit.supply.intent";
const identity=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/);
const envelope=z.object({userId:identity,organizationId:identity,draftKind:z.enum(["local","official"]).optional(),draftSourceId:collectionID.optional(),key:collectionID,route:z.enum(["create-color-split","cancel-upload-plan","create-upload-plan","continue-upload-plan","shein-shelf-confirm","save-completion-draft","transfer","save-target","approve","create-operation","review-decision","review-apply","resolve-upload"]),command:z.unknown(),lookupOnly:z.literal(true).optional(),reviewMemberId:identity.optional()}).strict();
export function parseSupplyIntent(raw:string|null):SupplyIntent|null{
 if(!raw || new TextEncoder().encode(raw).length>SUPPLY_MAX_BYTES)return null;
 try{
  const value=envelope.safeParse(JSON.parse(raw));if(!value.success)return null;
  if(value.data.reviewMemberId && value.data.route!=="review-decision" && value.data.route!=="review-apply")return null;
  const schema=supplyIntentRequestSchema(value.data.route);const command=schema?.safeParse(value.data.command);if(!command?.success)return null;
  if(value.data.draftKind==="local" && value.data.route!=="save-target")return null;
  if(value.data.route==="save-target" && value.data.draftKind!==undefined && (value.data.draftKind==="local")!==!!(command.data && "localTrial" in command.data && command.data.localTrial))return null;
  const commandSource=value.data.route==="create-color-split"?colorSplitPlanSchema.parse(command.data).request.sourceId:"sourceId" in command.data?command.data.sourceId:undefined;
  if(value.data.draftSourceId && commandSource!==value.data.draftSourceId)return null;
  if(value.data.route==="approve" && "actionId" in command.data && command.data.actionId && command.data.actionId!==value.data.key)return null;
  if(value.data.lookupOnly && (value.data.route!=="transfer" || !("itemIds" in command.data) || !Array.isArray(command.data.itemIds) || command.data.itemIds.length!==1))return null;
  return {...value.data,command:command.data};
 }catch{return null}
}
export function loadSupplyIntent():SupplyIntent|null{
 try{return parseSupplyIntent(sessionStorage.getItem(storageKey))}catch{return null}
}
// All panels in this tab share one sessionStorage entry. Check and update
// it synchronously. A late read must not replace or clear another command.
export function saveSupplyIntent(intent:SupplyIntent|null,expected:SupplyIntent|null=null):boolean{
 try{
  const stored=sessionStorage.getItem(storageKey);
  if(expected===null){
   if(stored!==null || intent===null)return false;
   const raw=JSON.stringify(intent);
   if(!parseSupplyIntent(raw))return false;
   sessionStorage.setItem(storageKey,raw);
   return true;
  }
  const prior=parseSupplyIntent(stored);
  const original=parseSupplyIntent(JSON.stringify(expected));
  if(!prior||!original||JSON.stringify(prior)!==JSON.stringify(original))return false;
  if(intent===null){sessionStorage.removeItem(storageKey);return true}
  return JSON.stringify(prior)===JSON.stringify(parseSupplyIntent(JSON.stringify(intent)));
 }catch{return false}
}
