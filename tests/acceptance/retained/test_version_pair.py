import copy
import unittest
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "deployments" / "docker" / "retained"))

from version_pair import OFF, ON, assert_candidate, expected_body, verify_live


def original():
    guard = "/opt/shuomi/retained/entry"
    entrypoint = [guard, "-config", "/opt/shuomi/retained/policy.json", "-profile", "app", "--", "/app/run"]
    return {
        "Id": "container-old", "Name": "/local-old", "Image": "sha256:" + "a"*64,
        "Path": guard, "Args": entrypoint[1:],
        "Config": {"Entrypoint": entrypoint, "Cmd": [], "Env": ["RUN_MODE=fixture"],
                   "Labels": {"com.docker.compose.project": "keep"}, "User": "1001",
                   "Healthcheck": {"Test": ["CMD", "health"]}},
        "HostConfig": {"NetworkMode": "container:holder", "AutoRemove": False,
                       "Privileged": False, "RestartPolicy": dict(ON),
                       "Mounts": [{"Type":"bind","Target":"/opt/shuomi/retained","ReadOnly": True}]},
        "Mounts": [{"Destination": "/opt/shuomi/retained", "Type": "bind", "RW": False,
                    "Source": "/operator/verified"}],
        "State": {"Running": True, "Restarting": False, "StartedAt": "first",
                  "Health": {"Status": "healthy"}},
    }


class PayloadTests(unittest.TestCase):
    def test_successor_preserves_entry_and_is_unarmed(self):
        old=original()
        target={"id":"sha256:"+"b"*64,"labels":{"com.docker.compose.project":"ignore","image":"new"}}
        payload=expected_body(old,target,"fixture")
        self.assertEqual(payload["Entrypoint"],old["Config"]["Entrypoint"])
        self.assertEqual(payload["HostConfig"]["Mounts"],old["HostConfig"]["Mounts"])
        self.assertEqual(payload["HostConfig"]["RestartPolicy"],OFF)
        self.assertEqual(old["HostConfig"]["RestartPolicy"],ON)
        self.assertEqual(payload["Labels"]["com.docker.compose.project"],"keep")

    def test_rejects_unreviewed_startup_mount_and_epoch(self):
        old=original()
        new=copy.deepcopy(old)
        new["Mounts"][0]["RW"]=True
        with self.assertRaises(RuntimeError):
            expected_body(new,{"id":"sha256:"+"b"*64,"labels":{}},"fixture")
        new=copy.deepcopy(old)
        new["State"]["StartedAt"]="different boot"
        with self.assertRaises(RuntimeError):
            verify_live(old,new)

    def test_record_cannot_be_accepted_after_early_arming(self):
        old=original()
        payload=expected_body(old,{"id":"sha256:"+"b"*64,"labels":{}},"fixture")
        new=copy.deepcopy(old)
        new["Image"]=payload["Image"]
        new["Config"]["Labels"]=payload["Labels"]
        with self.assertRaisesRegex(RuntimeError,"auto-start"):
            assert_candidate(old,new,payload)
