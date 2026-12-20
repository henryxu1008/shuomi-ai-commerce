"use client";

import {useRef,useState,type Ref} from "react";
import Link from "next/link";
import {ChevronRight,Plus,Search,X} from "lucide-react";
import {Button} from "@/components/ui/button";
import {ProviderMark} from "./common-model-providers";
import {ModelCategoryFilter,matchesCategory,type ModelCategory} from "./model-category";
import styles from "./platform-provider-directory.module.css";

type Row={id:string;name:string;accessibleName:string;template?:string;channel:string;tail?:string;enabled:boolean;hasKey:boolean;
 models:{name:string;abilities?:readonly string[]}[];imageService:boolean};
type SearchAccount={description:string;href?:string};
type Props={channels:Row[];searchAccount:SearchAccount;busy:boolean;addDisabled:boolean;headingRef:Ref<HTMLHeadingElement>;onSelect:(id:string)=>void;onAdd?:()=>void;
 category?:ModelCategory;onCategoryChange?:(value:ModelCategory)=>void};

export function PlatformProviderAccounts({channels,searchAccount,busy,addDisabled,headingRef,onSelect,onAdd,category="all",onCategoryChange}:Props){
 const [search,setSearch]=useState("");
 const input=useRef<HTMLInputElement>(null);
 const term=search.trim().toLowerCase();
 const filtered=channels.map(row=>({...row,models:row.models.filter(model=>matchesCategory(model.abilities,category))}))
  .filter(row=>(category==="all"||row.models.length)&&[row.name,row.tail,row.channel,...row.models.map(m=>m.name)].join(" ").toLowerCase().includes(term));
 const showSearchAccount=category==="all"&&"brave search 联网搜索".includes(term);
 function clear(){setSearch("");input.current?.focus();}
 return <>
  <header className={styles.pageHeader}>
   <div><h1 ref={headingRef} tabIndex={-1}>提供方模型</h1><p>选择账号查看已登记的型号，并管理密钥与连接设置。</p></div>
   {onAdd&&<Button type="button" className={styles.addAction} disabled={busy||addDisabled} onClick={onAdd}><Plus size={16} aria-hidden/>添加平台渠道</Button>}
  </header>
  {onCategoryChange&&<ModelCategoryFilter value={category} onChange={onCategoryChange} items={channels.flatMap(row=>row.models.map(m=>m.abilities??[]))}/>}
  <div className={styles.accountSurface}>
   <div className={styles.accountTools}>
    <label className={styles.accountSearch}><Search size={17} aria-hidden/><input ref={input} type="search" aria-label="搜索平台账号"
     placeholder="搜索账号名称、型号或渠道尾号" value={search} onChange={e=>setSearch(e.currentTarget.value)}/></label>
    {search&&<button className={styles.clear} type="button" aria-label="清除账号搜索" onClick={clear}><X size={16} aria-hidden/></button>}
   </div>
   <nav aria-label="平台提供方账号" className={styles.accountIndex}>
    {!channels.length?<p className={styles.empty} role="status">尚未添加平台模型账号。{onAdd?"可使用「添加平台渠道」连接提供方。":""}</p>:
     !filtered.length?(showSearchAccount?null:<p className={styles.empty} role="status">没有匹配的账号。</p>):
     [true,false].map(enabled=>{
      const accounts=filtered.filter(row=>row.enabled===enabled);
      if(!accounts.length&&(!enabled||term))return null;
      const label=enabled?"已启用":"已停用", headingId=enabled?"platform-provider-enabled":"platform-provider-disabled";
      return <section key={label} aria-labelledby={headingId} className={styles.accountGroup}>
       <h2 id={headingId}>{label} <span>{accounts.length}</span></h2>
       {accounts.length?<ul className={styles.accountRows}>{accounts.map(row=><li key={row.id}>
        <button type="button" className={styles.accountRow} aria-label={"查看 "+row.accessibleName}
         aria-describedby={"platform-account-state-"+row.id} disabled={busy} onClick={()=>onSelect(row.id)}>
         <span className={styles.mark}><ProviderMark template={row.template} channel={row.channel} size={25}/></span>
         <span className={styles.accountName}><strong>{row.name}</strong>{row.tail&&<small>渠道尾号 {row.tail}</small>}</span>
         <span className={styles.accountState} id={"platform-account-state-"+row.id} data-ready={row.enabled&&row.hasKey}>
          {!row.enabled?"已停用":row.hasKey?"密钥已保存":"尚未保存密钥"}</span>
         <span className={styles.accountModels}>{row.models.length?<>
          <span>{category==="all"?"已登记":"符合分类"} {row.models.length} 个型号</span><small>{row.models.slice(0,2).map(model=>model.name).join("、")}{row.models.length>2?" 等":""}</small>
         </>:<span>{row.imageService?"图片服务":"尚未登记型号"}</span>}</span>
         <span className={styles.rowNext} aria-hidden><span>查看详情</span><ChevronRight size={16}/></span>
        </button>
       </li>)}</ul>:<p className={styles.empty}>暂无已启用账号。</p>}
      </section>;
     })}
   </nav>
   {showSearchAccount&&<section className={styles.accountGroup} aria-labelledby="platform-search-accounts">
    <h2 id="platform-search-accounts">联网搜索</h2>
    <div className={styles.searchServiceRow}>
     <span className={styles.mark}><ProviderMark template="brave" size={25}/></span>
     <div><h3>Brave Search</h3><p>{searchAccount.description}</p></div>
     {searchAccount.href&&<Button asChild variant="outline" size="sm">
      <Link href={searchAccount.href} prefetch={false}>查看 Brave 搜索账号<ChevronRight size={15} aria-hidden/></Link>
     </Button>}
    </div>
   </section>}
  </div>
 </>;
}
