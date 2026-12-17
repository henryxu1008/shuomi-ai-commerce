import {copyFileSync,existsSync,mkdirSync,readFileSync,writeFileSync,realpathSync} from "node:fs";
import {dirname,join,resolve} from "node:path";
import {tmpdir} from "node:os";
const [lane,rawRoot]=process.argv.slice(2);
const root=realpathSync(".");
const scratch=rawRoot&&realpathSync(rawRoot);
if(!scratch||!scratch.startsWith(join(realpathSync(tmpdir()),"shuomi-pod-e2e-"))||
  root!==join(scratch,"repo","web","listingkit-ui")||!existsSync(join(scratch,".pod-e2e-scratch"))||
  !["draft","readiness"].includes(lane)||process.env.POD_PREVIEW_UI!=="isolated"){
 throw Error("refusing to apply fixture outside launcher-owned temporary checkout");
}
const draft=lane==="draft";
const name=draft?"pod-offline-preview":"pod-readiness-offline";
const slug=draft?"pod-offline-preview-session":"pod-readiness-session";
const endpoint=draft?"[action]":"check";
const which=join(root,"e2e","pod-offline");
function put(source,target){
 const out=join(root,target);
 mkdirSync(dirname(out),{recursive:true});
 if(existsSync(out))throw Error("fixture output must start absent");
 copyFileSync(join(which,lane,source),out);
}
put("route.ts.fixture","src/app/api/workbench/"+name+"/"+endpoint+"/route.ts");
put("card.tsx.fixture","src/components/workbench/listing/"+name+".tsx");
const session=readFileSync(join(which,"session.ts.fixture"),"utf8");
writeFileSync(join(root,"src/lib/server",slug+".ts"),draft?session:
 session.replaceAll("shuomi-pod-offline-browser-v1","shuomi-pod-readiness-offline-v1").replaceAll("pod-offline-preview","pod-readiness-offline"),"utf8");
function patch(path,needle,replacement){
 const p=resolve(root,path),before=readFileSync(p,"utf8").replace(/\r\n/g,"\n");
 if(!before.includes(needle))throw Error("fixture source drift: "+path);
 writeFileSync(p,before.replace(needle,replacement),"utf8");
}
const authImport='import { cookieName,previewConfig,previewSession } from "@/lib/server/'+slug+'";';
patch("src/app/workbench/listing/[stage]/page.tsx",'import { connection } from "next/server";',
 'import { connection } from "next/server";\nimport { cookies } from "next/headers";\nimport PODFixtureCard from "@/components/workbench/listing/'+name+'";\n'+authImport);
patch("src/app/workbench/listing/[stage]/page.tsx"," const mode = query.mode;",
 ` const mode = query.mode;
 if(mode === "${name}"){
  const config=previewConfig(), jar=await cookies();
  if(stage.data!=="waiting"||Object.keys(query).length!==1||!config||jar.getAll(cookieName).length!==1||!previewSession(jar.get(cookieName)?.value,config))notFound();
  return <PODFixtureCard/>;
 }`);
patch("src/proxy.ts",'import { NextRequest, NextResponse } from "next/server";',
 'import { NextRequest, NextResponse } from "next/server";\n'+authImport);
patch("src/proxy.ts",'export { authenticatedProxy as proxy };\nexport default authenticatedProxy;',
 `export const proxy:typeof authenticatedProxy=(request,...rest)=>{
  if(request instanceof NextRequest&&request.nextUrl.pathname==="/workbench/listing/waiting"&&request.nextUrl.searchParams.get("mode")==="${name}"){
   const config=previewConfig();
   if(!config||request.headers.get("host")!==config.browser.host||request.cookies.getAll(cookieName).length!==1||
      !previewSession(request.cookies.get(cookieName)?.value,config))return new Response(null,{status:404});
   return NextResponse.next();
  }
  return authenticatedProxy(request,...rest);
 };
 export default proxy;`);
patch("src/app/api/workbench/[...path]/route.ts",'import { NextRequest } from "next/server";',
 'import { NextRequest } from "next/server";\n'+authImport);
patch("src/app/api/workbench/[...path]/route.ts","  const session = request.auth as never;",
 `  if(request.method==="GET"&&path.length===1&&path[0]==="context"){
    const config=previewConfig();
    if(config&&request.headers.get("host")===config.browser.host&&
       request.headers.get("referer")===config.browser.origin+"/workbench/listing/waiting?mode=${name}"&&
       request.headers.get("sec-fetch-site")==="same-origin"&&request.cookies.getAll(cookieName).length===1&&
       previewSession(request.cookies.get(cookieName)?.value,config)){
      const {org,actor,member}=config.expected;
      return Response.json({user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
       organizations:[{id:org,name:"POD 离线验收",roles:[],permissions:[]}]},
       {headers:{"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
    }
  }
  const session = request.auth as never;`);
