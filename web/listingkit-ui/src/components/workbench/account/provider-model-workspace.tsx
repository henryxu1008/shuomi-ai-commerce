"use client";

import Link from "next/link";
import type {ReactNode} from "react";
import type {EnterpriseTextProvider} from "@/lib/contracts/managed-model-channels";
import {Boxes, Check, ChevronDown, KeyRound, MessageSquareText, Plus} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {isPresetRegistrationTemplate, type ManagedConnection} from "@/lib/contracts/channel-credentials";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {modelServicesPath} from "@/lib/contracts/model-services-navigation";
import {ProviderMark} from "./common-model-providers";
import {StatePill} from "./model-workspace";
import panel from "./model-workspace.module.css";
import styles from "./provider-model-workspace.module.css";

type Props={
 textProvider?:EnterpriseTextProvider;inventoryCount?:number;
 channels:ManagedConnection[];
 channel?:ManagedConnection;
 model?:string;
 ready?:boolean;
 tools:ReactNode;
 blocked:boolean;
 canAdd:boolean;
 missing:boolean;
 onChange:(id:string)=>void;
 register?:ReactNode;
 useModel?:ReactNode;
 canConfigure?:boolean;
 children:ReactNode;
};

export function ProviderModelWorkspace({channels,channel,model,tools,blocked,canAdd,ready,missing,onChange,children,register,useModel,canConfigure,textProvider,inventoryCount}:Props) {
 const template=channel?.registration?.template;
 const image=template==="grsai-product-image-v1"||template==="toapis-product-image-v1";
 const preset=isPresetRegistrationTemplate(template);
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
     {channel&&<p>{inventoryCount||textProvider?"型号与能力":image?"商品生图":"文本模型"} · {channel.baseUrl}</p>}
    </div>
   </div>
   {channel&&<StatePill ready={channel.enabled&&channel.keyPresent} attention={!channel.enabled||!channel.keyPresent}>
    {!channel.enabled?"已停用":channel.keyPresent?"密钥已保存":"尚未保存密钥"}
   </StatePill>}
   {tools}
  </Card>
  {channel&&<div className={styles.split}>
   <div className={styles.left}>
    {textProvider||inventoryCount?<Card className={styles.list}>
     <div className={styles.listHeader}><h2>自有型号</h2></div>
     <p>已添加 {textProvider?.models.length??inventoryCount} 个型号，{inventoryCount?"当前仅可查看。":"测试结果按能力分别显示。"}</p>
    </Card>:<Card className={styles.list}>
     <div className={styles.listHeader}><h2>已添加<span className={panel.count}>{model?1:0}</span></h2>{register}</div>
     {model?<div className={styles.current}>
      <Boxes size={17} aria-hidden/>
      <div><strong>{model}</strong><p>文本模型 · {ready===undefined?"已关联":ready?"可以选用":"待处理"}</p></div><Check size={16} aria-hidden/>
     </div>:<p>{image?"在商品图片任务里选择型号":preset?"模型尚未核验":"尚未关联文本模型"}</p>}
    </Card>}
    <Link className={panel.link} prefetch={false} href={manage}><KeyRound size={15} aria-hidden/>管理渠道与密钥</Link>
   </div>
   <Card className={styles.detail}>
    {model&&!textProvider&&!inventoryCount?<><header className={styles.modelHeader}><div><h2>{model}</h2><p>{channel.registration?.name} · 企业自付</p></div>
      <StatePill ready={ready} attention={ready===false}>{ready===undefined?"已关联":ready?"可以选用":"待处理"}</StatePill>
     </header>
     <section aria-label="模型能力" className={styles.capability}>
      <div><h3>模型能力</h3><p>型号关联不代表已核验，也不会自动设为企业默认。</p></div>
      <dl className={styles.capabilityGrid}>
       <div><dt><MessageSquareText aria-hidden size={16}/>文字输入与回复</dt><dd>文本接口 · 未在此页核验</dd></div>
       <div><dt>其他能力</dt><dd>未确认</dd></div>
      </dl>
     </section>
     <details className={styles.modelMore} key={channel.connectionId}><summary>核对、关联与其他操作</summary>{children}</details>
     <footer className={styles.modelFooter}><div><strong>已关联</strong><p>不会自动更改企业默认或单项用途。</p></div><div className={styles.modelActions}>
      {canConfigure&&<Button asChild variant="outline"><Link prefetch={false} href={modelServicesPath+"?view=purposes"}>按业务选模型</Link></Button>}
      {useModel}
     </div></footer>
    </>:<><header className={styles.modelHeader}><div><h2>当前渠道的型号</h2><p>{channel.registration?.name} · {image?"商品图片":"企业自有"}</p></div></header>{children}</>}
   </Card>
  </div>}
 </div>;
}
