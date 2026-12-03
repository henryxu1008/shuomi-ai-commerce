import { ProjectPage } from "@/components/workbench/project-center/project-page";
import { readProjectListFilters, type ProjectListView, type ProjectRouteQuery } from "@/lib/workbench/project-navigation";

export type ProjectListRouteProps = { searchParams: Promise<ProjectRouteQuery> };

export async function renderProjectList(view: ProjectListView, searchParams: ProjectListRouteProps["searchParams"]) {
  const initialFilters = readProjectListFilters(await searchParams);
  return <ProjectPage mode={view} initialFilters={initialFilters} />;
}
