import {readFileSync} from "node:fs";
import {expect,it} from "vitest";
import {documentedOpenAIModel,officialOpenAIModelServices,publishedOpenAIModelIDs} from "./official-openai-services";

it("matches the independent server publication catalog without granting capability from membership",()=>{
 const rows=readFileSync("../../internal/integration/aicapability/routeconfig/openai_public_models.txt","utf8").trim().split(/\s+/);
 expect([...publishedOpenAIModelIDs].sort()).toEqual(rows.sort());
 expect(documentedOpenAIModel("gpt-5.3-codex")).toBe(true);
 expect(officialOpenAIModelServices("gpt-5.3-codex")).toEqual([]);
 for(const id of ["gpt-6.3-astra-internal","future.model","gpt-6.3-astra-2026-01-01","ft:gpt-5","GPT-5","constructor"])
  expect(documentedOpenAIModel(id)).toBe(false);
});
