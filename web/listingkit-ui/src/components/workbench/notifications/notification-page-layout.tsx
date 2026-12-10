import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { ConsolePage, ConsoleState } from "../console/console-page";
import styles from "./notifications.module.css";

const center = { label: "通知中心", href: "/workbench/notifications" };
const detailPage = { label: "通知详情" };

export function NotificationPageLayout({ detail = false, unavailable = false, actions, children }: {
  detail?: boolean;
  unavailable?: boolean;
  actions?: ReactNode;
  children?: ReactNode;
}) {
  const description = detail ? "查看消息内容与相关业务入口。" : "官方消息与业务提醒集中查看，重要事项及时掌握。";

  return (
    <ConsolePage
      layout="overview"
      className={styles.page}
      title={detail ? detailPage.label : center.label}
      description={unavailable ? undefined : description}
      breadcrumbs={detail ? [center, detailPage] : [center]}
      actions={detail ? (
        <Button asChild variant="outline">
          <Link href={center.href} prefetch={false}><ArrowLeft size={15} aria-hidden="true" />返回通知中心</Link>
        </Button>
      ) : actions}
    >
      {unavailable ? (
        <ConsoleState kind="unavailable" title="通知服务尚未启用" />
      ) : children}
    </ConsolePage>
  );
}
