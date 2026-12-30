"use client";

import { useState, useSyncExternalStore } from "react";
import * as Popover from "@radix-ui/react-popover";
import { Palette } from "lucide-react";
import { useTheme } from "next-themes";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { applyWorkbenchPalette, defaultWorkbenchPalette, readWorkbenchPalette, workbenchPalettes, type WorkbenchPalette } from "@/lib/workbench-palette";
import toolbarStyles from "./workbench-toolbar.module.css";

const subscribeToHydration = () => () => {};
const getClientHydrationSnapshot = () => true;
const getServerHydrationSnapshot = () => false;

export function WorkbenchThemeControl({ iconOnly = false, showPalettes }: { iconOnly?: boolean; showPalettes: boolean }) {
  const { theme, setTheme } = useTheme();
  const mounted = useSyncExternalStore(subscribeToHydration, getClientHydrationSnapshot, getServerHydrationSnapshot);
  const [palette, setPalette] = useState<WorkbenchPalette>(defaultWorkbenchPalette);
  const modeSelect = (
    <Select
      className={showPalettes ? "h-9" : "h-9 w-auto px-2 py-0"}
      aria-label={showPalettes ? "明暗模式" : "显示主题"}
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

  if (!showPalettes) return modeSelect;

  return (
    <Popover.Root onOpenChange={open => { if (open) setPalette(readWorkbenchPalette()); }}>
      <Popover.Trigger asChild>
        {iconOnly ? (
          <button type="button" className={toolbarStyles.toolbarIcon} aria-label="显示主题" title="显示主题" disabled={!mounted}>
            <Palette size={19} aria-hidden="true" />
          </button>
        ) : (
          <Button type="button" size="icon" variant="outline" className="h-9 w-9 shrink-0" aria-label="显示主题" title="显示主题" disabled={!mounted}>
            <Palette size={18} aria-hidden="true" />
          </Button>
        )}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content className="console-user-popover grid gap-4" aria-label="显示主题设置" align="end" sideOffset={8} collisionPadding={12}
          onCloseAutoFocus={event => {
            // Radix restores focus asynchronously. A new control may already own it.
            const active = document.activeElement;
            if (active && active !== document.body && active !== document.documentElement) event.preventDefault();
          }}
        >
          <label className="grid gap-1.5">
            <span className="text-sm font-medium">配色方案</span>
            <Select
              className="h-9"
              value={palette}
              onChange={event => {
                const choice = workbenchPalettes.find(({ value }) => value === event.currentTarget.value);
                if (!choice) return;
                applyWorkbenchPalette(choice.value);
                setPalette(choice.value);
              }}
            >
              {workbenchPalettes.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
            </Select>
          </label>
          <label className="grid gap-1.5">
            <span className="text-sm font-medium">明暗模式</span>
            {modeSelect}
          </label>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
