"use client";

import {useRef,useState, type ReactNode} from "react";
import {Box,Check,Search,X} from "lucide-react";
import {Card} from "@/components/ui/card";
import {abilityLabel,matchesCategory,ModelCategoryFilter,type ModelCategory} from "./model-category";
import styles from "./provider-model-workspace.module.css";
import platform from "./platform-model-workspace.module.css";
import css from "./platform-provider-detail.module.css";

type ModelRow={name:string;abilities?:readonly string[];status?:string};
type Props={
 total:number;rows:ModelRow[];selected?:string;onSelect:(name:string)=>void;
 search:string;onSearch:(value:string)=>void;
 header:ReactNode;empty?:ReactNode;children:ReactNode;
};

// The account inventory determines the layout. Searching within a long
// list must not remove the search field or remount the selected editor.
export function ModelListDetail({total,rows,selected,onSelect,search,onSearch,header,empty,children}:Props){
 const input=useRef<HTMLInputElement>(null);
 const multiple=total>1;
 return <div className={styles.split} data-single={!multiple||undefined}>
  <aside className={styles.left}>
   <Card className={styles.list}>
    {header}
    {(multiple||search)&&<div className={css.modelSearch}>
     <Search size={15} aria-hidden/>
     <input ref={input} type="search" aria-label="查找已添加模型" placeholder="查找已添加模型" value={search}
      onChange={event=>onSearch(event.currentTarget.value)}/>
     {search&&<button type="button" aria-label="清空型号搜索" onClick={()=>{onSearch("");input.current?.focus()}}>
      <X size={15} aria-hidden/>
     </button>}
    </div>}
    {!rows.length&&empty}
    {multiple&&<div className={styles.choices} role="group" aria-label="已添加的型号">
     {rows.map(row=><button type="button" key={row.name} aria-pressed={selected===row.name}
       className={platform.option} onClick={()=>onSelect(row.name)}>
      <Box size={17} aria-hidden/><span><strong>{row.name}</strong>
       {row.abilities&&row.status!==abilityLabel(row.abilities)&&<small>{abilityLabel(row.abilities)}</small>}
       {row.status&&<small>{row.status}</small>}</span>
      {selected===row.name&&<Check aria-hidden size={15}/>}
     </button>)}
    </div>}
    {multiple&&selected&&!rows.some(row=>row.name===selected)&&<p role="status">仍在查看 {selected}。选择搜索结果可切换详情。</p>}
   </Card>
  </aside>
  {children&&<Card className={styles.detail}>{children}</Card>}
 </div>;
}

export function ReadOnlyModels({models,category,onCategoryChange}:{
 models:readonly {model:string;abilities:readonly string[]}[];
 category:ModelCategory;onCategoryChange:(category:ModelCategory)=>void;
}){
 const [search,setSearch]=useState("");
 const [selected,setSelected]=useState<string>();
 const found=models.filter(row=>row.model.toLowerCase().includes(search.trim().toLowerCase()));
 const rows=found.filter(row=>matchesCategory(row.abilities,category)).map(row=>({name:row.model,abilities:row.abilities}));
 const current=rows.find(row=>row.name===selected)??rows[0];
 return <section aria-label="已登记型号" className={styles.workspace}>
  <ModelCategoryFilter value={category} onChange={onCategoryChange} items={found.map(row=>row.abilities)}/>
  <ModelListDetail total={models.length} rows={rows} onSelect={setSelected} selected={current?.name}
   search={search} onSearch={setSearch}
   header={<><h3>已添加型号（{rows.length}）</h3><p>当前只能查看已登记型号，暂不可测试。</p></>}
   empty={<p role="status">{search.trim()?"没有匹配的型号。":"这个分类下还没有型号。"}</p>}>
   {current&&<article className={styles.modelHeader} aria-label={current.name}>
    <h2>{current.name}</h2><p>{abilityLabel(current.abilities)}</p>
   </article>}
  </ModelListDetail>
 </section>;
}
