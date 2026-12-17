// Loaded only into the disposable Next process and its compiler workers.
const net=require("node:net");
const allow=new Set(["127.0.0.1","::ffff:127.0.0.1","::1","localhost"]);
const connect=net.Socket.prototype.connect;
net.Socket.prototype.connect=function(...args){
 const first=Array.isArray(args[0])?args[0][0]:args[0];
 const host=typeof first==="object"?first?.host:
   typeof first==="number"&&typeof args[1]==="string"?args[1]:undefined;
 if(host&&!allow.has(host))throw new Error("isolated preview denied non-loopback transport");
 return connect.apply(this,args);
};
const originalFetch=globalThis.fetch;
globalThis.fetch=(resource,init)=>{
 const href=typeof resource==="string"?resource:resource instanceof URL?resource.href:resource.url;
 const origin=new URL(href).origin;
 if(origin!==process.env.LISTINGKIT_PUBLIC_BASE_URL&&origin!==process.env.POD_PREVIEW_GO_ORIGIN){
  return Promise.reject(new Error("isolated preview denied outbound fetch"));
 }
 return originalFetch(resource,init);
};
