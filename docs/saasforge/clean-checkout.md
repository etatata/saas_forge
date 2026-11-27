# Clean checkout onboarding

1. Install Go 1.25, Node.js 24 and pnpm 10.
2. Copy `.env.saasforge.example` to a local environment file and set `DATABASE_URL` and `ADMIN_SESSION_SECRET`.
3. Start PostgreSQL with `docker compose -f docker-compose.saasforge.yml up -d postgres`.
4. Run `go run ./backend/cmd/saasforge-migrate` with the database URL.
5. Run `bash scripts/check-saasforge.sh`.
6. Start `cmd/user-api`, `cmd/admin-api`, `cmd/saasforge-worker` and `apps/web`.

The most common failures are a missing PostgreSQL service, a missing `DATABASE_URL`, an invalid Admin session secret, and stale generated OpenAPI types. API and Worker startup never runs migrations implicitly.
