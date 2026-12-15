import type {AIScope} from "@/lib/api/ai-workbench";

// This one-use navigation hint lives only in the current browser document.
// It contains neither the product nor the user's text. All data is reread.
let intent: {key:string; until:number} | undefined;

export function titleReturnKey(scope:AIScope, access:string, conversation:string, message:string, before:number, task:string, applied=false) {
  return JSON.stringify([scope.userId,scope.organizationId,access,conversation,message,before,task,applied]);
}

export function requestTitleReturn(key:string) {
  intent = {key, until:Date.now()+60_000};
}

export function consumeTitleReturn(key:string) {
  const pending = intent;
  intent = undefined;
  return pending?.key===key && pending.until>=Date.now();
}
