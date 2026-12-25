import { connection } from "next/server";
import { SourceAccountsPage } from "@/components/workbench/source-accounts/source-accounts-page";

export default async function Page() { await connection(); return <SourceAccountsPage podCatalogAvailable={process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED==="true"}/>; }
