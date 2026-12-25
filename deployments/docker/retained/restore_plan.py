"""Offline inventory of retained data for a *new*, independently approved stack.

No Docker client, Compose generation, config writes, credential output, or start
operation. The caller authenticates the profile digest out of band; checksums
bind local evidence, they do not grant approval or establish its provenance.
"""
import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import urlsplit

from version_pair import ROLES, launch_hash, normalized_mounts, require


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def fmt(value, pattern):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def hex256(value):
    return fmt(value, "[a-f0-9]{64}")


def object_pairs(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "duplicate JSON field")
        result[key] = value
    return result


def reject_constant(_):
    raise ValueError("invalid JSON number")


def unpack(raw):
    return json.loads(raw, object_pairs_hook=object_pairs, parse_constant=reject_constant)


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def index(rows, key):
    require(isinstance(rows, list) and rows, "missing evidence rows")
    result = {r[key]: r for r in rows}
    require(len(result) == len(rows), "duplicate evidence row")
    return result


def volume_plan(raw, mapping, original_map, original_project):
    m = unpack(raw)
    new = mapping["project"]
    require(fmt(new, "[a-z0-9][a-z0-9_-]*") and new != original_project and
            sha(raw) == mapping["backupManifestSHA256"], "wrong project or frozen manifest")
    source, targets = index(m["volumes"], "alias"), index(mapping["volumes"], "alias")
    captured = index(original_map, "alias")
    require(m["failure"] == "" and m["network"] == "none" and m["readonlySource"] is True and
            type(m["count"]) is int and len(source) == m["count"] and source.keys() == targets.keys() == captured.keys(),
            "incomplete backup or mapping")
    original_names, clone_names = set(), set()
    result = {}
    for alias, r in source.items():
        t = targets[alias]
        require(t["source"] == captured[alias]["name"], "original volume alias differs from capture")
        require(fmt(alias, "[A-Za-z0-9][A-Za-z0-9_.-]*") and hex256(r["sha256"]) and
                isinstance(r["archive"], str) and r["archive"] and t["archive"] == r["archive"] and
                type(r["bytes"]) is int and r["bytes"] > 0 and type(r["entries"]) is int and r["entries"] >= 0 and
                type(r["empty"]) is bool and all(r[k] is True for k in
                ("tarListVerified", "repeatSourceHashMatch", "winHashMatch")), "unverified archive")
        require(all(fmt(t[k], "[A-Za-z0-9][A-Za-z0-9_.-]*") for k in ("source", "newVolume"))
                and t["newVolume"].startswith(new + "-"), "invalid clone volume name")
        original_names.add(t["source"])
        clone_names.add(t["newVolume"])
        result[alias] = {"newVolume": t["newVolume"], "sha256": r["sha256"],
                         "bytes": r["bytes"], "entries": r["entries"], "empty": r["empty"]}
    require(len(original_names) == len(clone_names) == len(source) and original_names.isdisjoint(clone_names)
            and len({r["archive"] for r in source.values()}) == len(source), "volume/backup collision")
    return result


def config_plan(old_bytes, new_bytes, change, source, target):
    old, new = unpack(old_bytes), unpack(new_bytes)
    require(change["sourceCommit"] == source and change["targetCommit"] == target and
            change["fromSHA256"] == sha(old_bytes) and change["toSHA256"] == sha(new_bytes),
            "configuration migration proof mismatch")
    # Reviewed *repository* schema retirement, not a permissive JSON patch engine.
    # Unknown options, in particular scopes/permissions, can never be discarded.
    ops = change["remove"]
    require(ops in ([], ["/startupTimeoutSeconds"]), "unreviewed configuration migration")
    if ops:
        require(type(old.get("startupTimeoutSeconds")) is int and 15 <= old.pop("startupTimeoutSeconds") <= 60,
                "unsupported original timeout")
    require(canonical(old) == canonical(new), "private configuration changed beyond reviewed operation")
    return new


def origin(value):
    require(isinstance(value, str) and value == value.strip() and value.isascii() and
            not re.search(r"[\s\\%?#]", value), "invalid protected origin")
    u = urlsplit(value)
    require(u.scheme == "https" and u.hostname and u.username is None and u.password is None
            and u.path == "" and u.port != 0 and value == "https://" + u.netloc, "invalid protected origin")
    return value


def env(container):
    result = {}
    for entry in container["Config"]["Env"]:
        key, sep, value = entry.partition("=")
        require(sep and key not in result, "ambiguous original environment")
        result[key] = value
    return result


def original_contract(p, pair, inspections, config, mapping):
    by_id = index(inspections, "Id")
    old_names = {r["source"] for r in mapping["volumes"]}
    require(pair["revision"] == p["sourceCommit"] and pair["tree"] == p["sourceTree"]
            and pair["holder"] in by_id, "old release reference mismatch")
    ids = []
    for role in ROLES:
        slot = pair[p["oldRoleSlots"][role]]
        c = by_id[slot["candidate"]]
        ids.append(c["Id"])
        consumers = p["target"]["originalConsumers"]
        require(not consumers or consumers.get(role) == c["Id"], "target paired consumer does not match original")
        require(c["HostConfig"]["NetworkMode"] == "container:" + pair["holder"] and
                launch_hash(c, normalize=True) == slot["candidateLaunch"], "original retained launch contract mismatch")
        if role == "listingkit-ui":
            ui = env(c)
    require(len(set(ids + [pair["holder"]])) == 3 and
            by_id[pair["holder"]]["Config"]["Labels"]["com.docker.compose.project"] == p["originalProject"],
            "ambiguous original pair or holder")
    # The sealed full original inspect roster includes manually retained peers.
    # Their membership comes from this receipt, not a Compose label scan.
    mounted = {m["Name"] for c in by_id.values() for m in normalized_mounts(c["Mounts"]).values()
               if m["Type"] == "volume"}
    require(mounted == old_names, "original mount roster differs from captured volume inventory")
    require(not p["target"]["originalConsumers"] or p["target"]["originalConsumers"].get("zitadel-api")
            == p["oldIdentityContainer"], "target identity consumer changed")
    z = env(by_id[p["oldIdentityContainer"]])
    z_port = z["ZITADEL_EXTERNALPORT"]
    require(z["ZITADEL_EXTERNALSECURE"].lower() == "true" and z_port.isascii() and z_port.isdigit() and
            origin(p["issuerOrigin"]) == origin(config["identity"]["issuerURL"]) == origin(ui["ZITADEL_ISSUER_URL"]) ==
            origin("https://" + z["ZITADEL_EXTERNALDOMAIN"] + ("" if z_port == "443" else ":" + z_port)) and
            origin(p["appOrigin"]) == origin(ui["AUTH_URL"]) == origin(ui["LISTINGKIT_PUBLIC_BASE_URL"]) and
            p["appOrigin"] != p["issuerOrigin"], "protected identity or application origin mismatch")
    return ui


def verify_render(base_bytes, selection_bytes, actual_bytes):
    # Reuse the official offline overlay boundary; do not invoke start.sh/Compose.
    # Never send the private renders or the child diagnostic to stdout/stderr.
    parts = (base_bytes, selection_bytes, actual_bytes)
    # Do not let the JavaScript parser silently resolve duplicate key spellings.
    for value in parts:
        unpack(value)
    script = Path(__file__).resolve().parents[1] / "verify-release-images.cjs"
    sep = b"\n@shuomi-next-model\n"
    require(all(sep not in b for b in parts), "invalid private render")
    checked = subprocess.run(["node", str(script)], input=sep.join(parts) + b"\n@shuomi-models-complete\n",
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=15,
                             env={k:v for k,v in os.environ.items() if not k.upper().startswith("NODE_")})
    require(checked.returncode == 0, "standard release image selection rejected")
    return unpack(actual_bytes)


def pair_ids(receipt, target):
    require(receipt["schemaVersion"] == 1 and receipt["sourceCommit"] == target["commit"] and
            receipt["sourceTree"] == target["tree"] and receipt["platform"] == "linux/amd64" and
            receipt["component"] == "All", "missing exact standard paired build")
    items = index(receipt["images"], "component")
    require(set(items) == {"Backend", "UI"} and items["Backend"]["target"] == "data-services-runtime",
            "standard serving target mismatch")
    return dict(zip(ROLES, [items[c]["imageId"] for c in ("Backend", "UI")]))


def target_origins(p, render, original_ui):
    ui = render["services"]["listingkit-ui"]["environment"]
    issuer = origin(p["issuerOrigin"])
    app = origin(p["appOrigin"])
    require(origin(ui["ZITADEL_ISSUER_URL"]) == issuer and origin(ui["AUTH_URL"]) == app
            and origin(ui["LISTINGKIT_PUBLIC_BASE_URL"]) == app and
            ui["ZITADEL_REDIRECT_URI"] == original_ui["ZITADEL_REDIRECT_URI"] == app + "/api/auth/callback/zitadel" and
            ui["ZITADEL_POST_LOGOUT_REDIRECT_URI"] == original_ui["ZITADEL_POST_LOGOUT_REDIRECT_URI"] == app, "target changes protected origins")
    z = render["services"]["zitadel-api"]["environment"]
    port = str(z["ZITADEL_EXTERNALPORT"])
    require(str(z["ZITADEL_EXTERNALSECURE"]).lower() == "true" and port.isdigit() and
            origin("https://" + z["ZITADEL_EXTERNALDOMAIN"] + ("" if port == "443" else ":" + port)) == issuer,
            "target uses a different identity origin")


def topology(p, render, mapping, rows, receipt, images, originals, original_ui, peers, legacy, crosswalk):
    target = p["target"]
    pair = pair_ids(receipt, target)
    serve = target["serve"]
    target_origins(p, render, original_ui)
    require(isinstance(serve, list) and len(serve) == len(set(serve)) and
            set(serve) == images.keys() == target["approvedImageIDs"].keys() and
            set(ROLES) <= set(serve) <= render["services"].keys() and render["name"] == mapping["project"],
            "target services or image evidence incomplete")
    # Source is the approved *new* stack, never an old support container's label/tag.
    aliases = target["volumeAliases"]
    require(set(aliases.values()) <= rows.keys() and len(set(aliases.values())) == len(aliases),
            "ambiguous target data ownership")
    old_volumes = {t["source"]: t["alias"] for t in mapping["volumes"]}
    by_id = index(originals, "Id")
    consumers = target["originalConsumers"]
    require(consumers.keys() == set(serve) and len(set(consumers.values())) == len(serve)
            and set(consumers.values()) <= by_id.keys(), "missing original consumer evidence")
    require(isinstance(crosswalk, dict) and crosswalk.keys() <= set(serve) - set(ROLES) and
            all(key != peer and peer in peers for key, peer in crosswalk.items()) and
            len({crosswalk.get(role, role) for role in serve}) == len(serve), "ambiguous peer-role crosswalk")
    used = set()
    result = {}
    for role in sorted(serve):
        require(fmt(role, "[a-z][a-z0-9-]*") and role not in {"bootstrap", "acceptance-fixture"}
                and not role.endswith(("-init", "-worker")), "non-serving role in recovery topology")
        service, img = render["services"][role], images[role]
        deps = set(service.get("depends_on", {}))
        mode = service.get("network_mode", "")
        if mode.startswith("service:"):
            deps.add(mode.split(":", 1)[1])
        require(all(name in serve or name == "bootstrap" or name.endswith("-init") for name in deps),
                "missing serving dependency")
        ref, image_id = service["image"], img["Id"]
        require(fmt(image_id, "sha256:[a-f0-9]{64}") and image_id == target["approvedImageIDs"][role]
                and img["Os"] == "linux" and img["Architecture"] == "amd64" and
                (ref == image_id or (ref in (img.get("RepoDigests") or []) if "@" in ref else
                 ":" in ref.rsplit("/", 1)[-1] and not ref.endswith(":latest") and ref in (img.get("RepoTags") or []))), "new image lacks matching independent immutable approval")
        if role in ROLES:
            labels = img["Config"]["Labels"]
            require(pair[role] == image_id and labels["org.opencontainers.image.revision"] == target["commit"]
                    and labels["org.opencontainers.image.tree"] == target["tree"] and
                    (role != ROLES[0] or labels["io.shuomi.build.backend-target"] == "data-services-runtime"),
                    "new build/OCI mismatch")
        consumer = by_id[consumers[role]]
        labels = consumer["Config"].get("Labels") or {}
        prior_role = labels.get("com.docker.compose.service")
        legacy_state = "NOT_APPLICABLE"
        if role not in ROLES:
            peer_role = crosswalk.get(role, role)
            if prior_role:
                require(role not in crosswalk, "crosswalk cannot replace original Compose role")
                require(prior_role == role and labels.get("com.docker.compose.project") == p["originalProject"],
                        "original Compose consumer has another role or project")
            else:
                # A captured manual peer may have drifted from its old launch pin.
                # Only use its independently registered name and the original data
                # mounts as source ownership. Never fix/accept that historical pin.
                name = peers.get(peer_role)
                require(isinstance(name, str) and "/" + name.lstrip("/") == consumer["Name"] and
                        sum(c.get("Name") == consumer["Name"] for c in originals) == 1 and
                        sum(v == name for v in peers.values()) == 1, "unproved original manual peer")
            pin = legacy.get(peer_role, {})
            legacy_state = ("CAPTURE_MATCH_ONLY" if pin and hex256(pin.get("id")) and pin["id"] == consumer["Id"] and
                           fmt(pin.get("image"), "sha256:[a-f0-9]{64}") and
                           pin.get("image") == consumer.get("Image") and
                           pin.get("launch") == launch_hash(consumer, normalize=True) else
                           "HISTORICAL_NO_GO" if pin else "UNPROVEN")
        old = normalized_mounts(consumer["Mounts"])
        mounted = {}
        for m in service.get("volumes", []):
            dest = m["target"]
            require(isinstance(dest, str) and dest.startswith("/") and ".." not in dest.split("/")
                    and dest not in mounted, "invalid target mount")
            if m["type"] == "volume":
                logical = m["source"]
                name = render["volumes"][logical].get("name")
                require(logical in aliases and name not in old_volumes and
                        (name == rows[aliases[logical]]["newVolume"] or
                         name == mapping["project"] + "-" + logical and not render["volumes"][logical].get("external")) and
                        render["volumes"][logical].get("driver", "local") == "local" and
                        not render["volumes"][logical].get("driver_opts"), "unmapped/redirected target volume")
                require(type(m.get("read_only", False)) is bool, "invalid mount mode")
                o = old.get(dest, {})
                require(o.get("Type") == "volume" and old_volumes.get(o.get("Name")) == aliases[logical]
                        and type(o.get("RW")) is bool and o["RW"] != m.get("read_only", False),
                        "consumer changed retained volume or access mode")
                mounted[dest] = {"alias": aliases[logical], "renderVolume": name, "readOnly": m.get("read_only", False)}
                used.add(logical)
            elif m["type"] == "bind":
                require(m.get("read_only") is True, "unreviewed writable source bind")
                mounted[dest] = {"kind": "bind-content-NOT-VERIFIED"}
            else:
                raise ValueError("unsupported target mount")
        require(all(m["Type"] != "volume" or dest in mounted and "alias" in mounted[dest]
                    for dest, m in old.items()), "target omitted a previously mounted original volume")
        result[role] = {"imageID": image_id, "dataMountIntent": mounted, "previousLaunchEvidence": legacy_state}
    require(used == set(aliases), "unconsumed data mapping")
    return result


def build(p, raw):
    require(set(p) == {"sourceCommit","sourceTree","originalProject","issuerOrigin","appOrigin","oldRoleSlots",
                      "oldIdentityContainer","excludedProjects","target","files"} and
            set(p["target"]) == {"commit","tree","serve","approvedImageIDs","volumeAliases","originalConsumers"}
            and set(p["oldRoleSlots"]) == set(ROLES) and
            all(fmt(x, "[0-9a-f]{40}") for x in (p["sourceCommit"], p["sourceTree"],
                p["target"]["commit"], p["target"]["tree"])), "invalid plan inputs")
    require(REQUIRED_FILES <= raw.keys() <= FILES and
            (not RENDER_FILES.intersection(raw) or RENDER_FILES <= raw.keys()), "incomplete private evidence")
    mapping = unpack(raw["mapping"])
    require(isinstance(p["excludedProjects"], list) and p["originalProject"] in p["excludedProjects"] and
            mapping["project"] not in p["excludedProjects"], "project is not independent")
    rows = volume_plan(raw["manifest"], mapping, unpack(raw["volumeMap"]), p["originalProject"])
    names_status = "NOT_VERIFIED"
    if "activeVolumeNames" in raw:
        active = unpack(raw["activeVolumeNames"])
        require(isinstance(active, list) and active and all(isinstance(n, str) and n for n in active) and
                len(set(active)) == len(active) and
                set(active).isdisjoint(row["newVolume"] for row in rows.values()),
                "existing volume collides with clone target or snapshot incomplete")
        names_status = "DISJOINT_IN_CAPTURE_ONLY"
    config = config_plan(raw["oldConfig"], raw["newConfig"], unpack(raw["migration"]),
                         p["sourceCommit"], p["target"]["commit"])
    originals = unpack(raw["originalInspects"])
    original_ui = original_contract(p, unpack(raw["pair"]), originals, config, mapping)
    result, release = {}, "NOT_VERIFIED"
    require("roleCrosswalk" not in raw or RENDER_FILES <= raw.keys(), "orphan peer-role crosswalk")
    if RENDER_FILES <= raw.keys():
        walk = unpack(raw["roleCrosswalk"]) if "roleCrosswalk" in raw else None
        if walk is not None:
            require(walk["roles"] and walk["sourceCommit"] == p["sourceCommit"] and walk["targetCommit"] == p["target"]["commit"]
                    and walk["peersSHA256"] == sha(raw["originalPeers"])
                    and walk["inspectsSHA256"] == sha(raw["originalInspects"]), "unbound peer-role crosswalk")
        r = verify_render(raw["baseRender"], raw["imageSelection"], raw["newRender"])
        result = topology(p, r, mapping, rows, unpack(raw["buildReceipt"]), unpack(raw["newImageInspects"]), originals, original_ui,
                          unpack(raw.get("originalPeers", b"{}")), unpack(raw.get("historicalSupport", b"{}")),
                          walk["roles"] if walk is not None else {})
        release = "OFFLINE_METADATA_MATCH"
    loader = loader_status(p["target"], raw)
    used = {m["alias"] for role in result.values() for m in role["dataMountIntent"].values() if "alias" in m}
    for alias, row in rows.items():
        row["disposition"] = "mapped-clone" if alias in used else "preserve-unmounted"
    # An offline draft is *always* held. Never serialize a command, Docker model,
    # raw environment, original volume names, credentials, or host-port bindings.
    return {"planOnly": True, "executable": False, "status": "BLOCKED_PENDING_ACCEPTANCE",
            "sourceCommit": p["sourceCommit"], "targetCommit": p["target"]["commit"],
            "project": mapping["project"], "backupManifestSHA256": sha(raw["manifest"]),
            "targetNameSnapshot": names_status, "retainedVolumes": rows, "candidateServices": result,
            "standardReleaseEvidence": release, "strictConfigLoaderEvidence": loader,
            "notVerified": ["exact target strict loader and original capabilities", "private binds and live target-volume name exclusivity",
                            "serving graph, commands, no initializers, isolation and host ports",
                            "database roles and schema", "OIDC, redirects, TLS and ingress",
                            "exclusive host ownership and original full SQL/Temporal idle",
                            "files, original features and Edge acceptance"]}


REQUIRED_FILES = {"manifest","mapping","volumeMap","pair","originalInspects","oldConfig","newConfig","migration"}
RENDER_FILES = {"baseRender","imageSelection","newRender","buildReceipt","newImageInspects"}
LOADER_FILES = {"loaderBuild","loaderContainer","loaderResult"}
FILES = REQUIRED_FILES | RENDER_FILES | LOADER_FILES | {"loaderBinding","loaderModules","loaderHolder","originalPeers","historicalSupport","activeVolumeNames","roleCrosswalk"}


def loader_status(target, raw):
    if not LOADER_FILES <= raw.keys():
        require(not (LOADER_FILES | {"loaderBinding", "loaderModules", "loaderHolder"}).intersection(raw), "incomplete loader evidence")
        return "NOT_RUN"
    build, run, result = (unpack(raw[k]) for k in ("loaderBuild", "loaderContainer", "loaderResult"))
    require(build["source"] == target["commit"] == run["source"] and build["tree"] == target["tree"] and
            hex256(build["binarySHA"]) and run["binarySHA"] == build["binarySHA"] and
            run["readonlyRoot"] is True and type(result["exit"]) is int,
            "invalid diagnostic provenance")
    if run["network"] != "none" or "loaderHolder" in raw:
        holder = unpack(raw["loaderHolder"])
        require(hex256(holder["Id"]) and run["network"] == "container:" + holder["Id"] and
                holder["HostConfig"]["NetworkMode"] == "none" and not holder["HostConfig"].get("PortBindings")
                and set(holder["NetworkSettings"]["Networks"]) == {"none"},
                "diagnostic did not share the isolated holder")
    require(not run.get("hostPorts") and not run.get("oldMounts"), "diagnostic exposed ports or original volumes")
    if result["exit"] != 0:
        require("loaderModules" not in raw, "failed loader cannot attest accepted configuration")
    # A past exit code by itself is not evidence about this specific copied config.
    if "loaderBinding" not in raw:
        return "REJECTED_UNBOUND" if result["exit"] != 0 else "UNBOUND_NOT_VERIFIED"
    bind = unpack(raw["loaderBinding"])
    require(bind["configSHA256"] == sha(raw["newConfig"]) and bind["containerID"] == run["id"] and
            bind["binarySHA256"] == build["binarySHA"] and bind["resultSHA256"] == sha(raw["loaderResult"]) and
            bind["mode"] == "current-application -inspect-modules", "strict loader run not bound")
    if result["exit"] != 0:
        return "REJECTED"
    require("loaderModules" in raw and sha(raw["loaderModules"]) == bind["stdoutSHA256"],
            "strict loader response not bound")
    modules = index(unpack(raw["loaderModules"]), "id")
    require(all(type(v["configured"]) is bool and type(v["enabled"]) is bool and
                type(v["ready"]) is bool and isinstance(v["checkStatus"], str) for v in modules.values()),
            "invalid strict loader output")
    return "PARSED_NOT_RUNTIME_ACCEPTANCE"


def read_regular(path):
    require(path.is_file() and not path.is_symlink() and not getattr(path, "is_junction", lambda: False)() and
            path.stat().st_size <= 32 * 1024 * 1024, "invalid private evidence file")
    return path.read_bytes()


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("profile", type=Path)
    ap.add_argument("profile_sha256", help="independently frozen private profile digest")
    ap.add_argument("output", type=Path, help="new file in a private operator directory")
    args = ap.parse_args()
    try:
        repo = Path(__file__).resolve().parents[3]
        require(not args.profile.resolve().is_relative_to(repo) and not args.output.resolve().is_relative_to(repo),
                "private inputs and output must be outside the repository")
        profile = read_regular(args.profile)
        require(sha(profile) == args.profile_sha256, "unverified plan profile")
        p = unpack(profile)
        files = p["files"]
        require(REQUIRED_FILES <= files.keys() <= FILES and
                (not RENDER_FILES.intersection(files) or RENDER_FILES <= files.keys()),
                "missing or unexpected evidence")
        raw = {}
        for key, ref in files.items():
            require(fmt(ref["name"], "[A-Za-z0-9][A-Za-z0-9._-]*[.]json") and hex256(ref["sha256"]),
                    "invalid evidence reference")
            value = read_regular(args.profile.parent / ref["name"])
            require(sha(value) == ref["sha256"], "evidence changed")
            raw[key] = value
        summary = build(p, raw)
        summary["profileSHA256"] = args.profile_sha256
        body = json.dumps(summary, sort_keys=True, indent=2).encode() + b"\n"
        # First and only write, outside the repository in a private caller-owned directory.
        with os.fdopen(os.open(args.output, os.O_WRONLY|os.O_CREAT|os.O_EXCL, 0o600), "wb") as out:
            out.write(body)
        print("Retained data inventory written. No service is authorized to start.")
    except RuntimeError as e:
        # require()'s diagnostics above and in normalized_mounts are fixed strings.
        sys.exit("Recovery plan rejected: " + str(e) + ". No service was started.")
    except (OSError, ValueError, TypeError, KeyError, AttributeError, subprocess.SubprocessError):
        sys.exit("Recovery plan rejected: missing, changed or incompatible private evidence. No service was started.")


if __name__ == "__main__":
    main()
