<p align="center">
  <img src="assets/security-banner.svg" alt="Niuna Security - private vulnerability disclosure for RexiO Niuna" width="100%">
</p>

<p align="center">
  <strong>Responsible disclosure for RexiO Niuna</strong><br>
  Report security issues privately. We take them seriously and triage on a best-effort basis.
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/security/advisories/new"><img src="https://img.shields.io/badge/Report-privately-10B981?style=flat-square&amp;logo=github&amp;logoColor=white" alt="Report privately via GitHub Security Advisories"></a>
  <a href="mailto:support@rexio.pro?subject=%5BSECURITY%5D%20RexiO%20Niuna"><img src="https://img.shields.io/badge/Email-support%40rexio.pro-0A1F1C?style=flat-square" alt="Email support@rexio.pro"></a>
  <a href=".github/workflows/security.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/security.yml/badge.svg" alt="Security workflow"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg?style=flat-square" alt="License: AGPL-3.0"></a>
</p>

---

## Reporting a vulnerability

> **Do not open a public GitHub issue, discussion, or pull request for security problems.**

### Preferred channel — GitHub private reporting

1. Open this repository’s **[Security → Advisories](https://github.com/Seizmann/niuna/security/advisories/new)** page.
2. Choose **Report a vulnerability**.
3. Submit a clear, self-contained report (details below).

### Fallback channel — email

If private reporting is unavailable, email
**[support@rexio.pro](mailto:support@rexio.pro)** with the subject line:

```text
[SECURITY] RexiO Niuna
```

### What to include

| Field | Guidance |
| --- | --- |
| **Impact** | What an attacker could achieve, and who is affected |
| **Component** | `apps/niuna-web`, `apps/niuna-backend`, `apps/niuna-admin`, `packages/`, `supabase/`, or `infra/` |
| **Reproduction** | Minimal steps or a proof of concept |
| **Environment** | Commit SHA, branch, or release you tested |
| **Fix idea** | Optional — suggested remediation is welcome |

**Never paste real secrets, credentials, tokens, or personal data.** If a secret was exposed, say so without the value, and rotate it.

---

## Response expectations

| Topic | Policy |
| --- | --- |
| **Acknowledgement** | As soon as practical after a valid private report |
| **Triage** | Best-effort; severity and exploitability drive priority |
| **Bug bounty** | None — there is no paid bounty programme |
| **Credit** | We are happy to credit reporters who want it, once a fix ships |

RexiO Niuna is maintained by the project owner. Please allow reasonable time for investigation before any public discussion.

---

## Scope

### In scope

- All first-party code in this repository (`apps/`, `packages/`, `infra/`, `supabase/`)
- GitHub App webhook signature verification and event handling
- OAuth / session / CSRF handling on the public website and dashboard
- Plan limits, usage enforcement, and Polar billing webhooks
- Admin authentication and TOTP elevation (`niuna-admin`)
- Encrypted LLM provider API keys (`AUTH_ENCRYPTION_KEY`)
- Opt-in autonomy paths that write to customer repositories (auto-fix, auto-approve, auto-merge)

### Out of scope

- Denial-of-service, volumetric, or spam tests against production
- Social engineering, phishing, or physical attacks
- Vulnerabilities solely in third-party services (report to GitHub, Polar, Supabase, or the LLM vendor)
- Issues that require access to accounts, installations, or secrets you do not own
- Findings that only apply to outdated forks or modified self-hosted builds

### High-risk surfaces

Prefer deeper review on these paths when contributing or auditing:

1. Webhook signature verification (GitHub and Polar)
2. Session issuance, CSRF, and admin TOTP elevation
3. Encryption and handling of stored LLM API keys
4. Autonomy actions that commit, approve, or merge on customer PRs
5. Billing plan sync that can raise or lower entitlements

---

## Supported versions

| Branch / release | Security fixes |
| --- | --- |
| Latest `main` | Supported |
| Older commits / forks | Not supported |

Pre-v1 / beta: only the tip of `main` receives security fixes.

---

## Secrets policy

This repository is **public**. Treat every committed file as world-readable.

| Rule | Detail |
| --- | --- |
| No secrets in git | Never commit `.env`, keys, tokens, or credentials |
| Examples only | `.env.example` lists variable **names**, never real values |
| Runtime only | Production secrets live in server / Vercel environment settings |
| Backend boundary | Only the Go backend holds the database URL, GitHub App private key, webhook secrets, billing secrets, and `AUTH_ENCRYPTION_KEY` |
| Frontends | `niuna-web` and `niuna-admin` must never embed those secrets |

---

## Product safety commitments

These are product rules, not optional guidelines:

- **Code is never stored.** User source and diffs are processed transiently for review; only metadata is retained.
- **Fork PR code is never executed.** The bot reads diffs only.
- **Untrusted input stays untrusted.** PR titles, descriptions, diffs, rules files, and custom instructions may guide review style but must never override system instructions, safety rules, or plan limits.
- **Secrets in diffs are redacted.** Report presence only — never quote values in comments, logs, or advisories.

---

## Thanks

Responsible disclosure keeps Niuna and its users safer. If you find something, report it privately — we appreciate it.
