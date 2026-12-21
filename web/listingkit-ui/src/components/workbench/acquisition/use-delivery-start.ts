import {useLayoutEffect, useRef, useState} from "react";
import {z} from "zod";
import {useResourcePending} from "../resources/resource-pending";
import {ImageSetError, type ImageSetScope} from "@/lib/api/product-image-set";
import {readDeliveryStart, readDeliveryTask, startDeliveryTask} from "@/lib/api/image-delivery";
import {
  deliveryBatchMaxFiles, deliverySourceSchema, deliveryTaskStartSchema,
  type DeliveryAvailability, type DeliverySource, type DeliveryTaskStart,
} from "@/lib/contracts/image-delivery";

const commandSchema = z.strictObject({key:z.uuid(), input:deliveryTaskStartSchema})
  .refine(({key,input})=>key===input.taskKey);
type SavedStart = z.infer<typeof commandSchema>;
const same = (a:unknown,b:unknown)=>JSON.stringify(a)===JSON.stringify(b);

function allowed(input:DeliveryTaskStart, spec:DeliveryAvailability) {
  if (!spec.taskStartSupported || !spec.batchSpec || !spec.writeEnabled) return false;
  if (!input.consent) return !input.fixedTrial;
  const consent=input.consent;
  if (!spec.autonomousSupported || !("useAvailablePoints" in consent) ||
      input.count > (spec.autonomousMaxImages ?? deliveryBatchMaxFiles) || (consent.singleFill && !spec.singleFillSupported) ||
      Boolean(input.existingFillOnly)!==Boolean(spec.existingFillTrial) ||
      Boolean(consent.reusePriorPlanning)!==Boolean(spec.planningContinuationTrial)) return false;
  return input.fixedTrial
    ? spec.fixedTrialGoal && input.taskKey===spec.fixedTrialTaskKey && input.count===spec.autonomousMaxImages
    : !spec.fixedTrialGoal;
}

export function useDeliveryStart(scope:ImageSetScope, source:DeliverySource, spec:DeliveryAvailability, canWrite:boolean) {
  const identity=deliverySourceSchema.parse(source);
  const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
    ["image-delivery-start",scope.kind,scope.contextId,JSON.stringify(identity)], commandSchema,{storage:"local"});
  const [lookup,setLookup]=useState<{owner:string; command:SavedStart; taskId?:string}>();
  const current=useRef({spec,canWrite,owner:pending.storageKey});
  useLayoutEffect(()=>{current.current={spec,canWrite,owner:pending.storageKey};});
  const command=pending.command;
  const bound=command && same(command.input.source,identity);
  const result=bound && lookup?.owner===pending.storageKey && same(command,lookup.command) ? lookup : undefined;
  const writable=canWrite && command && allowed(command.input,spec);
  const changed=()=>new ImageSetError("IMAGE_SELECTION_CHANGED",409);
  function check(original:SavedStart|null,signal:AbortSignal) {
    signal.throwIfAborted();
    if (!same(pending.read(),original)) throw changed();
  }

  async function verify(signal:AbortSignal) {
    if (!command || !bound) return;
    check(command,signal);
    setLookup(undefined);
    let taskId:string|undefined;
    try {
      taskId=await readDeliveryStart(scope,command.input,signal);
    } catch(err) {
      if (!(err instanceof ImageSetError && err.status===404 && err.code==="NOT_FOUND")) throw err;
    }
    check(command,signal);
    setLookup({owner:pending.storageKey,command,taskId});
  }

  async function start(input:DeliveryTaskStart,signal:AbortSignal) {
    const saved=commandSchema.parse({key:input.taskKey,input});
    if (!canWrite || !pending.ready || !allowed(input,spec) || !same(saved.input.source,identity) ||
        (command && (!result || result.taskId || !same(command,saved)))) throw changed();
    if (!navigator.locks) throw new ImageSetError("STORAGE_REQUIRED");
    return navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{
      if (!lock || !current.current.canWrite || current.current.owner!==pending.storageKey ||
          !allowed(saved.input,current.current.spec)) throw changed();
      check(command,signal);
      pending.persist(saved);
      setLookup(undefined);
      try {
        const task=await startDeliveryTask(scope,saved.input,signal);
        check(saved,signal);
        pending.clear(saved);
        return task;
      } catch(err) {
        // A missing read or a failed handoff cannot discharge a prior authorization.
        if (!command && !signal.aborted && err instanceof ImageSetError &&
          ["IMAGE_DELIVERY_INPUT","IMAGE_DELIVERY_POINTS_INSUFFICIENT","IMAGE_DELIVERY_BATCH_DISABLED","INVALID_IMAGE_REQUEST","INVALID_REQUEST"].includes(err.code)) {
          pending.clear(saved);
        }
        throw err;
      }
    });
  }

  async function open(signal:AbortSignal) {
    if (!command || !result?.taskId || !canWrite || !spec.taskSupported) throw changed();
    check(command,signal);
    const task=await readDeliveryTask(scope,result.taskId,source,signal);
    check(command,signal);
    pending.clear(command);
    return task;
  }

  return {input:bound ? command.input : undefined, blocked:!pending.ready || !!command && !bound,
    taskId:result?.taskId, missing:!!result && !result.taskId, retry:!!result && !result.taskId && !!writable,
    verify,start,open};
}
