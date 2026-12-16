import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test } from "@playwright/test";

const secret = "codex-research-centers-synthetic-ui-secret-only";
const project = "11111111-1111-4111-8111-111111111111";
const researchPath = "/workbench/data/research/" + project;
const selectionPath = "/workbench/supply/selection/" + project;
const at = "2026-12-14T12:25:17Z";

test("five saved observations cross the unchanged 16 KiB HTTP boundary", async ({ page, context, baseURL }) => {
  test.setTimeout(120_000);
  const origin = baseURL!;
  const issuer = "https://research-ui.invalid";
  const namespace = createHash("sha256").update(JSON.stringify([origin, issuer, "research-ui-fixture"])).digest("hex").slice(0, 32);
  const name = `shuomi.${namespace}.session-token`;
  const value = await encode({ secret, salt: name, maxAge: 3600, token: {
    accessToken: "synthetic-ui-access",
    expiresAt: Math.floor(Date.now() / 1000) + 3600,
    identityVersion: 3,
    identity: { tenantId: "org", userId: "user", userType: "zitadel", roles: [] },
  } });
  const padNames = ["test_pad_a","test_pad_b","test_pad_c","test_pad_d"];
  let remaining = 13623 - name.length - value.length - 1 - padNames.reduce((size, key) => size + key.length + 3, 0);
  const cookies = [{ name, value, url: origin, httpOnly:true }];
  for (const key of padNames) {
    const length = Math.min(3500, remaining);
    cookies.push({ name:key, value:"x".repeat(length), url:origin, httpOnly:true });
    remaining -= length;
  }
  expect(cookies.map(cookie => cookie.name+"="+cookie.value).join("; ").length).toBe(13623);
  await context.addCookies(cookies);

  const candidates = Array.from({ length:5 }, (_, index) => {
    const id = `22222222-2222-4222-8222-${String(index+1).padStart(12,"0")}`;
    const title = "隔离商品 " + (index+1);
    const asin = "B00000000" + (index+1);
    const source = {kind:"amazon_data",productKey:id,publicationId:id,operationId:id,version:"1"};
    return { id, revision:1, state:"TO_RESEARCH", selectedLinkId:id,
      evidenceDigest:String(index+1).repeat(64), evidence:[], history:[],
      observation:{ title, batchId:project, site:"us", asin,
        sourceUrl:"https://www.amazon.com/dp/"+asin, capturedAt:at, parserVersion:"amazon-v1",
        currency:"USD", price:10+index, priceBasis:"displayed_listing_offer", missing:["rating"],
        query:{mode:"keyword",keyword:"desk organizer tray",asinCount:0,limit:5,fields:["title","price"]},
        ref:{selection:{itemId:id,revision:1,publicationId:id,version:"1"},source,jobId:id,checksum:"a".repeat(64)},
        item:{id,batchId:project,revision:1,title,createdAt:at,source},
      },
    };
  });
  const permissions = ["workbench.project.read","workbench.project.manage","workbench.collection.read","workbench.data-market.use"];
  const currentProject = {id:project,title:"隔离调研项目",goal:"核对五份已保存原件及缺项",kind:"PRODUCT_RESEARCH",
    dueDate:"",revision:1,archived:false,createdAt:at,updatedAt:at,storeScope:false,references:[],
    taskTotal:0,taskCompleted:0,taskPending:0,taskSummaryAvailable:true};
  const writes: string[]=[];
  const inspected: string[][]=[];
  const inspection = {
    version:"market-research-inspection-v1", projectId:project,
    candidates:candidates.map((c,index)=>({
      ref:{ItemID:c.id,ItemRevision:"1",ProductKey:c.id,CatalogVersion:"1",PublicationID:c.id},
      research:{CandidateID:c.id,CandidateRevision:String(c.revision),SelectedLinkID:c.id,EvidenceDigest:c.evidenceDigest},
      observation:{site:"us",asin:c.observation.asin,capturedAt:at,parserVersion:"amazon-v1",checksum:"a".repeat(64),
        query:c.observation.query,currency:"USD",price:c.observation.price,priceBasis:"displayed_listing_offer"},
      facts:[{id:"fact:"+String(index+1).repeat(64),path:"title",value:c.observation.title}],
      missing:["sales"],warnings:["SAVED_OBSERVATIONS_ONLY"],
    })),
    summary:{selected:5,unpriced:0,prices:[{currency:"USD",basis:"displayed_listing_offer",count:5,minimum:10,maximum:14}]},
  };
  await page.route("**/*", async route => {
    const request=route.request(), url=new URL(request.url());
    if(url.origin!==origin){ await route.abort(); return; }
    if(!url.pathname.startsWith("/api/")){ await route.continue(); return; }
    const json=(data:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(data)});
    if(url.pathname==="/api/workbench/research/projects/"+project+"/analysis/inspect"&&request.method()==="POST"){
      const body=request.postDataJSON();
      inspected.push(body.candidates.map((c:{candidateId:string})=>c.candidateId));
      return json(inspection);
    }
    if(url.pathname==="/api/workbench/projects/"+project+"/visit"&&request.method()==="POST")return json({id:project,revision:1,replayed:false});
    if(request.method()!=="GET"){ writes.push(url.pathname); return json({ code:"FORBIDDEN" },403); }
    if(url.pathname==="/api/workbench/context")return json({user:{id:"user"},
      homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
      projectCenterAvailable:true,marketResearchAvailable:true,organizations:[{id:"org",name:"隔离企业",roles:[],permissions}]});
    if(url.pathname==="/api/workbench/projects/"+project)return json(currentProject);
    if(url.pathname==="/api/workbench/research/projects/"+project)return json({items:candidates,incomplete:false});
    if(url.pathname==="/api/workbench/data-services/amazon/jobs")return json([]);
    return json({code:"NOT_FOUND"},404);
  });

  const oldSample=JSON.stringify(candidates.map(c=>({candidateId:c.id,expectedRevision:"1",linkId:c.id,evidenceDigest:c.evidenceDigest,
    selection:{itemId:c.id,expectedRevision:"1",originalPublicationId:c.id,originalVersion:"1"}})));
  const oldAddress=selectionPath+"?"+new URLSearchParams({mode:"active",search:"",sample:oldSample});
  expect((await context.request.get(oldAddress,{headers:{referer:origin+researchPath},maxRedirects:0})).status()).toBe(431);

  await page.goto(researchPath+"?step=evidence");
  const group=page.getByRole("group",{name:"已收集的商品"});
  await expect(group.getByRole("checkbox")).toHaveCount(5);
  for(const box of await group.getByRole("checkbox").all()) await box.check();
  const enter=page.getByRole("link",{name:"进入智能选品",exact:true});
  await expect(enter).toHaveAttribute("href", /sample=v1\./);
  const candidateAddress=(await enter.getAttribute("href"))!;
  expect(candidateAddress.length).toBeLessThan(390);
  expect((await context.request.get(candidateAddress,{headers:{referer:origin+researchPath},maxRedirects:0})).status()).toBe(200);
  await enter.click();
  await expect(page.getByRole("heading",{name:"智能选品",level:1})).toBeVisible();
  await expect(group.getByRole("checkbox",{checked:true})).toHaveCount(5);
  await page.getByRole("navigation",{name:"智能选品步骤"}).getByRole("link",{name:"价格与特点比较"}).click();
  await expect(page.getByRole("button",{name:"查看所选商品比较"})).toBeEnabled();
  await page.getByRole("button",{name:"查看所选商品比较"}).click();
  await expect(page.getByText(/本次比较\s*5\s*件/)).toBeVisible();
  expect(inspected).toEqual([candidates.map(c=>c.id)]);
  await page.reload();
  await expect(group.getByRole("checkbox",{checked:true})).toHaveCount(5);
  const back=page.getByRole("link",{name:"返回市场调研",exact:true});
  await back.click();
  await expect(page.getByRole("heading",{name:"市场调研",level:1})).toBeVisible();
  await expect(group.getByRole("checkbox",{checked:true})).toHaveCount(5);

  candidates[0].revision=2;
  await page.goto(candidateAddress);
  await expect(page.getByRole("alert").filter({hasText:"所选商品资料已更新或暂时无法查看，请重新选择。"})).toBeVisible();
  await expect(group.getByRole("checkbox",{checked:true})).toHaveCount(0);
  expect(writes).toEqual([]);
  console.log(`Isolated HTTP: old target ${oldAddress.length} bytes → 431; compact target ${candidateAddress.length} bytes → 200; Cookie 13623 bytes`);
});
