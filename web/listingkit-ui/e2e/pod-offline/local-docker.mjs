import {existsSync,mkdirSync,realpathSync} from "node:fs";
import {join} from "node:path";
import {randomBytes} from "node:crypto";

const pipe="npipe:////./pipe/dockerDesktopLinuxEngine";
const image="postgres:17.2-alpine";
const label="shuomi.pod.offline.run";
const roles=new Set(["issue398_owner/pod_prep_fixture","pod_formal_owner/pod_formal_fixture"]);

export function rejectDockerOverrides(env){
 for(const [name,v] of Object.entries(env))if(/^DOCKER_(HOST|CONTEXT|CONFIG|TLS|TLS_VERIFY|CERT_PATH|API_VERSION)$/i.test(name)&&v)throw Error("Docker overrides not accepted by the offline fixture");
}

export function localDocker({tmp,env,exec,delay,workdir}){
 const root=env.ProgramFiles??env.PROGRAMFILES;
 const local=env.LOCALAPPDATA??env.LocalAppData;
 const known=[root&&join(root,"Docker","Docker","resources","bin","docker.exe"),local&&join(local,"Programs","DockerDesktop","resources","bin","docker.exe")].filter(p=>p&&existsSync(p));
 if(!known.length)throw Error("a local Docker Desktop CLI is not installed");
 const cli=realpathSync(known[0]);
 const dockerConfig=join(tmp,"docker-config");
 mkdirSync(dockerConfig,{recursive:true});
 const command=(args,extra={})=>exec(cli,["--config",dockerConfig,"--host",pipe,...args],workdir,{...env,...extra},true);
 const info=command(["info","--format","{{.OSType}}/{{.OperatingSystem}}"]);
 if(info!=="linux/Docker Desktop")throw Error("required local Docker Desktop Linux endpoint unavailable");
 const runID=randomBytes(12).toString("hex");
 let id,name;
 function owned(){
  if(!id||!name)return null;
  const raw=command(["inspect","--type","container",id]);
  const a=JSON.parse(raw);
  const x=Array.isArray(a)&&a.length===1?a[0]:null;
  if(!x||x.Id!==id||x.Name!=="/"+name||x.Config?.Labels?.[label]!==runID||x.Config?.Image!==image)
   throw Error("refusing an unexpected Docker container");
  return x;
 }
 async function start(user,database){
  if(id||!roles.has(user+"/"+database))throw Error("unexpected disposable database scope");
  const pass=randomBytes(32).toString("hex");
  name="shuomi-pod-local-"+randomBytes(8).toString("hex");
  const value=command(["run","--pull=never","--rm","-d","--name",name,"--label",label+"="+runID,
   "-e","POSTGRES_PASSWORD","-e","POSTGRES_USER="+user,"-e","POSTGRES_DB="+database,"-p","127.0.0.1::5432",image],{POSTGRES_PASSWORD:pass});
  if(!/^[0-9a-f]{64}$/.test(value))throw Error("local Docker returned no exact container ID");
  id=value;
  const x=owned(),ports=x.NetworkSettings?.Ports;
  const entry=ports?.["5432/tcp"];
  if(!x.State?.Running||!ports||Object.keys(ports).length!==1||!Array.isArray(entry)||entry.length!==1||
   entry[0].HostIp!=="127.0.0.1"||!/^[1-9][0-9]{0,4}$/.test(entry[0].HostPort)||
   Number(entry[0].HostPort)>65535)throw Error("fixture PostgreSQL has no verified exclusive IPv4 loopback mapping");
  for(let i=0;i<30;i++){
   try{command(["exec",id,"pg_isready","-h","127.0.0.1","-U",user,"-d",database]);break}
   catch{if(i===29)throw Error("loopback PostgreSQL did not become ready");await delay(200)}
  }
  return "postgresql://"+user+":"+pass+"@127.0.0.1:"+entry[0].HostPort+"/"+database+"?sslmode=disable";
 }
 function stop(){
  if(!id)return;
  if(owned()?.State?.Running)command(["stop",id]);
  id=undefined;name=undefined;
 }
 return {start,stop};
}
