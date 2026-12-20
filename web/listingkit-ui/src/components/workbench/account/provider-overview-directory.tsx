import Link from "next/link";
import {useManagedChannels} from "./model-workspace-data";
import {Button} from "@/components/ui/button";
import {ChevronRight} from "lucide-react";
import {ProviderAccountSummary} from "./common-model-providers";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {type ModelRouteScope} from "@/lib/api/model-route-pricing";
import panel from "./model-workspace.module.css";
import provider from "./common-model-providers.module.css";

type Props={scope:ModelRouteScope;blocked:boolean};

export function ProviderOverviewDirectory({scope,blocked}:Props){
 const query=useManagedChannels(scope,!blocked);
 return <section className={provider.page}>
  <header className={panel.directoryHeading}><h2>企业自有渠道{!blocked&&query.isSuccess&&<span>{query.data.channels.length}</span>}</h2>
   <Link className={panel.link} href={providerWorkspaceHref("enterprise",{step:"list"})} prefetch={false}>管理提供方<ChevronRight aria-hidden size={16}/></Link></header>
  {blocked?<p role="status">暂时无法确认渠道状态。</p>:query.isError?<div><p role="alert">暂时无法读取企业渠道。</p>
   <Button variant="outline" onClick={()=>void query.refetch()}>重新读取渠道</Button></div>:!query.data?<p role="status">正在读取企业渠道…</p>
   :query.data.channels.length?<div className={provider.accounts}>{query.data.channels.map(channel=>
    <Link key={channel.connectionId} className={provider.account} href={providerWorkspaceHref("enterprise",{step:"detail",connectionId:channel.connectionId})} prefetch={false}>
     <ProviderAccountSummary channel={channel} inventoryCount={query.data?.modelInventory?.[channel.connectionId]?.length} textProvider={query.data?.textProviders?.[channel.connectionId]}/>
    </Link>)}</div>:<p className={provider.panel}>暂无已保存的渠道。</p>}
 </section>;
}
