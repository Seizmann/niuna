import { useState } from "react";

import {
  Avatar,
  ConfirmBlock,
  EmptyState,
  ErrorState,
  Icon,
  Modal,
  SkeletonCards,
  SkeletonRows,
  StatusPill,
  downloadCsv,
  useAsync,
  useToast,
} from "../components/ui";
import {
  ApiError,
  asRecord,
  bool,
  createLlmModel,
  deleteLlmModel,
  fetchAdminBilling,
  fetchLlmModels,
  fetchTotpStatus,
  formatCount,
  formatMoney,
  formatRelative,
  humanizeAction,
  list,
  money,
  num,
  patchLlmModel,
  pick,
  polarFeeCents,
  reorderLlmModels,
  str,
  type Json,
  type LlmModelInput,
  type MeUser,
} from "../lib/api";

// ---------------------------------------------------------------------
// LLM Models
// ---------------------------------------------------------------------

interface ModelRow {
  raw: Json;
  id: string;
  tier: string;
  label: string;
  baseUrl: string;
  model: string;
  priority: number;
  enabled: boolean;
  keySet: boolean;
}

function toModelRow(item: Json): ModelRow {
  return {
    raw: item,
    id: str(item, "id") ?? "",
    tier: str(item, "tier") ?? "free",
    label: str(item, "label") ?? "Untitled model",
    baseUrl: str(item, "base_url") ?? "",
    model: str(item, "model") ?? "",
    priority: num(item, "priority") ?? 100,
    enabled: bool(item, "enabled") !== false,
    keySet: bool(item, "key_set") === true,
  };
}

export function ModelsPage() {
  const { data, error, loading, reload } = useAsync<Json>(
    () => fetchLlmModels(),
    [],
  );
  const [editing, setEditing] = useState<ModelRow | null>(null);
  const [addingTier, setAddingTier] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<ModelRow | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const toast = useToast();

  const models = (data ? list(data, "models") : [])
    .map(toModelRow)
    .sort((a, b) => a.priority - b.priority);
  const tiers = [
    {
      key: "free",
      title: "Free tier",
      chip: "50 reviews / month",
      chipClass: "chip chip-free",
      sub: "Cheaper models · fallback order is top to bottom",
    },
    {
      key: "paid",
      title: "Pro tier",
      chip: "500 reviews / month",
      chipClass: "chip chip-pro",
      sub: "Stronger models · fallback order is top to bottom",
    },
  ];

  const run = (id: string, action: () => Promise<unknown>, done: string) => {
    setBusyId(id);
    action()
      .then(() => {
        toast(done);
        reload();
      })
      .catch((err: unknown) =>
        toast(err instanceof ApiError ? err.message : "Action failed", "danger"),
      )
      .finally(() => setBusyId(null));
  };

  const move = (tierModels: ModelRow[], index: number, direction: -1 | 1) => {
    const target = index + direction;
    if (target < 0 || target >= tierModels.length) return;
    const reordered = [...tierModels];
    const [moved] = reordered.splice(index, 1);
    if (!moved) return;
    reordered.splice(target, 0, moved);
    run(
      moved.id,
      () => reorderLlmModels(moved.tier, reordered.map((m) => m.id)),
      `${moved.label} is now P${target + 1} in the ${moved.tier === "paid" ? "Pro" : "Free"} tier`,
    );
  };

  return (
    <>
      <div className="page-head">
        <div>
          <h1>LLM Models</h1>
          <p className="page-sub">
            Stored in database · changes apply without a redeploy · keys are
            encrypted at rest and never shown again
          </p>
        </div>
        <div className="page-head-actions">
          <button type="button" className="btn btn-primary" onClick={() => setAddingTier("free")}>
            <Icon name="plus" size={16} /> Add model
          </button>
        </div>
      </div>

      {loading ? (
        <div className="card">
          <SkeletonRows rows={6} />
        </div>
      ) : error ? (
        <div className="card">
          <ErrorState error={error} onRetry={reload} />
        </div>
      ) : (
        tiers.map((tier) => {
          const tierModels = models.filter((m) => m.tier === tier.key);
          return (
            <section key={tier.key} className="card tier-card">
              <div className="card-head">
                <div>
                  <h2>
                    {tier.title} <span className={tier.chipClass}>{tier.chip}</span>
                  </h2>
                  <p className="card-sub">{tier.sub}</p>
                </div>
                <button
                  type="button"
                  className="link-btn"
                  onClick={() => setAddingTier(tier.key)}
                >
                  <Icon name="plus" size={15} /> Add to tier
                </button>
              </div>
              {tierModels.length === 0 ? (
                <EmptyState
                  title={`No ${tier.title.toLowerCase()} models`}
                  body="Reviews in this tier cannot run until at least one enabled model is configured."
                  action={
                    <button
                      type="button"
                      className="btn btn-primary"
                      onClick={() => setAddingTier(tier.key)}
                    >
                      <Icon name="plus" size={16} /> Add model
                    </button>
                  }
                />
              ) : (
                <ul className="model-list">
                  {tierModels.map((model, index) => (
                    <li
                      key={model.id || index}
                      className={
                        model.enabled && index === 0
                          ? "model-row model-row-primary"
                          : "model-row"
                      }
                    >
                      <div className="model-move">
                        <button
                          type="button"
                          className="icon-btn icon-btn-small"
                          aria-label={`Move ${model.label} up`}
                          disabled={index === 0 || busyId === model.id}
                          onClick={() => move(tierModels, index, -1)}
                        >
                          <Icon name="arrowUp" size={14} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn icon-btn-small"
                          aria-label={`Move ${model.label} down`}
                          disabled={index === tierModels.length - 1 || busyId === model.id}
                          onClick={() => move(tierModels, index, 1)}
                        >
                          <Icon name="arrowDown" size={14} />
                        </button>
                      </div>
                      <span className={index === 0 ? "chip chip-priority chip-priority-first" : "chip chip-priority"}>
                        P{index + 1}
                      </span>
                      <div className="model-text">
                        <b>{model.label}</b>
                        <span className="mono muted">
                          {model.baseUrl.replace(/^https?:\/\//, "")}
                          {model.model ? ` · ${model.model}` : ""}
                        </span>
                      </div>
                      <span className={model.keySet ? "chip chip-key" : "chip chip-key-missing"}>
                        <Icon name="lock" size={12} />
                        {model.keySet ? "Key set · encrypted" : "No key set"}
                      </span>
                      <span className={model.enabled ? "model-state model-state-on" : "model-state"}>
                        ● {model.enabled ? "In rotation" : "Disabled"}
                      </span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={model.enabled}
                        aria-label={`${model.enabled ? "Disable" : "Enable"} ${model.label}`}
                        className={model.enabled ? "switch switch-on" : "switch"}
                        disabled={busyId === model.id}
                        onClick={() =>
                          run(
                            model.id,
                            () => patchLlmModel(model.id, { enabled: !model.enabled }),
                            `${model.label} ${model.enabled ? "disabled" : "enabled"}`,
                          )
                        }
                      >
                        <span className="switch-knob" />
                      </button>
                      <button
                        type="button"
                        className="link-btn"
                        onClick={() => setEditing(model)}
                      >
                        Edit
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          );
        })
      )}

      {(editing || addingTier) && (
        <ModelForm
          model={editing}
          defaultTier={addingTier ?? "free"}
          onClose={() => {
            setEditing(null);
            setAddingTier(null);
          }}
          onSaved={() => {
            setEditing(null);
            setAddingTier(null);
            reload();
          }}
          onDelete={
            editing
              ? () => {
                  setDeleting(editing);
                  setEditing(null);
                }
              : undefined
          }
        />
      )}
      {deleting && (
        <ConfirmBlock
          title="Delete model?"
          body={`${deleting.label} will be removed from the ${deleting.tier === "paid" ? "Pro" : "Free"} tier fallback chain. Its encrypted key is deleted with it.`}
          confirmLabel="Delete model"
          busy={busyId === deleting.id}
          onCancel={() => setDeleting(null)}
          onConfirm={() => {
            const target = deleting;
            setDeleting(null);
            run(target.id, () => deleteLlmModel(target.id), `${target.label} deleted`);
          }}
        />
      )}
    </>
  );
}

function ModelForm({
  model,
  defaultTier,
  onClose,
  onSaved,
  onDelete,
}: {
  model: ModelRow | null;
  defaultTier: string;
  onClose: () => void;
  onSaved: () => void;
  onDelete?: () => void;
}) {
  const toast = useToast();
  const [tier, setTier] = useState(model?.tier ?? defaultTier);
  const [label, setLabel] = useState(model?.label ?? "");
  const [baseUrl, setBaseUrl] = useState(model?.baseUrl ?? "");
  const [modelId, setModelId] = useState(model?.model ?? "");
  const [apiKey, setApiKey] = useState("");
  const [enabled, setEnabled] = useState(model?.enabled ?? true);
  const [temperature, setTemperature] = useState(
    String(num(model?.raw ?? {}, "temperature") ?? 0.2),
  );
  const [maxTokens, setMaxTokens] = useState(
    String(num(model?.raw ?? {}, "max_output_tokens") ?? 4096),
  );
  const [timeout, setTimeoutSeconds] = useState(
    String(num(model?.raw ?? {}, "timeout_seconds") ?? 180),
  );
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const submit = () => {
    if (!label.trim() || !baseUrl.trim() || !modelId.trim()) {
      setFormError("Label, base URL and model ID are required.");
      return;
    }
    if (!/^https?:\/\/\S+$/.test(baseUrl.trim())) {
      setFormError("Base URL must start with http:// or https:// and contain no spaces.");
      return;
    }
    if (!model && !apiKey.trim()) {
      setFormError("An API key is required for a new model.");
      return;
    }
    const input: LlmModelInput = {
      tier,
      label: label.trim(),
      base_url: baseUrl.trim(),
      model: modelId.trim(),
      enabled,
      temperature: Number(temperature) || 0.2,
      max_output_tokens: Number(maxTokens) || 4096,
      timeout_seconds: Number(timeout) || 180,
    };
    if (apiKey.trim()) input.api_key = apiKey.trim();
    setBusy(true);
    setFormError(null);
    const action = model ? patchLlmModel(model.id, input) : createLlmModel(input);
    action
      .then(() => {
        toast(model ? `${label} updated` : `${label} added`);
        onSaved();
      })
      .catch((err: unknown) =>
        setFormError(err instanceof ApiError ? err.message : "Save failed."),
      )
      .finally(() => setBusy(false));
  };

  return (
    <Modal title={model ? `Edit ${model.label}` : "Add model"} onClose={onClose} wide>
      <div className="form-grid">
        <label className="field">
          <span>Tier</span>
          <select value={tier} onChange={(event) => setTier(event.target.value)}>
            <option value="free">Free</option>
            <option value="paid">Pro</option>
          </select>
        </label>
        <label className="field">
          <span>Label</span>
          <input value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Custom free" maxLength={100} />
        </label>
        <label className="field field-wide">
          <span>Base URL (OpenAI-compatible)</span>
          <input
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
            placeholder="https://provider.example/v1"
            inputMode="url"
          />
        </label>
        <label className="field field-wide">
          <span>Model ID</span>
          <input value={modelId} onChange={(e) => setModelId(e.target.value)} placeholder="provider/model-name" maxLength={200} />
        </label>
        <label className="field field-wide">
          <span>
            {model
              ? model.keySet
                ? "Replace API key (leave blank to keep the current key)"
                : "API key"
              : "API key"}
          </span>
          <input
            type="password"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={model?.keySet ? "••••••••  key is set" : "sk-…"}
            autoComplete="off"
          />
          <small className="field-hint">
            Stored AES-256-GCM encrypted. It is never shown again after saving.
          </small>
        </label>
        <label className="field">
          <span>Temperature</span>
          <input value={temperature} onChange={(e) => setTemperature(e.target.value)} inputMode="decimal" />
        </label>
        <label className="field">
          <span>Max output tokens</span>
          <input value={maxTokens} onChange={(e) => setMaxTokens(e.target.value)} inputMode="numeric" />
        </label>
        <label className="field">
          <span>Timeout (seconds)</span>
          <input value={timeout} onChange={(e) => setTimeoutSeconds(e.target.value)} inputMode="numeric" />
        </label>
        <label className="field field-check">
          <span>Enabled</span>
          <button
            type="button"
            role="switch"
            aria-checked={enabled}
            className={enabled ? "switch switch-on" : "switch"}
            onClick={() => setEnabled(!enabled)}
          >
            <span className="switch-knob" />
          </button>
        </label>
      </div>
      {formError && (
        <p className="form-error" role="alert">
          {formError}
        </p>
      )}
      <div className="modal-actions">
        {onDelete && (
          <button type="button" className="btn btn-ghost-danger" onClick={onDelete} disabled={busy}>
            Delete model
          </button>
        )}
        <span className="modal-actions-spacer" />
        <button type="button" className="btn btn-outline" onClick={onClose} disabled={busy}>
          Cancel
        </button>
        <button type="button" className="btn btn-primary" onClick={submit} disabled={busy}>
          {busy ? "Saving…" : model ? "Save changes" : "Add model"}
        </button>
      </div>
    </Modal>
  );
}

// ---------------------------------------------------------------------
// Billing
// ---------------------------------------------------------------------

export function BillingPage() {
  const { data, error, loading, reload } = useAsync<Json>(
    () => fetchAdminBilling(),
    [],
  );

  if (loading) {
    return (
      <>
        <div className="page-head">
          <div>
            <h1>Billing &amp; revenue</h1>
            <p className="page-sub">Loading…</p>
          </div>
        </div>
        <SkeletonCards cards={5} />
        <div className="card">
          <SkeletonRows rows={6} />
        </div>
      </>
    );
  }
  if (error || !data) {
    return (
      <>
        <div className="page-head">
          <div>
            <h1>Billing &amp; revenue</h1>
            <p className="page-sub">Polar is merchant of record</p>
          </div>
        </div>
        <div className="card">
          <ErrorState error={error} onRetry={reload} />
        </div>
      </>
    );
  }

  const orders = list(data, "recent_orders");
  const subscriptions = asRecord(pick(data, "subscriptions"));
  const byStatus = asRecord(pick(subscriptions, "by_status"));
  const byPlan = asRecord(pick(subscriptions, "by_plan"));
  const installationsByPlan = asRecord(pick(data, "installations_by_plan"));
  const last30 = asRecord(pick(data, "last_30_days"));

  const mrr = money(data, "mrr");
  const paidActive = num(data, "paid_active_installations");
  const gross = money(last30, "gross");
  const fees = money(last30, "polar_fee_estimate");
  const payout = money(last30, "payout_estimate");
  const paidOrders = num(last30, "paid_orders");
  const refundedOrders = num(last30, "refunded_orders");
  const activeSubs = num(byStatus, "active");
  const cancelledSubs = num(byStatus, "cancelled");
  const cancelledShare =
    activeSubs !== undefined &&
    cancelledSubs !== undefined &&
    activeSubs + cancelledSubs > 0
      ? cancelledSubs / (activeSubs + cancelledSubs)
      : undefined;

  const subRows: Array<{ label: string; note: string; value?: number; tone: string }> = [
    { label: "Active", note: "", value: activeSubs, tone: "ok" },
    { label: "Past due", note: "retrying payment", value: num(byStatus, "past_due"), tone: "danger" },
    { label: "Paused", note: "", value: num(byStatus, "paused"), tone: "warn" },
    { label: "Cancelled", note: "", value: cancelledSubs, tone: "muted" },
    { label: "Expired", note: "", value: num(byStatus, "expired"), tone: "muted" },
    {
      label: "Pro installations",
      note: "by plan",
      value: num(installationsByPlan, "paid") ?? num(byPlan, "paid"),
      tone: "pro",
    },
    {
      label: "Free installations",
      note: "not billed",
      value: num(installationsByPlan, "free") ?? num(byPlan, "free"),
      tone: "free",
    },
  ];

  // Last-30-days money flow. The API has no LLM-cost series, so
  // there is no revenue-vs-cost chart; these three bars are the
  // exact gross / fee-estimate / payout-estimate fields.
  const flowBars = [
    { label: "Gross", value: gross, className: "bar-pro" },
    { label: "Polar fees (est.)", value: fees, className: "bar-amber" },
    { label: "Payout (est.)", value: payout, className: "bar-free" },
  ];
  const flowMax = Math.max(1, ...flowBars.map((bar) => bar.value ?? 0));

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Billing &amp; revenue</h1>
          <p className="page-sub">Polar is merchant of record · payouts to BDT bank account</p>
        </div>
        <div className="page-head-actions">
          <button
            type="button"
            className="btn btn-outline"
            disabled={orders.length === 0}
            onClick={() =>
              downloadCsv("niuna-orders.csv", [
                ["order", "account", "event", "amount_cents", "fee_estimate_cents", "status", "created_at"],
                ...orders.map((order) => {
                  const amountCents = num(order, "amount_cents");
                  const feeCents =
                    str(order, "status") === "paid" && amountCents !== undefined
                      ? polarFeeCents(amountCents)
                      : undefined;
                  return [
                    str(order, "id") ?? "",
                    str(order, "account_login") ?? "",
                    str(order, "event_type") ?? "",
                    String(amountCents ?? ""),
                    String(feeCents ?? ""),
                    str(order, "status") ?? "",
                    str(order, "created_at") ?? "",
                  ];
                }),
              ])
            }
          >
            <Icon name="download" size={16} /> Export CSV
          </button>
          <a className="btn btn-primary" href="https://polar.sh" target="_blank" rel="noreferrer">
            Open Polar dashboard <Icon name="external" size={15} />
          </a>
        </div>
      </div>

      <div className="kpi-grid kpi-grid-5">
        <div className="card kpi-card">
          <div className="kpi-label">MRR</div>
          <div className="kpi-value">{formatMoney(mrr)}</div>
          {paidActive !== undefined && (
            <div className="kpi-sub">{formatCount(paidActive)} paid active × $9</div>
          )}
        </div>
        <div className="card kpi-card">
          <div className="kpi-label">Gross · 30d</div>
          <div className="kpi-value">{formatMoney(gross)}</div>
          <div className="kpi-sub">
            {formatCount(paidOrders)} paid · {formatCount(refundedOrders)} refunded
          </div>
        </div>
        <div className="card kpi-card">
          <div className="kpi-label">Polar fees · 30d</div>
          <div className="kpi-value">{fees !== undefined ? `−${formatMoney(fees)}` : "—"}</div>
          <div className="kpi-sub">5% + 50¢ per paid order · estimated</div>
        </div>
        <div className="card kpi-card">
          <div className="kpi-label">Payout · 30d</div>
          <div className="kpi-value">{formatMoney(payout)}</div>
          <div className="kpi-sub">Gross − fees · estimated, manual withdrawal</div>
        </div>
        <div className="card kpi-card">
          <div className="kpi-label">Cancelled share</div>
          <div className="kpi-value">
            {cancelledShare !== undefined
              ? `${(cancelledShare * 100).toFixed(1)}%`
              : "—"}
          </div>
          <div className="kpi-sub">
            {formatCount(cancelledSubs)} cancelled · {formatCount(activeSubs)} active subs
          </div>
        </div>
      </div>

      <div className="grid-2-1">
        <section className="card">
          <div className="card-head">
            <div>
              <h2>Money flow · last 30 days</h2>
              <p className="card-sub">Gross, estimated Polar fees and payout</p>
            </div>
            <div className="legend">
              <span className="legend-dot legend-pro" /> Gross
              <span className="legend-dot legend-amber" /> Fees (est.)
              <span className="legend-dot legend-free" /> Payout (est.)
            </div>
          </div>
          {gross === undefined && fees === undefined && payout === undefined ? (
            <EmptyState
              title="No billing data yet"
              body="Gross, fee and payout estimates appear after the first Pro order."
            />
          ) : (
            <div className="bar-chart" role="img" aria-label="Gross, fees and payout, last 30 days">
              {flowBars.map((bar) => (
                <div
                  key={bar.label}
                  className="bar-col"
                  title={`${bar.label}: ${formatMoney(bar.value)}`}
                >
                  <div
                    className="bar-stack"
                    style={{ height: `${((bar.value ?? 0) / flowMax) * 100}%` }}
                  >
                    <div className={bar.className} style={{ height: "100%" }} />
                  </div>
                  <span className="bar-label">
                    {bar.label} · {formatMoney(bar.value)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="card">
          <div className="card-head">
            <div>
              <h2>Subscriptions</h2>
              <p className="card-sub">
                Synced from Polar webhooks
                {num(subscriptions, "total") !== undefined
                  ? ` · ${formatCount(num(subscriptions, "total"))} total`
                  : ""}
              </p>
            </div>
          </div>
          {subRows.every((row) => row.value === undefined) ? (
            <EmptyState
              title="No subscriptions yet"
              body="Active, past-due and cancelled Pro subscriptions will break down here."
            />
          ) : (
            <ul className="mix-list mix-list-plain">
              {subRows.map((row) => (
                <li key={row.label}>
                  <span className={`legend-dot legend-${row.tone}`} /> {row.label}
                  {row.note && <span className="muted">{row.note}</span>}
                  <b className="mono">{formatCount(row.value)}</b>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      <section className="card table-card">
        <div className="card-head table-card-head">
          <div>
            <h2>Recent orders</h2>
            <p className="card-sub">Latest Polar orders · fee estimated at 5% + 50¢ on paid orders</p>
          </div>
        </div>
        {orders.length === 0 ? (
          <EmptyState
            title="No orders yet"
            body="When an installation upgrades to Pro, the Polar order will appear here."
          />
        ) : (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>Order</th>
                  <th>Account</th>
                  <th>Event</th>
                  <th className="num-cell">Amount</th>
                  <th className="num-cell">Fee (est.)</th>
                  <th className="num-cell">Net (est.)</th>
                  <th>Status</th>
                  <th className="num-cell">Date</th>
                </tr>
              </thead>
              <tbody>
                {orders.map((order, i) => {
                  const amountCents = num(order, "amount_cents");
                  const amount =
                    amountCents !== undefined ? amountCents / 100 : undefined;
                  const feeCents =
                    str(order, "status") === "paid" && amountCents !== undefined
                      ? polarFeeCents(amountCents)
                      : undefined;
                  const fee = feeCents !== undefined ? feeCents / 100 : undefined;
                  const net =
                    amount !== undefined && fee !== undefined
                      ? amount - fee
                      : undefined;
                  const account = str(order, "account_login");
                  const orderId = str(order, "id");
                  return (
                    <tr key={orderId ?? i}>
                      <td>
                        <code className="ref-chip" title={orderId}>
                          {orderId ? orderId.slice(0, 8) : "—"}
                        </code>
                      </td>
                      <td>
                        {account ? (
                          <div className="account-cell">
                            <Avatar name={account} size={28} />
                            <b>{account}</b>
                          </div>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                      <td className="muted">
                        {humanizeAction(str(order, "event_type"))}
                      </td>
                      <td className="num-cell mono">{formatMoney(amount)}</td>
                      <td className="num-cell mono muted">
                        {fee !== undefined ? `−${formatMoney(fee)}` : "—"}
                      </td>
                      <td className="num-cell mono">{formatMoney(net)}</td>
                      <td>
                        <StatusPill status={str(order, "status")} />
                      </td>
                      <td className="num-cell mono muted">
                        {formatRelative(str(order, "created_at"))}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}

// ---------------------------------------------------------------------
// Settings (owner session + TOTP status)
// ---------------------------------------------------------------------

export function SettingsPage({
  user,
  totpEnrolled,
  onReEnroll,
  onSignOut,
}: {
  user: MeUser;
  totpEnrolled: boolean | undefined;
  onReEnroll: () => void;
  onSignOut: () => void;
}) {
  const name = user.display_name || user.login || "Owner";
  // /admin/totp/status is authoritative; the prop is the gate probe.
  const status = useAsync(() => fetchTotpStatus(), []);
  const enrolled = status.data?.totp_enabled ?? totpEnrolled;
  return (
    <>
      <div className="page-head">
        <div>
          <h1>Settings</h1>
          <p className="page-sub">Owner account and console security</p>
        </div>
      </div>
      {enrolled === false && (
        <section className="card notice-card" role="alert">
          <div>
            <h2>Authenticator not enrolled</h2>
            <p className="card-sub">
              Until you enroll, the admin API opens with GitHub sign-in
              alone — no second factor. Enroll an authenticator app to
              require a 6-digit code (12-hour elevation) for the console.
            </p>
          </div>
          <button type="button" className="btn btn-primary" onClick={onReEnroll}>
            <Icon name="lock" size={15} /> Enroll authenticator
          </button>
        </section>
      )}
      <section className="card settings-card">
        <div className="account-cell">
          <Avatar name={name} src={user.avatar_url} size={48} />
          <div>
            <b>{name}</b>
            <span className="muted mono">
              @{user.login ?? "owner"}
              {user.email ? ` · ${user.email}` : ""}
            </span>
          </div>
          <span className="chip chip-pro">Owner</span>
        </div>
        <dl className="detail-list">
          <div>
            <dt>Sign-in</dt>
            <dd>GitHub</dd>
          </div>
          <div>
            <dt>Authenticator (TOTP)</dt>
            <dd>
              {enrolled === undefined
                ? "Checking…"
                : enrolled
                  ? "On"
                  : "Not enrolled"}
            </dd>
          </div>
          {status.data && enrolled && (
            <>
              <div>
                <dt>Recovery codes remaining</dt>
                <dd>{formatCount(status.data.recovery_codes_remaining)}</dd>
              </div>
              <div>
                <dt>Session elevation</dt>
                <dd>
                  {status.data.elevated
                    ? `Elevated${
                        status.data.elevated_until
                          ? ` until ${new Date(status.data.elevated_until).toLocaleString("en-GB")}`
                          : ""
                      }`
                    : "Not elevated"}
                </dd>
              </div>
            </>
          )}
          <div>
            <dt>Audit log</dt>
            <dd>Every owner action is recorded</dd>
          </div>
        </dl>
        <div className="settings-actions">
          <button type="button" className="btn btn-outline" onClick={onReEnroll}>
            <Icon name="lock" size={15} />{" "}
            {enrolled ? "Re-enroll authenticator" : "Enroll authenticator"}
          </button>
          <button type="button" className="btn btn-ghost-danger" onClick={onSignOut}>
            Sign out
          </button>
        </div>
        <p className="muted settings-note">
          {enrolled
            ? "Re-enrolling replaces the current authenticator secret and issues new recovery codes. Keep the recovery codes in your password manager."
            : "Enrollment shows the secret and 8 one-time recovery codes exactly once. Keep the recovery codes in your password manager."}
        </p>
      </section>
    </>
  );
}
