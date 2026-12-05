import { ProjectPage } from "@/components/workbench/project-center/project-page";
import { projectRoundID } from "@/lib/contracts/project-center";
import { projectDetailReturnHref, type ProjectRouteQuery } from "@/lib/workbench/project-navigation";

export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ projectId: string }>;
  searchParams: Promise<ProjectRouteQuery>;
}) {
  const [{ projectId }, query] = await Promise.all([params, searchParams]);
  const round = projectRoundID.safeParse(query.roundId);
  return <ProjectPage projectId={projectId} roundID={round.success ? round.data : undefined} returnListHref={projectDetailReturnHref(query)} />;
}
