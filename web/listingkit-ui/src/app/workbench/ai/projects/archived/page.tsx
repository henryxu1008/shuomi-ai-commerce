import { renderProjectList, type ProjectListRouteProps } from "../project-list-route";

export default function Page({ searchParams }: ProjectListRouteProps) {
  return renderProjectList("archived", searchParams);
}
