import Image from "next/image";
import type { ReactNode } from "react";
import styles from "./account.module.css";

export function OrganizationIdentity({ name, detail }: { name: string; detail?: ReactNode }) {
  return <div className={styles.organizationIdentity}>
    <Image src="/console/account/organization-avatar.svg" width={48} height={48} alt="" unoptimized />
    <div>
      <h2>{name}</h2>
      {detail && <p>{detail}</p>}
    </div>
  </div>;
}
