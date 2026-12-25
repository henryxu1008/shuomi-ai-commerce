"""Offline fixture inputs only. Deliberately no Docker context, private backups, or network."""
import copy
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "deployments" / "docker" / "retained"))

from restore_plan import build, config_plan, loader_status, volume_plan
from version_pair import launch_hash


def digest(value):
    return hashlib.sha256(value).hexdigest()


def encoded(value):
    return json.dumps(value, separators=(",", ":")).encode()


def inventory():
    archives = [
        {"alias": f"v{i}", "archive": f"a{i}.tar", "sha256": digest(str(i).encode()),
         "bytes": 1024, "entries": i, "empty": i == 0, "tarListVerified": True,
         "repeatSourceHashMatch": True, "winHashMatch": True} for i in range(3)
    ]
    manifest = encoded({"failure": "", "network": "none", "readonlySource": True,
                        "count": len(archives), "volumes": archives})
    scope = {"backupManifestSHA256": digest(manifest), "project": "new-install",
             "volumes": [{"alias": a["alias"], "archive": a["archive"],
                          "source": "prior-" + a["alias"], "newVolume": "new-install-" + a["alias"]}
                         for a in archives]}
    return manifest, scope


def capture_map(scope):
    return [{"alias":r["alias"],"name":r["source"]} for r in scope["volumes"]]


class Inventory(unittest.TestCase):
    def test_preserve_all_including_empty_and_unused(self):
        manifest, scope = inventory()
        rows = volume_plan(manifest, scope, capture_map(scope), "old-install")
        self.assertEqual({"v0","v1","v2"}, set(rows))
        self.assertEqual("new-install-v1", rows["v1"]["newVolume"])
        self.assertNotIn("source", rows["v1"])

    def test_reject_omission_duplicate_collision_unverified_and_wrong_manifest(self):
        for mut in ("missing", "dup", "source", "orig", "outside", "manifest", "sha", "validation",
                    "same-project", "archive", "swapped"):
            raw, scope = inventory()
            captured = capture_map(scope)
            if mut == "swapped":
                v=scope["volumes"]
                v[0]["source"],v[1]["source"]=v[1]["source"],v[0]["source"]
            if mut == "missing": scope["volumes"].pop()
            if mut == "dup": scope["volumes"][1]["alias"] = "v2"
            if mut == "source": scope["volumes"][1]["source"] = scope["volumes"][0]["source"]
            if mut == "orig": scope["volumes"][0]["source"] = scope["volumes"][2]["newVolume"]
            if mut == "outside": scope["volumes"][2]["newVolume"] = "another-project-v2"
            if mut == "manifest": scope["backupManifestSHA256"] = "f" * 64
            if mut == "archive": scope["volumes"][0]["archive"] = "different.tar"
            if mut in ("sha", "validation"):
                m = json.loads(raw)
                m["volumes"][2]["winHashMatch" if mut == "validation" else "sha256"] = False
                raw = encoded(m)
                scope["backupManifestSHA256"] = digest(raw)
            with self.subTest(mut=mut), self.assertRaises((ValueError, RuntimeError)):
                volume_plan(raw, scope, captured, scope["project"] if mut == "same-project" else "old-install")



def fixture():
    manifest, mapping = inventory()
    old_c, old_t, new_c, new_t = (ch*40 for ch in "abcd")
    api, ui, zit, holder = (ch*64 for ch in "1234")
    app, issuer = "https://shop.test", "https://login.test"
    projects = {"com.docker.compose.project": "old-install"}
    env_ui = {"ZITADEL_ISSUER_URL": issuer, "AUTH_URL": app, "LISTINGKIT_PUBLIC_BASE_URL": app,
              "ZITADEL_REDIRECT_URI": app+"/api/auth/callback/zitadel", "ZITADEL_POST_LOGOUT_REDIRECT_URI": app}
    env_z = {"ZITADEL_EXTERNALDOMAIN":"login.test","ZITADEL_EXTERNALPORT":"443","ZITADEL_EXTERNALSECURE":"true"}
    ids = dict(zip(("current-application","listingkit-ui","zitadel-api"), (api, ui, zit)))
    mounts = {t["source"]: t["alias"] for t in mapping["volumes"]}
    rows, services, images, pair, aliases = [], {}, {}, {}, {}
    for n, (role, cid) in enumerate(ids.items()):
        sources = [("prior-v1", "/private/data")] if n == 0 else []
        environment = [{}, env_ui, env_z][n]
        c = {"Id": cid, "Image":"sha256:"+"a"*64, "Name":"/original-"+role,"Config":{"Labels":dict(projects, **{"com.docker.compose.service":role}) if n != 2 else {},
            "Env":[k+"="+v for k,v in environment.items()]},
            "HostConfig":{"NetworkMode":"container:"+holder}, "Mounts":[
                {"Type":"volume","Name":vol,"Destination":d,"RW":False} for vol,d in sources]}
        rows.append(c)
        pair[role] = {"candidate":cid,"candidateLaunch":launch_hash(c,normalize=True)}
        image = "sha256:"+str(n+5)*64
        services[role] = {"image":image,"environment":environment,"volumes":[]}
        for vol, dest in sources:
            key = "store"
            aliases[key] = mounts[vol]
            services[role]["volumes"].append({"type":"volume","source":key,"target":dest,"read_only":True})
        images[role] = {"Id":image, "Os":"linux", "Architecture":"amd64","Config":{"Labels":{
            "org.opencontainers.image.revision":new_c,"org.opencontainers.image.tree":new_t,
            "io.shuomi.build.backend-target":"data-services-runtime"}}}
    rows.append({"Id":holder,"Mounts":[{"Type":"volume","Name":"prior-v"+i,
                 "Destination":"/retained/"+i,"RW":True} for i in ("0","2")],"Config":{"Labels":projects}})
    original_roles = {"zitadel-api":rows[2]["Name"].lstrip("/")}
    historical = {"zitadel-api":{"id":zit,"image":rows[2]["Image"],"launch":"9"*64}}
    pair.update({"holder":holder, "revision":old_c,"tree":old_t})
    raw_config = {"identity":{"issuerURL":issuer,"clientSecret":"never-print-this-secret"},
                  "startupTimeoutSeconds":30, "enabled":False,"observation":{"savedOnly":True}}
    candidate = {k:v for k,v in raw_config.items() if k != "startupTimeoutSeconds"}
    change = {"sourceCommit":old_c,"targetCommit":new_c,"fromSHA256":digest(encoded(raw_config)),
              "toSHA256":digest(encoded(candidate)),"remove":["/startupTimeoutSeconds"]}
    receipt = {"schemaVersion":1,"sourceCommit":new_c, "sourceTree":new_t,"platform":"linux/amd64",
               "component":"All","images":[{"component": "Backend","target":"data-services-runtime",
                        "imageId":images["current-application"]["Id"]},
                        {"component":"UI","imageId":images["listingkit-ui"]["Id"]}]}
    render = {"name":mapping["project"],"services":services,
              "volumes":{"store":{"name":"new-install-v1"}}}
    selection = {"services":{r:{"image":s["image"]} for r,s in services.items()}}
    raw = {"manifest":manifest,"mapping":encoded(mapping),"volumeMap":encoded(capture_map(mapping)),
           "originalPeers":encoded(original_roles),"historicalSupport":encoded(historical),"pair":encoded(pair),"originalInspects":encoded(rows),
           "oldConfig":encoded(raw_config),"newConfig":encoded(candidate),"migration":encoded(change),
           "buildReceipt":encoded(receipt),"newImageInspects":encoded(images),"baseRender":encoded(render),
           "newRender":encoded(render),"imageSelection":encoded(selection)}
    p = {"sourceCommit":old_c,"sourceTree":old_t,"originalProject":"old-install",
         "excludedProjects":["old-install","busy-preview"],"issuerOrigin":issuer,"appOrigin":app,
         "oldRoleSlots":{r:r for r in ("current-application","listingkit-ui")},
         "oldIdentityContainer":zit,"target":{"commit":new_c,"tree":new_t,"serve":list(services),
            "approvedImageIDs":{r:i["Id"] for r,i in images.items()},
            "originalConsumers":ids,"volumeAliases":aliases},"files":{}}
    return p, raw


def edit(raw, name, mut):
    doc = json.loads(raw[name])
    mut(doc)
    raw[name] = encoded(doc)


class Evidence(unittest.TestCase):
    def test_real_contract_shapes_plan_only_including_unused(self):
        p, raw = fixture()
        result = build(p, raw)
        self.assertTrue(result["planOnly"])
        self.assertFalse(result["executable"])
        self.assertEqual("NOT_RUN", result["strictConfigLoaderEvidence"])
        self.assertEqual("OFFLINE_METADATA_MATCH", result["standardReleaseEvidence"])
        self.assertEqual("HISTORICAL_NO_GO",result["candidateServices"]["zitadel-api"]["previousLaunchEvidence"])
        self.assertEqual("mapped-clone", result["retainedVolumes"]["v1"]["disposition"])
        self.assertEqual("preserve-unmounted", result["retainedVolumes"]["v2"]["disposition"])
        for private in ("never-print", "shop.test", "login.test", "prior-v0", "candidateLaunch", "HostConfig"):
            self.assertNotIn(private, str(result))

    def test_explicit_mapping_keeps_normal_render_separate_from_clone(self):
        p, raw = fixture()
        for k in ("baseRender", "newRender"):
            edit(raw,k,lambda v: v["volumes"]["store"].update(name="new-install-store"))
        got=build(p,raw)
        mount=got["candidateServices"]["current-application"]["dataMountIntent"]["/private/data"]
        self.assertEqual("new-install-store",mount["renderVolume"])
        self.assertEqual("new-install-v1",got["retainedVolumes"][mount["alias"]]["newVolume"])

    def test_independently_reviewed_role_crosswalk_cannot_relabel_old_peers(self):
        p,raw=fixture()
        edit(raw,"originalPeers",lambda v:v.update({"old-identity":v.pop("zitadel-api")}))
        edit(raw,"historicalSupport",lambda v:v.update({"old-identity":v.pop("zitadel-api")}))
        with self.assertRaisesRegex(RuntimeError,"unproved original manual peer"):
            build(p,raw)
        crosswalk = {"sourceCommit":p["sourceCommit"],"targetCommit":p["target"]["commit"],
                     "peersSHA256":digest(raw["originalPeers"]),"inspectsSHA256":digest(raw["originalInspects"]),
                     "roles":{"zitadel-api":"old-identity"}}
        raw["roleCrosswalk"] = encoded(crosswalk)
        result = build(p,raw)
        self.assertEqual("HISTORICAL_NO_GO",result["candidateServices"]["zitadel-api"]["previousLaunchEvidence"])
        for field in ("sourceCommit","targetCommit","peersSHA256","inspectsSHA256"):
            raw["roleCrosswalk"] = encoded(dict(crosswalk,**{field:"f"*64}))
            with self.subTest(field=field),self.assertRaises(RuntimeError):
                build(p,raw)
        for roles in ({}, {"zitadel-api":"zitadel-api"},{"zitadel-api":"unknown"},{"listingkit-ui":"old-identity"}):
            raw["roleCrosswalk"] = encoded(dict(crosswalk,roles=roles))
            with self.subTest(roles=roles), self.assertRaises(RuntimeError):
                build(p,raw)

    def test_active_volume_names_include_manual_targets_not_just_project_labels(self):
        p,raw=fixture()
        self.assertEqual("NOT_VERIFIED",build(p,raw)["targetNameSnapshot"])
        raw["activeVolumeNames"]=encoded(["some-active-volume","another-unlabelled-volume"])
        self.assertEqual("DISJOINT_IN_CAPTURE_ONLY",build(p,raw)["targetNameSnapshot"])
        raw["activeVolumeNames"]=encoded(["new-install-v1"])
        with self.assertRaisesRegex(RuntimeError,"collides"):
            build(p,raw)

    def test_missing_official_images_still_returns_honest_inventory(self):
        from restore_plan import RENDER_FILES
        p, raw = fixture()
        for name in RENDER_FILES:
            del raw[name]
        result = build(p, raw)
        self.assertEqual("NOT_VERIFIED", result["standardReleaseEvidence"])
        self.assertEqual({}, result["candidateServices"])
        self.assertEqual(3, len(result["retainedVolumes"]))

    def test_no_unapproved_schema_changes_or_identity_rebinding(self):
        for change in ("savedOnly", "outside", "enabled", "ambiguous", "different-commit", "secret", "timeout"):
            p, raw = fixture()
            if change == "different-commit":
                edit(raw, "migration",lambda x:x.update(targetCommit="e"*40))
            else:
                old, new, migration = (json.loads(raw[k]) for k in ("oldConfig","newConfig","migration"))
                if change == "savedOnly": new["observation"].pop("savedOnly")
                if change == "outside": migration["remove"] += ["/observation/savedOnly"]
                if change == "enabled": new["enabled"] = 0  # Python False == 0 must not mask a change
                if change == "secret": new["identity"]["clientSecret"] = "other"
                if change == "timeout": old["startupTimeoutSeconds"] = True
                raw["oldConfig"],raw["newConfig"] = encoded(old), encoded(new)
                if change == "ambiguous": raw["newConfig"] = raw["newConfig"][:-1]+b',"enabled":false}'
                migration.update(fromSHA256=digest(raw["oldConfig"]),toSHA256=digest(raw["newConfig"]))
                raw["migration"] = encoded(migration)
            with self.subTest(change=change), self.assertRaises(RuntimeError):
                config_plan(raw["oldConfig"],raw["newConfig"],json.loads(raw["migration"]),
                            p["sourceCommit"],p["target"]["commit"])

    def test_refuse_unproved_launch_new_pins_origin_volumes_and_mutating_overlay(self):
        for bad in ("original-pair", "issuer", "new-issuer","image-tag-as-receipt", "old-support",
                    "wrong-tree", "swap-volumes", "mount-ro", "external-driver", "old-target-volume",
                    "port-overlay", "added-init", "source-role", "busy-project","wrong-support-role","missing-old-volume",
                    "unproved-manual","missing-serving-dependency"):
            p, raw = fixture()
            if bad == "original-pair":
                edit(raw,"pair",lambda v:v["current-application"].update(candidateLaunch="f"*64))
            if bad == "missing-old-volume": edit(raw,"originalInspects",lambda r:r[-1]["Mounts"].pop())
            if bad == "unproved-manual": raw.pop("originalPeers")
            if bad == "wrong-support-role":
                edit(raw,"originalInspects",lambda v:v[2]["Config"]["Labels"].update({"com.docker.compose.service":"identity-db"}))
            if bad == "missing-serving-dependency":
                for key in ("baseRender","newRender"):
                    edit(raw,key,lambda r:r["services"]["zitadel-api"].update(depends_on={"identity-db":{}}))
            if bad == "issuer": p["issuerOrigin"]="https://localhost:5000"
            if bad == "image-tag-as-receipt":
                edit(raw,"buildReceipt",lambda v:v["images"][0].update(imageId="fake:latest"))
            if bad == "old-support":
                edit(raw,"newImageInspects",lambda v:v["zitadel-api"].update(Id="sha256:"+"9"*64))
            if bad == "wrong-tree": edit(raw,"buildReceipt",lambda v:v.update(sourceTree="f"*40))
            if bad == "source-role": p["target"]["originalConsumers"]["listingkit-ui"]="1"*64
            if bad == "busy-project": p["excludedProjects"].append("new-install")
            if bad == "port-overlay": edit(raw,"newRender",lambda v:v["services"]["listingkit-ui"].update(ports=[{}]))
            if bad == "added-init":
                for key in ("baseRender","newRender"):
                    edit(raw,key,lambda v:v["services"].update({"schema-init":v["services"].pop("zitadel-api")}))
                edit(raw,"imageSelection",lambda v:v["services"].update({"schema-init":v["services"].pop("zitadel-api")}))
                p["target"]["serve"].append("schema-init")
            if bad in ("mount-ro","new-issuer","old-target-volume","external-driver","swap-volumes"):
                for key in ("baseRender","newRender"):
                    if bad == "mount-ro": edit(raw,key,lambda v:v["services"]["current-application"]["volumes"][0].update(read_only=False))
                    if bad == "new-issuer": edit(raw,key,lambda v:v["services"]["listingkit-ui"]["environment"].update(ZITADEL_ISSUER_URL="https://other.test"))
                    if bad == "old-target-volume": edit(raw,key,lambda v:v["volumes"]["store"].update(name="prior-v1"))
                    if bad == "external-driver": edit(raw,key,lambda v:v["volumes"]["store"].update(driver_opts={"device":"/original"}))
                    if bad == "swap-volumes": edit(raw,key,lambda v:v["volumes"]["store"].update(name="new-install-v2"))
                if bad == "swap-volumes": p["target"]["volumeAliases"]["store"]="v2"
            with self.subTest(bad=bad), self.assertRaises((RuntimeError,KeyError)):
                build(p, raw)

    def test_diagnostic_receipt_is_not_runnable_approval(self):
        p, raw = fixture()
        t = p["target"]
        raw["loaderBuild"] = encoded({"source":t["commit"],"tree":t["tree"],"binarySHA":"d"*64})
        raw["loaderContainer"] = encoded({"id":"a"*64,"source":t["commit"],"binarySHA":"d"*64,
                                              "network":"none","readonlyRoot":True})
        raw["loaderResult"] = encoded({"exit":1,"unknownField":"savedOnly"})
        raw["loaderHolder"] = encoded({"Id":"b"*64,"HostConfig":{"NetworkMode":"none","PortBindings":{}},
                                      "NetworkSettings":{"Networks":{"none":{}}}})
        edit(raw,"loaderContainer",lambda d:d.update(network="container:"+"b"*64,oldMounts=0,hostPorts=0))
        edit(raw,"loaderHolder",lambda d:d["HostConfig"].update(NetworkMode="bridge"))
        with self.assertRaises(RuntimeError):
            loader_status(t, raw)
        edit(raw,"loaderHolder",lambda d:d["HostConfig"].update(NetworkMode="none"))
        self.assertEqual("REJECTED_UNBOUND", loader_status(t, raw))
        raw["loaderBinding"] = encoded({"containerID":"a"*64,"binarySHA256":"d"*64,
                 "resultSHA256":digest(raw["loaderResult"]),"configSHA256":digest(raw["newConfig"]),
                 "mode":"current-application -inspect-modules"})
        self.assertEqual("REJECTED", loader_status(t, raw))
        raw.pop("loaderBinding")
        raw["loaderResult"] = encoded({"exit":0})
        self.assertEqual("UNBOUND_NOT_VERIFIED", loader_status(t,raw))
        raw["loaderModules"] = encoded([{"id":"fixture","configured":True,"enabled":True,"ready":False,"checkStatus":"unavailable"}])
        raw["loaderBinding"] = encoded({"containerID":"a"*64,"binarySHA256":"d"*64, "resultSHA256":digest(raw["loaderResult"]),
                                        "configSHA256":digest(raw["newConfig"]), "mode":"current-application -inspect-modules",
                                        "stdoutSHA256":digest(raw["loaderModules"])})
        self.assertEqual("PARSED_NOT_RUNTIME_ACCEPTANCE", loader_status(t,raw))
        edit(raw,"loaderBinding",lambda v:v.update(configSHA256="f"*64))
        with self.assertRaises(RuntimeError):
            loader_status(t,raw)

    def test_private_files_require_frozen_bytes_and_new_output(self):
        from restore_plan import __file__ as command
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            p, raw = fixture()
            for k,v in raw.items():
                path = root / (k+".json")
                path.write_bytes(v)
                p["files"][k] = {"name":path.name,"sha256":digest(v)}
            profile, out = root/"profile.json",root/"out.json"
            profile.write_bytes(encoded(p))
            args = [sys.executable,"-B",command,str(profile),digest(encoded(p)),str(out)]
            def run():
                return subprocess.run(args,capture_output=True,check=False)
            res = run()
            self.assertEqual(0,res.returncode,res.stderr)
            self.assertFalse(json.loads(out.read_bytes())["executable"])
            self.assertNotEqual(0,run().returncode)
            (root/"oldConfig.json").write_bytes(b"private data modified")
            args[-1] = str(root/"second.json")
            res = run()
            self.assertNotEqual(0,res.returncode)
            self.assertFalse(Path(args[-1]).exists())
            self.assertNotIn(b"never-print",res.stdout+res.stderr)
            p["files"]["oldConfig"]["name"] = "../other.json"
            profile.write_bytes(encoded(p))
            args[-2] = digest(encoded(p))
            self.assertNotEqual(0,run().returncode)
            self.assertFalse(Path(args[-1]).exists())


if __name__ == "__main__":
    unittest.main()
