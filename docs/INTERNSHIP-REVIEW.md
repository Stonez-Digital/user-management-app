# Internship Reviewer Guide — Stonez Digital School Management System

## Project summary

This repository contains a multi-tenant school-management platform. The backend is written in Go using Gin and GORM, with PostgreSQL as the production database path. The frontend is a React/Next.js and TypeScript application. The backend owns authentication, authorization, business logic, and database access; the frontend communicates with it through HTTP APIs.

This is a collaborative codebase. The contribution links below identify representative changes authored by the GitHub account `Onoja217`; they are not a claim of sole authorship of the whole product.

## What to assess

The strongest engineering areas for a backend-focused review are:

1. **Tenant isolation:** school-scoped reads and writes, tenant-aware relationships, and database constraints.
2. **Authentication and authorization:** JWT sessions, RBAC, active-account rules, and protected routes.
3. **Service and repository boundaries:** controller → service → repository flow and transaction ownership.
4. **Data integrity:** migrations, PostgreSQL constraints, transactional updates, and concurrency-sensitive workflows.
5. **Testing discipline:** unit tests, PostgreSQL-backed integration tests, frontend regression tests, and GitHub Actions.

Useful code locations:
- `cmd/server/` — application startup and dependency wiring.
- `internal/controller/` — HTTP handlers and request validation.
- `internal/service/` — business rules and orchestration.
- `internal/repository/` — persistence boundaries.
- `internal/middleware/` and `internal/authz/` — authentication, RBAC, and tenant context.
- `internal/database/` and `migrations/` — database setup and schema changes.
- `frontend/` — frontend application.
- `docs/SECURITY-RLS-ROLLOUT.md` and `docs/DOMAIN-ARCHITECTURE.md` — supporting architecture/security notes.

## Representative contributions by Onoja217

These commit records show specific files changed under the `Onoja217` GitHub author identity:

- [Bulk-import worker and tenant-security work](https://github.com/Stonez-Digital/user-management-app/commit/c1ae3aa93ed4b8cf911d0dec19d2eeb41123e29c) — server wiring, bulk-import controller/service/worker, database migration tests, PostgreSQL tenant-integrity tests, and security rollout documentation.
- [Tenant-scoped person onboarding and user handling](https://github.com/Stonez-Digital/user-management-app/commit/868e3dd5b7eb7fd5e428334a8a04277fb74faa60) — onboarding controller/service, user service/controller, and tenant-isolation tests.
- [Authentication tenant-boundary hardening](https://github.com/Stonez-Digital/user-management-app/commit/d598cef420432eb8702e7d9ad786419f68c8b8d5) — authentication controller and tenant-focused tests.
- [Security and frontend dependency/configuration changes](https://github.com/Stonez-Digital/user-management-app/commit/ece86cdd79501e197479ed8bd6204da988cf96b0) — security workflow and frontend package configuration.

Reviewers should inspect the commit diffs and tests to establish the exact contribution. The product is collaborative and has substantial work from other contributors.

## Run locally

Requirements are documented in the root README. At minimum, use the Go version specified by `go.mod`, Node.js 22, npm, and a local PostgreSQL instance for PostgreSQL-backed integration checks.

### Backend

From the repository root:

```bash
go test ./...
go run ./cmd/server
```

The Go test workflow provisions a disposable PostgreSQL 16 service and sets `TEST_DATABASE_URL` before running `go test ./...`. For local tests that require PostgreSQL, configure `TEST_DATABASE_URL` to point to a disposable local test database.

### Frontend

```bash
cd frontend
npm install
npm run dev
```

The frontend package currently exposes focused regression commands, including:

```bash
npm run test:dashboard-context
npm run test:role-access
npm run test:careerpath
npm run test:school-domains
npm run test:auth-refresh
npm run test:api-client
npm run test:backend-proxy
```

Run these from the `frontend/` directory after installing frontend dependencies. They exercise the repository's regression scripts; they are not a substitute for manually reviewing authorization and tenant boundaries.

## CI and quality gates

Relevant workflows under `.github/workflows/` include:
- `go-test.yml` — Go test suite with a PostgreSQL 16 service.
- `backend.yml` — Go tests, Docker image build, and production-acceptance script syntax validation for relevant changes.
- `frontend.yml` — frontend checks/build workflow.
- `security.yml` — security-focused validation.
- Additional production QA and smoke workflows.

Check the latest run status on the repository's Actions page before citing CI as passing. A historical successful run does not prove the current default branch or a new PR is green.

## Reviewer checklist

- [ ] Trace an authenticated request from middleware/controller through service and repository.
- [ ] Verify that school context is derived from trusted authenticated context, not an arbitrary client-supplied school ID.
- [ ] Inspect both read and mutation paths for cross-tenant isolation.
- [ ] Review transaction boundaries and database constraints for tenant-sensitive operations.
- [ ] Inspect negative tests that attempt cross-school access or invalid role transitions.
- [ ] Run Go tests against disposable PostgreSQL, not any production/customer database.
- [ ] Run the frontend regression scripts relevant to the changed area.
- [ ] Review the linked contribution diffs and confirm which changes were authored by the candidate.

## Scope and safety

This repository has production infrastructure and may be associated with real school data. Internship review must use isolated local fixtures or disposable test databases only. Do not run migrations, acceptance scripts, destructive tests, or row-mutating tests against production or the existing Stonez staging project containing customer data. Do not copy credentials, real student records, or production database exports into the review environment.
