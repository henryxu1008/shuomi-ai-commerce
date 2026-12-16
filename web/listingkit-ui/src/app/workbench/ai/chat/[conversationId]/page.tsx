import { notFound } from "next/navigation";
import { ChatPage } from "@/components/workbench/ai-workbench/chat-page";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import { configuredProductReviewOrigin } from "@/lib/server/product-title-review-request";
export default async function Page({ params }: { params: Promise<{ conversationId: string }> }) {
  const { conversationId } = await params;
  if (!isAcquisitionUUID(conversationId)) notFound();
  return <ChatPage mode="detail" shopifyImagesAvailable={process.env.LISTINGKIT_SHOPIFY_ISOLATED_GENERATED_IMAGES_ENABLED==="true"} conversationId={conversationId} productReviewAvailable={configuredProductReviewOrigin() !== null} />;
}
