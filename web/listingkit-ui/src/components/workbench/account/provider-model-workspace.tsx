"use client";

import Link from "next/link";
import type {ReactNode} from "react";
import {Boxes, ChevronDown, KeyRound, Plus} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import type {ManagedConnection} from "@/lib/contracts/channel-credentials";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {ProviderMark} from "./common-model-providers";
import {StatePill} from "./model-workspace";
import panel from "./model-workspace.module.css";
import styles from "./provider-model-workspace.module.css";

type Props={
 channels:ManagedConnection[];
 channel?:ManagedConnection;
 tools:ReactNode;
 blocked:boolean;
 canAdd:boolean;
 missing:boolean;
 onChange:(id:string)=>void;
 children:ReactNode;
};

export function ProviderModelWorkspace({channels,channel,tools,blocked,canAdd,missing,onChange,children}:Props) {
 const template=channel?.registration?.template;
 const manage=channel?providerWorkspaceHref("enterprise",{step:"detail",connectionId:channel.connectionId}):
  providerWorkspaceHref("enterprise",{step:"list"});
 if(!channels.length)return <Card className={styles.empty}>
  <Boxes size={28} aria-hidden/>
  <h2>暂无企业自助渠道。</h2>
  <p>{canAdd?"添加企业自己的服务账号，再在这里管理型号。":"请联系企业渠道管理员添加服务账号。"}</p>
  {canAdd&&<Button asChild><Link prefetch={false} href={providerWorkspaceHref("enterprise",{step:"add"})}><Plus size={16} aria-hidden/>添加提供方</Link></Button>}
 </Card>;
 return <div className={styles.workspace}>
  {missing&&<p role="status">原渠道已不在当前企业，请重新选择。</p>}
  <Card className={styles.toolbar}>
   <div className={styles.selector}>
    <ProviderMark template={template} size={34}/>
    <div>
     <label className={styles.choice}>
      <select aria-label="选择企业渠道" disabled={blocked} value={channel?.connectionId??""}
       onChange={event=>onChange(event.currentTarget.value)}>
       {!channel&&<option disabled value="">请选择渠道</option>}
       {channels.map(c=><option key={c.connectionId} value={c.connectionId}>{c.registration?.name}</option>)}
      </select>
      <ChevronDown size={15} aria-hidden/>
     </label>
     {channel&&<p>型号与能力 · {channel.baseUrl}</p>}
    </div>
   </div>
   {channel&&<StatePill ready={channel.enabled&&channel.keyPresent} attention={!channel.enabled||!channel.keyPresent}>
    {!channel.enabled?"已停用":channel.keyPresent?"密钥已保存":"尚未保存密钥"}
   </StatePill>}
   <Link className={panel.link} prefetch={false} href={manage}><KeyRound size={15} aria-hidden/>管理渠道与密钥</Link>
   {tools}
  </Card>
  {channel&&children}
 </div>;
}
