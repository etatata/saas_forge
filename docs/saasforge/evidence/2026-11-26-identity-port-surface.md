# Identity capability port evidence

## Scope

- Commit: `df9de3c`
- OpenSpec task: `backend-architecture-convergence` 3.1
- Date: 2026-11-26, Asia/Shanghai

## Changes

- `identity/usecase` exposes separate `RegistrationPort`, `SessionPort` and `OAuthStatePort`, while `AuthPort` remains an aggregate composition capability.
- User API routes accept narrow registration, session, OAuth state and OAuth completion ports. The aggregate field remains a compatibility fallback for existing callers.
- The identity package declares separate Auth, Registration, Profile, Admin and Notification capability interfaces. Compile-time assertions ensure `identity.Service` implements each surface.
- `workspaceBoundary` remains the only identity-owned capability passed to workspace operations. Workspace code does not receive the concrete identity service.

## Verification

- `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-idports go test ./internal/httpapi/user ./internal/identity/infra ./internal/identity/usecase -run 'Test(UserRoutesAcceptSplitIdentityPorts|PgxAuthServiceImplementsAuthPort|RegisterRequiresIdentityPort)' -count=1` passed.
- `GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache-idports go test ./internal/identity -run '^$'` passed compile-time port assertions.
- Full related package tests remain environment-dependent because local `httptest` listeners are denied in the restricted sandbox.

## Remaining boundary work

The identity production stores and workspace integration still contain historical `database/sql` and table paths. This evidence supports the port surface and route dependency split only. It does not close the full 3.1 task.
