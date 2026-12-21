"""Transactional replacement of two retained Docker containers.

Image, tenant, and host admission belong to the caller. This module preserves the
verified launch contract and journals the Docker changes. The same transaction
runs against the live adapter and the isolated-daemon test adapter.
"""
from pathlib import Path
import json
import copy
import hashlib
import ntpath
import tempfile
from pathlib import PurePosixPath
import os
import re
import secrets
import subprocess


ROLLOUT_LABEL = "io.shuomi.retained.version-switch"
ROLES = ("current-application", "listingkit-ui")
HOST_FIELDS = ("NetworkMode", "SecurityOpt", "CapAdd", "CapDrop", "ReadonlyRootfs",
               "PortBindings", "UsernsMode", "PidMode", "IpcMode", "Devices",
               "DeviceRequests", "LogConfig", "AutoRemove", "Privileged")


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def read(path):
    return json.loads(path.read_bytes())


def durable(path, data):
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=path.parent, delete=False) as handle:
        json.dump(data, handle, indent=2)
        handle.write("\n")
        handle.flush()
        os.fsync(handle.fileno())
    os.replace(handle.name, path)
    if os.name != "nt":
        parent = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(parent)
        finally:
            os.close(parent)


OFF={"Name":"no","MaximumRetryCount":0}
ON={"Name":"unless-stopped","MaximumRetryCount":0}


class MissingContainer(RuntimeError):
    """The supplied Docker adapter found no container with an exact reference."""


def launch_hash(container, normalize=False):
    config={k: container[k] for k in ("Config","HostConfig","Mounts")}
    if normalize:
        config=copy.deepcopy(config)
        config["Config"]["Hostname"]=container["Id"][:12]
        config["HostConfig"]["OomKillDisable"]=False
    return hashlib.sha256(json.dumps(config,sort_keys=True,separators=(",",":"),ensure_ascii=False).encode()).hexdigest()


def normalized_mounts(mounts):
    normalized={}
    for mount in mounts:
        copy_of_mount=dict(mount)
        if mount["Type"] == "bind":
            source=mount["Source"]
            desktop=re.fullmatch(r"/run/desktop/mnt/host/([a-zA-Z])(/.+)",source)
            if desktop:
                source=desktop[1]+":"+desktop[2]
            if re.match(r"^[A-Za-z]:[/\\]",source):
                source=ntpath.normcase(ntpath.normpath(source))
            copy_of_mount["Source"]=source
        require(mount["Destination"] not in normalized,"Duplicate container mount destination")
        normalized[mount["Destination"]]=copy_of_mount
    return normalized


def expected_body(old, target, token):
    host=copy.deepcopy(old["HostConfig"])
    config=copy.deepcopy(old["Config"])
    require(not host.get("AutoRemove") and not host.get("Privileged"),"Retained service launch unsafe")
    require(re.fullmatch("sha256:[0-9a-f]{64}",target["id"]),"Target must be an exact local image ID")
    entry=PurePosixPath(old["Path"])
    mounted=normalized_mounts(old["Mounts"]).get(str(entry.parent),{})
    require(entry.is_absolute() and config.get("Entrypoint",[])[:1]==[str(entry)] and
            "--" in old["Args"] and mounted.get("Type")=="bind" and mounted.get("RW") is False,
            "Version change must inherit the retained startup executable and read-only directory")
    if host["NetworkMode"].startswith("container:"):
        for field in ("Hostname","Domainname","ExposedPorts"):
            config.pop(field,None)
    config["Image"]=target["id"]
    config["Labels"]={**config["Labels"],**{k:v for k,v in target["labels"].items()
                                             if not k.startswith("com.docker.compose.")},
                      ROLLOUT_LABEL:token}
    host["RestartPolicy"]=dict(OFF)
    config["HostConfig"]=host
    return config


def verify_live(before, now):
    require(now["Id"] == before["Id"] and now["Image"] == before["Image"] and
            now["State"]["Running"] and not now["State"]["Restarting"] and
            now["State"].get("Health", {}).get("Status") == "healthy" and
            now["State"]["StartedAt"] == before["State"]["StartedAt"] and
            launch_hash(now) == launch_hash(before),
            "The live container or its boot timestamp changed during preparation")


def assert_candidate(old, candidate, payload, restart=OFF):
    require(candidate["Image"] == payload["Image"] and candidate["Path"] == old["Path"] and
            candidate["Args"] == old["Args"], "Candidate changed its pinned image or startup command")
    for item in ("Entrypoint", "Cmd", "Env", "Healthcheck", "User", "WorkingDir", "Labels"):
        require(candidate["Config"].get(item) == payload.get(item), f"Candidate changed {item}")
    for item in HOST_FIELDS:
        require(candidate["HostConfig"].get(item) == old["HostConfig"].get(item),
                f"Candidate changed {item}")
    require(candidate["HostConfig"]["RestartPolicy"] == restart, "Unexpected candidate auto-start policy")
    require(normalized_mounts(old["Mounts"]) == normalized_mounts(candidate["Mounts"]),
            "Candidate changed the configuration, data or startup mounts")


def state_fact(container):
    return {"id": container["Id"], "image": container["Image"], "name": container["Name"],
            "startedAt": container["State"]["StartedAt"],
            "launch": launch_hash(container, normalize=True),
            "policy": container["HostConfig"]["RestartPolicy"]}


def policy_independent_launch(container):
    model = {**container, "HostConfig": {**container["HostConfig"], "RestartPolicy": OFF}}
    return launch_hash(model, normalize=True)


class PairChange:
    def __init__(self, engine, directory, names, callbacks):
        self.docker = engine
        self.root = Path(directory)
        self.file = self.root / "plan.json"
        self.names = names
        self.callbacks = callbacks

    def _phase(self, plan, phase):
        plan["phase"] = phase
        durable(self.file, plan)

    def _inspect(self, id_or_name):
        try:
            return self.docker.inspect_container(id_or_name)
        except MissingContainer:
            return None

    def _policy(self, cid, new):
        d = self.docker
        if d.inspect_container(cid)["HostConfig"]["RestartPolicy"] != new:
            response = d.update_container(cid, restart_policy=new)
            require(not response.get("Warnings"), "Docker reported a restart policy warning")
        require(d.inspect_container(cid)["HostConfig"]["RestartPolicy"] == new,
                "Docker restart policy failed to settle")

    def _stop(self, cid):
        c = self.docker.inspect_container(cid)
        require(c["HostConfig"]["RestartPolicy"] == OFF, "Refusing to stop an armed container")
        if c["State"]["Running"]:
            self.docker.stop(cid, timeout=12)
        require(not self.docker.inspect_container(cid)["State"]["Running"], "Container did not stop")

    def apply(self, source, targets, admitted):
        """Replace only these two services. The caller must hold the shared lock."""
        d = self.docker
        old = {s: d.inspect_container(self.names[s]) for s in ROLES}
        for service, container in old.items():
            verify_live(admitted[service], container)
            require(container["HostConfig"]["RestartPolicy"] == ON, "Unexpected live restart policy")

        self.root.mkdir(exist_ok=False)
        token = secrets.token_hex(8)
        plan = {"phase": "preparing", "token": token, "source": source,
                "services": {s: {"name": self.names[s], "old": state_fact(c), "target": targets[s]["id"],
                                 "oldContract": policy_independent_launch(c)} for s,c in old.items()}}
        self._phase(plan, "preparing")
        self.callbacks.before_stage(old, self.root)
        for s in ROLES:
            slot = plan["services"][s]
            slot.update(stage=slot["name"]+"-next-"+token, parked=slot["name"]+"-before-"+token,
                        failed=slot["name"]+"-failed-"+token)
        self._phase(plan, "staging")

        payloads = {s: expected_body(old[s], targets[s], token) for s in ROLES}
        for s in ROLES:
            slot = plan["services"][s]
            created = d.create_container_from_config(payloads[s], name=slot["stage"])
            require(not created.get("Warnings"), f"{s} candidate creation warning")
            entry = d.inspect_container(created["Id"])
            slot["candidate"] = state_fact(entry)
            slot["candidateContract"] = policy_independent_launch(entry)
            durable(self.file, plan)
            require(entry["Name"] == "/" + slot["stage"] and entry["State"]["Status"] == "created",
                    f"{s} candidate started before activation")
            assert_candidate(old[s], entry, payloads[s])

        self.callbacks.before_stop(old)
        for s in ROLES:
            verify_live(old[s], d.inspect_container(self.names[s]))

        self._phase(plan, "activating")
        try:
            # Disarm both original containers before stopping or renaming either one.
            for s in ROLES:
                self._policy(plan["services"][s]["old"]["id"], OFF)
            for s in reversed(ROLES):
                slot = plan["services"][s]
                self._stop(slot["old"]["id"])
                d.rename(slot["old"]["id"], slot["parked"])
                d.rename(slot["candidate"]["id"], slot["name"])
            self._phase(plan, "starting")
            for s in ROLES:
                cid = plan["services"][s]["candidate"]["id"]
                self.callbacks.before_start(s)
                d.start(cid)
                self.callbacks.wait(s, cid)
                entry=d.inspect_container(cid)
                assert_candidate(old[s], entry, payloads[s])
                plan["services"][s]["healthy"] = state_fact(entry)
                durable(self.file,plan)
            self.callbacks.verify(plan)
            for s in ROLES:
                slot=plan["services"][s]
                archive=d.inspect_container(slot["old"]["id"])
                c=d.inspect_container(slot["candidate"]["id"])
                require(archive["Name"]=="/"+slot["parked"] and not archive["State"]["Running"]
                        and archive["HostConfig"]["RestartPolicy"]==OFF,
                        "An archived service is still active")
                require(state_fact(c)==slot["healthy"] and c["State"]["Health"]["Status"]=="healthy",
                        "A candidate no longer matches its healthy launch")
            durable(self.root/"healthy-before-arming.json",plan)
            self._phase(plan,"arming")
            for s in ROLES:
                self._policy(plan["services"][s]["candidate"]["id"],ON)
            for s in ROLES:
                slot=plan["services"][s]
                c=d.inspect_container(self.names[s])
                assert_candidate(old[s],c,payloads[s],restart=ON)
                require(c["Id"]==slot["candidate"]["id"] and c["State"]["Health"]["Status"]=="healthy" and
                        c["State"]["StartedAt"]==slot["healthy"]["startedAt"],
                        "Candidate changed after the healthy receipt")
                slot["armed"]=state_fact(c)
            self.callbacks.verify(plan)
            durable(self.root/"pair-active.json", self.callbacks.completion(plan))
            self._phase(plan,"active")
            return plan
        except (RuntimeError, OSError, ValueError, KeyError, subprocess.SubprocessError):
            if not (self.root/"pair-active.json").exists():
                self.recover()
            raise

    def recover(self):
        """Restore only an interrupted pair whose state and workload are known."""
        require(not (self.root/"pair-active.json").exists(), "Completed releases require a new reviewed rollback")
        plan=read(self.file)
        require(plan["phase"] in {"activating","starting","arming","recovering"},
                "No activated incomplete release to recover")
        d=self.docker
        candidates={}
        for s in ROLES:
            slot=plan["services"][s]
            require(slot["name"]==self.names[s] and re.fullmatch("[0-9a-f]{16}",plan["token"]),
                    "Recovery plan does not belong to this pair")
            original=d.inspect_container(slot["old"]["id"])
            c=d.inspect_container(slot["candidate"]["id"])
            active=self._inspect(slot["name"])
            require(active is None or active["Id"] in {original["Id"],c["Id"]},
                    "An unrelated container occupies the live name")
            require(original["Name"] in ("/"+slot["name"],"/"+slot["parked"]) and
                    policy_independent_launch(original)==slot["oldContract"],
                    "Archived original no longer matches the plan")
            require(c["Name"] in ("/"+slot["name"],"/"+slot["stage"],"/"+slot["failed"]) and
                    c["Config"]["Labels"].get(ROLLOUT_LABEL)==plan["token"] and
                    policy_independent_launch(c)==slot["candidateContract"],
                    "Candidate no longer matches the plan")
            candidates[s]=c
        self.callbacks.rollback_admission(plan,candidates)
        self._phase(plan,"recovering")
        for s in reversed(ROLES):
            slot=plan["services"][s]
            c=candidates[s]
            self._policy(c["Id"],OFF)
            self._stop(c["Id"])
            if c["Name"]=="/"+slot["name"]:
                d.rename(c["Id"],slot["failed"])
        for s in ROLES:
            slot=plan["services"][s]
            cid=slot["old"]["id"]
            c=d.inspect_container(cid)
            self._policy(cid,OFF)
            if c["Name"]!="/"+slot["name"]:
                d.rename(cid,slot["name"])
            if not c["State"]["Running"]:
                self.callbacks.before_start(s)
                d.start(cid)
            self.callbacks.wait(s,cid)
        self.callbacks.verify_rollback(plan)
        old_healthy = {s: d.inspect_container(plan["services"][s]["old"]["id"]) for s in ROLES}
        durable(self.root/"rollback-healthy-before-arming.json",
                {s: state_fact(old_healthy[s]) for s in ROLES})
        for s in ROLES:
            self._policy(plan["services"][s]["old"]["id"],ON)
        for s in ROLES:
            healthy = old_healthy[s]
            expected = state_fact({**healthy, "HostConfig": {**healthy["HostConfig"], "RestartPolicy": ON}})
            active = d.inspect_container(self.names[s])
            require(state_fact(active) == expected and active["State"]["Running"] and
                    not active["State"]["Restarting"] and active["State"]["Health"]["Status"] == "healthy",
                    "Restored service changed after the rollback health receipt")
        self._phase(plan,"rolled-back")
