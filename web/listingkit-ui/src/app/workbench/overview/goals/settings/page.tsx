import { CockpitPage } from "@/components/workbench/cockpit/cockpit-page";
import theme from "@/components/workbench/cockpit/cockpit-theme.module.css";

export default function GoalSettingsPage() {
  return <div className={theme.palette}><CockpitPage mode="settings" /></div>;
}
