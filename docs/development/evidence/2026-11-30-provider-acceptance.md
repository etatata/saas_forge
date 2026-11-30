# AI provider configuration acceptance

- Isolation: PostgreSQL 17.5 fixture database with synthetic credentials only.
- Providers: OpenRouter, Replicate and fal.ai native adapters exercised through injected HTTP transports.
- Checks: draft encryption, revision-bound probe, publish, worker submission, pinned model and authorization scheme.
- Worker restart and uncertain submission checks passed. An accepted upstream request is queried after restart and is not resubmitted.
- Callback route preserves provider-specific headers and raw body, and rejects bodies over 2 MiB.
- Real provider credentials were not used. fal.ai live credential status remains unverified locally.
- Commands: `cd backend && GOCACHE=/tmp/saasforge-ai-cache go test ./internal/ai/provider ./internal/platformruntime ./internal/httpapi/callbacks ./internal/platformconfig/store`; `npx --yes openspec validate platform-configuration-center --strict`.
