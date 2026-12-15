import {listWorkbenchStores} from "@/lib/api/workbench-stores";

// Preview and confirmation must resolve the same set, even for large workspaces.
export async function listChatShopifyStores(organizationId:string,signal:AbortSignal){
   const result=await listWorkbenchStores({page:1,pageSize:100,status:"active"},organizationId,signal);
   const items=[...result.items];
   for(let page=2;page<=Math.ceil(result.pagination.total/result.pagination.pageSize);page++){
    signal.throwIfAborted();
    const next=await listWorkbenchStores({page,pageSize:result.pagination.pageSize,status:"active"},organizationId,signal);
    items.push(...next.items);
   }
   signal.throwIfAborted();
   if(items.length!==result.pagination.total||new Set(items.map(s=>s.id)).size!==items.length)throw Error();
   return items.filter(store=>store.platform==="shopify");
}
