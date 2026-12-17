"use client";

import {useEffect,useId,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import {PlatformAcquisitionTitleApproval,PlatformStoreRouteChoiceApproval} from "./model-channel-configuration";
import styles from "./model-route-pricing.module.css";

export function PlatformBusinessApprovals({scope,member,organizationName,canPublish,disabled,initialOpen}:{
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;initialOpen:boolean;
}){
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
   {open&&member&&!disabled&&<div className={styles.stack}>
    <PlatformStoreRouteChoiceApproval scope={scope} member={member} organizationName={organizationName}
     canPublish={canPublish} disabled={disabled}/>
    <PlatformAcquisitionTitleApproval scope={scope} member={member} organizationName={organizationName}
     canPublish={canPublish} disabled={disabled}/>
   </div>}
  </div>
 </Card>;
}
