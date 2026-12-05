import { executionStatusLabel, kinds, projectBody } from "@/lib/contracts/project-center";

export const projectCenterPath = "/workbench/ai/projects";
export const projectSearchMaxLength = 256;

const projectLists = {
  active: projectCenterPath + "/active",
  recent: projectCenterPath + "/recent",
  archived: projectCenterPath + "/archived",
} as const;

export type ProjectListView = keyof typeof projectLists;
export type ProjectRouteQuery = Record<string, string | string[] | undefined>;

export type ProjectListFilters = {
  search: string;
  kind: string;
  workScope: string;
  storeId: string;
  status?: string;
};

export function readProjectListFilters(query: ProjectRouteQuery): ProjectListFilters {
  const search = singleValue(query.search).slice(0, projectSearchMaxLength);
  const kind = singleValue(query.kind);
  const scope = singleValue(query.workScope);
  const storeId = singleValue(query.storeId);
  const status = singleValue(query.status);

  return {
    search,
    kind: Object.hasOwn(kinds, kind) ? kind : "",
    workScope: scope === "store" || scope === "general" ? scope : "",
    storeId: scope === "store" && projectBody.shape.storeId.safeParse(storeId).success ? storeId : "",
    ...(Object.hasOwn(executionStatusLabel, status) ? { status } : {}),
  };
}

export function projectDetailHref(id: string, from: ProjectListView, filters: ProjectListFilters) {
  const query = new URLSearchParams({ from });
  appendFilters(query, filters);
  return projectCenterPath + "/" + encodeURIComponent(id) + "?" + query.toString();
}

export function projectDetailReturnHref(query: ProjectRouteQuery) {
  const from = singleValue(query.from);
  if (from !== "active" && from !== "recent" && from !== "archived") return projectCenterPath;

  const params = new URLSearchParams();
  appendFilters(params, readProjectListFilters(query));
  const search = params.toString();
  return projectLists[from] + (search ? "?" + search : "");
}

function singleValue(value: ProjectRouteQuery[string]) {
  return typeof value === "string" ? value : "";
}

function appendFilters(query: URLSearchParams, filters: ProjectListFilters) {
  for (const [key, value] of Object.entries(filters)) {
    if (value) query.set(key, value);
  }
}
