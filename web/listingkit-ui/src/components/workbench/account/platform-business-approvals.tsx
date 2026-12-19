"use client";

import {useEffect,useId,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import {PlatformAcquisitionTitleApproval,PlatformStoreRouteChoiceApproval} from "./model-channel-configuration";
import styles from "./model-route-pricing.module.css";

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

export function PlatformBusinessApprovals({initialOpen,...props}:ApprovalProps&{initialOpen:boolean}){
 const {member,canPublish,disabled}=props;
 const [open,setOpen]=useState(initialOpen);
 const sectionId=useId(),detailsId=useId();
 const heading=useRef<HTMLHeadingElement>(null);
 useEffect(()=>{if(initialOpen)heading.current?.focus()},[initialOpen]);
 return <Card className={styles.panel} role="region" aria-labelledby={sectionId}>
  <div className={styles.sectionHeader}>
   <div>
    <h2 id={sectionId} ref={heading} tabIndex={-1}>业务用途授权</h2>
    <p>管理企业在聊天中识别店铺、为已采集商品生成标题的权限。</p>
   </div>
   <Button type="button" variant="outline" aria-controls={detailsId} aria-expanded={open}
    disabled={disabled||!member} onClick={()=>setOpen(value=>!value)}>{open?"收起授权":canPublish?"管理授权":"查看授权"}</Button>
  </div>
  <div id={detailsId} hidden={!open}>
   {open&&<div className={styles.stack}>
    {(["store","title"] as const).map(kind=><Card key={kind} className={styles.purposeApprovalCard}>
     <PlatformPurposeApproval kind={kind} {...props}/>
    </Card>)}
   </div>}
  </div>
 </Card>;
}
