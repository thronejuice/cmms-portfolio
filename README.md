# CMMS — Breakdown Maintenance Portfolio Demo

A portfolio project: a Computerized Maintenance Management System (CMMS) built around a **Breakdown Maintenance (BM)** workflow with SLA tracking, downtime, triage and KPIs.

**Live demo:** https://cmms-portfolio-lemon.vercel.app (no sign-up; pick a role to start. Data stays in your browser.)

> **All data is fictional** ("Demo Auto Parts Co."). No real company, people, assets or figures. Feature scope was inspired by [Atlas CMMS](https://github.com/Grashjs/cmms) (AGPLv3); this project is a from-scratch rewrite and contains none of its code.

**Stack:** Next.js (App Router) · TypeScript · Tailwind · Recharts — Go Fiber · PostgreSQL (GORM) · OpenAPI · Docker Compose. Planned: MinIO for files.

## Status

| Phase | State |
|---|---|
| Frontend demo (mock data, swappable API layer) | ✅ this repo, `web/` |
| Web app on the real API (`NEXT_PUBLIC_API_MODE=http`): sign-in, the whole breakdown workflow, reports, plants, machines with QR labels, SLA versions, failure choices, users, audit log; end-to-end tests, production deployment with backup and restore (`deploy/`) | ✅ phase B7 |
| API: sign-in, roles and scopes, users, audit log, plant layout, machines with QR codes, versioned SLA, breakdown reports with photos, triage, the full repair workflow, acting supervisors, notifications, SLA alerts and pauses, KPIs with CSV/XLSX/PDF export (`api/`) | ✅ phases B0–B6 |
| PM, parts stock, purchasing | planned — see [docs/PLAN.md](docs/PLAN.md) and [docs/BACKEND_PLAN.md](docs/BACKEND_PLAN.md) |

## What the demo shows

- **BM workflow** with role-gated transitions: report → triage → assign → acknowledge → on site → diagnose → repair → test → *production confirms Restored* → supervisor approves close. Failed tests go back to the same technician; reopen, cancel and duplicate are supported.
- **"Your turn" list** at the top of each home page: what this person has to do now, including roles they are acting in. Other jobs are ranked by how close they are to their SLA.
- **Urgent jobs do not wait for triage:** an on-duty technician can take a stopped-machine or safety job, and the supervisor triages afterwards.
- **Repair records:** failure category, root cause, action, labour by technician, parts and photos. Closing is blocked until they are complete; an unknown cause on P1/P2 needs manager approval.
- **Hand-offs:** triage and assign in one step, technician workload, requests for help or handover, messages on the job, expected parts date, production releasing the machine, reporters asking to withdraw a wrong report, and correcting the reported machine.
- **Acting supervisors** for a time window, recorded as "on behalf of". Nobody can confirm or close their own repair.
- **In-app notifications** for new work, SLA thresholds and hand-offs, plus an **audit log** with date filters and CSV export.
- **SLA engine** (Response / Arrival / Restoration) with 50 % / 80 % / breach states, escalation targets, and a mandatory breach reason before closing. Restoration runs from machine stop until production confirms, and keeps running during *Waiting for Parts/Production*.
- Mobile-first quick report form with QR simulation, symptom templates and a local draft (no offline submission).
- Dashboard per role, and a KPI page (MTTR, MTBF, SLA compliance, repeat failures, Pareto) computed from the work orders, with filters, comparison with the previous period, and CSV export.
- Read-only previews of the other modules: assets with history, PM, checklists, meters, parts (low-stock alert), purchase orders, vendors, costs, files, locations, users, SLA settings.
- User switcher in the header to walk the whole flow, and a **+15 min** button to watch the SLA clock and alerts move.

## Run it

The demo, with its data in the browser:

```bash
cd web
npm install
npm run dev          # http://localhost:3000
npm test             # business-rule tests
```

The real system — web, API and PostgreSQL with the same fictional people:

```bash
docker compose up --build
```

Open http://localhost:3000 and sign in as `E1001` (operator), `M2001` (technician), `M3001` (maintenance supervisor), `P3001` (production supervisor), `M4001` (manager), `A0001` (administrator) or `Q5001` (viewer). The password is `demo-password`.

The hosted demo and `npm run dev` keep their data in one browser (`localStorage`), so a job reported on one device does not appear on another. Both modes sit behind one interface, `CmmsApi` in `web/src/lib/api.ts`; the mode is chosen when the app is built.

To install it on a server, see [docs/DEPLOY.md](docs/DEPLOY.md). To try it out with real users first, see [docs/UAT.md](docs/UAT.md). For the rules that always hold, with proofs and property tests, see [docs/INVARIANTS.md](docs/INVARIANTS.md). To run the end-to-end tests against `docker compose up`: `cd web && npx playwright install chromium && npm run e2e`.

### API

`docker compose up --build` also opens the API itself on http://localhost:8080. The contract is [`api/openapi/openapi.yaml`](api/openapi/openapi.yaml).

```bash
cd api
TEST_DATABASE_URL='postgres://cmms:cmms-local-only@localhost:5432/cmms?sslmode=disable' go test ./...
```

After changing the contract, run `npm run gen:api` in `web/` to refresh the TypeScript types. For a real installation, create the first administrator with `migrate admin <employee-code> <name>`; do not run `migrate seed`.

## Screenshots

| Dashboard | BM work order + SLA |
|---|---|
| ![dashboard](docs/screenshots/02-dashboard.png) | ![work order](docs/screenshots/06-bm-sla.png) |
| Triage | Mobile report |
| ![triage](docs/screenshots/04-triage.png) | ![mobile](docs/screenshots/07-mobile-report.png) |
| KPIs from work orders | Repair record |
| ![kpi](docs/screenshots/08-kpi.png) | ![repair](docs/screenshots/05-work-order.png) |
| ![mobile home](docs/screenshots/09-mobile-home.png) | |

## Design notes

- Business rules are pure, unit-tested functions (`web/src/lib/engine.ts`) over a single transition table (`web/src/lib/workflow.ts`); the Go API enforces the same table, and a test compares the two, never a free-form status update.
- SLA rules live in one place (`web/src/lib/sla.ts`) and mirror the planned `maintenance_sla_configs` table, with versioning so changing a target never affects open work orders.
- Safety (LOTO/permits) is intentionally a placeholder: the app records, it never asserts a machine is safe.
