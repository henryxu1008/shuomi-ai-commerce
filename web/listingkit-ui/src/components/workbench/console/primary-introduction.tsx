import Link from "next/link";
import type { ReactNode } from "react";
import { Card } from "@/components/ui/card";
import styles from "../data-services/data-services-overview.module.css";
import { Button } from "@/components/ui/button";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { cn } from "@/lib/utils/cn";
import { ConsolePage } from "./console-page";
import landingStyles from "./market-landing.module.css";
import homeStyles from "./primary-introduction.module.css";

const introductions = {
  research: {
    label: "市场调研", title: "先了解市场，再决定做什么商品",
    subtitle: "明确想进入的市场和想研究的商品，收集竞品资料，比较价格与特点，把值得继续评估的商品交给智能选品。",
    entries: [
      ["01 · 定方向", "调研项目", "说清楚想在哪个市场卖什么商品，以及这次要了解的问题，把相关资料放在一起。", "例如：这类商品卖多少钱，有哪些主要竞品？", "开始调研", "/workbench/data/research?step=projects"],
      ["02 · 找资料", "收集竞品资料", "围绕调研目标收集商品资料，并添加到对应项目，方便后续一起查看和比较。", "收集前先确认资料来源、数量和费用", "收集与整理资料", "/workbench/data/research?step=sources"],
      ["03 · 看差异", "比较重点商品", "选择2–5件重点商品，比较价格、规格和已有信息，记下还需要了解的问题。", "不同币种的价格分开查看，缺少的信息不作推测", "查看商品比较", "/workbench/data/research?step=summary"],
    ],
    flowTitle: "市场调研业务流程", flowSubtitle: "明确方向 → 收集资料 → 比较商品 → 确定下一步",
    steps: [["明确调研问题", "确定想进入的市场、商品类别和重点问题。"], ["收集竞品资料", "按调研目标收集资料，整理到同一个项目。"], ["比较价格和特点", "查看2–5件重点商品的价格、规格和信息差异。"], ["整理重点商品", "留下值得继续评估的商品和待了解的问题，再进入智能选品。"]],
    notes: [
      ["下一步", "先看清情况，再作选品决定", "调研帮助你整理竞品、价格和商品信息；智能选品继续比较重点商品，记录选择理由。没有可靠资料的销量、需求或利润不作推测。", "调研项目 → 重点商品 → 选品决定"],
      ["资料来源", "按当前可用渠道收集资料", "市场调研围绕市场和商品展开。当前系统已接通 Amazon 商品资料，其他平台资料暂不能直接添加到本流程。", "已接通 Amazon · 其他资料来源尚未开放"],
    ],
  },
  selection: {
    label: "智能选品", title: "把重点商品比清楚，再决定下一步",
    subtitle: "接着调研项目继续比较商品，需要时参考 AI 建议，写清选择或放弃的理由，再把选中的商品送入后续准备。",
    entries: [
      ["01 · 选重点", "商品比较", "从调研项目中选择2–5件重点商品，看看价格、规格和已有信息有哪些差别。", "先看已有资料，再判断还需要了解什么", "挑选重点商品", "/workbench/supply/selection?step=candidates"],
      ["02 · 作决定", "分析与选品决定", "需要时参考 AI 分析，再由你决定哪些商品值得测试，并记录选择或放弃的理由。", "暂未开通 AI 分析时，也可直接比较商品并作决定", "查看分析与评估", "/workbench/supply/selection?step=analysis"],
      ["03 · 继续准备", "后续商品准备", "确认要继续的商品，到资料清单核对后送入“待上传”，继续准备销售所需内容。", "资料分批收集时，分别核对商品和处理结果", "确认商品并转入", "/workbench/supply/selection?step=transfer"],
    ],
    flowTitle: "智能选品业务流程", flowSubtitle: "挑选商品 → 参考建议 → 记录理由 → 继续准备",
    steps: [["挑出重点商品", "从调研项目中选择要重点比较的商品。"], ["比较并参考建议", "查看价格和特点；需要 AI 建议时先确认分析内容与费用。"], ["记录选品决定", "写清选择或放弃的理由，决定是否继续测试。"], ["交给后续商品准备", "核对选中的商品，确认后进入“待上传”。"]],
    notes: [
      ["由你决定", "AI 给建议，负责人作决定", "AI 分析可以不用。你仍可根据已收集的资料比较商品，并记录自己的选择；AI 建议不会自动替你批准商品。", "分析建议供参考 · 选品决定由你确认"],
      ["后续流程", "选中商品后，还要准备销售资料", "在“我的数据”核对商品，再送入“待上传”。后续还要按销售平台要求完善资料、确认发布。", "选中或转入商品，不代表已采购、付款或上架"],
    ],
  },
  agents: {
    label: "智能市场",
    title: "打造属于自己的 AI 电商团队",
    subtitle: "发现适合当前业务的智能体，管理企业已启用的能力，或提交专属定制需求。",
    entries: [
      ["智能体市场", "按业务场景查找智能体，查看适用范围和所需资料。", "浏览智能体", "/workbench/agents/market"],
      ["我的智能体", "查看当前企业的智能体状态，有权限的成员可启用和配置。", "查看我的智能体", "/workbench/agents/mine"],
      ["智能体定制", "提交专属业务需求，由专员评估方案、周期和费用。", "了解定制服务", "/workbench/agents/custom"],
    ],
    capabilityTitle: "智能体适用场景",
    capabilities: [
      ["商品内容", "按目标语言整理标题、描述和卖点，确认后再采用建议。"],
      ["商品图片", "按支持的工作方式处理商品图片，核对结果再保存。"],
      ["选品对比", "比较已有商品资料，查看差异和还需补充的信息。"],
      ["店铺诊断", "根据可读取的经营资料了解异常和改进建议。"],
    ],
    flowTitle: "如何开始使用",
    steps: [
      ["查找智能体", "从智能体市场挑选适合业务的智能体。"],
      ["查看使用条件", "确认适用范围、所需资料和费用。"],
      ["为企业启用", "在「我的智能体」完成启用和配置。"],
      ["进入业务页面", "按智能体提供的入口开始使用。"],
    ],
    notes: [
      ["启用后在哪里使用", "在「我的智能体」管理和配置，按各智能体提供的入口使用。"],
      ["执行前的准备", "使用 AI 前请确认模型、费用和预算。定制方案由专员评估。"],
    ],
  },
  skills: {
    label: "技能库", title: "把业务经验沉淀为可复用的技能",
    subtitle: "查看官方模板，整理个人方法，沉淀团队技能，在支持的业务操作中按需使用。",
    entries: [
      ["标准方法", "官方模板", "查看已发布启用的模板与使用说明，\n按许可复制，也可直接自建技能。", "", "浏览官方模板", "/workbench/agents/skills/official"],
      ["个人沉淀", "我的技能", "保存个人业务方法与参考材料，\n管理版本，需要时提交团队审核。", "", "管理我的技能", "/workbench/agents/skills/mine"],
      ["企业复用", "团队技能", "维护当前企业可复用的业务方法，\n按权限审批个人提交和管理准入。", "", "管理团队技能", "/workbench/agents/skills/team"],
    ],
    featuresTitle: "让方法可以积累，也能被团队复用",
    featuresSubtitle: "把反复使用的方法整理下来，按版本迭代，在个人与团队之间有序复用",
    features: [["方法可复用", "把反复使用的业务方法保存下来。"], ["材料可组织", "为方法补充参考文本与模板。"], ["版本可管理", "更新时保存新版本，保留原有内容。"], ["团队可沉淀", "指定版本经审批后生成企业副本。"]],
    flowTitle: "如何开始使用", flowSubtitle: "从找到方法到业务中使用，按需要逐步完成",
    steps: [["选择来源", "浏览官方模板，或新建自己的技能"], ["完善方法", "编写方法与参考材料，并检查格式"], ["保存并启用", "保存版本，发布并启用后按需选择"], ["业务中使用", "在支持的业务操作中选用技能"]],
    notes: [
      ["个人与团队", "个人与团队如何复用", "个人技能归属本人；本人同意并提交指定版本后，\n由企业维护者审核并生成独立的团队副本。", ""],
      ["执行边界", "技能如何参与执行", "启用后在支持的业务操作中选择技能；执行继续\n使用现有智能体的权限、预算与审核。", ""],
    ],
  },
  tools: {
    label: "工具市场",
    title: "连接工具能力，让业务流程更高效",
    subtitle: "浏览官方工具、管理企业已启用的工具，或提交定制需求。",
    entries: [
      ["官方工具", "查找官方工具，了解用途、适用范围和使用要求。", "浏览官方工具", "/workbench/tools/official"],
      ["我的工具", "查看企业已启用的工具、授权和配置。", "管理我的工具", "/workbench/tools/mine"],
      ["工具定制", "提交采集、系统连接或自动化需求，由专员评估报价。", "了解定制服务", "/workbench/tools/custom"],
    ],
    capabilityTitle: "面向日常运营的工具能力",
    capabilities: [
      ["商品资料采集", "采集商品标题、主图和规格等信息，为后续处理提供资料。"],
      ["本地插件", "在已启用的工具中查看适用平台和插件下载说明。"],
      ["企业工具管理", "查看企业已启用的工具及其配置、权限和使用方式。"],
      ["系统连接与定制", "说明业务目标、数据来源与预期成果，供专员评估。"],
    ],
    flowTitle: "标准工具使用流程",
    steps: [
      ["挑选工具", "从官方工具中找到适合当前业务的工具。"],
      ["查看使用条件", "确认适用范围、授权要求、额度和费用。"],
      ["完成授权和配置", "在「我的工具」管理已启用的工具。"],
      ["按需使用", "按工具说明在支持的业务中使用。"],
    ],
    notes: [
      ["工具启用后在哪里使用", "可在「我的工具」查看使用入口，在线采集以当前开放情况为准。"],
      ["授权要求与服务费用", "工具费用以对应页面为准，定制交付以评估和报价结果为准。"],
    ],
  },
  orders: {
    label: "订单履约", title: "统一管理订单、采购与发货，让履约流程更清晰",
    subtitle: "围绕原订单核对需求、采购收货、库存装箱和发货交接，让每一步都有原单据可查。",
    entries: [
      ["原单处理", "订单处理", "查看原单商品、数量与时限，关联内部履约需求，按当前条件继续办理。", "", "查看订单与需求", "/workbench/store-orders/fulfill?step=source"],
      ["采购交付", "采购与收货", "按订单需求生成采购单，登记外部单号，跟进分批到货与合格实收。", "", "进入采购与收货", "/workbench/store-orders/fulfill?step=purchase"],
      ["仓库履约", "装箱与发货", "核对可用库存和预留，准备包裹，再逐笔确认平台发货操作。", "", "进入装箱与发货", "/workbench/store-orders/fulfill?step=stock"],
      ["物流核对", "交接与物流", "记录实际交接，分别查看平台回执、发货进度与物流结果。", "", "查看交接与物流", "/workbench/store-orders/fulfill?step=logistics"],
    ],
    entryLabels: [["原单核对", "履约需求"], ["内部采购", "分批收货"], ["库存预留", "包裹装箱"], ["实际交接", "平台回执"]],
    flowTitle: "订单业务如何流转", flowSubtitle: "从原单关联到采购、发货与交接，按业务步骤持续衔接",
    steps: [["核对原单与需求", "确认原单类型、商品数量和时限，关联履约需求。"], ["采购并登记收货", "按缺货需求采购，分批登记合格实收、拒收和短缺。"], ["预留库存并装箱", "核对可用数量，按原需求准备包裹与装箱单。"], ["核对并确认发货", "检查发货资料和原操作内容，单独确认平台操作。"], ["记录交接与物流", "记录实际交接，跟进物流及平台实收、入库差异。"]],
    notes: [
      ["业务协同", "订单、采购与仓库如何协同", "采购围绕原需求补货，仓库按合格收货预留库存，装箱后核对发货和实际交接。", "订单需求 · 采购收货 · 发货交接"],
      ["使用边界", "平台状态与实际交接分别核对", "内部移交不代表平台签收；供应商下单和付款仍在供应商平台完成。", "案例仅供合成试用 · 真实平台发货待联调"],
    ],
    notePoints: [
      [["订单处理", "原单与内部履约需求"], ["采购与收货", "采购单、实收与交付进度"], ["发货与物流", "包裹、回执与实际交接"]],
      [["平台订单", "状态、时限与收货观察"], ["企业库存", "以实际收货和交接为准"], ["操作确认", "逐笔核对平台操作内容"]],
    ],
  },
};

type IntroductionProps = {
  kind: keyof typeof introductions;
  available?: readonly boolean[];
  entryHrefs?: readonly string[];
  notice?: string;
  actions?: ReactNode;
  children?: ReactNode;
};

export function PrimaryIntroduction({ kind, available = introductions[kind].entries.map(() => true), entryHrefs, notice, actions, children }: IntroductionProps) {
  if (kind === "agents" || kind === "tools") {
    return <MarketIntroduction kind={kind} available={available} entryHrefs={entryHrefs} notice={notice} actions={actions}>{children}</MarketIntroduction>;
  }

  const data = introductions[kind], id = `primary-${kind}`;
  const isSkills = kind === "skills", isOrders = kind === "orders";
  const entryTones = isOrders ? ["blue", "teal", "purple", "amber"] : ["teal", "blue", "purple"];
  const stepTones = isOrders ? ["blue", "teal", "purple", "amber", "blue"] : ["teal", "blue", "green", "purple"];
  const content = <>
    {notice ? <p role="status" className={styles.subtitle}>{notice}</p> : null}
    <div className={`${styles.entries} ${isSkills ? homeStyles.entries : ""} ${isOrders ? homeStyles.orderEntries : ""}`}>{data.entries.map(([badge, title, description, audience, action, href], index) => {
      const content = <>{isOrders ? <div className={homeStyles.orderEntryHeading}><h2>{title}</h2><span className={styles.badge}>{badge}</span></div> : isSkills ? <><div className={homeStyles.entryHeading}><span className={homeStyles.entryNumber} aria-hidden="true">{String(index + 1).padStart(2, "0")}</span><h2>{title}</h2></div><span className={`${styles.badge} ${homeStyles.skillBadge}`}>{badge}</span></> : <>{badge ? <span className={styles.badge}>{badge}</span> : null}<h2>{title}</h2></>}<p className={styles.description}>{description}</p>{audience ? <p className={styles.audience}>{audience}</p> : null}{"entryLabels" in data ? <div className={homeStyles.entryLabels}>{data.entryLabels[index].map(label => <span key={label}>{label}</span>)}</div> : null}<span className={styles.action}>{available[index] ? `${action}${isSkills || isOrders ? "" : " →"}` : "暂未启用"}</span></>;
      return available[index] ? <Link key={href} href={entryHrefs?.[index] ?? href} prefetch={false} className={styles.entry} data-tone={entryTones[index]}>{content}</Link> : <Card key={href} className={styles.entry} data-tone={entryTones[index]} data-state="unavailable">{content}</Card>;
    })}</div>
    {"features" in data ? <section className={homeStyles.features} aria-labelledby={`${id}-features`}>
      <div className={homeStyles.featureHeading}><h2 id={`${id}-features`}>{data.featuresTitle}</h2><p>{data.featuresSubtitle}</p></div>
      <Card className={homeStyles.featurePanel}>{data.features.map(([title, description]) => <div key={title}><h3>{title}</h3><p>{description}</p></div>)}</Card>
    </section> : null}
    <section className={styles.flow} aria-labelledby={`${id}-flow`}><div className={styles.flowHeading}><h2 id={`${id}-flow`}>{data.flowTitle}</h2><p>{data.flowSubtitle}</p></div>
      <ol className={`${styles.steps} ${isSkills ? homeStyles.steps : ""} ${isOrders ? homeStyles.orderSteps : ""}`}>{data.steps.map(([title, description], index) => <li key={title}><Card className={styles.step} data-tone={stepTones[index]}><span className={styles.number}>{String(index + 1).padStart(2, "0")}</span><h3>{title}</h3><p>{description}</p></Card></li>)}</ol>
    </section>
    {children}
    <div className={`${styles.notes} ${isSkills ? homeStyles.notes : ""} ${isOrders ? homeStyles.orderNotes : ""}`}>{data.notes.map(([label, title, description, footer], index) => <Card key={label} className={`${styles.note} ${index === 0 && !isSkills ? styles.dataFlow : ""}`} data-tone={isOrders ? index === 0 ? "blue" : "teal" : index === 0 ? "teal" : "purple"}>{isOrders && "notePoints" in data ? <><div className={homeStyles.orderNoteCopy}><p className={styles.noteLabel}>{label}</p><h2>{title}</h2><p className={styles.description}>{description}</p><p className={styles.noteFooter}>{footer}</p></div><ul className={homeStyles.orderNotePoints}>{data.notePoints[index].map(([heading, detail]) => <li key={heading}><strong>{heading}</strong><span>{detail}</span></li>)}</ul></> : <>{!isSkills ? <p className={styles.noteLabel}>{label}</p> : null}<h2>{title}</h2><p className={styles.description}>{description}</p>{footer ? <p className={styles.noteFooter}>{footer}</p> : null}</>}</Card>)}</div>
  </>;

  if (kind === "research" || kind === "selection" || isOrders) {
    return (
      <ConsolePage
        layout="overview"
        className={styles.page}
        title={data.title}
        description={data.subtitle}
        breadcrumbs={isOrders ? findConsoleRoute("/workbench/store-orders")?.trail : [{ label: data.label }]}
        actions={actions}
      >
        <div className={cn(styles.content, isOrders && homeStyles.orders)}>{content}</div>
      </ConsolePage>
    );
  }

  return <section className={`${styles.page} ${homeStyles.page} ${isSkills ? homeStyles.skills : ""}`} aria-labelledby={id}>
    <header className={styles.header}><p className={styles.eyebrow}>{data.label}</p><h1 id={id}>{data.title}</h1><p className={styles.subtitle}>{data.subtitle}</p>{actions ? <div className={homeStyles.headerActions}>{actions}</div> : null}</header>
    {content}
  </section>;
}

type MarketIntroductionProps = IntroductionProps & {
  kind: "agents" | "tools";
  available: readonly boolean[];
};

const marketTones = ["blue", "teal", "purple", "amber"];

function MarketIntroduction({ kind, available, entryHrefs, notice, actions, children }: MarketIntroductionProps) {
  const market = introductions[kind];

  const content = (
    <>
      {notice ? <p role="status">{notice}</p> : null}

      <nav className={homeStyles.marketEntries} aria-label={market.label + "入口"}>
        {market.entries.map(([title, description, action, href], index) => {
          const titleId = `${kind}-entry-${index}`;
          const actionId = titleId + "-action";
          return (
            <Card key={href} className={homeStyles.marketEntry} data-market-tone={marketTones[index]}>
              <h2 id={titleId}>{title}</h2>
              <p>{description}</p>
              {available[index] ? (
                <Button asChild className={homeStyles.marketAction} variant={kind === "tools" ? "secondary" : "default"}>
                  <Link href={entryHrefs?.[index] ?? href} prefetch={false} aria-labelledby={titleId + " " + actionId}>
                    <span id={actionId}>{action}</span>
                  </Link>
                </Button>
              ) : <span className={homeStyles.marketUnavailable}>暂未启用</span>}
            </Card>
          );
        })}
      </nav>

      <section className={homeStyles.marketCapabilities} aria-labelledby={kind + "-capabilities"}>
        <h2 id={kind + "-capabilities"}>{market.capabilityTitle}</h2>
        <div className={homeStyles.marketCapabilityGrid}>
          {market.capabilities.map(([title, detail], index) => (
            <Card className={homeStyles.marketCapability} key={title} data-market-tone={marketTones[index]}>
              <h3>{title}</h3>
              <p>{detail}</p>
            </Card>
          ))}
        </div>
      </section>

      <div className={homeStyles.marketDetails}>
        <section className={homeStyles.marketGuide} aria-labelledby={kind + "-usage"}>
          <h2 id={kind + "-usage"}>{market.flowTitle}</h2>
          <ol className={homeStyles.marketSteps} role="list">
            {market.steps.map(([title, detail], index) => (
              <li key={title} data-market-tone={marketTones[index]}>
                <span aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
                <div>
                  <h3>{title}</h3>
                  <p>{detail}</p>
                </div>
              </li>
            ))}
          </ol>
        </section>
        <aside className={homeStyles.marketNotes} aria-label="使用说明">
          {market.notes.map(([label, detail]) => (
            <Card key={label} className={homeStyles.marketNote}>
              <h2>{label}</h2>
              <p>{detail}</p>
            </Card>
          ))}
        </aside>
      </div>
      {children}
    </>
  );

  return (
    <ConsolePage
      layout="overview"
      title={market.title}
      description={market.subtitle}
      breadcrumbs={[{ label: market.label }]}
      actions={actions}
    >
      <div className={landingStyles.content} data-market={kind}>{content}</div>
    </ConsolePage>
  );
}
