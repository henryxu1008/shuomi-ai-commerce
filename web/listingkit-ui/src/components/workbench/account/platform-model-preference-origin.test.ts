import {expect,it} from "vitest";
import {preferenceOrigin} from "./platform-model-preference-origin";
const name="same-model";
const rows=(template:string)=>({connection:{connectionId:"a",organizationId:"platform-model-channel-owner",registration:{template,connectionId:"a",organizationId:"platform-model-channel-owner"},revision:"1"},publication:{textModels:[{model:name,version:"native"}]},registeredText:{models:[{model:name,version:"extra"}]},bailianChatDrafts:{models:[{model:name,version:"cold",credentialRevision:"1"}]}});
it("distinguishes base and additional Responses registrations, preserves their exact model generation",()=>{
 expect(preferenceOrigin(rows("openai-responses-v1"),name)).toEqual({source:"registered-text",generation:"native"});
 expect(preferenceOrigin(rows("openai-mini-v1"),name)).toEqual({source:"registered-text",generation:"extra"});
 expect(preferenceOrigin(rows("openai-mini-v1"),"gpt-5.4-mini-2026-03-17")).toEqual({source:"fixed-mini"});
 expect(preferenceOrigin({...rows("openai-responses-v1"),publication:null},name)).toBeUndefined();
 expect(preferenceOrigin(rows("bailian-responses-v1"),name)).toBeUndefined();
 expect(preferenceOrigin(rows("openai-compatible-mini-v1"),name)).toBeUndefined();
});
it("never reuses preferences from a same-named or earlier-credential cold model",()=>{
 expect(preferenceOrigin(rows("platform-bailian-text-setup-v1"),name)).toEqual({source:"bailian-draft",generation:"cold"});
 const row=rows("platform-bailian-text-setup-v1");row.connection.revision="2";expect(preferenceOrigin(row,name)).toBeUndefined();
 expect(preferenceOrigin(rows("openai-responses-v1"),"unknown")).toBeUndefined();
});
