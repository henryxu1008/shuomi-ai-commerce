"use client";

import { useSyncExternalStore } from "react";
import { MoonStar, Sun } from "lucide-react";
import { useTheme } from "next-themes";
import { Select } from "@/components/ui/select";
import cockpitTheme from "./cockpit/cockpit-theme.module.css";

const subscribeToHydration = () => () => {};
const getClientHydrationSnapshot = () => true;
const getServerHydrationSnapshot = () => false;

export function WorkbenchThemeControl({ iconOnly = false }: { iconOnly?: boolean }) {
  const { theme, resolvedTheme, setTheme } = useTheme();
  const mounted = useSyncExternalStore(subscribeToHydration, getClientHydrationSnapshot, getServerHydrationSnapshot);

  if (iconOnly) {
    const isLight = mounted && resolvedTheme === "light";
    const label = mounted ? (isLight ? "切换深色主题" : "切换浅色主题") : "显示主题";
    return (
      <button type="button" className={cockpitTheme.toolbarIcon} aria-label={label} title={label} disabled={!mounted} onClick={() => setTheme(isLight ? "dark" : "light")}>
        {isLight ? <Sun size={19} aria-hidden="true" /> : <MoonStar size={19} aria-hidden="true" />}
      </button>
    );
  }

  return (
    <Select
      className="h-9 w-auto px-2 py-0"
      aria-label="显示主题"
      disabled={!mounted}
      value={mounted ? (theme ?? "dark") : ""}
      onChange={event => setTheme(event.currentTarget.value)}
    >
      <option value="" disabled hidden>显示主题</option>
      <option value="light">浅色</option>
      <option value="dark">深色</option>
      <option value="system">跟随系统</option>
    </Select>
  );
}
