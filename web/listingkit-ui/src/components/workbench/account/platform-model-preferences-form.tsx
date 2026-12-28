"use client";
import {useId,useLayoutEffect,useState} from "react";
import {Braces,Crosshair,RotateCcw,ScanEye,Wrench} from "lucide-react";
import {Button} from "@/components/ui/button";
import type {PlatformModelSettings} from "@/lib/contracts/platform-model-settings-draft";
import css from "./platform-provider-detail.module.css";

const caps=[["tools","工具调用",Wrench],["vision","视觉输入",ScanEye],["json","JSON 输出",Braces],["reason","推理",Crosshair]] as const;
const modes=[[undefined,"自动"],["allow","支持"],["deny","不支持"]] as const;
type View={originVersion:string;revision:string;settings:PlatformModelSettings};
type Edit={revision:string;originVersion:string;value:PlatformModelSettings;manual:boolean;length:string};
type Props={onEditingChange?:(editing:boolean)=>void;view?:View;busy?:boolean;pending?:boolean;error?:string;save?:(v:PlatformModelSettings)=>Promise<void>;recover?:()=>Promise<void>;refresh?:()=>Promise<void>;canStopWaiting?:boolean;stopWaiting?:()=>Promise<void>;model:string;unavailable?:string};
const eq=(a:PlatformModelSettings,b:PlatformModelSettings)=>caps.every(([k])=>a[k]===b[k])&&a.contextWindow===b.contextWindow&&a.effort===b.effort;
export function PreferencesForm({onEditingChange,view,busy,pending,error,save,recover,refresh,canStopWaiting,stopWaiting,unavailable}:Props){
 const id=useId(),[edit,setEdit]=useState<Edit>(),[result,setResult]=useState("");
 const initial:Edit={revision:view?.revision??"",originVersion:view?.originVersion??"",value:view?.settings??{},length:String(view?.settings.contextWindow??""),manual:view?.settings.contextWindow!==undefined};
 const current=edit??initial,values=current.value;
 const stale=!!edit&&(!view||edit.originVersion!==view.originVersion||edit.revision!==view.revision);
 const disabled=!!unavailable||!view||busy||pending||stale;
 const v={...values};
 if(current.manual)v.contextWindow=Number(current.length);else delete v.contextWindow;
 const invalid=current.manual&&(!/^[1-9][0-9]{0,11}$/.test(current.length));
 const changed=!!view&&!eq(v,view.settings);
 const editing=!!pending||!!edit&&(changed||invalid||stale);
 useLayoutEffect(()=>{
  if(!editing||!onEditingChange)return;
  onEditingChange(true);
  return ()=>onEditingChange(false);
 },[editing,onEditingChange]);
 function revise(p:Partial<Edit>){if(disabled)return;setResult("");setEdit({...current,...p});}
 function patch(key:typeof caps[number][0],value:undefined|"allow"|"deny"){
   const copy={...values};if(value)copy[key]=value;else delete copy[key];if(key==="reason"&&value==="deny")delete copy.effort;revise({value:copy});
 }
 const voidFailure=()=>{};
 return <section aria-label="型号能力配置草稿" className={css.prefSection}>
  <div className={css.capArea}><div className={css.capHead}><h3>模型能力</h3><button type="button" className={css.reset} disabled={disabled||(!current.manual&&eq(values,{}))} onClick={()=>revise({value:{},length:"",manual:false})}><RotateCcw size={14} aria-hidden/>恢复自动</button></div>
  <p className={css.caption}>自动参考提供方资料。手动标注仅存为草稿，不会改变调用。</p>
  <div className={css.grid}>{caps.map(([key,label,Icon])=><div key={key} className={css.capRow}><span id={id+key}><Icon size={15} aria-hidden/>{label}</span>
   <div className={css.segments} role="group" aria-labelledby={id+key}>{modes.map(([mode,label])=><button key={label} type="button" disabled={disabled} aria-pressed={values[key]===mode} onClick={()=>patch(key,mode)}>{label}</button>)}</div></div>)}
   <div className={css.field}><label htmlFor={id+"length-mode"}>上下文长度 <small>tokens</small></label><select id={id+"length-mode"} disabled={disabled} value={current.manual?"manual":"auto"} onChange={e=>revise({manual:e.target.value==="manual"})}><option value="auto">提供方默认</option><option value="manual">手动填写</option></select>
   {current.manual&&<><input aria-label="上下文长度数值" inputMode="numeric" maxLength={12} value={current.length} disabled={disabled} onChange={e=>revise({length:e.target.value})} aria-invalid={invalid}/>{invalid&&<small>请输入最多 12 位的正整数。</small>}</>}</div>
   <div className={css.field}><label htmlFor={id+"effort"}>推理强度</label><select id={id+"effort"} disabled={disabled||values.reason==="deny"} value={values.effort??""} onChange={e=>{const value={...values};if(e.target.value)value.effort=e.target.value as PlatformModelSettings["effort"];else delete value.effort;revise({value})}}><option value="">{values.reason==="deny"?"不适用":"提供方默认"}</option><option value="low">低</option><option value="medium">中</option><option value="high">高</option></select></div>
  </div></div>
  <div className={css.saveRow}><div aria-live="polite"><p>{unavailable||error||(stale?"登记或设置已变化，请重新读取。":pending?"上次保存结果待确认；只查询原回执。":!view?"正在读取当前型号的配置…":changed?"配置尚未保存":result||(eq(view.settings,{})?"未保存草稿，当前显示自动":"已保存草稿，未应用到调用"))}</p>
   {stale&&<button type="button" onClick={()=>{setEdit(undefined);void refresh?.().catch(voidFailure)}}>放弃修改并重新读取</button>}
   {error&&!pending&&!stale&&refresh&&<button type="button" onClick={()=>void refresh().catch(voidFailure)}>重新读取</button>}
   {pending&&<><button type="button" disabled={busy} onClick={()=>void recover?.().then(()=>{setEdit(undefined);setResult("已查询原回执，以当前设置为准。")}).catch(voidFailure)}>查询原回执</button>{canStopWaiting&&<button type="button" disabled={busy} onClick={()=>void stopWaiting?.().then(()=>setEdit(undefined)).catch(voidFailure)}>停止等待并刷新</button>}</>}
   </div><Button type="button" disabled={disabled||!save||!changed||invalid} onClick={()=>void save?.(v).then(()=>{setEdit(undefined);setResult(eq(v,{})?"已恢复自动，此型号没有手动标注。":"已保存草稿，未应用到调用")}).catch(voidFailure)}>保存配置</Button></div>
 </section>;
}
