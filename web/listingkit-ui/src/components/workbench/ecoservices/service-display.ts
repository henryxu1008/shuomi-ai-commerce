export const categories=[{id:"COMPANY_REGISTRATION",name:"公司注册",group:"enterprise"},{id:"TRADEMARK_REGISTRATION",name:"商标注册",group:"enterprise"},{id:"STORE_OPENING",name:"店铺开通",group:"shop"},{id:"STORE_OPERATION",name:"店铺代运营",group:"shop"}] as const;
export function yuan(minor:string){const v=BigInt(minor);return "¥"+(v/BigInt(100)).toString()+"."+(v%BigInt(100)).toString().padStart(2,"0")}
