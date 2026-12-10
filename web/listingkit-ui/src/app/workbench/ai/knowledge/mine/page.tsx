import {KnowledgePage} from "@/components/workbench/knowledge/knowledge-page";
import {ConsoleState} from "@/components/workbench/console/console-page";
import {KnowledgeListLayout} from "@/components/workbench/knowledge/knowledge-list-layout";
import {isKnowledgeAvailable} from "@/lib/server/knowledge-availability";

export default function Page() {
  return isKnowledgeAvailable() ? <KnowledgePage /> : <KnowledgeListLayout view="mine" enterpriseAvailable={false}>
    <ConsoleState kind="unavailable" title="知识库尚未开放" />
  </KnowledgeListLayout>;
}
