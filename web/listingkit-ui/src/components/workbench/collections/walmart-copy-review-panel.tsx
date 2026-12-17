"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {captureWalmartRule,readWalmartRuleCatalog,readWalmartRuleCommand,confirmWalmartReview,prepareWalmartReview,readWalmartDraft,readWalmartReviewFields,readWalmartReviewOptions,SupplyAPIError,type SupplyScope} from "@/lib/api/supply-chain";
import type {WalmartCopyDraft} from "@/lib/contracts/supply-chain";
import {matchesWalmartReview,walmartReviewInput,type WalmartReviewConfirm,type WalmartReviewFields,type WalmartReviewOptions,type WalmartRuleCatalog,type WalmartRuleCaptureState} from "@/lib/contracts/walmart-copy-review";

type Props={scope:SupplyScope;item:string;store:string;saved:NonNullable<WalmartCopyDraft["draft"]>;cancel:()=>void;accepted:(v:WalmartCopyDraft)=>void;permissionLost:()=>void};
type Fields={identifierType:string;identifier:string;condition:string;price:string;weight:string;image:string;english:boolean;values:Record<string,string>};
type Attempt={input:WalmartReviewConfirm;key:string};
const empty:Fields={identifierType:"",identifier:"",condition:"",price:"",weight:"",image:"",english:false,values:{}};
const bindings={
  outdated:"原商品资料已更新，请先核对原稿版本。此版不能继续审核。",
  text_missing:"先补齐美国英语标题和描述、保存草稿，再回来校验。",
  sku_required:"这里仅支持一个商品规格。请到商品资料补齐规格；多规格商品请使用现有 Walmart 刊登入口。",
  rules_unavailable:"没有可用的此店商品类目规则。请在现有 Walmart 刊登入口核对并保存最新规则资料，再回来。这里不会自动联网查询。",
  image_missing:"没有此商品版本可用的 Walmart 主图。请到商品图片选定并审核主图，再回来。",
};
const sourceDate=(t:string)=>new Date(t).toLocaleString("zh-CN",{hour12:false});
const privateDenied=(e:unknown)=>e instanceof SupplyAPIError&&(e.status===401||e.status===403||e.code==="IDENTITY_CONTEXT_CHANGED");
const uncertain=(e:unknown)=>e instanceof SupplyAPIError&&(e.code==="OUTCOME_UNKNOWN"||e.status>=500);
function issue(e:unknown){
  if(e instanceof SupplyAPIError){
    if(e.code==="UNSUPPORTED_WALMART_FIELDS")return "所选规则含这个表单不能填写的必填项。请用现有 Walmart 刊登入口补资料。";
    if(e.code==="WALMART_LOCAL_VALIDATION_FAILED")return "资料未通过该类目的本地检查。请对照字段名称检查编号、价格、重量和必填属性。";
    if(e.code==="REVISION_CONFLICT"||e.status===404)return "草稿、主图或类目规则已更新或不再可用。当前输入尚未保存。请核对资料后重开草稿。";
    if(e.status===400)return "资料未通过格式检查，请填写所有必填项。";
  }
  return "暂时无法读取或校验资料。未确认任何内容，请稍后再试。";
}
export function WalmartCopyReviewPanel({scope,item,store,saved,cancel,accepted,permissionLost}:Props){
  const task=useRef<AbortController>(null);
  const heading=useRef<HTMLHeadingElement>(null);
  const [state,setState]=useState<{options?:WalmartReviewOptions;error?:string}>({});
  const [rule,setRule]=useState("");
  const [catalog,setCatalog]=useState<WalmartRuleCatalog>();
  const [category,setCategory]=useState("");
  const [ruleRequest,setRuleRequest]=useState<string>();
  const [rules,setRules]=useState<WalmartReviewFields>();
  const [form,setForm]=useState<Fields>(empty);
  const [checked,setChecked]=useState<WalmartReviewConfirm>();
  const [pending,setPending]=useState<Attempt>();
  const [mayRetry,setMayRetry]=useState(false);
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const [checkNumber,setCheckNumber]=useState(0);
  useEffect(()=>{
    heading.current?.focus();
    const ctrl=new AbortController();
    void readWalmartReviewOptions(scope,item,store,ctrl.signal).then(options=>{
      if(ctrl.signal.aborted)return;
      if(options.draftId!==saved.id||options.revision!==saved.revision){
        setState({error:"这份草稿在别处更新了。请关闭此表单，再重新打开草稿。"});
      }else {setState({options});if(options.pendingRule)setRuleRequest(options.pendingRule.commandKey);}
    }).catch(e=>{
      if(ctrl.signal.aborted)return;
      if(privateDenied(e))permissionLost();else setState({error:issue(e)});
    });
    return ()=>{ctrl.abort();task.current?.abort();};
  },[scope,item,store,saved.id,saved.revision,permissionLost,checkNumber]);

  function request(fn:(signal:AbortSignal)=>Promise<void>){
    if(task.current)return;
    const ctl=new AbortController();
    task.current=ctl;
    setBusy(true);
    void fn(ctl.signal).finally(()=>{
      if(task.current!==ctl)return;
      task.current=null;
      if(!ctl.signal.aborted)setBusy(false);
    });
  }
  function display(e:unknown,signal:AbortSignal){
    if(signal.aborted)return;
    if(privateDenied(e)){permissionLost();return;}
    setError(issue(e));
  }
  function change(patch:Partial<Fields>){
    setForm(f=>({...f,...patch}));
    setChecked(undefined);
    setError("");
  }
  function choose(id:string){
    setRule(id);setRules(undefined);change({values:{},condition:""});
    if(!id)return;
    request(async signal=>{
      try{
        const v=await readWalmartReviewFields(scope,item,store,id,signal);
        if(signal.aborted)return;
        if(v.draftId!==saved.id){setError("草稿已更新，请重新打开。");return;}
        setRules(v);
        // Only the very same retained rule and target draft can supply a
        // starting point. A new rule is not an implicit category mapping.
        const previous=saved.localReview, options=state.options;
        if(previous&&options&&previous.rule.id===v.rule.id&&previous.rule.hash===v.rule.hash&&previous.input.sourceSKU===options.sourceSKU){
          const i=previous.input;
          setForm({identifierType:i.identifier.productIdType,identifier:i.identifier.productId,condition:i.condition,
            price:i.price,weight:i.shippingWeight,image:options.images.some(a=>a.id===i.mainImageId)?i.mainImageId:"",
            values:{...i.values},english:false});
        }
      }catch(e){display(e,signal);}
    });
  }
  const sameDraft=(v:{draftId:string;revision:number})=>v.draftId===saved.id&&v.revision===saved.revision;
  function readCatalog(){
    setError("");setCatalog(undefined);setCategory("");
    request(async signal=>{
      try{
        const result=await readWalmartRuleCatalog(scope,item,store,signal);
        if(signal.aborted)return;
        if(!sameDraft(result)){setError("草稿已更新，请重新打开。");return;}
        setCatalog(result);
      }catch(e){display(e,signal);}
    });
  }
  async function finishRuleCapture(out:WalmartRuleCaptureState,signal:AbortSignal){
    if(signal.aborted)return;
    if(!sameDraft(out)){setError("查到的是另一版本；请重新打开原草稿。没有重送。");return;}
    if(out.state==="pending"){
      setRuleRequest(out.commandKey);setError("正在核对原请求。请查询结果，不会自动重读。");return;
    }
    setRuleRequest(undefined);
    if(out.state==="not_saved"){
      setError("已确认这次没有保存规则。可以重新读取本店类目；标题和描述仍在。");setCatalog(undefined);setCategory("");return;
    }
    const next=await readWalmartReviewOptions(scope,item,store,signal);
    if(signal.aborted)return;
    if(!sameDraft(next)){setError("草稿已更新，请重新打开。");return;}
    setState({options:next});setCatalog(undefined);setCategory("");setRule("");setRules(undefined);setChecked(undefined);
    setForm(empty);
    if(next.state!=="ready"||!out.rule||!next.rules.some(x=>x.id===out.rule?.id))return;
    setRule(out.rule.id);
    const fields=await readWalmartReviewFields(scope,item,store,out.rule.id,signal);
    if(signal.aborted)return;
    if(fields.draftId!==saved.id||fields.rule.hash!==out.rule.hash){setError("类目规则或草稿已变化，请重新核对。");return;}
    setRules(fields);
  }
  function attachRule(){
    if(!catalog||!sameDraft(catalog)||!category||ruleRequest||pending||busy)return;
    const key=crypto.randomUUID();
    setError("");setChecked(undefined);
    request(async signal=>{
      let out:WalmartRuleCaptureState;
      try{
        out=await captureWalmartRule(scope,item,store,{draftId:saved.id,expectedRevision:saved.revision,productType:category,version:catalog.version},key,signal);
      }catch(e){
        if(signal.aborted)return;
        if(uncertain(e)){setRuleRequest(key);setError("暂未确认规则是否保存，请先查询原请求。不会自动重读。");}
        else display(e,signal);
        return;
      }
      try{await finishRuleCapture(out,signal);}catch(e){display(e,signal);}
    });
  }
  function recoverRule(key:string){
    setError("");
    request(async signal=>{
      try{await finishRuleCapture(await readWalmartRuleCommand(scope,item,store,key,signal),signal);}
      catch(e){
        if(signal.aborted)return;
        if(privateDenied(e)){permissionLost();return;}
        if(e instanceof SupplyAPIError&&e.code==="UNSUPPORTED_WALMART_FIELDS"){display(e,signal);return;}
        setError("暂时未能查到原请求，请稍后再查。不会自动重读。");
      }
    });
  }
  function prepare(){
    const options=state.options;
    if(!rules||!options?.sourceSKU||pending||ruleRequest||busy)return;
    if(rules.fields.some(f=>!form.values[f.section+"."+f.name]?.trim())){
      setError("请填完类目必填项，再做本地检查。");return;
    }
    const check=walmartReviewInput.safeParse({draftId:saved.id,expectedRevision:saved.revision,ruleRecordId:rules.rule.id,sourceSKU:options.sourceSKU,
      identifier:{productIdType:form.identifierType,productId:form.identifier.trim()},condition:form.condition.trim(),price:form.price.trim(),
      shippingWeight:form.weight.trim(),mainImageId:form.image,values:Object.fromEntries(Object.entries(form.values).map(([k,v])=>[k,v.trim()])),
      englishConfirmed:form.english});
    if(!check.success){setError("请检查商品编号、价格和重量，并确认文案使用美国英语。");return;}
    setError("");setChecked(undefined);
    request(async signal=>{
      try{
        const out=await prepareWalmartReview(scope,item,store,check.data,signal);
        if(!signal.aborted)setChecked({...check.data,digest:out.digest});
      }catch(e){display(e,signal);}
    });
  }
  function confirm(a:Attempt){
    if(busy)return;
    setError("");setMayRetry(false);
    request(async signal=>{
      try{
        const result=await confirmWalmartReview(scope,item,store,a.input,a.key,signal);
        if(!signal.aborted)accepted(result);
      }catch(e){
        if(signal.aborted)return;
        if(uncertain(e)){
          setPending(a);
          setError("还不能确认这次审核是否已保存。请先查询；不会自动重送。");
        }else{
          setPending(undefined);setChecked(undefined);display(e,signal);
        }
      }
    });
  }
  function recover(a:Attempt){
    if(busy)return;
    setMayRetry(false);setError("");
    request(async signal=>{
      try{
        const result=await readWalmartDraft(scope,item,store,signal,a.key);
        if(signal.aborted)return;
        if(!result.draft?.localReview||!matchesWalmartReview(a.input,result.draft.localReview.input)){
          setError("查到的信息和本次审核不一致。请关闭后重新打开草稿，不要重送。");return;
        }
        accepted(result);
      }catch(e){
        if(signal.aborted)return;
        if(privateDenied(e)){permissionLost();return;}
        const missing=e instanceof SupplyAPIError&&e.status===404;
        setMayRetry(missing);
        setError(missing?"没有查到这次审核。可按原资料再试一次。":"暂时未能查到结果，请稍后再查。");
      }
    });
  }
  const options=state.options, disabled=busy||!!pending||!!ruleRequest;
  const values=checked?.values;
  return <section aria-labelledby="walmart-copy-review" aria-busy={busy} className="space-y-4 rounded-xl border bg-background p-4 sm:p-5">
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="space-y-1"><h4 ref={heading} id="walmart-copy-review" tabIndex={-1} className="font-semibold outline-none">补齐刊登资料</h4>
        <p className="text-sm text-muted-foreground">Walmart 美国站 · 美国英语 · 只做本地审核，不提交。</p></div>
      <Button variant="ghost" size="sm" onClick={cancel} disabled={busy}>返回草稿</Button>
    </div>
    {!options&&!state.error&&<p role="status" className="text-sm">正在读取已保存的规则和图片…</p>}
    {state.error&&<div role="alert" className="space-y-2 text-sm"><p>{state.error}</p><Button variant="outline" size="sm" onClick={()=>{setState({});setCheckNumber(c=>c+1);}}>重新读取</Button></div>}
    {options&&options.state!=="ready"&&<p role="status" className="rounded-lg bg-muted/50 p-3 text-sm leading-6">{options.state==="rules_unavailable"&&options.ruleCaptureAvailable?"这家店还没有可用的类目规则。读取后仍在这份草稿补资料，不用另建商品。":bindings[options.state]}</p>}
    {options?.ruleCaptureAvailable&&<div className="space-y-2 rounded-lg border p-3">
      <p className="text-sm">按本店的 Walmart 要求核对资料。只读取类目规则，不上传商品或图片。</p>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" disabled={disabled} onClick={readCatalog}>{catalog?"重新读取本店类目":"读取本店类目"}</Button>
        {ruleRequest&&<Button variant="outline" size="sm" disabled={busy} onClick={()=>recoverRule(ruleRequest)}>查询规则读取结果</Button>}
      </div>
      {catalog&&<label className="grid max-w-lg gap-2 text-sm">从本店读取的类目
        <Select value={category} disabled={disabled} onChange={e=>setCategory(e.target.value)}>
          <option value="">选择本商品的 Walmart 类目</option>
          {catalog.productTypes.map(p=><option key={p}>{p}</option>)}
        </Select>
      </label>}
      {catalog&&<Button variant="outline" size="sm" disabled={disabled||!category} onClick={attachRule}>读取规则并用于这份草稿</Button>}
    </div>}
    {options?.state==="ready"&&<>
      <label className="grid max-w-lg gap-2 text-sm font-medium">Walmart 商品类目
        <Select value={rule} disabled={disabled} onChange={e=>choose(e.target.value)}>
          <option value="">选择此店已保存规则的类目</option>
          {options.rules.map(r=><option key={r.id} value={r.id}>{r.productType}</option>)}
        </Select>
      </label>
      {rules&&<form className="space-y-4" onSubmit={e=>{e.preventDefault();prepare();}}>
        <p className="text-xs leading-5 text-muted-foreground">使用此店在 {sourceDate(rules.rule.observedAt)} 保存的类目规则（{rules.rule.version}），仅用于本地检查。规则超过 24 小时需重新核对。</p>
        <fieldset className="grid gap-3 sm:grid-cols-2" disabled={disabled}>
          <label className="grid gap-2 text-sm font-medium">商品编号类型
            <Select value={form.identifierType} onChange={e=>change({identifierType:e.target.value})} required>
              <option value="">选择编号类型</option>{["GTIN","UPC","EAN","ISBN","WPID"].map(v=><option key={v}>{v}</option>)}
            </Select>
          </label>
          <label className="grid gap-2 text-sm font-medium">商品编号
            <Input value={form.identifier} onChange={e=>change({identifier:e.target.value})} maxLength={128} required/>
          </label>
          <label className="grid gap-2 text-sm font-medium">商品状态（按类目规则填写）
            {rules.conditionChoices?.length?
              <Select value={form.condition} onChange={e=>change({condition:e.target.value})} required>
                <option value="">请选择</option>{rules.conditionChoices.map(v=><option key={v} value={v}>{v==="New"?"全新":v}</option>)}
              </Select>:<Input value={form.condition} onChange={e=>change({condition:e.target.value})} maxLength={128} required/>}
          </label>
          <label className="grid gap-2 text-sm font-medium">售价（美元）
            <Input inputMode="decimal" value={form.price} onChange={e=>change({price:e.target.value})} maxLength={24} required/>
          </label>
          <label className="grid gap-2 text-sm font-medium">发货重量（磅）
            <Input inputMode="decimal" value={form.weight} onChange={e=>change({weight:e.target.value})} maxLength={24} required/>
          </label>
          <label className="grid gap-2 text-sm font-medium">已审核主图
            <Select value={form.image} onChange={e=>change({image:e.target.value})} required>
              <option value="">选择此商品的主图</option>
              {options.images.map((a,i)=><option key={a.id} value={a.id}>主图 {i+1}（{a.width}×{a.height}）</option>)}
            </Select>
          </label>
          {rules.fields.map(f=>{
            const key=f.section+"."+f.name,value=form.values[key]??"", choices=f.choices??(f.kind==="boolean"?["true","false"]:undefined);
            const update=(v:string)=>change({values:{...form.values,[key]:v}});
            return <label key={key} className="grid min-w-0 gap-2 break-words text-sm font-medium">{f.label}
              {choices?<Select value={value} onChange={e=>update(e.target.value)} required><option value="">请选择</option>
                {choices.map(v=><option key={v} value={v}>{f.kind==="boolean"?(v==="true"?"是":"否"):v}</option>)}</Select>:
                <Input inputMode={f.kind==="number"?"decimal":f.kind==="integer"?"numeric":"text"} value={value} onChange={e=>update(e.target.value)} maxLength={1024} required/>}
            </label>;
          })}
        </fieldset>
        <p className="break-words text-xs text-muted-foreground">沿用自有商品规格：{options.sourceSKU}。不沿用 Shopify 的价格、库存或分类。</p>
        <label className="flex items-start gap-2 text-sm"><input className="mt-1 size-4" type="checkbox" checked={form.english} disabled={disabled}
          onChange={e=>change({english:e.target.checked})}/>我已检查标题、描述及文案属性，使用美国英语。</label>
        {!checked&&<Button variant="outline" type="submit" disabled={disabled||!form.english}>{busy?"正在检查…":"本地校验"}</Button>}
      </form>}
    </>}
    {error&&<div role="alert" className="space-y-2 rounded-lg bg-muted/50 p-3 text-sm leading-6">
      <p>{error}</p>
      {pending&&<div className="flex flex-wrap gap-2"><Button variant="outline" size="sm" disabled={busy} onClick={()=>recover(pending)}>查询本地审核结果</Button>
        {mayRetry&&<Button variant="outline" size="sm" disabled={busy} onClick={()=>confirm(pending)}>按原资料再试</Button>}</div>}
    </div>}
    {checked&&rules&&!pending&&!ruleRequest&&<div className="space-y-3 rounded-lg bg-muted/40 p-4">
      <p role="status" className="text-sm font-medium">本地校验通过 · 尚未确认</p>
      <p className="break-words text-sm">{saved.content.title} · {rules.rule.productType} · US${checked.price} · {checked.shippingWeight} 磅</p>
      <p className="break-words text-sm">{checked.identifier.productIdType} {checked.identifier.productId} · {checked.condition==="New"?"全新":checked.condition}</p>
      {values&&Object.keys(values).length>0&&<dl className="grid gap-x-4 gap-y-1 break-words text-sm sm:grid-cols-2">
        {rules.fields.map(f=><div key={f.section+"."+f.name}><dt className="text-muted-foreground">{f.label}</dt><dd>{values[f.section+"."+f.name]}</dd></div>)}</dl>}
      <p className="text-sm text-muted-foreground">确认后只保存此版审核记录，不代表 Walmart 已验过。</p>
      <Button onClick={()=>confirm({key:crypto.randomUUID(),input:checked})} disabled={busy}>{busy?"正在确认…":"确认本地审核"}</Button>
    </div>}
  </section>;
}
