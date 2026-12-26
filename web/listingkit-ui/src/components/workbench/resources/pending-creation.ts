import { z } from "zod";
import { pendingPayloadDigest } from "./pending-payload";

const markers = z.record(z.string().regex(/^[a-f0-9]{64}$/), z.uuid());

export class CreationBlocked extends Error {}
export type CreationMarker = { key: string; replay: boolean; clear: () => void };

function read(slot: string) {
  const raw = localStorage.getItem(slot);
  return raw === null ? {} : markers.parse(JSON.parse(raw));
}

export function hasCreation(slot: string) {
  try { return localStorage.getItem(slot) !== null; }
  catch { return false; }
}

// Lock the dictionary before hashing. A competing click must not queue behind
// a successful request and then find an empty slot. Only the owner service
// can settle the command, the browser retains no name, files or request body.
export async function withCreation(
  slot: string, payload: unknown, proposed: string, retry: boolean,
  submit: (marker: CreationMarker) => Promise<void>, signal?: AbortSignal,
) {
  const unavailable = "无法核实或保存原请求编号，尚未提交。请检查浏览器存储和跨页锁定功能后再试。";
  const changed = "原创建记录已变化，尚未提交。请刷新页面，核对最新结果。";
  let started = false;
  try {
    const before = localStorage.getItem(slot);
    await navigator.locks.request(slot, { ifAvailable: true }, async lock => {
      if (!lock) throw new CreationBlocked("另一页面正在提交，请稍后核对结果。");
      const digest = await pendingPayloadDigest(JSON.stringify([slot, payload]));
      if (signal?.aborted) throw new CreationBlocked("当前身份或权限已变化，尚未提交。请重新核对。");
      if (before !== localStorage.getItem(slot)) throw new CreationBlocked(changed);
      const saved = read(slot);
      if (retry && saved[digest] !== proposed) throw new CreationBlocked(changed);
      const key = saved[digest] ?? proposed;
      if (!saved[digest]) {
        const value = JSON.stringify({ ...saved, [digest]: key });
        localStorage.setItem(slot, value);
        if (localStorage.getItem(slot) !== value) throw new CreationBlocked(unavailable);
      }
      started = true;
      await submit({ key, replay: !!saved[digest], clear() {
        const current = read(slot);
        if (current[digest] !== key) return;
        delete current[digest];
        if (Object.keys(current).length === 0) localStorage.removeItem(slot);
        else localStorage.setItem(slot, JSON.stringify(current));
      } });
    });
  } catch (error) {
    if (started || error instanceof CreationBlocked) throw error;
    throw new CreationBlocked(unavailable);
  }
}
