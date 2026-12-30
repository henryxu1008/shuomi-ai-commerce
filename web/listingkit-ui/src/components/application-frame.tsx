"use client";

import { usePathname } from "next/navigation";

import { QueryProvider } from "@/components/providers/query-provider";
import { ThemeProvider } from "@/components/providers/theme-provider";
import { ToastProvider } from "@/components/providers/toast-provider";
import { WorkbenchContextProvider } from "@/components/providers/workbench-context-provider";
import { ZitadelAuthGate } from "@/components/providers/zitadel-auth-gate";
import { ReviewDraftSyncProvider } from "@/components/workbench/task-center/review-draft-sync";
import {ResearchHandoffProvider} from "@/components/workbench/project-center/research-handoff-provider";
import { WorkspaceAppShell } from "@/components/workbench/workspace-app-shell";

const publicRoutes = new Set([
  "/",
  "/login",
  "/unauthorized",
  "/privacy-policy",
  "/user-agreement",
  "/ai-compute-billing",
  "/service-agreement",
  "/referrals/register",
]);

export function isPublicRoute(pathname: string | null): boolean {
  return pathname !== null && publicRoutes.has(pathname);
}

function isWorkbenchPath(pathname: string | null): boolean {
  return pathname === "/workbench" || pathname?.startsWith("/workbench/") === true;
}

export function isWorkbenchRoute(pathname: string | null): boolean {
  return isWorkbenchPath(pathname) || pathname === "/capture/1688" || pathname === "/capture/amazon";
}

export function ApplicationFrame({ children, dataServicesAvailable = false, reportCenterAvailable = false, toolMarketAvailable = false, supplyMarketAvailable = false, productAcquisitionAvailable = false, productCollectionsAvailable = false, supplyChainAvailable = false, supplyPreparationAvailable = false, supplyCompletionDraftsAvailable = false, nativeRunsAvailable = false, productReviewAvailable = false, ecoservicesAvailable = false, sheinRecordsAvailable = false, notificationCenterAvailable = false, supportAvailable = false }: Readonly<{ children: React.ReactNode; dataServicesAvailable?: boolean; reportCenterAvailable?: boolean; toolMarketAvailable?: boolean; supplyMarketAvailable?: boolean; productAcquisitionAvailable?: boolean; productCollectionsAvailable?: boolean; supplyChainAvailable?: boolean; supplyPreparationAvailable?: boolean; supplyCompletionDraftsAvailable?: boolean; nativeRunsAvailable?: boolean; productReviewAvailable?: boolean; ecoservicesAvailable?: boolean; sheinRecordsAvailable?: boolean; notificationCenterAvailable?: boolean; supportAvailable?: boolean }>) {
  const pathname = usePathname();

  // Public marketing, legal, and login routes must not initialize the authenticated
  // workspace shell (which reads client-side navigation state).
  if (isPublicRoute(pathname)) {
    return <>{children}</>;
  }
  if (pathname?.startsWith("/invitations/")) {
    return <ThemeProvider defaultTheme="dark"><div className="console-theme"><QueryProvider>{children}</QueryProvider></div></ThemeProvider>;
  }
  const consoleTheme = isWorkbenchPath(pathname) ? "console-theme workbench-theme" : "console-theme";
  if(pathname === "/workbench/stores/shein/callback") {
    return <ThemeProvider defaultTheme="dark"><div className={consoleTheme}><QueryProvider><WorkbenchContextProvider>{children}</WorkbenchContextProvider></QueryProvider></div></ThemeProvider>;
  }

  if (isWorkbenchRoute(pathname)) {
    return (
      <ThemeProvider defaultTheme="dark">
        <div className={consoleTheme}>
          <QueryProvider>
            <ToastProvider>
              <WorkbenchContextProvider>
                {/* The shell remounts its frame on route changes. Keep the tab handoff above it. */}
                <ReviewDraftSyncProvider>
                <ResearchHandoffProvider>
                  <WorkspaceAppShell supportAvailable={supportAvailable} dataServicesAvailable={dataServicesAvailable} reportCenterAvailable={reportCenterAvailable} toolMarketAvailable={toolMarketAvailable} supplyMarketAvailable={supplyMarketAvailable} productCollectionsAvailable={productCollectionsAvailable} supplyChainAvailable={supplyChainAvailable} supplyPreparationAvailable={supplyPreparationAvailable} supplyCompletionDraftsAvailable={supplyCompletionDraftsAvailable} productAcquisitionAvailable={productAcquisitionAvailable} nativeRunsAvailable={nativeRunsAvailable} productReviewAvailable={productReviewAvailable} ecoservicesAvailable={ecoservicesAvailable} sheinRecordsAvailable={sheinRecordsAvailable} notificationCenterAvailable={notificationCenterAvailable}>{children}</WorkspaceAppShell>
                </ResearchHandoffProvider>
                </ReviewDraftSyncProvider>
              </WorkbenchContextProvider>
            </ToastProvider>
          </QueryProvider>
        </div>
      </ThemeProvider>
    );
  }

  return (
    <ThemeProvider>
      <QueryProvider>
        <ToastProvider>
          <ZitadelAuthGate>
            {children}
          </ZitadelAuthGate>
        </ToastProvider>
      </QueryProvider>
    </ThemeProvider>
  );
}
