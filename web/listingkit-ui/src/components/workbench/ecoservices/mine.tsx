"use client";
import Link from "next/link";
import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ConsolePage,ConsoleState} from "@/components/workbench/console/console-page";
import {Card} from "@/components/ui/card";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {ecoRequest,ecoPageSchema,type EcoScope} from "@/lib/api/ecoservices";
import {EcoBoundary,EcoPagination,ReadFailure,categories,serviceStates,financialStates,date,yuan,NonPaymentNotice,ecoSearchKeyword,ecoSearchTooLongMessage} from "./shared";
import {RequestDetail} from "./request-detail";
export function EcoservicesMine({nonPaymentOnly=false,initialSide="buyer"}:{nonPaymentOnly?:boolean;initialSide?:"buyer"|"provider"}={}){return <EcoBoundary>{scope=><Mine key={scope.userId+scope.organizationId} scope={scope} nonPaymentOnly={nonPaymentOnly} initialSide={initialSide}/>}</EcoBoundary>}
function Mine({scope,nonPaymentOnly,initialSide}:{scope:EcoScope;nonPaymentOnly:boolean;initialSide:"buyer"|"provider"}){
 const context=useWorkbenchContext(),[page,setPage]=useState(1),[search,setSearch]=useState(""),[category,setCategory]=useState(""),[selectedSide,setSide]=useState(initialSide),[stage,setStage]=useState(""),[from,setFrom]=useState(""),[to,setTo]=useState(""),[selected,setSelected]=useState("");
 const [draftSearch,setDraftSearch]=useState("");
 const keyword=ecoSearchKeyword(draftSearch);
 const canRead=context.permissions.includes("workbench.ecoservices.read"),canManage=context.permissions.includes("workbench.ecoservices.manage");
 const side=canManage?selectedSide:"buyer";
 const params=new URLSearchParams({page:String(page),pageSize:"20",side});if(search)params.set("search",search);if(category)params.set("category",category);if(stage)params.set("stage",stage);if(from)params.set("from",new Date(from+"T00:00:00").toISOString());if(to)params.set("to",new Date(to+"T23:59:59.999").toISOString());
 const query=useQuery({queryKey:["ecoservices",scope.userId,scope.organizationId,"requests",params.toString(),context.permissions.join("|")],queryFn:({signal})=>ecoRequest(scope,"requests?"+params,ecoPageSchema,{signal}),enabled:canRead});
 const c=query.data?.counts,count=(states:string[])=>query.data?states.reduce((n,s)=>n+(c?.[s]??0),0):"—";
 const hasFilters=Boolean(search||category||stage||from||to);
 return <ConsolePage layout="overview" title="我的服务" className="eco-page" description="跟进已提交需求、服务进度、交付验收与售后处理。" breadcrumbs={[{label:"生态服务",href:"/workbench/services"},{label:"我的服务"}]} actions={<Button asChild variant="outline"><Link href="/workbench/services/market">前往服务市场</Link></Button>}>
  {nonPaymentOnly?<NonPaymentNotice/>:null}
  {!canRead?<ConsoleState kind="unavailable" title="当前身份没有服务读取权限"/>:<>
   <div className="eco-stats">{[["pending","待处理",count(["REQUESTED","QUOTED","ORDER_PENDING","PAID_READY"])],["servicing","服务中",count(["SERVICING"])],["acceptance","待验收",count(["AWAITING_ACCEPTANCE"])],["completed","已验收",count(["ACCEPTED"])]].map(([id,label,value])=><button className="eco-stat" key={id} aria-pressed={stage===id} onClick={()=>{setStage(stage===id?"":String(id));setPage(1)}}><span>{label}</span><strong>{value}</strong></button>)}</div>
   <Card className="eco-mine-search">
    <form className="eco-filter" role="search" aria-label="查询服务记录" onSubmit={event=>{
     event.preventDefault();
     if(keyword===null)return;
     setSearch(keyword);
     setPage(1);
    }}>
     <label>服务名称或编号<Input type="search" maxLength={200} placeholder="输入服务名称或编号" value={draftSearch}
      aria-invalid={keyword===null||undefined} aria-describedby={keyword===null?"eco-mine-search-error":undefined}
      onChange={event=>setDraftSearch(event.target.value)}/></label>
     <label>服务类型<select value={category} onChange={e=>{setCategory(e.target.value);setPage(1)}}><option value="">全部类型</option>{categories.map(c=><option key={c.id} value={c.id}>{c.name}</option>)}</select></label>
     <label>当前身份<select value={side} onChange={e=>{setSide(e.target.value==="provider"?"provider":"buyer");setPage(1)}}><option value="buyer">我购买的服务</option>{canManage?<option value="provider">我提供的服务</option>:null}</select></label>
     <label>提交日期起<input type="date" value={from} onChange={e=>{setFrom(e.target.value);setPage(1)}}/></label>
     <label>提交日期止<input type="date" value={to} min={from} onChange={e=>{setTo(e.target.value);setPage(1)}}/></label>
     <Button type="submit" disabled={keyword===null}>查询</Button>
     <Button type="button" variant="outline" onClick={()=>{setDraftSearch("");setSearch("");setCategory("");setStage("");setFrom("");setTo("");setPage(1)}}>重置筛选</Button>
     {keyword===null?<span id="eco-mine-search-error" className="basis-full text-sm text-destructive">{ecoSearchTooLongMessage}</span>:null}
    </form>
   </Card>
   {query.isPending?<ConsoleState kind="loading" title="正在读取已保存服务"/>:query.error?<ReadFailure error={query.error} retry={()=>void query.refetch()}/>:query.data?.requests?.length?<Card className="eco-table-card"><div className="eco-table-heading"><h2>服务记录</h2><span>共 {query.data.total} 项</span></div><div className="eco-table-wrap"><table className="eco-table"><thead><tr><th>服务名称</th><th>服务类型</th><th>服务进度</th><th>资金状态</th><th>费用</th><th>提交时间</th><th>操作</th></tr></thead><tbody>{query.data.requests.map(r=><tr key={r.id}><td>{r.title}<small>编号 {r.id}</small><small>{r.description.slice(0,60)}</small></td><td>{categories.find(c=>c.id===r.category)?.name}</td><td><span className="eco-status">{serviceStates[r.state]}</span></td><td>{financialStates[r.financialState]??"尚未收款"}</td><td>{r.quote?yuan(r.quote.amountMinor):"待报价"}</td><td>{date(r.createdAt)}</td><td><Button variant="outline" onClick={()=>setSelected(r.id)}>查看进度</Button></td></tr>)}</tbody></table></div><EcoPagination page={page} total={query.data.total} onPage={setPage}/></Card>:
    hasFilters?<ConsoleState kind="empty" title="暂无符合条件的服务">请更换搜索内容或重置筛选。</ConsoleState>:
    <ConsoleState kind="empty" title="暂无服务记录">{nonPaymentOnly?"当前尚未开放提交服务需求。":side==="provider"?"客户向你提交的服务需求会显示在这里。":"在服务市场提交的需求会显示在这里。"}</ConsoleState>}
  </>}
  {selected?<RequestDetail key={selected} scope={scope} id={selected} onClose={()=>{setSelected("");void query.refetch()}}/>:null}
 </ConsolePage>;
}
