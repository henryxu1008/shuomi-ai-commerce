import styles from "./module-overview.module.css";

export function OverviewGuide({ headingId, title, description, steps, layout }: {
  headingId: string;
  title: string;
  description?: string;
  steps: readonly { title: string; description: string }[];
  layout?: "qualification" | "store";
}) {
  return (
    <section className={styles.guide} aria-labelledby={headingId}>
      <header>
        <h2 id={headingId}>{title}</h2>
        {description ? <p>{description}</p> : null}
      </header>
      <ol className={styles.steps} data-layout={layout} role="list">
        {steps.map((step, index) => (
          <li key={step.title} className={styles.stepCard}>
            <div>
              <span className={styles.stepNumber} aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
              <h3>{step.title}</h3>
            </div>
            <p>{step.description}</p>
          </li>
        ))}
      </ol>
    </section>
  );
}
