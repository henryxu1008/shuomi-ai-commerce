import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {directoryConnectionID} from "./channel-credentials";
const settingsSource=z.enum(["fixed-mini","registered-text","bailian-draft"]);
export type SettingsSource=z.infer<typeof settingsSource>;
const override=z.enum(["allow","deny"]).optional();
const platformModelSettings=z.strictObject({
 tools:override,vision:override,json:override,reason:override,
 contextWindow:z.number().int().positive().max(999999999999).optional(),effort:z.enum(["low","medium","high"]).optional(),
}).refine(s=>s.effort===undefined||s.reason!=="deny");
export type PlatformModelSettings=z.infer<typeof platformModelSettings>;
const target={source:settingsSource,model:z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/)};
const settingsTarget=z.strictObject(target).refine(x=>x.source!=="fixed-mini"||x.model==="gpt-5.4-mini-2026-03-17");
const entry={...target,originVersion:z.string().regex(/^ms-origin-[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/),settings:platformModelSettings};
export const saveModelSettingsDraft=z.strictObject({...entry,expectedRevision:routeFact,expectedMemberId:routeFact});
const modelSettingsView=z.strictObject({...entry,connectionId:directoryConnectionID,revision:routeFact});
export const modelSettingsReply=z.strictObject({organizationId:routeFact,actorId:routeFact,memberId:routeFact,requestKey:z.uuidv4().optional(),result:modelSettingsView}).refine(v=>!v.requestKey||v.result.revision!=="NONE");
export function modelSettingsEndpoint(parts:string[],method:string){
 if(parts[0]!=="platform-channels"||!directoryConnectionID.safeParse(parts[1]).success||parts[2]!=="model-settings-draft")return;
 if(parts.length===3&&method==="GET")return {mode:"read" as const};
 if(parts.length===4&&parts[3]==="save"&&method==="POST")return {mode:"save" as const};
 if(parts.length===5&&parts[3]==="receipts"&&z.uuidv4().safeParse(parts[4]).success&&method==="GET")return {mode:"receipt" as const,key:parts[4]};
}
const positiveRevision=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(v=>BigInt(v)<BigInt(2)**BigInt(63));
const settingsEpoch=z.strictObject({credentialRevision:positiveRevision,registrationRevision:positiveRevision,generation:routeFact});
export type SettingsEpoch=z.infer<typeof settingsEpoch>;
export function parseSettingsTarget(params:URLSearchParams){
 if(Array.from(params.keys()).length!==5||params.getAll("source").length!==1||params.getAll("model").length!==1)return;
 const v=settingsTarget.safeParse({source:params.get("source"),model:params.get("model")});const e=settingsEpoch.safeParse({credentialRevision:params.get("credentialRevision"),registrationRevision:params.get("registrationRevision"),generation:params.get("generation")});
 return v.success&&e.success?{...v.data,...e.data}:undefined;
}
export function sameSettings(a:PlatformModelSettings,b:PlatformModelSettings){return a.tools===b.tools&&a.vision===b.vision&&a.json===b.json&&a.reason===b.reason&&a.contextWindow===b.contextWindow&&a.effort===b.effort;}
