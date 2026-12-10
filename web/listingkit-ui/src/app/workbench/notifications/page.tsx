import { NotificationCenterPage } from "@/components/workbench/notifications/notification-center";
import { NotificationPageLayout } from "@/components/workbench/notifications/notification-page-layout";
import { requireAuthenticatedSubject } from "@/lib/server/referral-page-auth";
import { isNotificationCenterAvailable } from "@/lib/server/notification-availability";
export default async function Page() {
  const subject = await requireAuthenticatedSubject("/workbench/notifications");
  return isNotificationCenterAvailable() ? <NotificationCenterPage expectedUserId={subject.userId} realm={subject.realm} /> : <NotificationPageLayout unavailable />;
}
