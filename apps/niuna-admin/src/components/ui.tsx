import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { ApiError } from "../lib/api";

// ---------------------------------------------------------------------
// Logo mark: emerald speech bubble with code chevrons (matches the
// RexiO Niuna avatar used on niuna-web).
// ---------------------------------------------------------------------

export function LogoMark({ size = 30 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden="true">
      <path
        d="M8 6h32a4 4 0 0 1 4 4v20a4 4 0 0 1-4 4H22l-9.5 8.5V34H8a4 4 0 0 1-4-4V10a4 4 0 0 1 4-4Z"
        fill="#0a8a5f"
      />
      <path
        d="m17 15-6 5 6 5M31 15l6 5-6 5"
        fill="none"
        stroke="#f5c86b"
        strokeWidth="3.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

/**
 * Niuna wordmark (owner-chosen W4): Fraunces serif "Niuna" with an
 * emerald period. Copy and titles keep the "RexiO Niuna" product name.
 */
export function Wordmark() {
  return (
    <span className="wordmark">
      Niuna<span className="wordmark-dot">.</span>
    </span>
  );
}

// ---------------------------------------------------------------------
// Vector icons (stroke style, currentColor)
// ---------------------------------------------------------------------

const PATHS: Record<string, ReactNode> = {
  overview: (
    <>
      <rect x="3.5" y="3.5" width="7" height="7" rx="1.6" />
      <rect x="13.5" y="3.5" width="7" height="7" rx="1.6" />
      <rect x="3.5" y="13.5" width="7" height="7" rx="1.6" />
      <rect x="13.5" y="13.5" width="7" height="7" rx="1.6" />
    </>
  ),
  installations: (
    <>
      <path d="M12 3.2 20 7.4v9.2L12 20.8 4 16.6V7.4Z" />
      <path d="M4 7.4 12 11.6l8-4.2M12 11.6v9.2" />
    </>
  ),
  users: (
    <>
      <circle cx="9" cy="8.2" r="3.4" />
      <path d="M3.4 20c.7-3.2 2.9-4.8 5.6-4.8s4.9 1.6 5.6 4.8" />
      <path d="M15.6 5.2a3.4 3.4 0 0 1 0 6.1M17.9 15.5c1.5.7 2.4 2.1 2.8 4.5" />
    </>
  ),
  models: (
    <>
      <rect x="7" y="7" width="10" height="10" rx="2" />
      <rect x="10.2" y="10.2" width="3.6" height="3.6" rx="1" />
      <path d="M9.5 7V3.8M14.5 7V3.8M9.5 20.2V17M14.5 20.2V17M7 9.5H3.8M7 14.5H3.8M20.2 9.5H17M20.2 14.5H17" />
    </>
  ),
  billing: (
    <>
      <rect x="3" y="5.5" width="18" height="13" rx="2.2" />
      <path d="M3 10h18M6.5 15h4" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3.2" />
      <path d="M12 3.4v2.6M12 18v2.6M3.4 12H6M18 12h2.6M5.9 5.9l1.9 1.9M16.2 16.2l1.9 1.9M18.1 5.9l-1.9 1.9M7.8 16.2l-1.9 1.9" />
    </>
  ),
  invites: (
    <>
      <rect x="3" y="5.5" width="18" height="13" rx="2.2" />
      <path d="m3.5 7 8.5 6 8.5-6" />
    </>
  ),
  gift: (
    <>
      <rect x="3.5" y="8" width="17" height="4" rx="1" />
      <path d="M5.5 12v8a1.5 1.5 0 0 0 1.5 1.5h10A1.5 1.5 0 0 0 18.5 20v-8M12 8v13.5M12 8H8.2a2.7 2.7 0 1 1 2.7-2.7c1 0 1.1 2.7 1.1 2.7Zm0 0h3.8a2.7 2.7 0 1 0-2.7-2.7C12.1 5.3 12 8 12 8Z" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="6.5" />
      <path d="m20.5 20.5-4.6-4.6" />
    </>
  ),
  chevronLeft: <path d="m14.5 5.5-6.5 6.5 6.5 6.5" />,
  chevronRight: <path d="m9.5 5.5 6.5 6.5-6.5 6.5" />,
  chevronDown: <path d="m5.5 9.5 6.5 6.5 6.5-6.5" />,
  plus: <path d="M12 5v14M5 12h14" />,
  x: <path d="m6 6 12 12M18 6 6 18" />,
  check: <path d="m4.5 12.5 5 5 10-11" />,
  alert: (
    <>
      <path d="M12 4 21 20H3Z" />
      <path d="M12 10v4.4M12 17.2v.3" />
    </>
  ),
  ban: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="m6.2 6.2 11.6 11.6" />
    </>
  ),
  lock: (
    <>
      <rect x="5.5" y="10.5" width="13" height="9.5" rx="2" />
      <path d="M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5" />
    </>
  ),
  download: (
    <>
      <path d="M12 4v11M7 11l5 5 5-5M4.5 20h15" />
    </>
  ),
  external: (
    <>
      <path d="M14 4h6v6M20 4l-9 9" />
      <path d="M19 13.5V19a1.5 1.5 0 0 1-1.5 1.5h-12A1.5 1.5 0 0 1 4 19V7a1.5 1.5 0 0 1 1.5-1.5H11" />
    </>
  ),
  copy: (
    <>
      <rect x="9" y="9" width="11" height="11" rx="2" />
      <path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1" />
    </>
  ),
  arrowUp: <path d="M12 19V5M6 11l6-6 6 6" />,
  arrowDown: <path d="M12 5v14M6 13l6 6 6-6" />,
  refresh: (
    <>
      <path d="M20 12a8 8 0 1 1-2.3-5.6M20 3.8v4h-4" />
    </>
  ),
  github: (
    <path
      fill="currentColor"
      stroke="none"
      d="M12 2.6a9.4 9.4 0 0 0-3 18.3c.5.1.7-.2.7-.5v-1.7c-2.8.6-3.4-1.2-3.4-1.2-.4-1.1-1.1-1.4-1.1-1.4-.9-.6.1-.6.1-.6 1 .1 1.5 1 1.5 1 .9 1.6 2.4 1.1 3 .9.1-.7.4-1.1.6-1.4-2.2-.2-4.6-1.1-4.6-4.9 0-1.1.4-2 1-2.7-.1-.2-.4-1.2.1-2.6 0 0 .8-.3 2.7 1a9.3 9.3 0 0 1 5 0c1.9-1.3 2.7-1 2.7-1 .5 1.4.2 2.4.1 2.6.6.7 1 1.6 1 2.7 0 3.8-2.4 4.7-4.6 4.9.4.3.7.9.7 1.9v2.8c0 .3.2.6.7.5A9.4 9.4 0 0 0 12 2.6Z"
    />
  ),
};

export function Icon({
  name,
  size = 19,
}: {
  name: keyof typeof PATHS;
  size?: number;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="icon"
    >
      {PATHS[name]}
    </svg>
  );
}

// ---------------------------------------------------------------------
// Avatar: GitHub image when available, pastel initial tile otherwise
// ---------------------------------------------------------------------

const TILE_COLORS = [
  ["#d9f2e4", "#0a6b4a"],
  ["#dbeafe", "#1d4ed8"],
  ["#ede9fe", "#6d28d9"],
  ["#fef3c7", "#92400e"],
  ["#ffe4e6", "#be123c"],
  ["#e0f2fe", "#0369a1"],
] as const;

export function Avatar({
  name,
  src,
  size = 34,
}: {
  name: string;
  src?: string | null;
  size?: number;
}) {
  const [failed, setFailed] = useState(false);
  const initial = (name.trim()[0] ?? "?").toUpperCase();
  let hash = 0;
  for (const ch of name) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0;
  const [bg, fg] = TILE_COLORS[hash % TILE_COLORS.length] ?? TILE_COLORS[0];
  if (src && !failed) {
    return (
      <img
        className="avatar"
        src={src}
        alt=""
        width={size}
        height={size}
        style={{ width: size, height: size }}
        onError={() => setFailed(true)}
      />
    );
  }
  return (
    <span
      className="avatar avatar-tile"
      style={{ width: size, height: size, background: bg, color: fg }}
      aria-hidden="true"
    >
      {initial}
    </span>
  );
}

// ---------------------------------------------------------------------
// Chips and status pills
// ---------------------------------------------------------------------

export function PlanChip({ plan }: { plan: string | undefined }) {
  const paid = plan === "paid" || plan === "pro";
  return <span className={paid ? "chip chip-pro" : "chip chip-free"}>{paid ? "Pro" : "Free"}</span>;
}

export function StatusPill({ status }: { status: string | undefined }) {
  const value = (status ?? "active").toLowerCase();
  let tone = "ok";
  let label = "Active";
  if (value === "blocked") {
    tone = "danger";
    label = "Blocked";
  } else if (value === "suspended") {
    tone = "warn";
    label = "Suspended";
  } else if (value === "past_due" || value === "past due") {
    tone = "danger";
    label = "Past due";
  } else if (value === "canceling" || value === "cancelling" || value === "cancel_at_period_end") {
    tone = "warn";
    label = "Canceling";
  } else if (value === "paid") {
    tone = "ok";
    label = "Paid";
  } else if (value === "redeemed") {
    tone = "ok";
    label = "Redeemed";
  } else if (value === "revoked") {
    tone = "danger";
    label = "Revoked";
  } else if (value === "refunded") {
    tone = "warn";
    label = "Refunded";
  } else if (
    value === "created" ||
    value === "paused" ||
    value === "cancelled" ||
    value === "canceled" ||
    value === "expired"
  ) {
    tone = "muted";
    label = value.replace(/^\w/, (c) => c.toUpperCase());
  } else if (value === "uninstalled" || value === "deleted" || value === "inactive") {
    tone = "muted";
    label = value === "uninstalled" ? "Uninstalled" : "Inactive";
  } else if (value === "owner" || value === "admin") {
    tone = "owner";
    label = "Owner";
  } else if (value !== "active") {
    label = value.replace(/_/g, " ").replace(/^\w/, (c) => c.toUpperCase());
  }
  return (
    <span className={`pill pill-${tone}`}>
      <span className="pill-dot" aria-hidden="true" />
      {label}
    </span>
  );
}

// ---------------------------------------------------------------------
// Loading / empty / error states
// ---------------------------------------------------------------------

export function SkeletonRows({ rows = 6 }: { rows?: number }) {
  return (
    <div className="skeleton-wrap" aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton-row" style={{ width: `${92 - i * 6}%` }} />
      ))}
    </div>
  );
}

export function SkeletonCards({ cards = 4 }: { cards?: number }) {
  return (
    <div className="kpi-grid" aria-busy="true" aria-label="Loading">
      {Array.from({ length: cards }, (_, i) => (
        <div key={i} className="card kpi-card skeleton-card">
          <div className="skeleton-row" style={{ width: "55%" }} />
          <div className="skeleton-row skeleton-tall" style={{ width: "70%" }} />
          <div className="skeleton-row" style={{ width: "45%" }} />
        </div>
      ))}
    </div>
  );
}

export function EmptyState({
  title,
  body,
  action,
}: {
  title: string;
  body: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <div className="empty-mark">
        <LogoMark size={34} />
      </div>
      <h3>{title}</h3>
      <p>{body}</p>
      {action}
    </div>
  );
}

export function ErrorState({
  error,
  onRetry,
}: {
  error: unknown;
  onRetry: () => void;
}) {
  const message =
    error instanceof ApiError
      ? error.message
      : "Something went wrong while loading this screen.";
  return (
    <div className="empty-state" role="alert">
      <div className="empty-mark empty-mark-warn">
        <Icon name="alert" size={22} />
      </div>
      <h3>Could not load</h3>
      <p>{message}</p>
      <button type="button" className="btn btn-outline" onClick={onRetry}>
        <Icon name="refresh" size={16} /> Try again
      </button>
    </div>
  );
}

// ---------------------------------------------------------------------
// Toasts
// ---------------------------------------------------------------------

interface Toast {
  id: number;
  tone: "ok" | "danger";
  text: string;
}

const ToastContext = createContext<(text: string, tone?: Toast["tone"]) => void>(
  () => undefined,
);

export function useToast() {
  return useContext(ToastContext);
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);
  const push = useCallback((text: string, tone: Toast["tone"] = "ok") => {
    const id = nextId.current++;
    setToasts((current) => [...current.slice(-3), { id, tone, text }]);
    window.setTimeout(() => {
      setToasts((current) => current.filter((toast) => toast.id !== id));
    }, 4200);
  }, []);
  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="toast-stack" aria-live="polite">
        {toasts.map((toast) => (
          <div key={toast.id} className={`toast toast-${toast.tone}`}>
            <Icon name={toast.tone === "ok" ? "check" : "alert"} size={16} />
            <span>{toast.text}</span>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

// ---------------------------------------------------------------------
// Modal + confirm dialog
// ---------------------------------------------------------------------

export function Modal({
  title,
  onClose,
  children,
  wide = false,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
}) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div className="overlay" role="presentation" onMouseDown={onClose}>
      <div
        className={wide ? "modal modal-wide" : "modal"}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="modal-head">
          <h2>{title}</h2>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close">
            <Icon name="x" size={18} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

export function ConfirmBlock({
  title,
  body,
  confirmLabel,
  danger = true,
  busy,
  onCancel,
  onConfirm,
}: {
  title: string;
  body: string;
  confirmLabel: string;
  danger?: boolean;
  busy: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <Modal title={title} onClose={onCancel}>
      <p className="modal-body">{body}</p>
      <div className="modal-actions">
        <button type="button" className="btn btn-outline" onClick={onCancel} disabled={busy}>
          Cancel
        </button>
        <button
          type="button"
          className={danger ? "btn btn-danger" : "btn btn-primary"}
          disabled={busy}
          onClick={onConfirm}
        >
          {busy ? "Working…" : confirmLabel}
        </button>
      </div>
    </Modal>
  );
}

// ---------------------------------------------------------------------
// Six digit boxes for TOTP codes
// ---------------------------------------------------------------------

export function DigitBoxes({
  value,
  onChange,
  disabled = false,
  autoFocus = true,
}: {
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  autoFocus?: boolean;
}) {
  const inputs = useRef<Array<HTMLInputElement | null>>([]);
  const digits = value.padEnd(6, " ").slice(0, 6).split("");

  const setDigit = (index: number, digit: string) => {
    const next = digits.map((d, i) => (i === index ? digit : d === " " ? "" : d));
    onChange(next.join("").replace(/\s/g, "").slice(0, 6));
  };

  return (
    <div className="digit-boxes">
      {digits.map((digit, index) => (
        <input
          key={index}
          ref={(el) => {
            inputs.current[index] = el;
          }}
          className="digit-box"
          inputMode="numeric"
          autoComplete={index === 0 ? "one-time-code" : "off"}
          aria-label={`Digit ${index + 1}`}
          maxLength={1}
          disabled={disabled}
          autoFocus={autoFocus && index === 0}
          value={digit.trim()}
          onChange={(event) => {
            const raw = event.target.value.replace(/\D/g, "");
            if (!raw) {
              setDigit(index, "");
              return;
            }
            if (raw.length > 1) {
              onChange(raw.slice(0, 6));
              inputs.current[Math.min(raw.length, 5)]?.focus();
              return;
            }
            setDigit(index, raw);
            if (index < 5) inputs.current[index + 1]?.focus();
          }}
          onKeyDown={(event) => {
            if (event.key === "Backspace" && !digit.trim() && index > 0) {
              inputs.current[index - 1]?.focus();
            }
          }}
          onPaste={(event) => {
            event.preventDefault();
            const pasted = event.clipboardData.getData("text").replace(/\D/g, "");
            if (pasted) {
              onChange(pasted.slice(0, 6));
              inputs.current[Math.min(pasted.length, 5)]?.focus();
            }
          }}
        />
      ))}
    </div>
  );
}

// ---------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------

export function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const toast = useToast();
  return (
    <button
      type="button"
      className="btn btn-outline btn-small"
      onClick={() => {
        void navigator.clipboard
          .writeText(text)
          .then(() => toast("Copied to clipboard"))
          .catch(() => toast("Copy failed — select and copy manually", "danger"));
      }}
    >
      <Icon name="copy" size={14} /> {label}
    </button>
  );
}

export function downloadCsv(filename: string, rows: string[][]) {
  // Neutralize spreadsheet formula injection: cells starting with =, +, -,
  // @, |, % (or any whitespace before them) get a leading apostrophe so spreadsheet apps
  // treat them as text, then standard CSV quoting applies.
  const escape = (cell: string) => {
    const safe = /^\s*[=+\-@|%]/.test(cell) ? `'${cell}` : cell;
    return `"${safe.replace(/"/g, '""')}"`;
  };
  const csv = rows.map((row) => row.map(escape).join(",")).join("\n");
  const url = URL.createObjectURL(new Blob([csv], { type: "text/csv" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.click();
  URL.revokeObjectURL(url);
}

/** Async data hook: loading / error / reload, no stale setState. */
export function useAsync<T>(load: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const [nonce, setNonce] = useState(0);
  const loadRef = useRef(load);
  loadRef.current = load;

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    loadRef
      .current()
      .then((result) => {
        if (!cancelled) setData(result);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, nonce]);

  const reload = useCallback(() => setNonce((n) => n + 1), []);
  return { data, error, loading, reload, setData };
}
