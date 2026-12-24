import { Controller, type CaptureTab } from './controller';
import { capturePageSource, validatePlatformCapture } from './platforms';
import { entryError, entryMessages, type EntryError } from './entry-errors';
import { pageMessage, pageSender, type PageState } from './page-messages';
import { ReturnSession } from './return-session';
import { UUID } from './validation';
import { extractTab } from './capture-tab';
import { FamilyBridge, isFamilyCommand } from './amazon/family-bridge';
import { DraftStore } from './draft-store';
declare const APP_CAPTURE_URL: string;
declare const APP_AMAZON_CAPTURE_URL: string;

async function extractCurrent(target?: CaptureTab) {
  const tabs: readonly CaptureTab[] = target ? [target] : await chrome.tabs.query({ active: true, currentWindow: true });
  if (tabs.length !== 1) throw Error('INVALID_PAGE');
  return (await extractTab(tabs[0])).payload;
}
const location = new ReturnSession(chrome.storage?.session);
const drafts = new DraftStore();
let revision: string = crypto.randomUUID();
const locate = async () => { const tabs = await chrome.tabs.query({active:true,currentWindow:true}); if (tabs.length !== 1) throw Error('INVALID_PAGE'); return tabs[0]; };
const newController = (restoreLatest=true) => new Controller(drafts, locate, APP_CAPTURE_URL, extractCurrent, async url => {
  const tab = await chrome.tabs.create({ url });
  if (tab.id === undefined) throw Error('HANDOFF_UNAVAILABLE');
  return tab.id;
}, () => chrome.runtime.id, validatePlatformCapture,
  source => capturePageSource(source).platform === 'amazon' ? APP_AMAZON_CAPTURE_URL : APP_CAPTURE_URL,
  async id => {
    const target = new URL(controller.recoveryURL()??'');
    const current = new URL((await chrome.tabs.get(id)).url??'');
    const params=new URLSearchParams(current.hash.slice(1)),key=new URLSearchParams(target.hash.slice(1)).get('operationKey');
    if(!key||current.origin!==target.origin||current.pathname!==target.pathname||current.search||current.username||current.password
      || params.get('operationKey')!==key&&params.get('idempotencyKey')!==key)throw Error('ORIGINAL_TAB_UNAVAILABLE');
    const tab = await chrome.tabs.update(id, { active: true });
    if (!tab || tab.id !== id || !Number.isInteger(tab.windowId) || tab.windowId < 0) throw Error('ORIGINAL_TAB_UNAVAILABLE');
    await chrome.windows.update(tab.windowId, { focused: true });
  }, { prepare: source => location.prepare(source, revision), bind: id => location.bind(id, revision), tabID: () => location.tabID(),
    open: async (source, url) => {
      const original = location.tabID(), target = new URL(url);
      const params = new URLSearchParams(target.hash.slice(1));
      const key = params.get('idempotencyKey'), nonce = params.get('handoffId');
      if (!nonce) throw Error('HANDOFF_UNAVAILABLE');
      let own: chrome.tabs.Tab | undefined;
      if (original !== undefined) try {
        const tab = await chrome.tabs.get(original), current = new URL(tab.url ?? '');
        const params = new URLSearchParams(current.hash.slice(1));
        if (current.origin === target.origin && current.pathname === target.pathname && !current.search && !current.username && !current.password
          && (params.get('idempotencyKey') === key || params.get('operationKey') === key)) own = tab;
      } catch { /* A missing/reassigned tab is never guessed or navigated. */ }
      if(location.state!=='none')await location.clear(); await location.prepare(source, revision);
      const tab = own ? await chrome.tabs.update(own.id!, {url,active:true}) : await chrome.tabs.create({url});
      if (!tab || tab.id === undefined) throw Error('HANDOFF_UNAVAILABLE');
      await location.bind(tab.id, revision, nonce); if (tab.windowId !== undefined) await chrome.windows.update(tab.windowId,{focused:true}); return tab.id;
    },
     handoffSession: {
       load: async () => { await location.ready; return location.handoff; },
       assertCurrent: (tab, nonce) => { location.assertHandoff(tab, nonce); },
       remember: binding => location.rememberHandoff(binding),
     } },restoreLatest);
let controller = newController();
const family = new FamilyBridge(() => controller, location, drafts, APP_AMAZON_CAPTURE_URL);
let resetting: Promise<void> | undefined;
let initializationFailure=false;
const ready = Promise.all([location.ready, family.ready, drafts.ready, controller.ready]).then(() => { if (location.revision) revision = location.revision; else if(family.revision) revision = family.revision; }).catch(()=>{initializationFailure=true;});
function assertReady(){if(initializationFailure)throw Error('DRAFT_CORRUPT');}
let error: EntryError | undefined;
const commandName = 'capture-current-product';
const isBusy = () => Boolean(resetting) || controller.isBusy() || family.busy;
function entrySnapshot() {
  return { ...controller.snapshot(), revision, loading: isBusy(), sourceURL: controller.snapshot().sourceURL ?? location.sourceURL ?? null,
    returnState: !location.unavailable&&controller.snapshot().captured ? 'available' as const : location.state, error: location.unavailable ? 'RETURN_STATE_UNAVAILABLE' as const : error };
}
async function snapshot() {
  let shortcut: string | null = null;
  try { shortcut = (await chrome.commands.getAll()).find(command => command.name === commandName)?.shortcut ?? ''; }
  catch { /* Unknown assignment is different from an unassigned shortcut. */ }
  return { ...entrySnapshot(), shortcut, ...(location.state!=='available' && family.active ? {family:await family.status()} : {}) };
}
async function report(code?: EntryError) {
  error = code;
  try {
    await chrome.action.setBadgeText({ text: code ? '!' : '' });
    await chrome.action.setTitle({ title: code ? `商品采集：${entryMessages[code]}（打开扩展查看）` : '商品采集 · 采集并在应用确认' });
  } catch { /* A badge failure cannot change a capture/handoff result. */ }
}
async function perform(type: string, tab?: CaptureTab) {
  assertReady();
  if (type !== 'popup.status') {
    if (resetting || family.busy) throw Error('ACTION_IN_PROGRESS');
    location.assertReadable();
    family.location.assertReadable();
    if(family.active && location.state!=='available' && type!=='popup.new'){await family.focus();return;}
  }
  switch (type) {
    case 'popup.captureAndHandoff':
      if (location.state === 'available') { await controller.returnToApplication(); break; }
      if (location.state === 'uncertain' && !controller.snapshot().captured && !controller.isBusy()) throw Error('HANDOFF_UNAVAILABLE');
      if (!controller.isBusy() && !controller.snapshot().captured) revision = crypto.randomUUID();
      await controller.captureAndHandoff(tab); break;
    case 'popup.return': await controller.returnToApplication(); break;
    case 'popup.new':
      await reset(); break;
    case 'popup.status': return;
    default: throw Error('INVALID_MESSAGE');
  }
  await report();
}
function reset(captureTab?: CaptureTab, scope?: 'family') {
  if (isBusy()) throw Error('ACTION_IN_PROGRESS');
  location.assertReadable();
  resetting = Promise.resolve().then(async () => {
    if(family.active)await family.abandonInterrupted();
    await location.clear();
    controller = newController(false); await controller.ready; revision = crypto.randomUUID();
    // Reserve the new entry before releasing reset's async busy boundary.
    if (captureTab) { if(scope==='family')await family.begin(captureTab,revision);else await controller.captureAndHandoff(captureTab); }
  }).finally(() => { resetting = undefined; });
  return resetting;
}
async function pageSnapshot(sourceURL: string): Promise<PageState> {
  const state = entrySnapshot();
  return { revision, loading: state.loading, captured: state.captured, handed: state.handed, sameProduct: state.sourceURL === sourceURL, returnState: initializationFailure ? 'uncertain' : state.returnState, ...(!initializationFailure && location.state!=='available' && family.active ? {family:await family.status()} : {}) };
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if(isFamilyCommand(message)) {
    void (async()=>{await ready;try{assertReady();respond({ok:true,result:await family.handle(message,sender)});}catch(e){respond({ok:false,code:entryError(e)});}})();
    return true;
  }
  if (pageMessage(message)) {
    const target = pageSender(sender);
    if (!target) return false;
    void (async () => {
      await ready;
      try { assertReady(); }
      catch (failure) { respond({ ok: false, code: entryError(failure), state: await pageSnapshot(target.sourceURL) }); return; }
      try {
        const check = await chrome.scripting.executeScript({ target: { tabId: target.id, documentIds: [target.documentId] }, world: 'ISOLATED', func: () => document.URL });
        if (check.length !== 1 || check[0].frameId !== 0 || check[0].documentId !== target.documentId
          || capturePageSource(check[0].result as string).sourceURL !== target.sourceURL) throw Error('PAGE_CHANGED');
      } catch { respond({ ok: false, code: 'PAGE_CHANGED', state: await pageSnapshot(target.sourceURL) }); return; }
      try {
        if (message.type !== 'page.status') {
          // Compare and reserve/reset synchronously after document validation.
          if (message.revision !== revision) throw Error('ENTRY_CHANGED');
          if (message.type === 'page.capture' && !family.active && (isBusy() || controller.snapshot().captured || location.state !== 'none')) throw Error('ENTRY_CHANGED');
          if (message.type === 'page.return' && !family.active && location.state !== 'available' && !controller.snapshot().captured) throw Error('ORIGINAL_TAB_UNAVAILABLE');
          if (message.type === 'page.newCapture') { await reset(target, message.scope); await report(); }
          else if(family.active && location.state!=='available'){await family.focus();}
          else if(message.type==='page.capture' && message.scope==='family'){await family.begin(target,revision);await report();}
          else await perform(message.type === 'page.return' ? 'popup.return' : 'popup.captureAndHandoff', target);
        }
        const code = entrySnapshot().error;
        respond({ ok: !location.unavailable, ...(code ? { code } : {}), state: await pageSnapshot(target.sourceURL) });
      } catch (failure) {
        const code = entryError(failure); await report(code);
        respond({ ok: false, code, state: await pageSnapshot(target.sourceURL) });
      }
    })();
    return true;
  }
  if (sender.id===chrome.runtime.id&&sender.url===chrome.runtime.getURL('popup.html')&&!sender.tab&&message&&['popup.drafts','popup.restoreDraft','popup.removeDraft'].includes(message.type)) {
    void(async()=>{await ready;try{
      const keys=Object.keys(message);
      if(message.type==='popup.drafts'){if(keys.length!==1)throw Error('INVALID_MESSAGE');respond({ok:true,drafts:await drafts.summaries()});return;}
      if(keys.length!==3||!UUID.test(message.id)||!Number.isInteger(message.expectedRevision)||message.expectedRevision<1)throw Error('INVALID_MESSAGE');
      if(isBusy())throw Error('ACTION_IN_PROGRESS');
      resetting=(async()=>{
        if(message.type==='popup.removeDraft'){
          await drafts.remove(message.id,message.expectedRevision);await family.forget(message.id);
          if(controller.draftID===message.id){await location.clear();controller=newController(false);await controller.ready;revision=crypto.randomUUID();}
        }else{
          assertReady();const d=await drafts.get(message.id);if(!d||d.revision!==message.expectedRevision||['capturing','sending'].includes(d.phase))throw Error('DRAFT_CHANGED');
          if(family.active)await family.abandonInterrupted();
          await location.clear();revision=d.id;
          if(d.payload){await controller.restore(d.id);await controller.returnToApplication();}
          else{await family.select(d.id);await family.focus();}
        }
      })().finally(()=>{resetting=undefined;});await resetting;
      respond({ok:true,drafts:await drafts.summaries(),reloadRequired:initializationFailure});
    }catch(e){respond({ok:false,code:entryError(e)});}})();return true;
  }
  if (sender.id !== chrome.runtime.id || sender.url !== chrome.runtime.getURL('popup.html') || sender.tab
    || !message || typeof message.type !== 'string'
    || (message.type === 'popup.new' ? Object.keys(message).length !== 2 || typeof message.revision !== 'string' || !UUID.test(message.revision)
      : Object.keys(message).length !== 1)) return false;
  void (async () => {
    await ready;
    try {
      if (message.type === 'popup.new' && message.revision !== revision) throw Error('ENTRY_CHANGED');
      await perform(message.type); respond({ ok: !location.unavailable, state: await snapshot() });
    }
    catch (failure) {
      const code = entryError(failure); await report(code);
      respond({ ok: false, code, state: await snapshot() });
    }
  })();
  return true; // Compatible asynchronous response in Chrome and Edge.
});
chrome.commands.onCommand.addListener((command, tab) => {
  if (command !== commandName) return;
  void (async () => {
    await ready;
    try {
      if (location.state === 'none' && !controller.snapshot().handed && (!tab || tab.id === undefined || !tab.url)) throw Error('INVALID_PAGE');
      await perform('popup.captureAndHandoff', tab ? { id: tab.id, url: tab.url } : undefined);
    } catch (failure) { await report(entryError(failure)); }
  })();
});
chrome.runtime.onMessageExternal.addListener((message, sender, respond) => {
  void (async () => {
    await ready;
    for (;;) {
      await resetting?.catch(() => {});
      const answered = await location.run(async () => {
        // Never wait for a transition while holding its navigation queue.
        if (resetting) return false;
        assertReady();
        respond(await controller.message(message, sender));
        return true;
      });
      if (answered) return;
    }
  })().catch(e => respond({version:2,code:entryError(e)}));
  return true;
});

chrome.tabs.onRemoved?.addListener(id=>{void ready.then(()=>family.closed(id)).catch(()=>report('FAMILY_INTERRUPTED'));});
