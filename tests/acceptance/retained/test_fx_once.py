import io
import json
import sys
import tempfile
import unittest
from contextlib import contextmanager
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "deployments" / "docker" / "retained"))
from version_pair import IsolatedColdFX


class IsolatedFixture:
    """Process protocol fixture only: never opens a service, DB or Temporal."""
    run_id = "56795743-0db7-4c5b-a335-19ef09167131"
    proof = "a" * 64

    def __init__(self, root, fault):
        self.root, self.fault, self.calls, self.lock = root, fault, [], False

    @contextmanager
    def exclusive_original_release(self):
        assert not self.lock
        self.lock = True
        try:
            yield self
        finally:
            self.lock = False

    def call(self, s):
        assert self.lock
        self.calls.append(s)

    def original_receipt_dir(self):
        return self.root

    def verify_isolated_original(self, run):
        self.call("proof")
        assert run == self.run_id
        return "b" * 64 if self.fault == "changed proof" and self.calls.count("proof") == 3 else self.proof

    def check_original_non_fx_prerequisites(self, proof):
        self.call("pre")
        if self.fault == "failed old gate":
            raise RuntimeError("failed original SQL/Temporal/OIDC prerequisite")

    def frozen_helper_frame(self, run, proof):
        frame = {"Installation": proof, "Task": {"TickRun": run if self.fault != "foreign" else "other"}}
        if self.fault in ("expired proof", "changed queue proof"):
            frame["QueueEvidence"] = {"Rows": [{"Scheduled": 29}]}
        return frame

    def read_original_expired_fx_queue(self, run, proof):
        self.call("queue proof")
        return {"Rows": [{"Scheduled": 30 if self.fault == "changed queue proof" and self.calls.count("queue proof") == 2 else 29}]}

    @contextmanager
    def start_isolated_original_helper(self):
        self.call("start")
        if self.fault == "lost launch":
            raise RuntimeError("unknown")
        run = self.run_id
        rec = json.loads((self.root / "cold-fx" / run / "attempt.json").read_text())
        assert rec["phase"] == "unknown"
        challenge = {"Installation": self.proof, "Nonce": "f" * 64}
        if self.fault == "invalid nonce":
            challenge["Nonce"] = "bad"
        response = b"tick-delivered-owner-stopped\n" if self.fault != "lost reply" else b""
        self.stdin = io.BytesIO()
        self.stdout = io.BytesIO(json.dumps(challenge).encode() + b"\n" + response)
        yield self
        if self.fault == "lost container exit":
            raise RuntimeError("container exit unknown")

    def wait(self, timeout):
        self.call("exitcode")
        return int(self.fault == "bad exit")

    def require_helper_exited_and_exclusive(self, run, proof):
        self.call("stop")
        if self.fault == "exit unknown":
            raise RuntimeError("unknown worker")

    def check_original_full_idle(self, proof):
        self.call("full idle")
        if self.fault == "late work":
            raise RuntimeError("changed original idle")


class ColdFX(unittest.TestCase):
    def test_one_shot_fails_closed(self):
        for fault in ("ok", "failed old gate", "foreign", "lost launch", "changed proof", "invalid nonce", "lost reply", "bad exit", "lost container exit", "exit unknown", "late work", "expired proof", "changed queue proof"):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as root:
                host = IsolatedFixture(Path(root), fault)
                op = IsolatedColdFX(host)
                if fault in ("ok", "expired proof"):
                    self.assertEqual(op.run(host.run_id)["phase"], "isolated-verified")
                    if fault == "ok":
                        self.assertEqual(host.calls, ["proof", "pre", "proof", "start", "pre", "proof", "exitcode", "stop", "full idle"])
                    else:
                        self.assertEqual(host.calls.count("queue proof"), 2)
                        self.assertLess(host.calls.index("queue proof"), host.calls.index("start"))
                else:
                    with self.assertRaises(RuntimeError):
                        op.run(host.run_id)
                if "start" in host.calls:
                    self.assertEqual(host.calls.count("stop"), 1)
                    self.assertGreater(host.calls.index("stop"), host.calls.index("start"))
                    if fault not in ("ok", "expired proof", "late work"):
                        self.assertNotIn("full idle", host.calls)
                path = Path(root) / "cold-fx" / host.run_id / "attempt.json"
                if fault == "failed old gate":
                    self.assertFalse(path.exists())
                    self.assertNotIn("start", host.calls)
                else:
                    state = json.loads(path.read_text())
                    self.assertEqual(state["phase"], "isolated-verified" if fault in ("ok", "expired proof") else "unknown")
                    with self.assertRaises(FileExistsError):
                        op.run(host.run_id)
                    self.assertLessEqual(host.calls.count("start"), 1)
                self.assertFalse(host.lock)
