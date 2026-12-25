import {expect,it} from "vitest";
import {nativeOwnIntakeBody,ownIntakeBody,parseAIWorkbenchResponse} from "./ai-workbench";

const messageId="2350e3c0-68fe-4c06-a520-bac3106eb604";
const rows=[{attributes:{Color:"Black",Size:"M"},sku:"BM",evidence:"Black M BM"},{attributes:{Color:"Black",Size:"L"},sku:"BL",evidence:"Black L BL"},{attributes:{Color:"White",Size:"M"},sku:"WM",evidence:"White M WM"}];

it("reads all explicitly suggested native rows, including incomplete rows, but no images or unbounded candidate",()=>{
 const view={state:"editing",messageId,preparation:{title:"Tray",rows}};
 expect(parseAIWorkbenchResponse("own-intake-read",200,view)).toEqual(view);
 expect(parseAIWorkbenchResponse("own-intake-read",200,{...view,preparation:{...view.preparation,rows:[{attributes:{},sku:"A",evidence:"A"},{attributes:{},sku:"B",evidence:"B"}]}})).not.toBeNull();
 expect(parseAIWorkbenchResponse("own-intake-read",200,{...view,preparation:{...view.preparation,rows:[{...rows[0],image:1},...rows.slice(1)]}})).toBeNull();
 expect(parseAIWorkbenchResponse("own-intake-read",200,{...view,preparation:{...view.preparation,rows:Array.from({length:257},()=>rows[0])}})).toBeNull();
});

it("keeps the text-only confirmation mapping closed and the previous photo input unchanged",()=>{
 const variants=rows.map((row,i)=>({sourceId:row.sku,title:row.sku,sku:row.sku,attributes:row.attributes,currency:i===1?"EUR":"USD",price:i+1,...(i===0?{stock:0}:{})}));
 const command={action:"create_product",product:{title:"Tray",description:"",images:[],variants}};
 const suggestedRows=variants.map((v,index)=>({index,sourceId:v.sourceId}));
 const body={command,images:[],suggestedRows};
 expect(nativeOwnIntakeBody.safeParse(body).success).toBe(true);
 expect(ownIntakeBody.safeParse(body).success).toBe(false);
 for(const bad of [
  {...body,suggestedRows:undefined},
  {...body,suggestedRows:null},
  {...body,suggestedRows:[{index:0}]},
  {...body,suggestedRows:[{index:0,sourceId:"missing"}]},
  {...body,suggestedRows:[{index:0,sourceId:"BM"},{index:1,sourceId:"BM"}]},
  {...body,suggestedRows:[{index:0,sourceId:"BM"},{index:0,sourceId:"BL"}]},
  {...body,suggestedRows:[{index:0,sourceId:"BM",other:true}]},
 ])expect(nativeOwnIntakeBody.safeParse(bad).success).toBe(false);
 expect(nativeOwnIntakeBody.safeParse({...body,suggestedRows:[{index:0,sourceId:"BM"},{index:1,sourceId:null},{index:2,sourceId:"WM"}],command:{...command,product:{...command.product,variants:[variants[0],variants[2]]}}}).success).toBe(true);
});
