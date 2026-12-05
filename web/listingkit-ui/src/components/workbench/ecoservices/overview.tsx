import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConsolePage } from "@/components/workbench/console/console-page";
import overviewStyles from "@/components/workbench/console/primary-overview.module.css";
import { NonPaymentNotice } from "./shared";
import "./overview.css";

const entries = [
  {
    title: "服务市场", href: "/workbench/services/market", action: "浏览服务市场",
    description: "按企业设立、品牌保护或店铺运营等需求查找方案，查看服务范围、预计周期与费用说明。",
    qualificationDescription: "查看服务类型及适用范围，了解不同业务场景可查阅的服务信息。",
  },
  {
    title: "我的服务", href: "/workbench/services/mine", action: "查看我的服务",
    description: "查看已提交的服务需求，跟进方案确认、办理节点及售后状态。",
    qualificationDescription: "查询已有服务记录和处理状态。",
  },
  {
    title: "申请加入", href: "/workbench/services/join", action: "了解入驻要求",
    description: "机构或服务团队可查看入驻要求，提交资质并跟进审核与合作进度。",
    qualificationDescription: "查看入驻要求，提交机构资质，跟进审核与协议确认。",
  },
];

const qualificationSteps = [
  { title: "准备机构资料", description: "准备营业执照、服务类型和服务地区。", tone: "blue" },
  { title: "提交资质申请", description: "在「申请加入」提交资料，等待平台审核。", tone: "teal" },
  { title: "确认合作协议", description: "审核通过后，在原申请中查看并确认合作协议。", tone: "purple" },
];

const serviceSteps = [
  { title: "查找服务", description: "按业务场景筛选服务，核对适用地区。", tone: "blue" },
  { title: "查看服务方案", description: "核对服务范围、办理周期和费用，确认交付条件。", tone: "teal" },
  { title: "提交服务需求", description: "填写业务目标和要求，等待服务方确认。", tone: "purple" },
  { title: "跟进交付", description: "在「我的服务」查看办理节点、交付结果和待确认事项。", tone: "amber" },
];

export function EcoservicesOverview({ nonPaymentOnly = false }: { nonPaymentOnly?: boolean }) {
  const steps = nonPaymentOnly ? qualificationSteps : serviceSteps;

  return (
    <ConsolePage
      className={`eco-overview-page ${overviewStyles.alignedPage}`}
      breadcrumbs={[{ label: "生态服务" }]}
      title="连接专业服务资源，补齐跨境经营关键环节"
      description={nonPaymentOnly
        ? "查看服务信息、查询已有服务，或了解机构入驻和资质申请。"
        : "围绕企业设立、品牌保护、店铺开通和日常运营，查找服务方案并跟进已提交需求。"}
    >
      <div className="eco-overview-content">
        {nonPaymentOnly ? <NonPaymentNotice /> : null}
        <nav className="eco-overview-entries" aria-label="生态服务入口">
          {entries.map(entry => (
            <Card key={entry.href} className="eco-overview-entry">
              <h2>{entry.title}</h2>
              <p>{nonPaymentOnly ? entry.qualificationDescription : entry.description}</p>
              <Button asChild variant="outline">
                <Link href={entry.href} prefetch={false}>{entry.action}</Link>
              </Button>
            </Card>
          ))}
        </nav>

        <section className="eco-overview-guide" aria-labelledby="eco-overview-guide-title">
          <h2 id="eco-overview-guide-title">{nonPaymentOnly ? "如何提交资质申请" : "如何获取服务"}</h2>
          <ol className="eco-overview-steps" data-qualification={nonPaymentOnly || undefined} role="list">
            {steps.map((step, index) => (
              <li key={step.title} data-tone={step.tone} className="eco-overview-step-card">
                <div>
                  <span className="eco-overview-step-number" aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
                  <h3>{step.title}</h3>
                </div>
                <p>{step.description}</p>
              </li>
            ))}
          </ol>
        </section>

        {!nonPaymentOnly && (
          <div className="eco-overview-notes">
            <Card className="eco-overview-note">
              <h2>在哪里查看进度</h2>
              <p>进入「我的服务」查看待确认事项、办理节点和交付结果，必要时联系服务方核对。</p>
            </Card>
            <Card className="eco-overview-note">
              <h2>服务信息如何确认</h2>
              <p>申请前核对服务范围、报价和办理周期，确认机构资质、资料要求和交付方式。</p>
            </Card>
          </div>
        )}
      </div>
    </ConsolePage>
  );
}
