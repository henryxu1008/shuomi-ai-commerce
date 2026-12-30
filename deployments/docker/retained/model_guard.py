"""Read-only adapter for a locked retained release. No SQL connection or credentials here."""
import copy
import hashlib
import json
import re
import subprocess


class Hold(RuntimeError):
    """Preserve the current resources and require operator review."""


def require(ok):
    if not ok:
        raise Hold("unverified retained model or scheduler transition")


def history_digest(events):
    raw = json.dumps({"events": events}, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(raw.encode()).hexdigest()


class FXHistory:
    """Use after the existing single-workflow, idle and safe timer window checks."""
    def __init__(self):
        self.last = None

    def observe(self, anchor, run_id, events):
        require(events and events[-1]["eventType"] == "EVENT_TYPE_TIMER_STARTED")
        for prior in (anchor, self.last):
            if prior is not None:
                count = prior["eventCount"]
                require(run_id == prior["runID"] and 0 < count <= len(events)
                        and history_digest(events[:count]) == prior["historySHA256"])
        self.last = {"runID": run_id, "eventCount": len(events), "historySHA256": history_digest(events)}


class Guard:
    """One instance per locked operation. Persist its last observation in the sealed receipt."""
    def __init__(self, executable, sha256):
        self.executable = executable
        self.sha256 = sha256
        self.last = None

    def _run(self, flag, doc=None):
        require(self.executable.is_absolute() and not self.executable.is_symlink()
                and hashlib.sha256(self.executable.read_bytes()).hexdigest() == self.sha256)
        result = subprocess.run([str(self.executable), flag], timeout=30,
                                input=json.dumps(doc).encode() if doc else b"", capture_output=True)
        if result.returncode:
            message = result.stderr.strip()
            if message in (b"invalid or incomplete model history",
                           b"protected model selection, option or history changed",
                           b"price, eligibility or unrecognized maintenance change requires review"):
                raise Hold(message.decode())
            raise Hold("retained verifier did not return a valid observation")
        return result.stdout

    def _observe(self, reader, previous, metadata):
        lines = reader(self._run("--query").decode().strip())
        require(len(lines) == 1)
        try:
            current = json.loads(lines[0])
            state = json.loads(self._run("--verify", {"Before": previous, "Current": current}))
        except (ValueError, UnicodeError):
            raise Hold("unreadable retained observation") from None
        require(isinstance(state, dict) and set(state) == {"Legacy", "Fixed", "Chains"}
                and state["Legacy"] == current["Legacy"] and len(state["Legacy"]) == 3
                and isinstance(state["Chains"], dict) and len(state["Fixed"]) == 2)
        observed = copy.deepcopy(metadata)
        observed["protectedExistingRoutesAndAccounts"][:3] = state["Legacy"]
        observed["modelSeal"] = state
        self.last = copy.deepcopy(observed)
        return observed

    def bootstrap(self, reader, verified_metadata):
        # Only for the original pinned receipt, after checking its public cache prefix.
        require(self.last is None and "modelSeal" not in verified_metadata)
        legacy = verified_metadata["protectedExistingRoutesAndAccounts"][:3]
        return self._observe(reader, {"Legacy": legacy}, verified_metadata)

    def advance(self, reader, anchor, metadata):
        # All non-model state is still exact. Reuse only the last verified
        # descendant of this release's separately authenticated anchor.
        self._validate_anchor(anchor)
        prior = self.last if self.last is not None else anchor
        if self.last is not None:
            self._validate_anchor(prior)
            a, b = anchor["modelSeal"], prior["modelSeal"]
            require(a["Fixed"] == b["Fixed"] and a["Legacy"][2] == b["Legacy"][2])
            for name, chain in a["Chains"].items():
                require(b["Chains"].get(name, [])[:len(chain)] == chain)
        for before in (anchor, prior):
            require(set(metadata) == set(before) - {"modelSeal"})
            for name, value in metadata.items():
                old = before[name]
                if name == "protectedExistingRoutesAndAccounts":
                    require(len(value) >= 3 and value[3:] == old[3:])
                elif name == "publicDescriptiveCacheCounts":
                    require(len(value) == len(old) == 2
                            and all(int(x) >= int(y) for x, y in zip(value, old)))
                else:
                    require(value == old)
        return self._observe(reader, prior["modelSeal"], metadata)

    @staticmethod
    def _validate_anchor(anchor):
        seal = anchor.get("modelSeal")
        require(isinstance(seal, dict) and set(seal) == {"Legacy", "Fixed", "Chains"}
                and isinstance(seal["Chains"], dict) and isinstance(seal["Fixed"], list)
                and len(seal["Fixed"]) == 2 and "protectedStores" in anchor
                and "protectedExistingRoutesAndAccounts" in anchor
                and seal["Legacy"] == anchor["protectedExistingRoutesAndAccounts"][:3]
                and all(chain and all(re.fullmatch("[0-9a-f]{64}", h) for h in chain)
                        for chain in seal["Chains"].values()))
