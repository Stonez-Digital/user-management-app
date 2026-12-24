# AI agent architecture: school registration

## Goal

Add provider-independent AI assistance to school registration without giving a model authority over school approval, activation, domain provisioning, or user onboarding.

## First agent boundary

The initial contract lives in `internal/agent`:

- `SchoolRegistrationInput` is an explicit allow-list of school profile fields.
- `Provider` is the vendor adapter boundary. A future Gemini, OpenAI, or local-model adapter must implement this interface.
- `SchoolRegistrationAgent` applies a timeout and validates every provider result before it can be used by application code.
- Provider output is limited to a summary, findings, a completeness score, a risk level, and one of three non-authoritative recommendations.

The input deliberately excludes administrator identity and credentials, user records, authentication tokens, database handles, and tenant secrets. The agent has no tools for SQL, HTTP requests, file access, account creation, approval, activation, or provisioning.

## Current implementation status

This is the provider-neutral contract and unit-tested orchestration boundary. The fake provider exists only in tests. No real model SDK, API key, network call, background worker, signup integration, or production provider is included yet. The deterministic assessment service in `internal/service` remains separate and is not represented as generative AI.

## Safe integration sequence

1. Add a durable, retryable assessment job/outbox written with the existing school-signup transaction. Do not rely on an untracked goroutine for work that must survive restarts.
2. Run the agent from a background worker using a restricted projection of the pending school profile. Do not load administrator password hashes or user records.
3. Persist the structured result as advisory evidence, with provider/model/version metadata and execution status. Keep provider failures retryable and never fail or roll back school signup solely because an AI provider is unavailable.
4. Expose results only to authorised platform administrators through existing role checks. Do not create a public endpoint that exposes internal risk findings.
5. Keep all AI output in shadow mode initially. A platform administrator makes the approval decision through the existing approval workflow.
6. Add a real provider adapter only after provider selection, secrets handling, data-retention review, cost limits, and disposable PostgreSQL 17 integration tests.

## Non-negotiable invariants

- An AI recommendation cannot approve, activate, suspend, or provision a school.
- AI cannot create, invite, activate, or assign roles to users.
- Individual onboarding remains controlled by the existing school-admin invitation/onboarding flow.
- The platform administrator remains the authority for school approval.
- No production database, production secret, or live school record is used in tests.
