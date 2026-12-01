export type AccountPageKind = "overview" | "profile" | "profile-settings" | "profile-business" | "profile-verification" | "organization";

export function accountPagePath(page: AccountPageKind) {
  return page === "overview" ? "/workbench/account" : page === "profile" ? "/workbench/account/profile" : page === "profile-settings" ? "/workbench/account/profile/settings" : page === "profile-business" ? "/workbench/account/profile/business" : page === "profile-verification" ? "/workbench/account/profile/verification" : "/workbench/account/organization";
}

const accountSections = [
  "/workbench/account/profile",
  "/workbench/account/organization",
  "/workbench/account/referrals",
] as const;

export function accountSectionPath(pathname: string) {
  if (pathname === "/workbench/account/referrals/complete") return undefined;
  return accountSections.find(section => pathname === section || pathname.startsWith(section + "/"));
}

export function usesAlignedAccountChrome(pathname: string) {
  return pathname === accountPagePath("overview") || accountSectionPath(pathname) !== undefined;
}
