import {openAIQueryModel} from "@/lib/contracts/channel-credentials";
type Row={model:string;version:string;credentialRevision?:string};
type OriginRows={connection:{connectionId:string;organizationId:string;registration?:{template:string;connectionId:string;organizationId:string}|null;revision:string};registeredText?:{models:Row[];unavailable?:boolean}|null;publication?:{textModels?:Row[]}|null;bailianChatDrafts?:{models:Row[];unavailable?:boolean}|null};
/** Select only what the account's real registration authority can prove. A shared name is not a registration. */
export function preferenceOrigin(row:OriginRows,model:string){
 const {connection}=row,reg=connection.registration;
 if(!reg||reg.organizationId!=="platform-model-channel-owner"||reg.organizationId!==connection.organizationId||reg.connectionId!==connection.connectionId)return;
 const template=reg.template;
 if(template==="openai-mini-v1"&&model===openAIQueryModel)return {source:"fixed-mini" as const};
 const registered=template==="openai-mini-v1"&&!row.registeredText?.unavailable?row.registeredText?.models:
    template==="openai-responses-v1"?row.publication?.textModels:undefined;
 const exact=registered?.find(item=>item.model===model);if(exact)return {source:"registered-text" as const,generation:exact.version};
 if(template!=="platform-bailian-text-setup-v1"||row.bailianChatDrafts?.unavailable)return;
 const draft=row.bailianChatDrafts?.models.find(item=>item.model===model&&item.credentialRevision===row.connection.revision);
 if(draft)return {source:"bailian-draft" as const,generation:draft.version};
}
