import {podRequest} from "./pod";
import {artworkModelOptions,artworkRunSchema,artworkIntentSchema,type ArtworkIntent} from "../contracts/pod-artwork";
import {knowledgeId} from "./knowledge";
import type {ConfigurationScope} from "./agent-configuration";
export const readArtworkModels=(scope:ConfigurationScope,signal?:AbortSignal)=>podRequest(scope,"model-options",artworkModelOptions,signal,undefined,"pod-artwork");
export const readArtworkRun=(scope:ConfigurationScope,id:string,signal?:AbortSignal)=>podRequest(scope,"runs/"+knowledgeId.parse(id),artworkRunSchema,signal,undefined,"pod-artwork");
export const readArtworkByKey=(scope:ConfigurationScope,context:string,key:string,signal?:AbortSignal)=>podRequest(scope,"by-key/"+knowledgeId.parse(context)+"/"+knowledgeId.parse(key),artworkRunSchema,signal,undefined,"pod-artwork");
export function writeArtwork(scope:ConfigurationScope,input:ArtworkIntent,signal?:AbortSignal){const i=artworkIntentSchema.parse(input);return podRequest(scope,i.kind==="start"?"start":"runs/"+i.runId+"/"+i.kind,artworkRunSchema,signal,i,"pod-artwork")}
