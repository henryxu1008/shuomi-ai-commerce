import {draftCopy,type DraftCopy,type Proposal} from "@/lib/contracts/own-proposal";
import {applyIntakeVariants} from "./own-product-intake-model";
import {specificationsFromRows} from "./own-product-editor-model";
import {variantCombinationKey,specificationSignature} from "./own-product-model";

export function restoreProposal(value:unknown){
 const result=draftCopy.safeParse(value);
 return result.success?result.data:null;
}

// Preserve the server's evidence order even when the user sorts the gallery.
export function mergeProposal(copy:DraftCopy,p:Proposal,fields:string[]){
 const f=structuredClone(copy.form);
 const pick=new Set(fields);
 for(const name of ["title","description","brand"] as const){
  if(!pick.has(name)||!p[name])continue;
  f[name]=p[name].value;
  if(name==="description")delete f.descriptionFormat;
 }
 for(const [name,v] of Object.entries(p.attributes??{})){
  if(!pick.has("attribute:"+name))continue;
  const row=f.attributes.find(x=>x.name.trim()===name);
  if(row)row.value=v.value;
  else f.attributes.push({id:crypto.randomUUID(),name,value:v.value});
 }
 const variants=p.variants??[];
 const key=(v:{attributes:Record<string,string>})=>variantCombinationKey(v.attributes);
 let active=f.mode==="multiple"?f.rows:[f.single];
 if(pick.has("variants")&&variants.length){
  if(variants.some(v=>f.removed.includes(key(v))))throw new Error("建议包含你已删除的规格，请手动核对。");
  if(f.mode==="multiple"&&f.specs.length&&specificationSignature(f.specs)!==f.generated)throw new Error("请先确认已编辑的规格组合。");
  const incoming=variants.map(v=>({attributes:v.attributes,evidence:v.quote??v.sources?.join(",")??""}));
  const merged=applyIntakeVariants({rows:incoming},active,f.images,false,new Set(f.removed));
  active=merged.rows;
  if(active.length>1||Object.keys(active[0].attributes).length){
   f.mode="multiple";f.rows=active;f.specs=specificationsFromRows(active);f.generated=specificationSignature(f.specs);
  }else{f.mode="single";f.single=active[0]}
 }
 for(const [i,v] of variants.entries()){
  const sku=pick.has("sku:"+(i+1)),price=pick.has("price:"+(i+1)),stock=pick.has("stock:"+(i+1));
  if(!sku&&!price&&!stock)continue;
  const target=active.find(r=>key(r)===key(v));
  if(!target)throw new Error("请一并勾选规格组合，才能填写对应的售价、库存或编码。");
  if(sku&&v.sku)target.sku=v.sku;
  if(price&&v.priceSuggestion?.currency){
   target.price=String(v.priceSuggestion.amount);
   target.currency=v.priceSuggestion.currency;
  }
  if(stock&&v.stockSuggestion)target.stock=String(v.stockSuggestion.quantity);
 }
 if(pick.has("photos")){
  const urls=new Map(copy.input.photos.map(x=>[x.hash,x.url]));
  const gallery:string[]=[];
  f.commonImages=[];
  for(const row of active)row.images=[];
  for(const choice of p.photos){
   const url=urls.get(choice.id);
   if(!url||gallery.includes(url))throw new Error("商品照片已变化，请核对原图。");
   gallery.push(url);
   if(choice.use==="common")f.commonImages.push(url);
   if(choice.use==="variant"){
    const v=variants[(choice.variant??0)-1];
    const target=v&&active.find(row=>key(row)===key(v));
    if(!target)throw new Error("请先采用对应规格，再分配商品图片。");
    target.images.push(url);
   }
  }
  if(gallery.length!==urls.size)throw new Error("建议未覆盖本次全部照片，请重新核对。");
  f.images=gallery;
 }
 return f;
}
