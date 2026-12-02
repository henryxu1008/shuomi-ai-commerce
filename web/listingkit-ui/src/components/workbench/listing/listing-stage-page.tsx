import type { ReactNode } from "react";
import { ConsolePage } from "@/components/workbench/console/console-page";
import type { Stage, SupplyStagePage } from "@/lib/contracts/supply-chain";
import { listingBreadcrumbs } from "@/lib/workbench/console-navigation";
import { listingHome, listingStageHref, listingStages, type ListingStageContext } from "@/lib/workbench/listing-navigation";
import { ListingStageTabs } from "./listing-stage-tabs";
import styles from "./listing-stage-page.module.css";

export function ListingStagePage({ current, context, counts, description, actions, contentClassName, waitingAvailable = true, children }: {
  current: Stage;
  context: ListingStageContext;
  counts?: SupplyStagePage["counts"];
  description: string;
  actions?: ReactNode;
  contentClassName?: string;
  waitingAvailable?: boolean;
  children: ReactNode;
}) {
  const stage = listingStages.find(({ id }) => id === current);
  const breadcrumbs = stage ? [
    ...listingBreadcrumbs.map(item => item.href === listingHome
      ? { ...item, href: waitingAvailable ? listingStageHref("waiting", context) : undefined }
      : item),
    { label: stage.label },
  ] : listingBreadcrumbs;

  return (
    <ConsolePage
      className={styles.page}
      title={stage?.label ?? "刊登管理"}
      description={description}
      breadcrumbs={breadcrumbs}
      actions={actions}
    >
      <ListingStageTabs current={current} context={context} counts={counts} />
      <div className={contentClassName}>{children}</div>
    </ConsolePage>
  );
}
