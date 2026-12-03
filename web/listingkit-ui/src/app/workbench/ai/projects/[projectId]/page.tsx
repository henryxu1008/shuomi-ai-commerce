import { ProjectPage } from "@/components/workbench/project-center/project-page";
import { projectDetailReturnHref, type ProjectRouteQuery } from "@/lib/workbench/project-navigation";

export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ projectId: string }>;
  searchParams: Promise<ProjectRouteQuery>;
}) {
  const [{ projectId }, query] = await Promise.all([params, searchParams]);
  return <ProjectPage projectId={projectId} returnListHref={projectDetailReturnHref(query)} />;
}
