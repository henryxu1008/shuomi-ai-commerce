import { connection } from "next/server";
import { notFound, redirect } from "next/navigation";
import { DataServicesPage } from "@/components/workbench/data-services/data-services-page";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import { amazonRealtimeAcquisitionAnchor, amazonRealtimeAcquisitionHref } from "@/lib/workbench/console-navigation";

export default async function Page({ searchParams }: { searchParams: Promise<{ focus?: string | string[] }> }) {
  await connection();
  const capabilities = consolePrimaryDeploymentCapabilities();
  if (!capabilities.dataServicesAvailable) notFound();
  const { focus } = await searchParams;
  if (focus === amazonRealtimeAcquisitionAnchor) redirect(amazonRealtimeAcquisitionHref);
  return <DataServicesPage mode="market" productAcquisitionAvailable={capabilities.productAcquisitionAvailable} productCollectionsAvailable={capabilities.productCollectionsAvailable} />;
}
