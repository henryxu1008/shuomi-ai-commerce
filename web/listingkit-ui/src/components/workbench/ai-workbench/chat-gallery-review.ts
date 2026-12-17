
import {
  galleryDigest, galleryReceiptStoryboard, galleryRoles, gallerySave,
  type GalleryCopy, type GalleryOverview, type GalleryRole, type GallerySave,
} from "@/lib/contracts/chat-gallery";

const subjectChecks = {
  apparel:"对照原图的颜色、剪裁和结构。鞋类特别看包头、后跟及原有标记，不把包头画成露趾。",
  storage:"核对原品的开合、分区和零部件。画面看不出的容量、展开尺寸、承重不能从大小猜测。",
  accessory:"核对接口、夹口、比例和随附配件。只有已确认的适配关系才能展示。",
  generic:"对照同款原图，核对形状、颜色、标识和实物包含的东西。不确定的内容先不要使用。",
} as const;
export type GallerySubjectFamily = keyof typeof subjectChecks;

const purposeChecks = {
  main:"商品主体完整、轮廓清楚，不混入其他商品或额外广告文字。",
  scene:"使用方式真实，环境道具不会被误认为随商品出售，关键商品细节未被遮挡。",
  benefits:"说明和箭头须指向可核对的可见细节，不添加未经确认的卖点、品牌或认证。",
  detail:"放大的必须是同款商品的结构、接口或材质；不能把没拍到的细节补出来。",
  specifications:"规格、适用款式与单位都能在已确认资料中找到；缺少的项目不填。",
} satisfies Record<GalleryRole,string>;

const reasons = [
  {key:"subject",level:"blocking",label:"商品、颜色或结构不符",correction:"source",next:"先别把这张选进交付。对照同款原图，再从原商品核对或补图。"},
  {key:"marks",level:"blocking",label:"原标识被改动或出现了新标识",correction:"source",next:"先别交付这张。标识要对照原图，不能用改叠字来遮住问题。"},
  {key:"unsupported",level:"blocking",label:"规格或卖点找不到依据",correction:"source",next:"先核对商品资料。未经证实的尺寸、容量、适配、承重或认证不要出现在成图上。"},
  {key:"overlay",level:"improvement",label:"硕米加上的标题或说明需要改",correction:"copy",next:"只改硕米加上的标题或说明，不改商品原照上的字和标识。"},
  {key:"framing",level:"improvement",label:"构图或清晰度可以更好",correction:"source",next:"优先查看已有原图能否满足这个用途。别为一张不合适的图重做整套。"},
] as const;

export function galleryReviewGuide(family:GallerySubjectFamily|undefined,role:GalleryRole) {
  return {subject:subjectChecks[family??"generic"],purpose:purposeChecks[role],
    reasons:role==="main"?reasons.filter(r=>r.key!=="overlay"):reasons};
}

export type SingleCopyReview = {
  role:GalleryRole;
  actionId:string;
  revision:number;
  basisDigest:string;
  archiveDigest:string;
};

function sameRoles<T>(left:T[],right:T[]) {
  return left.length===right.length&&left.every((v,i)=>v===right[i]);
}

export function readySingleCopy(overview:GalleryOverview|undefined, role:GalleryRole):SingleCopyReview|undefined {
  const receipt=overview?.receipt,basis=overview?.basis;
  if(role==="main"||!basis||receipt?.state!=="ready"||receipt.basisDigest!==basis.digest)return undefined;
  const current=basis.slots.filter(s=>s.available).map(s=>s.role);
  const missing=galleryRoles.filter(s=>!current.includes(s));
  const approved=galleryReceiptStoryboard(receipt);
  if(approved ? approved.identity!==basis.storyboardIdentity||!sameRoles(approved.missing,missing)
    : !!basis.storyboardIdentity||missing.length!==0)return undefined;
  if(!sameRoles(current,receipt.slots.map(s=>s.role))||!sameRoles(current,receipt.manifest.entries.map(s=>s.slot))||
    !current.includes(role))return undefined;
  return {role,actionId:receipt.actionId,revision:receipt.revision,basisDigest:basis.digest,archiveDigest:receipt.manifest.sha256};
}

export function singleCopyStillCurrent(overview:GalleryOverview|undefined, submitted:SingleCopyReview) {
  const live=readySingleCopy(overview,submitted.role);
  return live?.actionId===submitted.actionId&&live.revision===submitted.revision&&
    live.basisDigest===submitted.basisDigest&&live.archiveDigest===submitted.archiveDigest;
}

export function previewCopyChange(overview:GalleryOverview|undefined,submitted:SingleCopyReview,copy:GalleryCopy) {
  if(!singleCopyStillCurrent(overview,submitted))return false;
  const old=overview?.receipt?.slots.find(s=>s.role===submitted.role)?.copy;
  if(!old)return false;
  const a=old.lines??[],b=copy.lines??[];
  return a.length===b.length&&a.every((line,i)=>line.x===b[i].x&&line.y===b[i].y&&b[i].text.trim()!=="")&&
    (copy.title!==old.title||a.some((line,i)=>line.text!==b[i].text));
}

export function singleCopyRequest(overview:GalleryOverview|undefined,submitted:SingleCopyReview,actionId:string,copy:GalleryCopy,digest:string):GallerySave|undefined {
  const receipt=overview?.receipt;
  if(!receipt||actionId===receipt.actionId||!galleryDigest.safeParse(digest).success||
    !previewCopyChange(overview,submitted,copy))return undefined;
  // Same approved basis and immutable archive; the existing confirm action
  // still recomputes each exact byte and rejects a changed live predecessor.
  const slots=receipt.slots.map(slot=>slot.role===submitted.role?{role:slot.role,copy,digest}:slot);
  const approval=galleryReceiptStoryboard(receipt);
  const prior={actionId,parentActionId:submitted.actionId,basisDigest:submitted.basisDigest,slots};
  const request=gallerySave.safeParse(approval?{...prior,storyboardApproval:approval}:prior);
  return request.success?request.data:undefined;
}
