"""No host state, network, Temporal or scheduler required."""
import copy
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "deployments" / "docker" / "retained"))
from model_guard import Guard, Hold, FXHistory, history_digest


def meta():
    return {"protectedExistingRoutesAndAccounts": ["1|"+"a"*64]*3 + ["1"]*4,
            "publicDescriptiveCacheCounts": ["1", "2"], "protectedStores": {"store": ["original"]}}


class GuardTests(unittest.TestCase):
    def test_process_pin_and_sanitized_errors(self):
        with patch("model_guard.subprocess.run") as run:
            with self.assertRaises(Hold):
                Guard(Path(__file__), "0"*64).bootstrap(lambda _: [], meta())
            run.assert_not_called()
            import hashlib
            executable = Path(__file__)
            guard = Guard(executable, hashlib.sha256(executable.read_bytes()).hexdigest())
            run.return_value.returncode = 1
            run.return_value.stderr = b"private data"
            with self.assertRaises(Hold) as caught:
                guard.bootstrap(lambda _: [], meta())
            self.assertNotIn("private", str(caught.exception))

    def test_advance_all_phases_and_reject_rewind(self):
        guard = Guard(Path(__file__), "a"*64)
        anchor = meta()
        legacy = anchor["protectedExistingRoutesAndAccounts"][:3]
        state = {"Legacy": legacy, "Fixed": legacy[:2], "Chains": {"cap": ["a"*64]}}
        reader = lambda _: [json.dumps({"Legacy": state["Legacy"]})]
        seen = []

        def verifier(flag, doc=None):
            if flag == "--query":
                return b"SELECT ..."
            seen.append(doc["Before"])
            return json.dumps(state).encode()

        with patch.object(guard, "_run", verifier):
            before = guard.bootstrap(reader, anchor)
            saved = copy.deepcopy(before)
            self.assertEqual(seen, [{"Legacy": legacy}])
            state["Legacy"][1] = "2|"+"b"*64
            state["Chains"]["cap"].append("b"*64)
            backup = guard.advance(reader, before, meta())
            self.assertEqual(backup["protectedExistingRoutesAndAccounts"][:3], state["Legacy"])
            guard.advance(reader, before, meta())
            self.assertEqual(seen[-1], backup["modelSeal"])
            self.assertEqual(before, saved)
            for key in ("protectedStores", "modelSeal", "protectedExistingRoutesAndAccounts"):
                bad = copy.deepcopy(before)
                del bad[key]
                with self.assertRaises(Hold):
                    guard.advance(reader, bad, meta())
            bad = meta()
            bad["protectedExistingRoutesAndAccounts"][-1] = "0"
            with self.assertRaises(Hold):
                guard.advance(reader, before, bad)
            with self.assertRaises(Hold):
                guard.advance(reader, before, {**meta(), "protectedStores": {}})
            with self.assertRaises(Hold):
                guard.advance(reader, before, {**meta(), "publicDescriptiveCacheCounts": ["1", "1"]})
            with self.assertRaises(Hold):
                guard.bootstrap(reader, anchor)

    def test_fx_timer_may_advance_without_rewriting_prefix(self):
        timer = {"eventType": "EVENT_TYPE_TIMER_STARTED", "id": "1"}
        events = [timer]
        frame = {"runID": "same", "eventCount": 1, "historySHA256": history_digest(events)}
        guard = FXHistory()
        guard.observe(frame, "same", events)
        advanced = events + [{"eventType": "EVENT_TYPE_TIMER_FIRED"}, dict(timer, id="3")]
        guard.observe(frame, "same", advanced)
        for run, bad in [("different", advanced), ("same", events),
                         ("same", [dict(timer, id="2")] + advanced[1:]),
                         ("same", advanced + [{"eventType": "EVENT_TYPE_ACTIVITY_TASK_STARTED"}])]:
            with self.assertRaises(Hold):
                guard.observe(frame, run, bad)
