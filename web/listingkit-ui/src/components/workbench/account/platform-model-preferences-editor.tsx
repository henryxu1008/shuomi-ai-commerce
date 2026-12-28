"use client";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import type {SettingsSource} from "@/lib/contracts/platform-model-settings-draft";
import {usePlatformModelSettingsDraft} from "./use-platform-model-settings-draft";
import {PreferencesForm} from "./platform-model-preferences-form";
type Epoch={credentialRevision:string;registrationRevision:string;generation:string};
export function PlatformModelPreferencesEditor({scope,member,connectionId,model,source,epoch,onEditingChange,disabled}:{onEditingChange?:(editing:boolean)=>void;disabled?:boolean;scope:ModelRouteScope;member:string;connectionId:string;model:string;source:SettingsSource;epoch:Epoch}){
 const api=usePlatformModelSettingsDraft(scope,member,connectionId,source,model,true,epoch);
 return <PreferencesForm {...api} busy={api.busy||disabled} onEditingChange={onEditingChange} model={model}/>;
}