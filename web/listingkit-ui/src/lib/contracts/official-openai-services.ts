// Display-only evidence from the exact model and snapshot pages under
// https://developers.openai.com/api/docs/models/ (checked 2026-12-16).
// GET /v1/models has no capability fields. Never use a prefix, an alias
// inherited by a snapshot, or the presence of a row to infer permission.
export const officialOpenAIModelsURL="https://developers.openai.com/api/docs/models/all";
export const publicOpenAIServiceLabels={
 text:"文本生成",vision:"看图理解",images:"图片生成与编辑",realtime:"实时语音",
 audioInput:"音频输入",audio:"语音对话",speech:"语音合成",transcription:"语音转文字",translation:"语音翻译",
 embeddings:"向量检索",moderation:"内容审核",
} as const;
export type PublicOpenAIService=keyof typeof publicOpenAIServiceLabels;
export const documentedOpenAIServiceTypes=Object.keys(publicOpenAIServiceLabels) as PublicOpenAIService[];

const exactModelServices=new Map<string,readonly PublicOpenAIService[]>();
function document(services:readonly PublicOpenAIService[],...ids:string[]) {
 for(const id of ids)exactModelServices.set(id,services);
}

document(["text","vision","audioInput"],"gpt-6.3-astra");
document(["text","vision"],
 "gpt-6.2-sol","gpt-6.1-terra","gpt-6-luna","gpt-6.2-astra","gpt-6-astra","gpt-6.1-sol","gpt-6-sol",
 "gpt-5.6-sol","gpt-5.6-luna","gpt-5.6-terra","gpt-5.5","gpt-5.5-2026-04-23",
 "gpt-5.4","gpt-5.4-2026-03-05","gpt-5.4-mini","gpt-5.4-mini-2026-03-17","gpt-5.4-nano","gpt-5.4-nano-2026-03-17",
 "gpt-5","gpt-5-2025-08-07","gpt-5-mini","gpt-5-mini-2025-08-07","gpt-5-nano","gpt-5-nano-2025-08-07",
 "gpt-4.1","gpt-4.1-2025-04-14",
 "gpt-4o","gpt-4o-2024-08-06","gpt-4o-2024-11-20","gpt-4o-2024-05-13","gpt-4o-mini","gpt-4o-mini-2024-07-18");
document(["images"],
 "gpt-image-2.6-sunburst","gpt-image-2.6-flare","gpt-image-2.5-sunburst","gpt-image-2.5-sunburst-2026-09-08",
 "gpt-image-2.5-flare","gpt-image-2.5-flare-2026-09-08","gpt-image-2","gpt-image-1.5","gpt-image-1","gpt-image-1-mini");
document(["realtime"],"gpt-live-1.1");
document(["realtime","vision"],"gpt-realtime-2.1","gpt-realtime-2.1-mini");
document(["audio"],"gpt-audio-1.5");
document(["speech"],"tts-1","tts-1-hd","gpt-4o-mini-tts","gpt-4o-mini-tts-2025-12-15","gpt-4o-mini-tts-2025-03-20");
document(["translation"],"gpt-realtime-translate");
document(["transcription"],
 "gpt-transcribe","gpt-live-transcribe","gpt-realtime-whisper","gpt-4o-mini-transcribe","gpt-4o-mini-transcribe-2025-12-15",
 "gpt-4o-mini-transcribe-2025-03-20","gpt-4o-transcribe","gpt-4o-transcribe-diarize","whisper-1");
document(["embeddings"],"text-embedding-3-small","text-embedding-3-large");
document(["moderation"],"omni-moderation-latest","omni-moderation-2024-09-26");

// Publicly documented but outside the classified commerce service types.
// Cross-checked against the server publication catalog by contract tests.
const publishedWithoutService=["gpt-5.3-codex"];
export const publishedOpenAIModelIDs=[...exactModelServices.keys(),...publishedWithoutService] as const;
const published=new Set<string>(publishedOpenAIModelIDs);
export function documentedOpenAIModel(id:string){return published.has(id)}

export function officialOpenAIModelServices(modelID:string):readonly PublicOpenAIService[] {
 return exactModelServices.get(modelID)??[];
}
