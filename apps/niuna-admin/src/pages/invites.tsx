import { useState } from "react";

import {
  ConfirmBlock,
  CopyButton,
  EmptyState,
  ErrorState,
  Icon,
  Modal,
  SkeletonRows,
  StatusPill,
  useAsync,
  useToast,
} from "../components/ui";
import {
  ApiError,
  canRevokeInvite,
  createInvite,
  fetchInvites,
  formatCount,
  formatDate,
  formatRelative,
  inviteStatus,
  revokeInvite,
  type CreatedInvite,
  type Invite,
} from "../lib/api";
import { Kpi, PageHead } from "./operations";

// ---------------------------------------------------------------------
// Invites: one-time links that grant 30 days of Pro on sign-in.
// The code/link is returned once at creation and never listed
// again, so the create dialog shows it with a copy button before
// it can be closed away.
// ---------------------------------------------------------------------

const EXPIRY_PRESETS = [7, 30, 90] as const;

export function InvitesPage() {
  const { data, error, loading, reload } = useAsync(
    () => fetchInvites(),
    [],
  );
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<Invite | null>(null);
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  const invites = data?.invites ?? [];
  const counts = {
    active: invites.filter((invite) => inviteStatus(invite) === "active").length,
    redeemed: invites.filter((invite) => inviteStatus(invite) === "redeemed").length,
    expired: invites.filter((invite) => inviteStatus(invite) === "expired").length,
    revoked: invites.filter((invite) => inviteStatus(invite) === "revoked").length,
  };

  const applyRevoke = () => {
    if (!revoking) return;
    setBusy(true);
    revokeInvite(revoking.id)
      .then(() => {
        toast(`Revoked invite “${revoking.label}”`);
        setRevoking(null);
        reload();
      })
      .catch((err: unknown) =>
        toast(err instanceof ApiError ? err.message : "Revoke failed", "danger"),
      )
      .finally(() => setBusy(false));
  };

  return (
    <>
      <PageHead
        title="Invites"
        sub="One-time links that grant 30 days of Pro when the recipient signs in with GitHub"
      >
        <button
          type="button"
          className="btn btn-primary"
          onClick={() => setCreating(true)}
        >
          <Icon name="plus" size={16} /> Create invite
        </button>
      </PageHead>

      <div className="kpi-grid">
        <Kpi label="Active invites" value={formatCount(counts.active)} sub="Unused and unexpired" />
        <Kpi label="Redeemed" value={formatCount(counts.redeemed)} sub="30 days of Pro granted" />
        <Kpi label="Expired" value={formatCount(counts.expired)} sub="Never redeemed in time" />
        <Kpi label="Revoked" value={formatCount(counts.revoked)} sub="Withdrawn before use" />
      </div>

      <section className="card table-card">
        {loading ? (
          <SkeletonRows rows={6} />
        ) : error ? (
          <ErrorState error={error} onRetry={reload} />
        ) : invites.length === 0 ? (
          <EmptyState
            title="No invites yet"
            body="Create an invite to give someone 30 days of Pro. The link is shown once — copy it and send it to them."
            action={
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => setCreating(true)}
              >
                <Icon name="plus" size={16} /> Create invite
              </button>
            }
          />
        ) : (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>Label</th>
                  <th>Status</th>
                  <th>Created</th>
                  <th>Expires</th>
                  <th>Redeemed by</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {invites.map((invite) => {
                  const status = inviteStatus(invite);
                  return (
                    <tr key={invite.id}>
                      <td>
                        <b>{invite.label || "Untitled invite"}</b>
                      </td>
                      <td>
                        <StatusPill status={status} />
                      </td>
                      <td className="mono muted">
                        {formatDate(invite.created_at)}
                        <span className="muted"> · {formatRelative(invite.created_at)}</span>
                      </td>
                      <td className="mono muted">
                        {invite.expires_at ? formatDate(invite.expires_at) : "—"}
                      </td>
                      <td>
                        {invite.redeemed_by_login ? (
                          <span className="mono">@{invite.redeemed_by_login}</span>
                        ) : (
                          <span className="muted">—</span>
                        )}
                        {invite.redeemed_at && (
                          <span className="muted"> · {formatDate(invite.redeemed_at)}</span>
                        )}
                      </td>
                      <td className="num-cell">
                        {canRevokeInvite(invite) && (
                          <button
                            type="button"
                            className="btn btn-ghost-danger btn-small"
                            onClick={() => setRevoking(invite)}
                          >
                            Revoke
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {creating && (
        <CreateInviteDialog
          onClose={() => setCreating(false)}
          onCreated={reload}
        />
      )}
      {revoking && (
        <ConfirmBlock
          title="Revoke invite?"
          body={`“${revoking.label}” will stop working immediately. Anyone holding the link will no longer be able to claim 30 days of Pro with it.`}
          confirmLabel="Revoke invite"
          busy={busy}
          onCancel={() => setRevoking(null)}
          onConfirm={applyRevoke}
        />
      )}
    </>
  );
}

function CreateInviteDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: () => void;
}) {
  const [label, setLabel] = useState("");
  const [expiryDays, setExpiryDays] = useState("30");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<CreatedInvite | null>(null);
  const toast = useToast();

  const days = Number(expiryDays);
  const valid =
    label.trim().length > 0 &&
    Number.isInteger(days) &&
    days >= 1 &&
    days <= 365;

  const submit = () => {
    if (!valid || busy) return;
    setBusy(true);
    setError(null);
    createInvite(label.trim(), days)
      .then((invite) => {
        setCreated(invite);
        onCreated();
        toast(`Invite “${invite.label}” created`);
      })
      .catch((err: unknown) =>
        setError(err instanceof ApiError ? err.message : "Creating the invite failed."),
      )
      .finally(() => setBusy(false));
  };

  if (created) {
    const link =
      created.link ||
      `https://niuna.rexio.pro/invite/${encodeURIComponent(created.code)}`;
    return (
      <Modal title="Invite created" onClose={onClose}>
        <p className="modal-body">
          Send this link to the recipient. It grants <b>30 days of Pro</b> when
          they sign in with GitHub
          {created.expires_at
            ? ` and expires ${formatDate(created.expires_at)}`
            : ""}
          . <b>It is shown only once</b> — copy it now; it cannot be recovered
          from the list.
        </p>
        <div className="invite-link-box">
          <code className="mono">{link}</code>
          <CopyButton text={link} label="Copy link" />
        </div>
        <div className="modal-actions">
          <span className="modal-actions-spacer" />
          <button type="button" className="btn btn-primary" onClick={onClose}>
            Done
          </button>
        </div>
      </Modal>
    );
  }

  return (
    <Modal title="Create invite" onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <div className="form-grid">
          <label className="field field-wide">
            Label
            <input
              value={label}
              onChange={(event) => setLabel(event.target.value)}
              placeholder="e.g. For the Dhaka JS meetup speaker"
              maxLength={100}
              autoFocus
            />
            <span className="field-hint">
              Only you see this — use it to remember who the invite is for.
            </span>
          </label>
          <div className="field field-wide">
            <span>Link expires in</span>
            <div className="preset-row" role="group" aria-label="Expiry presets">
              {EXPIRY_PRESETS.map((preset) => (
                <button
                  key={preset}
                  type="button"
                  className={
                    days === preset ? "filter-chip filter-chip-on" : "filter-chip"
                  }
                  aria-pressed={days === preset}
                  onClick={() => setExpiryDays(String(preset))}
                >
                  {preset} days
                </button>
              ))}
              <label className="preset-custom">
                <input
                  type="number"
                  min={1}
                  max={365}
                  value={expiryDays}
                  onChange={(event) => setExpiryDays(event.target.value)}
                  aria-label="Custom expiry in days"
                />
                <span className="muted">days</span>
              </label>
            </div>
            <span className="field-hint">
              The recipient gets 30 days of Pro from sign-in, whenever they
              redeem before the link expires.
            </span>
          </div>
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
            {busy ? "Creating…" : "Create invite"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
