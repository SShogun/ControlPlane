# ControlPlane

Runbooks for teams, where nothing goes live until someone else has checked it.

A Go server with a React interface and PostgreSQL. It has drafts and versions, review and approval, team access control, flags for problems and an audit log.

![A reviewer compares a submitted version with the live one](screenshots/review.png)

## Try it

```sh
docker compose up --build
```

Open <http://localhost:6767> and pick a person on the sign-in page. Every demo account has the password `password123`.

| Person | Role | Team |
|---|---|---|
| alice@example.com | Admin | Engineering |
| bob@example.com | Reviewer | Engineering |
| charlie@example.com | Member | Engineering |
| diana@example.com | Member | Operations |

The demo only listens on your own machine. `docker compose --profile metrics up --build` also starts Prometheus on <http://localhost:9090>.

| Sign in | Dashboard |
|---|---|
| ![Sign in](screenshots/sign-in.png) | ![Dashboard](screenshots/dashboard.png) |
| **History and changes** | **Audit log** |
| ![Version history](screenshots/history-and-diff.png) | ![Audit log](screenshots/audit-log.png) |

## How a runbook goes live

```mermaid
stateDiagram-v2
    [*] --> draft: create, revise or roll back
    draft --> draft: edit
    draft --> submitted: author submits
    submitted --> approved: a reviewer approves
    submitted --> rejected: a reviewer sends it back with a note
    rejected --> draft: author revises
    approved --> [*]: this version is now live
```

Readers keep seeing the live version while a newer one is being written or reviewed. Rolling back starts a new draft from an old version, which is reviewed like any other.

## Who may do what

| | Member | Reviewer | Admin |
|---|---|---|---|
| Read live public runbooks, and live ones of their teams | yes | yes | all |
| See a private runbook | own | own | all |
| See a draft | own | own | all |
| See a submitted version | own | own, their teams and public | all |
| Write and submit | own | own | all |
| Approve, send back, resolve flags | no | their teams and public, never their own work | all, never their own work |
| Delete | own drafts | own drafts | anything |
| Teams, new people, audit log | no | no | yes |

## How it is built

```mermaid
flowchart LR
    browser["React app"] -->|"/api/v1 (JSON, session cookie, CSRF token)"| web["cmd/web: chi router and handlers"]
    web --> data["internal/data: permissions and transactions"]
    data --> db[("PostgreSQL")]
    web -.->|serves the built files| browser
    prom["Prometheus"] -.->|/metrics| web
```

| Folder | Contents |
|---|---|
| `cmd/web` | The server: routes, middleware, API handlers |
| `cmd/seed` | Applies the migrations and adds the demo data |
| `internal/data` | Types, permission rules and SQL |
| `internal/validator` | Input checks |
| `internal/webui` | Embeds the built interface in the server |
| `frontend` | React, TypeScript, Vite and Tailwind CSS |
| `migrations` | The database schema |

## Security

- **The database holds the line.** A unique index allows one open version per runbook. A trigger makes the audit log append-only. Check constraints limit statuses, roles and visibility.
- **Every read is filtered.** Lists, search, counts and the dashboard apply the same rule as opening a runbook. A runbook you may not see answers "not found".
- **Nobody approves their own work**, including someone who edited another person's draft.
- **A change and its audit entry commit together**, or neither does.
- **Production refuses unsafe settings.** With `ENV=prod` the server does not start without a database URL and a CSRF secret of at least 32 bytes. Cookies are secure and the demo cannot be switched on.
- **Sign-in** is limited per address, takes as long for unknown addresses as for wrong passwords, and renews the session.
- **Browsers** get a strict content security policy, SameSite cookies and CSRF tokens. Markdown is rendered without raw HTML.
- **Metrics** are labelled by route pattern, never by address, and in production only admins see them.

## Settings

| Variable | Meaning | Default |
|---|---|---|
| `ENV` | `dev` or `prod` | `dev` |
| `HOST`, `PORT` | Where to listen | all addresses, `6767` |
| `DATABASE_URL` | PostgreSQL connection | the test database below; required in `prod` |
| `CSRF_SECRET` | At least 32 bytes | a development value; required in `prod` |
| `TRUSTED_PROXY_CIDRS` | Proxies whose `X-Forwarded-For` is believed | none |
| `DEMO_MODE` | Offer the demo accounts. Ignored in `prod` | `false` |
| `METRICS_PUBLIC` | Serve `/metrics` to anyone in `prod` | `false` |

The server speaks plain HTTP. In production put it behind a proxy that handles TLS.

**Do not run `cmd/seed` against production.** It creates accounts with the public password above. There is no screen for creating the first admin: add that user and an `admin` membership in the database.

## Develop

You need Go 1.26, Node 22 and PostgreSQL 16, or Docker for the database.

```sh
docker compose -f docker-compose.test.yml up -d --wait   # database on port 5433
make seed                                                # schema and demo data
make dev                                                 # builds the interface and starts the server
```

For live reloading, run the server as above and `npm run dev` in `frontend/`.

| Command | What it does |
|---|---|
| `make test` | All tests, with the race detector. They empty the test database |
| `make test-integration` | Starts the test database in Docker, then `make test` |
| `make lint` | golangci-lint |
| `make security-check` | govulncheck |
| `make build` | Programs in `bin/`, with the interface inside |

`make dev` and `make build` overwrite the placeholder page in `internal/webui/dist`. Restore it with `git checkout internal/webui/dist` before committing.

`/healthz` says the server is running. `/readyz` says it can reach the database.

## API

All paths start with `/api/v1`. Changes need the `X-CSRF-Token` header, with the token from `/meta`.

| Path | Methods |
|---|---|
| `/meta`, `/auth/me` | GET |
| `/auth/login`, `/auth/logout` | POST |
| `/dashboard`, `/teams` | GET |
| `/notebooks` | GET (`q`, `status`, `visibility`, `team_id`, `tag`), POST |
| `/notebooks/{id}` | GET, DELETE |
| `/notebooks/{id}/draft` | PUT |
| `/notebooks/{id}/revise`, `/submit`, `/flags` | POST |
| `/notebooks/{id}/revisions` | GET |
| `/approvals`, `/approvals/{revisionId}` | GET |
| `/approvals/{revisionId}/approve`, `/reject` | POST |
| `/moderation/flags` | GET (`status`) |
| `/moderation/flags/{id}/resolve` | POST |
| `/admin/teams` | GET, POST |
| `/admin/members` | POST |
| `/admin/audit` | GET (`event_type`, `entity_type`, `q`, `limit`, `offset`) |

## Earlier design notes

Written while the first version, with server-rendered pages, was being built.

- [Architecture](refs/Control%20Plane%20Notebook%20Architecture.md)
- [Reading map](refs/Control%20Plane%20Notebook%20Reading%20Map.md)
- [Notebook and ledger APIs compared](refs/Control%20Plane%20Notebook%20vs%20Ledger%20API.md)
- [Backend wiring, phases 0 to 5](refs/GO_BACKEND_WIRING_RECIPE_PHASE_0_TO_5.md)

## License

See [LICENSE](LICENSE).
