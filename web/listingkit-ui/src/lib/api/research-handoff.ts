import {dataRequest} from "./data-services";
import {researchRequest} from "./market-research";
import {projectRequest,type ProjectScope} from "./project-center";
import {inspectResearch} from "./research-analysis";
import {fetchWorkbenchContext} from "./workbench-context";
import {jobSchema} from "../contracts/data-services";
import {researchFixtureStatus,researchPage,researchPaginationFixtureStatus} from "../contracts/market-research";
import {project} from "../contracts/project-center";
import {researchAnalysisInput,type ResearchInspection} from "../contracts/research-analysis";
import {handoffToken,type ResearchHandoffStore,candidateMatchesJob,researchFixtureJob,researchHandoffAllowed,researchPaginationFixtureJob,researchScopeKey,sameResearchJob,specificationFacts,type ResearchHandoff} from "../workbench/research-handoff";
import type {z} from "zod";

export class HandoffChanged extends Error {}
class HandoffAccessChanged extends Error {}

export function handoffMessage(error:unknown) {
  const status=error instanceof Error && "status" in error ? error.status : undefined;
  const code=error instanceof Error && "code" in error ? error.code : undefined;
  if (error instanceof HandoffAccessChanged || status===401 || status===403 ||
      code==="FORBIDDEN" || code==="IDENTITY_CONTEXT_CHANGED" || code==="UNAUTHORIZED" ||
      code==="AUTHENTICATION_REQUIRED" || code==="ORGANIZATION_CONTEXT_CHANGED")
    return "当前身份或权限已变化。请先核对企业、项目和资料的访问权限，再重新确认。";
  if (error instanceof HandoffChanged || code==="AGENT_CONFLICT" || code==="REVISION_CONFLICT" || code==="PROJECT_ARCHIVED")
    return "项目、样本或依据已变化。请回原项目核对当前批次，重新选择同批商品和依据。";
  return "暂时无法核对原资料。请稍后回原项目重新核对所选原件并确认。";
}

export function stopHandoff(store:ResearchHandoffStore,current:ResearchHandoff,error:unknown) {
  if (store.getSnapshot()!==current) return;
  store.start(current.scope,current.projectId,current.job,{token:handoffToken(current),message:handoffMessage(error)});
}

type Input = z.infer<typeof researchAnalysisInput>;
export function matchesResearchInspection(out:ResearchInspection, input:Input) {
  return out.candidates.length===input.candidates.length && input.candidates.every(choice=>
    out.candidates.some(row=>row.research.CandidateID===choice.candidateId &&
      row.research.CandidateRevision===choice.expectedRevision &&
      row.research.SelectedLinkID===choice.linkId && row.research.EvidenceDigest===choice.evidenceDigest &&
      row.ref.ItemID===choice.selection.itemId && row.ref.ItemRevision===choice.selection.expectedRevision &&
      row.ref.PublicationID===choice.selection.originalPublicationId && row.ref.CatalogVersion===choice.selection.originalVersion));
}

export async function verifyResearchHandoff(scope:ProjectScope,draft:ResearchHandoff,signal:AbortSignal,approved=false) {
  const confirmed=draft.confirmed;
  if (!confirmed) throw new Error("No confirmed research");
  const input=researchAnalysisInput.parse({candidates:confirmed.choices});
  const deadline=AbortSignal.any([signal,AbortSignal.timeout(10_000)]);
  const jobRequest=draft.job.state==="IMPORTED" && draft.job.fixture==="pagination"
    ? researchRequest(scope,draft.projectId,researchPaginationFixtureStatus,deadline,{fixture:"readPagination"}).then(result=>{
      if(!result.ready)throw new Error("Synthetic pagination samples unavailable");
      return researchPaginationFixtureJob(result.batch);
    })
    : draft.job.state==="IMPORTED"
    ? researchRequest(scope,draft.projectId,researchFixtureStatus,deadline,{fixture:"read"}).then(result=>{
      if(!result.ready)throw new Error("Synthetic research samples unavailable");
      return researchFixtureJob(result.batch);
    })
    : dataRequest(scope,"amazon/jobs/"+draft.job.id,jobSchema,undefined,deadline);
  const [currentProject,job,page,inspection]=await Promise.all([
    projectRequest(scope,"/"+draft.projectId,project,deadline),
    jobRequest,
    researchRequest(scope,draft.projectId,researchPage,deadline,{after:confirmed.after}),
    inspectResearch(scope,draft.projectId,input,deadline),
  ]);
  deadline.throwIfAborted();
  if (page.incomplete) throw new Error("Incomplete research page");
  const representative=page.items.find(candidate=>candidate.id===confirmed.representative);
  if (currentProject.id!==draft.projectId || currentProject.archived || currentProject.kind!=="PRODUCT_RESEARCH" ||
      !sameResearchJob(draft.job,job) || !representative ||
      approved && (representative.state!=="APPROVED_FOR_TEST" || representative.revision!==confirmed.approvalRevision) || inspection.projectId!==draft.projectId ||
      !matchesResearchInspection(inspection,input) || !input.candidates.every(choice=>page.items.some(candidate=>
        candidate.id===choice.candidateId && candidateMatchesJob(candidate,job) &&
        String(candidate.revision)===choice.expectedRevision && candidate.selectedLinkId===choice.linkId &&
        candidate.evidenceDigest===choice.evidenceDigest))) throw new HandoffChanged();
  const sources=new Set(inspection.candidates.flatMap(specificationFacts).map(fact=>fact.sourceKey));
  if (confirmed.requirements.specs.some(spec=>!sources.has(spec.sourceKey))) throw new HandoffChanged();
  const context=await fetchWorkbenchContext(deadline);
  const organization=context.organizations.find(org=>org.id===context.effectiveOrganizationId);
  const permissions=organization?.permissions??[];
  if (context.selectionRequired || !organization || !context.effectiveMemberId ||
      researchScopeKey(context.user.id,organization.id,context.effectiveMemberId,permissions)!==draft.scope ||
      !researchHandoffAllowed(permissions,approved)) throw new HandoffAccessChanged();
  deadline.throwIfAborted();
  return {inspection,representative};
}
