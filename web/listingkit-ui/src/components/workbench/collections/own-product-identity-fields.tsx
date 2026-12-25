"use client";
import {Input} from "@/components/ui/input";

export function OwnProductIdentityFields({title,brand,onTitle,onBrand,disabled}:{title:string;brand:string;onTitle:(value:string)=>void;onBrand:(value:string)=>void;disabled?:boolean}){
 return <>
  <label className="grid gap-2 text-sm">商品名称<Input required maxLength={2000} value={title} placeholder="输入商品名称" disabled={disabled} onChange={e=>onTitle(e.target.value)}/></label>
  <label className="grid gap-2 text-sm">品牌<Input value={brand} maxLength={2000} placeholder="选填" disabled={disabled} onChange={e=>onBrand(e.target.value)}/></label>
 </>;
}
