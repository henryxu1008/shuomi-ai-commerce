"use client";

import {useCallback,useLayoutEffect,useRef} from "react";
import {useSearchParams} from "next/navigation";
import {platformServiceTypeFromQuery,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref,providerWorkspaceLocation,type ProviderSurface,type ProviderWorkspaceLocation} from "@/lib/contracts/provider-workspace-navigation";

export type ProviderWorkspaceRoute={
 location:ProviderWorkspaceLocation;
 go:(to:ProviderWorkspaceLocation,replace?:boolean)=>void;
};

export function useProviderWorkspaceRoute(surface:ProviderSurface,scope:string|undefined,enabled:boolean):ProviderWorkspaceRoute|undefined{
 const query=useSearchParams();
 const type=surface==="platform"?platformServiceTypeFromQuery(query):undefined;
 const previous=useRef<string|undefined>(undefined);
 const go=useCallback((to:ProviderWorkspaceLocation,replace=false)=>{
  const next=withPlatformServiceType(providerWorkspaceHref(surface,to),type);
  if(next===window.location.pathname+window.location.search)return;
  if(replace)window.history.replaceState(null,"",next);
  else window.history.pushState(null,"",next);
 },[surface,type]);
 useLayoutEffect(()=>{
  if(!scope)return;
  const before=previous.current;
  previous.current=scope;
  if(enabled&&before&&before!==scope)go({step:"list"},true);
 },[scope,enabled,go]);
 if(!enabled)return undefined;
 return {location:providerWorkspaceLocation(query),go};
}
