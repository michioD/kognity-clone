"use client";

import { useEffect, useRef, useId, ReactNode } from "react";
import { X } from "lucide-react";

type Props = { title: string; busy?: boolean; onClose: () => void; children: ReactNode };

export function Dialog({ title, busy, onClose, children }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector<HTMLElement>("[data-focus]")?.focus();
    return () => dialog.close();
  }, []);
  return (
    <dialog ref={ref} aria-labelledby={id} onCancel={event => {
      event.preventDefault();
      if (!busy) onClose();
    }} onClick={event => {
      if (!busy && event.target === ref.current) onClose();
    }}>
      <div className="p-5 sm:p-6">
        <div className="mb-5 flex items-center justify-between gap-2">
          <h2 id={id} className="text-xl font-semibold tracking-tight">{title}</h2>
          <button className="icon-btn" type="button" onClick={onClose} disabled={busy} aria-label="Close"><X size={19} /></button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
