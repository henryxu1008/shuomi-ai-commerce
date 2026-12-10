"use client";

import {useRef,useState} from "react";
import {findConsoleRoute} from "@/lib/workbench/console-navigation";
import {ConsolePage} from "../console/console-page";
import {WorkbenchViewNav} from "../console/workbench-view-nav";
import {AcquisitionPage} from "./acquisition-page";
import {DataServicesPage} from "../data-services/data-services-page";

type Platform="1688"|"amazon";
export function OnlineAcquisitionHub({has1688,hasAmazon,initial,plansEnabled=false}:{has1688:boolean;hasAmazon:boolean;initial:Platform;plansEnabled?:boolean}){
 const [active,setActive]=useState<Platform>(initial);
 const activeRef=useRef<Platform>(initial);
 const [visited,setVisited]=useState({"1688":initial==="1688",amazon:initial==="amazon"});
 function choose(platform:Platform){
  activeRef.current=platform;setVisited(previous=>({...previous,[platform]:true}));setActive(platform);
 }
 const title=active==="amazon"?"Amazon 在线采集":"1688 在线采集";
 const description=active==="amazon"
  ?"按 ASIN、商品链接、关键词或类目采集。成功保存的商品可在「我的数据」查看。"
  :plansEnabled
   ?"采集成功的商品保存到我的数据，按需转入待上传。"
   :"提交公开的 1688 商品链接或商品编号，无需登录 1688。";
 return <ConsolePage layout="overview" title={title} description={description} breadcrumbs={findConsoleRoute("/workbench/supply/acquisition")?.trail}>
  <WorkbenchViewNav label="采集平台" className="mb-4">
   {has1688?<button type="button" aria-pressed={active==="1688"} onClick={()=>choose("1688")}>1688</button>:null}
   {hasAmazon?<button type="button" aria-pressed={active==="amazon"} onClick={()=>choose("amazon")}>Amazon</button>:null}
  </WorkbenchViewNav>
  {has1688&&visited["1688"]?<div hidden={active!=="1688"}><AcquisitionPage plansEnabled={plansEnabled} shouldAutoOpen={()=>activeRef.current==="1688"}/></div>:null}
  {hasAmazon&&visited.amazon?<div hidden={active!=="amazon"}><DataServicesPage mode="amazon"/></div>:null}
 </ConsolePage>;
}
