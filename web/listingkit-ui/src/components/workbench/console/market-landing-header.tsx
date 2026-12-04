import type { ReactNode } from "react";
import styles from "./market-landing.module.css";

export function MarketLandingHeader({ id, label, title, description, children }: {
  id: string;
  label: string;
  title: string;
  description: string;
  children?: ReactNode;
}) {
  return (
    <header className={styles.hero}>
      <p className={styles.label}>{label}</p>
      <h1 id={id}>{title}</h1>
      <p>{description}</p>
      {children}
    </header>
  );
}
