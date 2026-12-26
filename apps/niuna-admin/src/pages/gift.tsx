import { useState } from "react";

import { Icon, Modal, useToast } from "../components/ui";
import {
  ApiError,
  formatDate,
  giftInstallation,
  grantBadge,
  revokeInstallationGift,
  str,
  type Json,
} from "../lib/api";

// ---------------------------------------------------------------------
// Pro gift dialogs for one installation. A gift stacks Pro days
// on top of whatever the installation already has; the reason is
// required because every gift/revoke lands in the audit log.
// ---------------------------------------------------------------------

const GIFT_PRESETS = [7, 30, 90] as const;

function accountLogin(item: Json): string {
  return str(item, "account_login") ?? "this installation";
}

export function GiftDialog({
  item,
  onClose,
  onDone,
}: {
  item: Json;
  onClose: () => void;
  onDone: () => void;
}) {
  const [daysText, setDaysText] = useState("30");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toast = useToast();

  const days = Number(daysText);
  const valid =
    Number.isInteger(days) && days >= 1 && days <= 3650 && reason.trim().length > 0;
  const currentGift = grantBadge(item);
  const grantEndsAt = str(item, "grant_ends_at");

  const submit = () => {
    const id = str(item, "id");
    if (!id || !valid || busy) return;
    setBusy(true);
    setError(null);
    giftInstallation(id, days, reason.trim())
      .then(() => {
        toast(`Gifted ${days} days of Pro to ${accountLogin(item)}`);
        onDone();
      })
      .catch((err: unknown) =>
        setError(err instanceof ApiError ? err.message : "Gifting failed."),
      )
      .finally(() => setBusy(false));
  };

  return (
    <Modal title={`Gift Pro to ${accountLogin(item)}`} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <p className="modal-body">
          {currentGift
            ? `A Pro gift is already active (${currentGift.replace("Gift · ", "")}${
                grantEndsAt ? `, until ${formatDate(grantEndsAt)}` : ""
              }). New days extend it.`
            : "The installation gets full Pro — unlimited repositories, 500 reviews a month — for the gifted period. No payment is taken."}
        </p>
        <div className="form-grid">
          <div className="field field-wide">
            <span>Gift length</span>
            <div className="preset-row" role="group" aria-label="Gift length presets">
              {GIFT_PRESETS.map((preset) => (
                <button
                  key={preset}
                  type="button"
                  className={
                    days === preset ? "filter-chip filter-chip-on" : "filter-chip"
                  }
                  aria-pressed={days === preset}
                  onClick={() => setDaysText(String(preset))}
                >
                  {preset} days
                </button>
              ))}
              <label className="preset-custom">
                <input
                  type="number"
                  min={1}
                  max={3650}
                  value={daysText}
                  onChange={(event) => setDaysText(event.target.value)}
                  aria-label="Custom gift length in days"
                />
                <span className="muted">days</span>
              </label>
            </div>
          </div>
          <label className="field field-wide">
            Reason
            <input
              value={reason}
              onChange={(event) => setReason(event.target.value)}
              placeholder="e.g. Launch-week thank-you, support goodwill"
              maxLength={500}
              autoFocus
            />
            <span className="field-hint">Recorded in the audit log with this gift.</span>
          </label>
        </div>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="modal-actions">
          <span className="modal-actions-spacer" />
          <button type="button" className="btn btn-outline" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="btn btn-primary" disabled={!valid || busy}>
            <Icon name="gift" size={16} />
            {busy ? "Gifting…" : `Gift ${Number.isInteger(days) ? days : "—"} days of Pro`}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function RevokeGiftDialog({
  item,
  onClose,
  onDone,
}: {
  item: Json;
  onClose: () => void;
  onDone: () => void;
}) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toast = useToast();

  const grantEndsAt = str(item, "grant_ends_at");
  const valid = reason.trim().length > 0;

  const submit = () => {
    const id = str(item, "id");
    if (!id || !valid || busy) return;
    setBusy(true);
    setError(null);
    revokeInstallationGift(id, reason.trim())
      .then(() => {
        toast(`Revoked the Pro gift for ${accountLogin(item)}`);
        onDone();
      })
      .catch((err: unknown) =>
        setError(err instanceof ApiError ? err.message : "Revoking the gift failed."),
      )
      .finally(() => setBusy(false));
  };

  return (
    <Modal title={`Revoke Pro gift for ${accountLogin(item)}?`} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <p className="modal-body">
          The gift{grantEndsAt ? ` running until ${formatDate(grantEndsAt)}` : ""}{" "}
          ends immediately. The installation returns to its stored plan
          {str(item, "plan") === "paid"
            ? " (paid Pro, so nothing visibly changes)"
            : " (Free: 2 repositories, 50 reviews a month)"}
          . Reviews already completed are unaffected.
        </p>
        <label className="field">
          Reason
          <input
            value={reason}
            onChange={(event) => setReason(event.target.value)}
            placeholder="e.g. Gifted to the wrong installation"
            maxLength={500}
            autoFocus
          />
          <span className="field-hint">Recorded in the audit log with this revoke.</span>
        </label>
        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}
        <div className="modal-actions">
          <span className="modal-actions-spacer" />
          <button type="button" className="btn btn-outline" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="btn btn-danger" disabled={!valid || busy}>
            {busy ? "Revoking…" : "Revoke gift"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
