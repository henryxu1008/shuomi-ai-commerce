import type { ReactNode } from "react";

type Props = {
  modelStatus: string;
  usageStatus: string;
  next: ReactNode;
  className?: string;
};

export function ProviderFirstUseStatus({ modelStatus, usageStatus, next, className }: Props) {
  return (
    <section aria-label="账号已保存" className={`rounded-lg border bg-muted/20 p-3 ${className ?? ""}`}>
      <h3 className="text-sm font-semibold">账号已保存</h3>
      <dl className="mt-2 grid gap-2 text-sm sm:grid-cols-2">
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">型号</dt>
          <dd className="break-words">{modelStatus}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-muted-foreground">使用状态</dt>
          <dd className="break-words">{usageStatus}</dd>
        </div>
      </dl>
      <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 border-t pt-2 text-sm">
        <span className="shrink-0 font-medium">下一步</span>
        <div className="min-w-0 max-w-full break-words">{next}</div>
      </div>
    </section>
  );
}
