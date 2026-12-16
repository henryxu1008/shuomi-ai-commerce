import {expect,it} from "vitest";
import {summarizeTaskRecords,reviewInScope} from "./task-center-summary";

it("counts five disjoint states and correlates exact task, review and agent run identities",()=>{
 const tasks=[{id:"t1",kind:"product.content.localize",agentRunId:"run1",reviewId:"review1",state:"WAITING_CONFIRMATION",projectionAvailable:true},{id:"t2",state:"PAUSED",projectionAvailable:true}];
 const native=[{agentId:"product.content.agent",runId:"run1",state:"RUNNING"},{agentId:"product.image.agent",runId:"run1",state:"ERROR"},{agentId:"product.content.agent",runId:"run2"}];
 expect(summarizeTaskRecords(tasks,[{proposal_id:"review1"},{proposal_id:"review2"},{proposal_id:"review3",workbench_scoped:true}],native)).toEqual({counts:{WAITING_CONFIRMATION:2,RUNNING:0,COMPLETED:0,ERROR:1,PAUSED:1},excluded:1});
});
it("does not infer pending or completed from unclassified original runs",()=>{
 expect(summarizeTaskRecords([],[],[{agentId:"a",runId:"generated"},{agentId:"b",runId:"cancelled"}])).toEqual({counts:{WAITING_CONFIRMATION:0,RUNNING:0,COMPLETED:0,ERROR:0,PAUSED:0},excluded:2});
});
it("does not publish precise counts from unreadable task projections",()=>{
 expect(()=>summarizeTaskRecords([{id:"t",projectionAvailable:false}],[],[])).toThrow();
});

it("counts an independent restoration while keeping the original task-linked review excluded",()=>{
 const reviews=[{proposal_id:"source",workbench_scoped:true},{proposal_id:"child",workbench_scoped:true,restoration:true}];
 expect(summarizeTaskRecords([],reviews,[]).counts.WAITING_CONFIRMATION).toBe(1);
});

it("places a restoration only under general and all, apart from unrecorded proposals",()=>{
 const scopes=["all","general","unrecorded","project","store"];
 expect(scopes.filter(kind=>reviewInScope({proposal_id:"restored",workbench_scoped:true,restoration:true},kind))).toEqual(["all","general"]);
 expect(scopes.filter(kind=>reviewInScope({proposal_id:"manual"},kind))).toEqual(["all","unrecorded"]);
 expect(scopes.filter(kind=>reviewInScope({proposal_id:"linked",workbench_scoped:true},kind))).toEqual([]);
});
