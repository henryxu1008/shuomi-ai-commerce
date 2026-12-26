import { z } from "zod";
import { ShopTitleWorkspace } from "./shop-title-workspace";

export const dynamic = "force-dynamic";
export default function Page() {
  return <ShopTitleWorkspace firstChat={z.uuid().parse(process.env.SM4_CHAT)} />;
}
