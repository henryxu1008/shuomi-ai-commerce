"use client";
import { useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";
import { Button } from "@/components/ui/button";
import styles from "./resources.module.css";
export function ResourceDialog({
  title,
  onClose,
  locked = false,
  children,
  className,
  initialFocusRef,
  returnFocusRef,
  subtitle,
  closeLabel = "关闭",
  dismissOnBackdrop = false,
}: {
  title: string;
  onClose: () => void;
  locked?: boolean;
  children: ReactNode;
  className?: string;
  initialFocusRef?: RefObject<HTMLElement | null>;
  returnFocusRef?: RefObject<HTMLElement | null>;
  subtitle?: ReactNode;
  closeLabel?: string;
  dismissOnBackdrop?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    const trigger = returnFocusRef?.current ?? document.activeElement;
    dialog.showModal();
    initialFocusRef?.current?.focus();
    return () => {
      const focused = document.activeElement;
      const restoreFocus = focused === document.body || dialog.contains(focused);
      dialog.close();
      if (restoreFocus && trigger instanceof HTMLElement && trigger.isConnected && document.activeElement !== trigger) {
        trigger.focus({ preventScroll: true });
      }
    };
  }, [initialFocusRef, returnFocusRef]);
  return (
    <dialog
      ref={ref}
      className={[styles.resourceDialog,className].filter(Boolean).join(" ")}
      aria-label={title}
      onClick={dismissOnBackdrop && !locked ? event => {
        if (event.target !== event.currentTarget) return;
        const { top, right, bottom, left } = event.currentTarget.getBoundingClientRect();
        if (event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom) onClose();
      } : undefined}
      onCancel={(event) => {
        event.preventDefault();
        if (!locked) onClose();
      }}
    >
      <div className={styles.dialogHeading} data-slot="resource-dialog-heading">
        {subtitle ? <div><h2>{title}</h2>{subtitle}</div> : <h2>{title}</h2>}
        <Button
          variant="outline"
          disabled={locked}
          onClick={onClose}
          aria-label={closeLabel}
        >
          ×
        </Button>
      </div>
      {children}
    </dialog>
  );
}
