import { redirect } from "next/navigation";
import { serverAuth } from "@/auth";
import { readZitadelIdentityFromSession, readZitadelSessionError } from "@/lib/server/zitadel-auth";
import { readZitadelServerAccessToken } from "@/lib/server/zitadel-server-token";
import { MembersPage } from "./members-page";

export async function OrganizationMembersRoute({ view }: { view: "members" | "roles" }) {
  const session = await serverAuth();
  const identity = readZitadelIdentityFromSession(session);
  if (!identity || !readZitadelServerAccessToken(session) || readZitadelSessionError(session)) {
    redirect("/login?returnTo=" + encodeURIComponent("/workbench/account/organization/" + view));
  }
  return <MembersPage expectedUserId={String(identity.userId)} view={view} />;
}
