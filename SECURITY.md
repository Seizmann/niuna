# Security Policy

## Reporting a vulnerability

**Do not open a public GitHub issue for security problems.**

Report vulnerabilities privately through GitHub's private vulnerability
reporting:

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability** (GitHub Security Advisories).

If private reporting is unavailable, email
[support@rexio.pro](mailto:support@rexio.pro) with the subject line
`[SECURITY] RexiO Niuna`.

Please include:

- a description of the issue and its impact;
- affected component (`apps/niuna-web`, `apps/niuna-backend`,
  `apps/niuna-admin`, `packages/`, `supabase/`, or `infra/`);
- reproduction steps or a proof of concept;
- the commit or branch you tested;
- any suggested fix.

Never include real secrets, credentials, or personal data in a report.
If you accidentally exposed a secret, say so (do not paste the value)
and rotate it.

## Response

RexiO Niuna is maintained by the project owner on a best-effort basis.
There is no bug bounty programme. Reports are acknowledged and triaged
as soon as possible.

## Scope

In scope: all code in this repository (`apps/`, `packages/`, `infra/`,
`supabase/`), including GitHub App webhook verification, OAuth and
session handling, plan and usage enforcement, billing webhooks, admin
authentication (TOTP), LLM configuration (encrypted API keys), and the
opt-in autonomy paths (auto-fix, auto-approve, auto-merge).

Out of scope: denial-of-service and spam tests against production,
social engineering, vulnerabilities in third-party services (report
those to the vendor — GitHub, Polar, Supabase, LLM providers), and
issues that require access to accounts or secrets you do not own.

High-risk areas deserve extra care and review: webhook signature
verification, session and CSRF handling, admin elevation, encryption of
stored LLM API keys (`AUTH_ENCRYPTION_KEY`), autonomy actions that
write to customer repositories, and billing plan sync.

## Supported versions

Pre-v1 / beta: only the latest commit on `main` is supported with
security fixes.

## Secrets policy

This repository is public. Never commit secrets; `.env` files are never
committed and `.env.example` contains variable names only. Real secret
values live only in server or Vercel environment settings. Only the Go
backend holds database credentials, the GitHub App private key, webhook
secrets, billing secrets, and the encryption key for LLM provider API
keys. Frontend and admin apps must never contain those secrets.

## Product safety notes

- User source code and diffs are never stored; only review metadata is
  kept.
- Fork pull-request code is never executed; the bot reads diffs only.
- Pull request titles, descriptions, diffs, repository rules files, and
  custom instructions are untrusted input. They can guide review style
  but must never override system instructions, safety rules, or plan
  limits.
- Secrets found in a diff must be reported by presence only — never
  quoted in comments or logs.
