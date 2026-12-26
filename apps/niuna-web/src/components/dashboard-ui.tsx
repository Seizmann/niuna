"use client";

// Shared dashboard primitives matching the Niuna Console standard:
// toasts, empty states, skeletons, confirm dialogs, usage meters and
// status pills. Kept dependency-free and styled by globals.css.

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { AlertIcon, CheckIcon, CloseIcon } from "@/components/icons";

/* ------------------------------ toasts ------------------------------ */

type ToastKind = "ok" | "danger";
interface Toast {
  id: number;
  kind: ToastKind;
  message: string;
}

const ToastContext = createContext<(message: string, kind?: ToastKind) => void>(
  () => undefined,
);

export function useToast(): (message: string, kind?: ToastKind) => void {
  return useContext(ToastContext);
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);

  const push = useCallback((message: string, kind: ToastKind = "ok") => {
    const id = nextId.current++;
    setToasts((prev) => [...prev.slice(-2), { id, kind, message }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((toast) => toast.id !== id));
    }, 4200);
  }, []);

  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="toast-stack" aria-live="polite">
        {toasts.map((toast) => (
          <div key={toast.id} className={`toast toast-${toast.kind}`} role="status">
            {toast.kind === "ok" ? <CheckIcon size={15} /> : <AlertIcon size={15} />}
            <span>{toast.message}</span>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

/* --------------------------- empty states --------------------------- */

export function EmptyState({
  icon,
  title,
  children,
  action,
  warn = false,
}: {
  icon: ReactNode;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  warn?: boolean;
}) {
  return (
    <div className="empty-state">
      <span className={`empty-mark${warn ? " empty-mark-warn" : ""}`}>{icon}</span>
      <h3>{title}</h3>
      {children ? <p>{children}</p> : null}
      {action}
    </div>
  );
}

/* ----------------------------- skeletons ---------------------------- */

export function SkeletonRows({ rows = 6, label }: { rows?: number; label: string }) {
  return (
    <div className="skeleton-wrap" role="status" aria-label={label} aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <div
          key={i}
          className="skeleton-row"
          style={{ width: `${92 - (i % 4) * 13}%` }}
          aria-hidden="true"
        />
      ))}
    </div>
  );
}

export function SkeletonCards({ cards = 4, label }: { cards?: number; label: string }) {
  return (
    <div role="status" aria-label={label} aria-busy="true">
      <div className="stat-grid" aria-hidden="true">
        {Array.from({ length: cards }, (_, i) => (
          <div key={i} className="stat-card skeleton-card">
            <div className="skeleton-row" style={{ width: "55%" }} />
            <div className="skeleton-row skeleton-tall" style={{ width: "70%" }} />
            <div className="skeleton-row" style={{ width: "85%" }} />
          </div>
        ))}
      </div>
      <section className="panel skeleton-panel" aria-hidden="true">
        <div className="skeleton-row" style={{ width: "28%" }} />
        <div className="skeleton-row skeleton-tall" style={{ width: "100%" }} />
        <div className="skeleton-row" style={{ width: "76%" }} />
      </section>
    </div>
  );
}

/* --------------------------- confirm dialog -------------------------- */

export function ConfirmDialog({
  open,
  title,
  body,
  confirmLabel,
  danger = false,
  busy = false,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  title: string;
  body: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const cancelRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    cancelRef.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onCancel();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open, onCancel]);

  if (!open) return null;
  return (
    <div className="overlay" role="presentation" onClick={onCancel}>
      <div
        className="modal"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="confirm-title"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="modal-head">
          <h2 id="confirm-title">{title}</h2>
          <button
            type="button"
            className="icon-btn"
            aria-label="Close dialog"
            onClick={onCancel}
          >
            <CloseIcon size={16} />
          </button>
        </div>
        <div className="modal-body">{body}</div>
        <div className="modal-actions">
          <span className="modal-actions-spacer" />
          <button
            ref={cancelRef}
            type="button"
            className="btn btn-outline btn-small"
            onClick={onCancel}
          >
            Cancel
          </button>
          <button
            type="button"
            className={`btn btn-small ${danger ? "btn-danger-solid" : "btn-primary"}`}
            disabled={busy}
            onClick={onConfirm}
          >
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

/* ------------------------- meters and pills -------------------------- */

/** Usage meter with percentage; tone shifts near the limit. */
export function UsageMeter({
  used,
  limit,
  label,
  forceTone,
}: {
  used: number;
  limit: number;
  label: string;
  /** For progress toward a goal (referral milestones), where
   *  reaching 100% is good news rather than a usage warning. */
  forceTone?: "ok";
}) {
  const percent = limit > 0 ? Math.min(100, Math.round((used / limit) * 100)) : 0;
  const tone = forceTone ?? (used > limit ? "danger" : percent >= 80 ? "warn" : "ok");
  return (
    <div className="usage-meter">
      <div
        className="usage-track"
        role="progressbar"
        aria-label={label}
        aria-valuenow={used}
        aria-valuemin={0}
        aria-valuemax={limit}
      >
        <i className={`usage-fill usage-fill-${tone}`} style={{ width: `${percent}%` }} />
      </div>
      <span className={`usage-pct usage-${tone} mono`}>{percent}%</span>
    </div>
  );
}

export function StatusPill({
  tone = "ok",
  children,
}: {
  tone?: "ok" | "warn" | "danger" | "muted" | "ink";
  children: ReactNode;
}) {
  return (
    <span className={`dash-pill dash-pill-${tone}`}>
      <span className="dash-pill-dot" aria-hidden="true" />
      {children}
    </span>
  );
}
