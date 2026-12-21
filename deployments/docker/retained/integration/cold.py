"""Drive the same PairChange against a nested same-version Docker daemon."""
import argparse
import http.client
import io
import json
from pathlib import Path
import re
import secrets
import subprocess
import sys
import os
import shutil
import tempfile
import time
from urllib.parse import quote, urlencode

ROOT=Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT.parent))
from version_pair import PairChange, ROLES, OFF, ON, MissingContainer, normalized_mounts, require, read

DEST="/opt/retained"
PREFIX=DEST+"/entry"
TAGS="io.shuomi.retained.fixture"
SLEEP = 'trap "exit 0" TERM INT; sleep infinity & wait "$!"'
OUTER_LABEL="io.shuomi.fixture=retained-version-switch"
DID="unix:///arena/daemon.sock"
NAMES={"current-application":"fixture-backend","listingkit-ui":"fixture-ui"}

def host(*args,raw=None,check=True,timeout=60):
    p=subprocess.run(["docker","--context",CONTEXT,*args],input=raw,capture_output=True,timeout=timeout)
    if p.returncode and check:
        msg=p.stderr.decode(errors="replace").strip().splitlines() or ["unknown command error"]
        raise RuntimeError("Isolated command failed: "+" | ".join(msg[:3])[:480])
    return p

class BytesSocket:
    def __init__(self,data):
        self.data=data
    def makefile(self,*args,**kwargs):
        return io.BytesIO(self.data)

class Lab:
    def __init__(self, inputs):
        self.inputs=inputs
        self.token=secrets.token_hex(6)
        self.name="shuomi-retained-fixture-"+self.token
        self.outer=None
        self.docker_id=None

    def create(self):
        host_id=host("info","--format","{{.ID}}").stdout.decode().strip()
        self.host_id=host_id
        self.version=host("version","--format","{{.Server.Version}}/{{.Server.GitCommit}}").stdout.decode().strip()
        p=host("run","-d","--rm","--pull","never","--name",self.name,"--label",OUTER_LABEL,
               "--network","none","--privileged","--cgroupns","private","--no-healthcheck",
               "--mount",f"type=bind,src={self.inputs.stage},dst=/fixture,readonly",
               "--entrypoint","/bin/sh",self.inputs.base,"-ec",SLEEP)
        self.outer=p.stdout.decode().strip()
        require(re.fullmatch("[0-9a-f]{64}",self.outer),"Unexpected outer fixture container identity")
        self.verify_outer()
        self.exec("sh","-ec", "mkdir -p /arena/bin /arena/data /arena/run /arena/startup; "+
                  "cp /fixture/bin/* /arena/bin/; "+
                  "cp /fixture/retained-entry /arena/startup/entry; cp /fixture/policy.json /arena/startup/policy.json; cp /fixture/server /fixture/bridge /arena/; "+
                  "cp /arena/server /arena/startup/server; "+
                  "chmod 755 /arena/bin/* /arena/startup/entry /arena/startup/server /arena/server /arena/bridge")
        self.start_daemon()
        self.cli("image","load","--input","/fixture/fixture-image.tar",timeout=120)
        c=json.loads(self.cli("image","inspect",self.inputs.fixture_image))[0]
        require(re.fullmatch(r"sha256:[0-9a-f]{64}",c["Id"]),"Fixture image did not load into the isolated daemon")
        self.fixture_image=c["Id"]

    def verify_outer(self):
        c=json.loads(host("inspect",self.outer).stdout)[0]
        mounts=normalized_mounts(c["Mounts"])
        intended=normalized_mounts([{"Destination":"/fixture","Source":str(self.inputs.stage),"Type":"bind","RW":False}])
        mounted=mounts.get("/fixture",{})
        require(c["Id"]==self.outer and c["Name"]=="/"+self.name and c["Image"]==self.inputs.base and
                c["Config"]["Labels"].get("io.shuomi.fixture")=="retained-version-switch" and
                c["HostConfig"]["NetworkMode"]=="none" and c["HostConfig"]["CgroupnsMode"]=="private" and
                set(mounts)=={"/fixture"} and all(mounted.get(k)==v for k,v in intended["/fixture"].items()) and not c["HostConfig"]["PortBindings"] and
                c["HostConfig"].get("PidMode")!="host" and c["HostConfig"].get("IpcMode")!="host",
                "Outer fixture is not isolated")

    def exec(self,*args,raw=None,check=True,timeout=60):
        self.verify_outer()
        return host("exec","-i",self.outer,*args,raw=raw,check=check,timeout=timeout)

    def cli(self,*args,timeout=60):
        return self.exec("/arena/bin/docker","--host",DID,*args,timeout=timeout).stdout.decode().strip()

    def start_daemon(self):
        host("exec","-d",self.outer,"/bin/sh","/fixture/daemon.sh")
        for _ in range(50):
            probe=self.exec("/arena/bin/docker","--host",DID,"info","--format","{{.ID}}|{{json .Labels}}",check=False)
            if probe.returncode==0:
                docker_id,labels=probe.stdout.decode().strip().split("|",1)
                require(docker_id and docker_id!=self.host_id and
                        (self.docker_id is None or docker_id==self.docker_id) and
                        "io.shuomi.retained.isolated=version-switch" in json.loads(labels),
                        "This daemon is not the same isolated fixture identity")
                self.docker_id=docker_id
                require(self.cli("version","--format","{{.Server.Version}}/{{.Server.GitCommit}}")==self.version,
                        "Isolated daemon version differs")
                return
            time.sleep(1)
        raise RuntimeError("Isolated daemon did not become ready")

    def stop_daemon(self):
        self.assert_engine()
        self.exec("sh","-ec",'p=$(cat /arena/dockerd.pid); test "$(readlink /proc/$p/exe)" = /arena/bin/dockerd; kill -TERM "$p"')
        for _ in range(40):
            if self.exec("sh","-ec",'test -f /arena/dockerd.pid && kill -0 "$(cat /arena/dockerd.pid)"',check=False).returncode:
                return
            time.sleep(1)
        raise RuntimeError("Isolated daemon did not shut down")

    def assert_engine(self):
        self.verify_outer()
        require(self.cli("info","--format","{{.ID}}")==self.docker_id and self.docker_id!=self.host_id,
                "Inner Engine identity changed")

    def request(self,method,path,value=None):
        raw=json.dumps(value).encode() if value is not None else b""
        request=(f"{method} {path} HTTP/1.1\r\nHost: isolated-docker.invalid\r\n"
                 f"Content-Type: application/json\r\nContent-Length: {len(raw)}\r\nConnection: close\r\n\r\n").encode()+raw
        response=self.exec("/arena/bridge",raw=request).stdout
        msg=http.client.HTTPResponse(BytesSocket(response))
        msg.begin()
        data=msg.read()
        if msg.status==404:
            raise MissingContainer("Missing isolated Docker object")
        if not 200<=msg.status<300:
            raise RuntimeError("Isolated Docker HTTP "+str(msg.status)+": "+data.decode(errors="replace")[:250])
        return json.loads(data) if data else None

    def close(self):
        if self.outer:
            self.verify_outer()
            host("stop","-t","15",self.outer,timeout=30)


class FixtureEngine:
    def __init__(self,lab,holder):
        self.lab=lab
        self.holder=holder

    def allow_name(self,name):
        require(re.fullmatch(r"fixture-(?:backend|ui)(?:-(?:next|before|failed)-[0-9a-f]{16})?",name),
                "Only named fixture targets can be mutated")

    def inspect_container(self,id):
        c=self.lab.request("GET","/containers/"+quote(id,safe="")+"/json")
        self.allow_name(c["Name"].removeprefix("/"))
        require(c["Config"]["Labels"].get(TAGS)==self.lab.token and
                c["HostConfig"]["NetworkMode"]=="container:"+self.holder,
                "Container is outside the nested release fixture")
        return c

    def write(self,cid,endpoint,body=None,query=None):
        self.lab.assert_engine()
        c=self.inspect_container(cid)
        return self.lab.request("POST","/containers/"+c["Id"]+"/"+endpoint+("?" + urlencode(query) if query else ""),body)

    def create_container_from_config(self,config,name):
        self.allow_name(name)
        self.lab.assert_engine()
        require(config["Labels"].get(TAGS)==self.lab.token and
                config["HostConfig"]["NetworkMode"]=="container:"+self.holder and
                config["HostConfig"]["RestartPolicy"]==OFF and not config["HostConfig"]["Privileged"],
                "Unsafe creation request in fixture")
        return self.lab.request("POST","/containers/create?"+urlencode({"name":name}),config)

    def update_container(self,cid,restart_policy):
        return self.write(cid,"update",{"RestartPolicy":restart_policy})
    def start(self,cid):
        return self.write(cid,"start")
    def stop(self,cid,timeout):
        return self.write(cid,"stop",query={"t":timeout})
    def rename(self,cid,name):
        self.allow_name(name)
        return self.write(cid,"rename",query={"name":name})

class Checks:
    def __init__(self,lab,engine,deny_rollback=False):
        self.lab=lab
        self.engine=engine
        self.deny_rollback=deny_rollback

    def before_stage(self,old,root):
        self.lab.assert_engine()
        check_live(self.lab,self.engine,{s:old[s]["Id"] for s in ROLES})

    def before_stop(self,old):
        self.lab.assert_engine()

    def before_start(self,role):
        self.lab.assert_engine()
        if role=="listingkit-ui":
            state=self.engine.inspect_container(NAMES["current-application"])["State"]
            require(state["Running"] and state.get("Health",{}).get("Status")=="healthy",
                    "Frontend was allowed to start ahead of a healthy backend")

    def wait(self,role,cid):
        for _ in range(24):
            status=self.engine.inspect_container(cid)["State"].get("Health",{}).get("Status")
            if status=="healthy":
                return
            time.sleep(.6)
        raise RuntimeError(f"Unhealthy fixture container: {role} (last health: {status})")

    def verify(self,plan):
        for s in ROLES:
            require(self.engine.inspect_container(NAMES[s])["Id"]==plan["services"][s]["candidate"]["id"],
                    "Live test candidate does not match journal")

    def completion(self,plan):
        return {"fixture":self.lab.token,"active":{s:plan["services"][s]["armed"] for s in ROLES}}

    def rollback_admission(self,plan,candidates):
        self.lab.assert_engine()
        if self.deny_rollback:
            raise RuntimeError("Simulated unfinished workflow blocks rollback")

    def verify_rollback(self,plan):
        check_live(self.lab,self.engine,{s:plan["services"][s]["old"]["id"] for s in ROLES})


def leave_marker(lab,image_marker):
    lab.exec("sh","-ec","printf %s \"$1\" >/arena/marker","fixture",image_marker)
    builder=lab.cli("create","--name","fixture-image-"+image_marker,"--network","none",lab.fixture_image,"true")
    lab.cli("cp","/arena/marker",builder+":/release-marker")
    actual=lab.cli("commit","--change","LABEL fixture.version="+image_marker,builder)
    require(re.fullmatch("sha256:[0-9a-f]{64}",actual),"Expected a local synthetic image ID")
    lab.cli("rm",builder)
    return actual


def check_live(lab,engine,expected):
    for s in ROLES:
        c=engine.inspect_container(NAMES[s])
        require(c["Id"]==expected[s] and c["State"]["Health"]["Status"]=="healthy",
                "The isolated active pair has an unexpected identity or health")
        require(lab.cli("exec",c["Id"],"cat","/retained-data/record")=="retained fixture data",
                "The fixture data was not preserved across the image change")


def inactive(lab,engine,directory):
    plan=read(directory/"plan.json")
    for s in ROLES:
        archived=engine.inspect_container(plan["services"][s]["old"]["id"])
        require(not archived["State"]["Running"] and archived["HostConfig"]["RestartPolicy"]==OFF,
                "A parked old fixture container started or has an auto-start policy")


def fixture(lab,out):
    holder=lab.cli("run","-d","--pull","never","--name","fixture-holder","--network","none",
                   "--restart","unless-stopped","--label",TAGS+"="+lab.token,
                   "--mount","type=volume,src=fixture-data,dst=/data",lab.fixture_image,"sh","-ec",SLEEP)
    lab.cli("exec",holder,"sh","-ec","printf '%s' 'retained fixture data' >/data/record")
    upstream=lab.cli("run","-d","--pull","never","--name","fixture-upstream","--network","container:"+holder,
                     "--restart","unless-stopped","--label",TAGS+"="+lab.token,
                     "--mount","type=bind,src=/arena/server,dst=/server,readonly","--entrypoint","/server",lab.fixture_image)
    lab.cli("exec",upstream,"touch","/tmp/allow")
    engine=FixtureEngine(lab,holder)
    original_image=leave_marker(lab,"v1")
    next_image=leave_marker(lab,"v2")
    require(original_image!=next_image,"Fixture target image did not change")
    original={}
    for s in ROLES:
        health="test -s /tmp/business-started"
        profile="backend"
        business="exec " + DEST + "/server backend"
        if s=="listingkit-ui":
            profile="frontend"
            business=SLEEP
            health+=" && { test ! -f /retained-data/reject-v2 || grep -qx v1 /tmp/business-started; }"
        original[s]=lab.cli("run","-d","--name",NAMES[s],"--pull","never","--network","container:"+holder,
                            "--label",TAGS+"="+lab.token,"--restart","unless-stopped",
                            "--health-cmd",health,"--health-interval","1s",
                            "--health-timeout","1s","--health-retries","2",
                            "--mount","type=bind,src=/arena/startup,dst="+DEST+",readonly",
                            "--mount","type=volume,src=fixture-data,dst=/retained-data,readonly",
                            "--entrypoint",PREFIX,original_image,"-config",DEST+"/policy.json","-profile",profile,"--","/bin/sh","-ec",
                            "cat /release-marker > /tmp/business-started; "+business)
        Checks(lab,engine).wait(s,original[s])
    target={s:{"id":next_image,"labels":{"fixture.version":"v2"}} for s in ROLES}

    def approved():
        return {role:engine.inspect_container(original[role]) for role in ROLES}

    lab.cli("exec",holder,"touch","/data/reject-v2")
    checks=Checks(lab,engine)
    bad=PairChange(engine,out/"health-failure",NAMES,checks)
    try:
        bad.apply({"fixture":lab.token},target,approved())
        raise AssertionError("Expected failed health simulation")
    except RuntimeError as error:
        require(str(error)=="Unhealthy fixture container: listingkit-ui (last health: unhealthy)",str(error))
    require(read(bad.file)["phase"]=="rolled-back","Failed candidate did not complete rollback")
    check_live(lab,engine,original)
    for slot in read(bad.file)["services"].values():
        require(engine.inspect_container(slot["candidate"]["id"])["HostConfig"]["RestartPolicy"]==OFF,
                "Failed candidate retained auto-start")
    print("Health check failure restored the exact original pair and disabled both failed candidates.",flush=True)

    checks=Checks(lab,engine,deny_rollback=True)
    blocked=PairChange(engine,out/"unknown-work",NAMES,checks)
    try:
        blocked.apply({"fixture":lab.token},target,approved())
        raise AssertionError("Expected the failed workload admission")
    except RuntimeError as error:
        require("unfinished workflow" in str(error),str(error))
    plan=read(blocked.file)
    require(plan["phase"]=="starting","The unknown-activity failure mutated the rollback phase")
    for s,slot in plan["services"].items():
        c=engine.inspect_container(NAMES[s])
        require(c["Id"]==slot["candidate"]["id"] and c["State"]["Running"] and c["HostConfig"]["RestartPolicy"]==OFF,
                "Unsafe auto-rollback or unexpected arming")
    checks.deny_rollback=False
    blocked.recover()
    check_live(lab,engine,original)
    print("Unverified active work blocked automatic rollback. Verified recovery led to the original pair.",flush=True)

    lab.cli("exec",holder,"rm","/data/reject-v2")
    checks=Checks(lab,engine)
    final=PairChange(engine,out/"upgrade",NAMES,checks)
    finished=final.apply({"fixture":lab.token},target,approved())
    live={s:finished["services"][s]["armed"]["id"] for s in ROLES}
    check_live(lab,engine,live)
    inactive(lab,engine,final.root)
    for s in ROLES:
        require(lab.cli("exec",live[s],"cat","/tmp/business-started")=="v2","New container did not run its new image")
        lab.cli("exec",live[s],"rm","/tmp/business-started")
    lab.cli("exec",upstream,"rm","/tmp/allow")
    lab.cli("exec",holder,"touch","/data/hold-backend-readiness")

    lab.stop_daemon()
    lab.start_daemon()
    for _ in range(23):
        if all(engine.inspect_container(id)["State"]["Running"] for id in live.values()):
            break
        time.sleep(1)
    require(lab.cli("inspect","--format","{{.State.Running}}",holder,upstream)=="true\ntrue",
            "Engine did not restore the shared network holder and upstream")
    inactive(lab,engine,final.root)
    for s in ROLES:
        c=engine.inspect_container(live[s])
        require(c["State"]["Running"] and not c["State"]["Restarting"] and
                c["HostConfig"]["RestartPolicy"]==ON,"The new active service did not auto-start")
        require(c["State"].get("Health",{}).get("Status")!="healthy",
                "A new business process bypassed the startup health gate")
        lab.cli("exec",live[s],"test","!","-e","/tmp/business-started")
    lab.cli("exec",upstream,"touch","/tmp/allow")
    checks.wait("current-application",live["current-application"])
    require(lab.cli("exec",live["listingkit-ui"],"sh","-ec",
                    "test ! -e /tmp/business-started && printf waiting")=="waiting",
            "Frontend did not wait for the backend readiness endpoint")
    lab.cli("exec",holder,"rm","/data/hold-backend-readiness")
    for s in ROLES:
        checks.wait(s,live[s])
        require(lab.cli("exec",live[s],"cat","/tmp/business-started")=="v2","Upgrade marker was lost on cold start")
    check_live(lab,engine,live)
    inactive(lab,engine,final.root)
    for run in ("health-failure","unknown-work"):
        for slot in read(out/run/"plan.json")["services"].values():
            c=engine.inspect_container(slot["candidate"]["id"])
            require(not c["State"]["Running"] and c["HostConfig"]["RestartPolicy"]==OFF,
                    "Cold restart started a failed candidate")
    print("Same-version cold restart inherited the gate and volume, recovered only v2, kept original and failed containers stopped.",flush=True)


def identify_image(ref, reject_volumes=False):
    meta=json.loads(host("image","inspect",ref).stdout)[0]
    cid=meta["Id"]
    require(re.fullmatch("sha256:[0-9a-f]{64}",cid) and meta["Os"]=="linux" and meta["Architecture"]=="amd64",
            "Fixture images must already exist locally for Linux amd64")
    require(not reject_volumes or not meta["Config"].get("Volumes"),"Outer fixture image declares unmanaged volumes")
    return cid


def prepare_inputs(args,stage):
    # Read exactly the maintained nested Engine tool set. Do not expose its
    # host source directory, socket, credentials or other files to the fixture.
    stage.joinpath("bin").mkdir()
    for tool in ("dockerd","containerd","containerd-shim-runc-v2","runc","docker-init","docker-proxy","docker"):
        source=args.engine_tools/tool
        require(source.is_file() and not source.is_symlink(),f"Local isolated Engine tool unavailable: {tool}")
        shutil.copyfile(source,stage/"bin"/tool)
    for f in ("daemon.sh","policy.json"):
        shutil.copyfile(ROOT/f,stage/f)
    env={**os.environ,"GOOS":"linux","GOARCH":"amd64","CGO_ENABLED":"0","GOPROXY":"off"}
    repo=ROOT.parents[3]
    for name,package in (
        ("retained-entry","./deployments/docker/retained/entry"),
        ("bridge","./deployments/docker/retained/integration/bridge"),
        ("server","./deployments/docker/retained/integration/server"),
    ):
        subprocess.run(["go","build","-mod=readonly","-trimpath","-o",str(stage/name),package],
                       env=env,cwd=repo,check=True,timeout=180)
    args.base=identify_image(args.engine_image,reject_volumes=True)
    identify_image(args.fixture_image)
    host("image","save","--output",str(stage/"fixture-image.tar"),args.fixture_image,timeout=120)
    args.stage=stage


def main():
    parser=argparse.ArgumentParser(description="Run real retained version switches in a private nested Engine.")
    parser.add_argument("--context",required=True)
    parser.add_argument("--engine-tools",required=True,type=Path)
    parser.add_argument("--engine-image",required=True,help="Cached Linux glibc image for the isolated daemon")
    parser.add_argument("--fixture-image",required=True,help="Cached Linux image with /bin/sh (Alpine works)")
    parser.add_argument("--evidence",required=True,type=Path,help="New output directory for simulated release receipts")
    args=parser.parse_args()
    require(re.fullmatch("[A-Za-z0-9._-]+",args.context),"Invalid local Docker context name")
    global CONTEXT
    CONTEXT=args.context
    contexts=json.loads(host("context","inspect",CONTEXT).stdout)
    endpoint=contexts[0]["Endpoints"]["docker"]["Host"]
    require(endpoint.startswith("unix:///") or endpoint=="npipe:////./pipe/dockerDesktopLinuxEngine",
            "Use an explicitly selected local Docker Unix socket or Windows Desktop Linux pipe")
    args.evidence.mkdir()
    with tempfile.TemporaryDirectory(prefix="retained-fixture-") as temp:
        prepare_inputs(args,Path(temp))
        lab=Lab(args)
        try:
            lab.create()
            fixture(lab,args.evidence)
        finally:
            lab.close()
    print("Isolated version-switch evidence:",args.evidence,flush=True)


if __name__=="__main__":
    main()
