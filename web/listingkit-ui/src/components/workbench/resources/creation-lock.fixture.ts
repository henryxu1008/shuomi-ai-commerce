// Model Web Locks' non-queued, same-origin exclusion for these jsdom pages.
export function installCreationLocks() {
  const held = new Set<string>();
  Object.defineProperty(navigator, "locks", { configurable: true, value: {
    async request(name: string, options: LockOptions | (() => unknown), run: (lock: {name: string} | null) => Promise<unknown>) {
      // Upload recovery uses the standard two-argument overload.
      if (typeof options === "function") return options();
      if (!options.ifAvailable) throw Error("Must not queue an old click");
      if (held.has(name)) return run(null);
      held.add(name);
      try { return await run({name}); }
      finally { held.delete(name); }
    },
  } });
}
