import { ProjectPage } from "@/components/workbench/project-center/project-page";
import { readProjectListFilters } from "@/lib/workbench/project-navigation";
import type { ProjectListRouteProps } from "./project-list-route";

export default async function Page({ searchParams }: ProjectListRouteProps) {
  const filters = readProjectListFilters(await searchParams);
  if (Object.values(filters).some(Boolean)) {
    return <ProjectPage mode="active" initialFilters={filters} />;
  }

  return <ProjectPage mode="guide" />;
}
