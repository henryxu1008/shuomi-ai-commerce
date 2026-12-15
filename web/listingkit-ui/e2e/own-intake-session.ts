import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import type {BrowserContext} from "@playwright/test";

export const secret="codex-own-intake-isolated-browser-only";
export async function signInOwnIntake(context:BrowserContext,origin:string){
 if(process.env.AUTH_SECRET!==secret||!/^http:\/\/127\.0\.0\.1:\d+$/.test(origin))throw new Error("Isolated browser session required");
 const issuer="https://own-intake-ui.invalid",client="own-intake-fixture";
 const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32);
 const name=`shuomi.${namespace}.session-token`;
 const value=await encode({secret,salt:name,maxAge:600,token:{accessToken:"admin",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"B",userId:"admin",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:"B",url:origin,httpOnly:true,sameSite:"Lax"}]);
}
