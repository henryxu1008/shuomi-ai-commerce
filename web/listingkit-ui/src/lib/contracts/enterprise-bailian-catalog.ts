import {z} from "zod";
import {routeFact} from "./model-route-pricing";

export const enterpriseBailianCatalogTemplate="enterprise-bailian-beijing-catalog-v1";
export const beijingWorkspace=z.string().regex(/^llm-[a-z0-9]{1,59}$/);
export const enterpriseBailianModelID=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/);
const enterpriseBailianRevision=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(v=>BigInt(v)<BigInt(2)**BigInt(62));
export const enterpriseBailianConnection=z.string().regex(/^uc-[a-f0-9]{8}-[a-f0-9]{4}-8[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
const beijingSuffix=".cn-beijing.maas.aliyuncs.com/api/v1";
export const beijingBailianBase=(workspace:string)=>beijingWorkspace.safeParse(workspace).success?"https://"+workspace+beijingSuffix:"";
export const beijingBailianBaseURL=z.string().min(1).refine(base=>beijingBailianBase(base.slice("https://".length,-beijingSuffix.length))===base);
export const enterpriseBailianDirectoryInput=z.strictObject({expectedMemberId:routeFact,expectedRevision:enterpriseBailianRevision,page:z.number().int().min(1).max(100)});
export const enterpriseBailianDirectoryReply=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,connectionId:enterpriseBailianConnection,expectedRevision:enterpriseBailianRevision,
 result:z.strictObject({
  status:z.enum(["listed","empty","permission-denied","authentication-rejected","throttled","timeout","unconfirmed","unavailable"]),
  page:enterpriseBailianDirectoryInput.shape.page,hasMore:z.boolean(),models:z.array(enterpriseBailianModelID).max(20),retryAfter:z.iso.datetime().optional(),
 }).refine(row=>new Set(row.models).size===row.models.length&&(row.status==="listed"?!!row.models.length:!row.models.length)&&
  (!row.hasMore||row.status==="listed"||row.status==="empty")&&(!row.retryAfter||row.status==="throttled")),
});
