import { FileCheck2, ListChecks, MessagesSquare, Target } from "lucide-react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { projectCenterPath } from "@/lib/workbench/project-navigation";
import styles from "./project-page.module.css";

export function ProjectGuide({ executionAvailable }: { executionAvailable: boolean }) {
  const capabilities = [
    { icon: Target, title: "明确项目目标", description: "说明要完成什么，并记录项目涉及的店铺和业务。" },
    {
      icon: MessagesSquare,
      title: executionAvailable ? "规划与评估" : "整理项目资料",
      description: executionAvailable
        ? "查看项目方案和执行条件，先处理待确认的问题。"
        : "把相关会话和资料放在同一个项目里，方便随时查看。",
    },
    { icon: ListChecks, title: "跟踪执行任务", description: "查看任务进展，需要处理时进入原任务继续。" },
    { icon: FileCheck2, title: "查看项目成果", description: "打开关联任务已提供的成果，回顾项目进度和结果。" },
  ];
  const steps = [
    { title: "创建项目", description: "填写项目名称、目标和业务范围。" },
    executionAvailable
      ? { title: "规划与评估", description: "查看项目方案并评估所需条件。" }
      : { title: "关联已有工作", description: "在项目中关联已有会话、任务和资料。" },
    executionAvailable
      ? { title: "确认并执行", description: "确认方案后按步骤推进，查看进展和成果。" }
      : { title: "查看进展与成果", description: "进入项目查看关联任务的进度和成果。" },
  ];

  return (
    <div className={styles.guide}>
      <Card className={styles.guidePanel}>
        <h2>一个项目，从目标到任务，再到最终成果</h2>
        <p>{executionAvailable
          ? "把目标和方案放在一个项目中，先评估条件，再确认执行。随时查看进展、待处理事项和成果。"
          : "把目标、任务和资料放在一个项目中，随时查看进展、待处理事项和成果。"}</p>
      </Card>
      <Card className={styles.guidePanel}>
        <h2 className={styles.guideSectionTitle}>项目可以帮你做什么？</h2>
        <div className={styles.guideCapabilities}>
          {capabilities.map(({ icon: Icon, title, description }) => (
            <div className={styles.guideTile} key={title}>
              <h3><Icon size={19} aria-hidden="true" />{title}</h3>
              <p>{description}</p>
            </div>
          ))}
        </div>
      </Card>
      <Card className={styles.guidePanel}>
        <h2 className={styles.guideSectionTitle}>创建项目，只需要三步</h2>
        <ol className={styles.guideSteps} role="list">
          {steps.map(({ title, description }, index) => (
            <li className={styles.guideTile} key={title}>
              <h3><span className={styles.stepNumber} aria-hidden="true">{index + 1}</span>{title}</h3>
              <p>{description}</p>
            </li>
          ))}
        </ol>
        <Button asChild className={styles.guideAction}>
          <Link href={projectCenterPath + "/templates"} prefetch={false}>查看项目模板</Link>
        </Button>
      </Card>
    </div>
  );
}
