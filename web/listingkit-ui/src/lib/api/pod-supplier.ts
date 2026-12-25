import {podRequest} from "./pod";
import type {MarketScope} from "./supply-market";
import * as c from "../contracts/pod-supplier";

export const readSupplierBindings=(s:MarketScope,signal?:AbortSignal)=>podRequest(s,"supplier-accounts",c.supplierBindingsSchema,signal);
export const configureSupplier=(s:MarketScope,input:c.SupplierConfigure,signal?:AbortSignal)=>podRequest(s,"supplier-accounts/configure",c.supplierBindingSchema,signal,{key:input.operationId,body:c.supplierConfigureSchema.parse(input)});
export const verifySupplier=(s:MarketScope,input:c.SupplierAccount&{operationId:string;testGeneration:string},signal?:AbortSignal)=>podRequest(s,"supplier-accounts/verify",c.supplierVerifyResultSchema,signal,{key:input.operationId,body:c.supplierVerifySchema.parse(input)});
export type SupplierFilters={keyword:string;categoryId:string;productType:""|"template"|"brand"};
function query(a:c.SupplierAccount,params:Record<string,string>){return new URLSearchParams({...a,...params}).toString()}
export const listSupplierCatalog=(s:MarketScope,a:c.SupplierAccount,page:number,filters:SupplierFilters,signal?:AbortSignal)=>podRequest(s,"supplier-catalog/list?"+query(a,{page:String(page),size:"10",...filters}),c.supplierPageSchema,signal);
export const readSupplierDetail=(s:MarketScope,a:c.SupplierAccount,productId:string,manufacturerId:string,signal?:AbortSignal)=>podRequest(s,"supplier-catalog/detail?"+query(a,{productId,manufacturerId}),c.supplierDetailSchema,signal);
export const readSupplierCategories=(s:MarketScope,a:c.SupplierAccount,productType:"template"|"brand",signal?:AbortSignal)=>podRequest(s,"supplier-catalog/categories?"+query(a,{productType}),c.supplierCategoriesSchema,signal);
