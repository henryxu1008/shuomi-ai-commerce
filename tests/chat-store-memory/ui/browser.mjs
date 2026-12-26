import { createServer } from "node:http";
import { once } from "node:events";
import { join } from "node:path";
import { chromium, expect } from "@playwright/test";
import next from "next";

// Test-only private Next instance. The real API host came from httptest, not
// the browser. No profile reuse, redirects off-machine or execution endpoints.
const host = "127.0.0.1";
const token = process.env.SM4_SCREEN_TOKEN;
if (!token || !process.env.SM4_SYNTHETIC?.startsWith("http://127.0.0.1:"))
  throw new Error("Launch only via the isolated fixture.");
const app = next({ dev: true, dir: process.cwd(), hostname: host, webpack: true });
const server = createServer();
let browser;
let success = false;
try {
  await app.prepare();
  server.on("request", app.getRequestHandler());
  server.on("upgrade", app.getUpgradeHandler());
  server.listen(0, host);
  await once(server, "listening");
  const origin = "http://" + host + ":" + server.address().port;
  browser = await chromium.launch({
    channel: process.platform === "win32" ? "msedge" : "chromium", headless: true,
    args: ["--disable-background-networking", "--no-first-run", "--disable-sync", "--disable-component-update"],
  });
  const responses = [];
  const errors = [];
  const external = [];
  const shots = process.env.SM4_EVIDENCE;
  async function shot(page, tag) {
    await expect.poll(() => page.evaluate(() =>
      document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    if (shots) await page.screenshot({ path: join(shots, tag + ".png"), animations: "disabled", fullPage: true });
  }
  async function open(width, height) {
    const context = await browser.newContext({
      viewport: { width, height }, locale: "zh-CN", timezoneId: "Asia/Shanghai",
      reducedMotion: "reduce", serviceWorkers: "block", hasTouch: width === 390, isMobile: width === 390,
    });
    await context.route("**/*", route => {
      const r = route.request();
      const url = new URL(r.url());
      if (url.origin !== origin) {
        external.push(url.origin);
        return route.abort();
      }
      return url.pathname === "/api" ?
        route.continue({ headers: { ...r.headers(), "x-sm4-test": token } }) : route.continue();
    });
    const p = await context.newPage();
    p.setDefaultTimeout(15000);
    p.on("pageerror", e => errors.push(e.message.slice(0, 160)));
    p.on("response", r => {
      if (r.url() === origin + "/api") {
        const body = r.request().postDataJSON();
        responses.push({ op: body.op, code: r.status(), withRef: Boolean(body.preference), chat: body.chat });
      }
    });
    await p.goto(origin, { waitUntil: "networkidle", timeout: 60000 });
    return p;
  }

  const click = (page, name) => page.getByRole("button", { name, exact: true }).click();
  const choose = (page, which) => page.getByRole("combobox", { name: "本次店铺" }).selectOption(which);
  const value = page => page.getByRole("checkbox", { name: "本次使用标题偏好" });
  const read = (page, s) => expect(page.getByText(s, { exact: true }).first()).toBeVisible({ timeout: 14000 });
  const fresh = async p => {
    const r = p.waitForResponse(res => res.request().method() === "POST" && res.request().postDataJSON().op === "create");
    await click(p, "新建会话");
    expect((await r).status()).toBe(200);
    await expect(p.getByRole("combobox")).toHaveValue("");
    await expect(value(p)).toHaveCount(0);
    await expect(p.getByRole("button", { name: "本店最近的标题任务" })).toHaveCount(0);
  };
  for (const [width, height] of [[1440, 900], [390, 844]]) {
    const begin = responses.length;
    const p = await open(width, height);
    const stale = await open(width, height);
    try {
      await expect(p.getByRole("combobox")).toHaveValue("");
      await expect(value(p)).toHaveCount(0);
      await choose(p, "north");
      await read(p, "未设置标题偏好");
      await click(p, "设置偏好");
      await p.keyboard.press("Escape");
      await expect(p.getByRole("dialog")).toHaveCount(0);
      await expect(p.getByRole("button", { name: "设置偏好" })).toBeFocused();
      await click(p, "设置偏好");
      await shot(p, width + "-save");
      await click(p, "确认记住");
      await expect(value(p)).toBeChecked();
      await click(p, "管理偏好");
      await expect(p.getByText(/本次会话 · .* 保存/)).toBeVisible();
      await click(p, "关闭");

      await fresh(p);
      await choose(p, "south");
      await read(p, "未设置标题偏好");
      await click(p, "本店最近的标题任务");
      await read(p, "暂时没有可查看的标题任务。");
      await choose(p, "north");
      await expect(value(p)).toBeChecked();
      await click(p, "管理偏好");
      await expect(p.getByText(/之前的会话 · .* 保存/)).toBeVisible();
      await shot(p, width + "-provenance");
      await click(p, "关闭");
      await click(p, "本店最近的标题任务");
      const rows = p.locator(".list-row");
      await expect(rows).toHaveCount(5);
      await expect(p.getByRole("dialog")).toHaveCount(0);
      await shot(p, width + "-recent");
      await p.getByRole("button", { name: /已中断/ }).click();
      await read(p, "商品标题 · 已中断");
      await expect(p.getByRole("dialog").getByRole("button")).toHaveCount(1);
      await click(p, "关闭");
      await p.getByRole("button", { name: /结果待确认/ }).click();
      await read(p, "商品标题 · 结果待确认");
      await expect(p.getByRole("dialog").getByRole("button")).toHaveCount(1);
      await shot(p, width + "-unknown");
      await p.getByText("查看完整编号").click();
      const firstId = await p.locator("dd").first().innerText();
      await click(p, "关闭");
      await p.getByRole("button", { name: /结果待确认/ }).click();
      await p.getByText("查看完整编号").click();
      await expect(p.locator("dd").first()).toHaveText(firstId);
      await click(p, "关闭");
      await click(p, "本店最近的标题任务");
      await p.getByLabel("本次要求").fill("标题保留品牌和尺寸。");
      await shot(p, width + "-compose");
      await click(p, "准备标题");
      await read(p, "标题方案已准备，尚未生成。");

      await fresh(p);
      await choose(p,"north");
      await expect(value(p)).toBeChecked();
      await value(p).uncheck();
      await read(p, "本次不用");
      await p.getByLabel("本次要求").fill("这次只用商品原名。");
      await click(p, "准备标题");
      await read(p, "标题方案已准备，尚未生成。");

      await fresh(p);
      await choose(p, "north");
      await expect(value(p)).toBeChecked();
      await choose(stale, "north");
      await expect(value(stale)).toBeChecked();
      await click(stale, "管理偏好");
      await stale.getByLabel("不用促销语").check();
      await click(p, "管理偏好");
      await click(p, "忘记偏好");
      await click(p, "取消");
      await click(p, "忘记偏好");
      await shot(p, width + "-forget");
      await click(p, "确认忘记");
      await read(p, "未设置标题偏好");
      await click(stale, "保存更改");
      await read(stale, "记录已变化，请重新选择店铺查看。");
      await expect(value(stale)).toHaveCount(0);
      await stale.context().close();
      await p.reload({ waitUntil: "networkidle" });
      await expect(p.getByRole("combobox")).toHaveValue("");
      await choose(p, "north"); await read(p, "未设置标题偏好");
      await click(p, "本店最近的标题任务");
      await p.getByRole("button", { name: /结果待确认/ }).click();
      await p.getByText("查看完整编号").click();
      await expect(p.locator("dd").first()).toHaveText(firstId);
      await click(p, "关闭");
      const log = responses.slice(begin);
      expect(log.filter(x => x.op === "change").map(x=>x.code)).toEqual([200,200,409]);
      expect(log.filter(x => x.op === "prepare").map(x=>x.withRef)).toEqual([true,false]);
      expect(log.filter(x => x.op === "prepare").every(x=>x.code===200)).toBeTruthy();
      expect(log.filter(x=>x.code !== 200).map(x=>x.code)).toEqual([409]);
      expect(new Set(log.filter(x=>x.op==="prepare").map(x=>x.chat)).size).toEqual(2);
      expect(log.filter(x=>x.op==="tasks").length).toBeGreaterThanOrEqual(6);
      console.log(width+"x"+height+": consent, origin, cross-chat, store reset, choose original receipt, skip, forget, stale conflict, reload PASS");
    } catch (error) {
      console.warn("Observed:",await p.locator("body").innerText({timeout:1000}).then(s=>s.slice(-400)).catch(()=>"no body"));
      console.warn("Last routes:",responses.slice(-4).map(x=>x.op+"="+x.code),errors);
      await shot(p,width+"-failure").catch(()=>{});
      throw error;
    } finally {
      await p.context().close();
    }
  }
  expect(errors).toEqual([]);
  expect(external).toEqual([]);
  console.log("PRIVATE_BROWSER_PASS", browser.version());
  success = true;
} catch (e) {
  console.error(String(e).slice(0,1200));
} finally {
  if (browser) await browser.close();
  server.closeAllConnections();
  server.close();
  await app.close();
  process.exit(success ? 0 : 1);
}
