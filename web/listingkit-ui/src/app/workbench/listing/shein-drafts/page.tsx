import { connection } from "next/server";
import { notFound } from "next/navigation";
import { SheinDraftPreparationPage } from "@/components/workbench/listing/shein-draft-preparation-page";
import { collectionID, collectionVersion } from "@/lib/contracts/product-collection";

export default async function Page({ searchParams }: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  await connection();
  if (process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED !== "true") notFound();

  const query = await searchParams;
  const item = collectionID.optional().safeParse(query.item);
  const version = collectionVersion.optional().safeParse(query.version);
  if (!item.success || !version.success || (version.data && !item.data)) notFound();

  return <SheinDraftPreparationPage itemId={item.data} version={version.data} />;
}
