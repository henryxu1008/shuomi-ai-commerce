"use client";

import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import {PlatformAcquisitionTitleApproval,PlatformStoreRouteChoiceApproval} from "./model-channel-configuration";

type ApprovalProps={
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;
};

export function PlatformPurposeApproval({kind,scope,member,organizationName,canPublish,disabled}:ApprovalProps&{
 kind:"store"|"title";
}){
 if(disabled||!member)return <p className="text-xs text-muted-foreground">暂时无法读取授权：请先确认当前登录与企业范围。</p>;
 const Approval=kind==="store"?PlatformStoreRouteChoiceApproval:PlatformAcquisitionTitleApproval;
 return <Approval scope={scope} member={member} organizationName={organizationName} canPublish={canPublish} disabled={disabled} inline/>;
}
