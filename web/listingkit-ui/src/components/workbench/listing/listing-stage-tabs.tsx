import Link from "next/link";
import { Button } from "@/components/ui/button";
import type { Stage, SupplyStagePage } from "@/lib/contracts/supply-chain";
import { listingStages, listingStageHref, type ListingStageContext } from "@/lib/workbench/listing-navigation";
import styles from "./listing-stage-page.module.css";

export function ListingStageTabs({ current, context, counts }: {
  current: Stage;
  context: ListingStageContext;
  counts?: SupplyStagePage["counts"];
}) {
  return (
    <nav aria-label="商品刊登阶段" className={styles.stages}>
      {listingStages.map(({ id, label }) => {
        const active = current === id;
        const count = counts && (id === "waiting" ? counts.waiting + counts.ready : counts[id]);
        return (
          <Button key={id} asChild variant={active ? "default" : "outline"}>
            <Link href={listingStageHref(id, context)} prefetch={false} aria-current={active ? "page" : undefined}>
              {label}{count === undefined ? "" : " (" + count + ")"}
            </Link>
          </Button>
        );
      })}
    </nav>
  );
}
