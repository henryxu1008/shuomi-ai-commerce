"use client";

import {useEffect,useMemo,useState} from "react";
import Link from "next/link";
import {useQueryClient} from "@tanstack/react-query";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {readOwnContentSource,ProductAgentError} from "@/lib/api/product-agent";
import {Button} from "@/components/ui/button";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {ProductAgentPanel} from "../acquisition/product-agent-panel";
import {rememberChatSkillLocation,skillLaunchMatches,type SkillLaunchInput,type SkillLaunch} from "@/lib/contracts/skill-launch";
import {SkillLaunchError,SkillLaunchSummary,useLaunchVersion} from "../skills/skill-launch";

export function OwnProductOptimizePage({itemId,enabled,knowledgeAvailable=false,launch}:{itemId:string;enabled:boolean;knowledgeAvailable?:boolean;launch?:SkillLaunchInput}){
 const context=useWorkbenchContext();
 const userId=context.user?.id,organizationId=context.effectiveOrganization?.id;
 const scope=useMemo(()=>userId&&organizationId?{userId,organizationId}:null,[userId,organizationId]);
 if(context.isLoading||context.isSwitching)return <ConsoleState kind="loading" title="正在确认当前企业"/>;
 if(!scope||context.selectionRequired||context.error||context.blockingError)return <ConsoleState kind="error" title="请先确认登录身份与当前企业"/>;
 if(launch&&!skillLaunchMatches(launch,scope,"product-title"))return <SkillLaunchError/>;
 if(enabled&&!["workbench.collection.read","local_agent.write","workbench.agent.use"].every(permission=>context.permissions.includes(permission)))
  return <ConsoleState kind="error" title="当前身份没有优化自有商品的权限，请确认当前企业和权限。"/>;
 const authority=[context.effectiveMemberId,[...context.roles].sort(),[...context.permissions].sort()];
 return <ScopedOptimize key={JSON.stringify([scope,itemId,launch,enabled,authority])} itemId={itemId} scope={scope} enabled={enabled} knowledgeAvailable={knowledgeAvailable} launch={launch as SkillLaunch|undefined}/>;
}
function ScopedOptimize({itemId,scope,enabled,knowledgeAvailable,launch}:{itemId:string;scope:{userId:string;organizationId:string};enabled:boolean;knowledgeAvailable:boolean;launch?:SkillLaunch}){
 const version=useLaunchVersion(launch,scope);
 const client=useQueryClient();
 function refreshEligibility(){for(const kind of ["application-products","choice","application-overview"])void client.invalidateQueries({queryKey:["supply-market",scope.userId,scope.organizationId,kind]})}
 const [source,setSource]=useState<Awaited<ReturnType<typeof readOwnContentSource>>|null>(null),[failure,setFailure]=useState(""),[reload,setReload]=useState(0);
 function withdrawSource() {
  setSource(null);
  setFailure("ACCESS_CHANGED");
 }
 useEffect(()=>{
  if(!enabled)return;
  const controller=new AbortController();
  void readOwnContentSource(itemId,scope,controller.signal).then(value=>{
   if(!controller.signal.aborted){setSource(value);setFailure("")}
  }).catch(error=>{
   if(controller.signal.aborted)return;
   if(error instanceof ProductAgentError&&error.accessLost)withdrawSource();
   else setFailure(error instanceof ProductAgentError?error.code:"DEPENDENCY_UNAVAILABLE");
  });
  return()=>controller.abort();
 },[itemId,scope,enabled,reload]);
 return <ConsolePage title="优化自有商品" description="根据已保存资料优化标题，审核并采用后可重新检查优选申请资格。" breadcrumbs={[{label:"我的数据",href:"/workbench/data/mine?view=own"},{label:"自有商品资料",href:`/workbench/data/mine/own/${itemId}`},{label:"优化商品内容"}]} actions={<div className="flex gap-3"><Button asChild variant="outline"><Link href={`/workbench/data/mine/own/${itemId}`}>返回商品资料</Link></Button><Button asChild variant="outline"><Link href="/workbench/supply/applications/new" onClick={refreshEligibility}>检查优选资格</Link></Button></div>}>
 {!enabled?<ConsoleState kind="error" title="当前环境尚未开放内容优化"/>:failure?<ConsoleState kind="error" title={failure==="ACCESS_CHANGED"?"当前身份或权限已变化，请确认登录和企业后重新读取。":failure==="AGENT_CONFLICT"?"商品来源已变化，请重新读取后确认":"当前商品或内容优化依赖不可用"}><Button variant="outline" onClick={()=>setReload(value=>value+1)}>重新读取商品来源</Button></ConsoleState>:!source?<ConsoleState kind="loading" title="正在读取自有商品来源"/>:<div className="space-y-5">{launch?<><SkillLaunchSummary launch={launch} version={version.version}/>{version.error&&<p role="alert">{version.error} 原标题请求仍可核实。</p>}</>:null}<div><h2 className="font-semibold">{source.title}</h2><p className="text-sm text-muted-foreground">已保存版本 {source.originalVersion} · 本次可优化版本 {source.catalogVersion}。生成建议后需在审核页采用，才能改变商品内容。</p></div><ProductAgentPanel onAccessLost={withdrawSource} initialSkill={launch?.selection} lockInitialSkill={!!launch?.chatReturn} initialSkillReady={!launch?.chatReturn||version.ready} onRequestLocation={launch?.chatReturn?path=>rememberChatSkillLocation(launch,path):undefined} enabled knowledgeAvailable={knowledgeAvailable} operationId={itemId} productKey={source.productKey} catalogVersion={source.catalogVersion} ownSource={{catalogVersion:source.catalogVersion,publicationId:source.publicationId}}/></div>}
 </ConsolePage>;
}
