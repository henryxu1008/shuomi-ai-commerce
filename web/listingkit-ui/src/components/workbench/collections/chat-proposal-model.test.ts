import {expect,it} from "vitest";
import {mergeProposal, restoreProposal} from "./chat-proposal-model";
import {newVariantRow, removeVariantImage} from "./own-product-model";
import type {DraftCopy, Proposal} from "@/lib/contracts/own-proposal";

const a={url:"https://example.org/p",hash:"1".repeat(64),bytes:99};
const b={url:"https://example.org/q",hash:"2".repeat(64),bytes:99};
const row={...newVariantRow({Size:"S"}),stock:"0",sku:"manual"};
const copy:DraftCopy={
 input:{notes:"S 5 USD 9.90",style:"",answers:"",goal:"",photos:[a,b]}, references:{},
 form:{title:"handwritten",brand:"",description:"",attributes:[],mode:"multiple",specs:[],single:newVariantRow(),rows:[row],images:[a.url,b.url],commonImages:[a.url],removed:[],generated:"",bulk:{prefix:"",currency:"",price:"",stock:""}}
};
const p:Proposal={title:{value:"Suggested",sources:[a.hash]},brand:{value:"Logo",sources:[b.hash]},photos:[
 {id:b.hash,use:"common",reason:"Full view"},{id:a.hash,use:"variant",variant:1,reason:"Detail"}],
 variants:[{attributes:{Size:"S"},quote:"S",stockSuggestion:{quantity:5,evidence:"5"},priceSuggestion:{amount:9.9,currency:"USD",evidence:"USD 9.90"}},{attributes:{Size:"L"},sources:[a.hash]}]};
it("merges only explicitly selected fields, preserves zero, prior row identity and empty brand",()=>{
 const next=mergeProposal(copy,p,["variants","photos"]);
 expect(next.title).toBe("handwritten");expect(next.brand).toBe("");
 expect(next.commonImages).toEqual([b.url]);expect(next.images).toEqual([b.url,a.url]);
 expect(next.rows).toHaveLength(2);
 expect(next.rows[0]).toMatchObject({id:row.id,sku:"manual",stock:"0",price:"",currency:"",images:[a.url]});
 expect(mergeProposal(copy,p,["title"]).title).toBe("Suggested");
 const chosen=mergeProposal(copy,p,["price:1","stock:1"]);
 expect(chosen.rows[0]).toMatchObject({price:"9.9",currency:"USD",stock:"5",sku:"manual",id:row.id});
 expect(copy.form.commonImages).toEqual([a.url]);
});
it("can restore the draft after removing a photo without original imports",()=>{
 const single=removeVariantImage({...copy.form.single,images:[a.url]},a.url);
 expect(restoreProposal({...copy,form:{...copy.form,single}})?.form.single.images).toEqual([]);
});
it("refuses changed media on restoration and refuses to recreate a removed combination",()=>{
 expect(restoreProposal({...copy,form:{...copy.form,images:["https://example.org/private"]}})).toBeNull();
 expect(restoreProposal(copy)?.form.rows[0].stock).toBe("0");
 expect(()=>mergeProposal({...copy,form:{...copy.form,removed:['[["Size","L"]]']}},p,["variants"])).toThrow();
 expect(()=>mergeProposal(copy,{...p,photos:[{id:"f".repeat(64),use:"common",reason:"wrong"}]},["photos"])).toThrow();
});
