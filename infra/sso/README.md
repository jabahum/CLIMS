# CLIMS in the MoH SSO Dashboard

This is the runbook. For the overview (how the systems connect, who owns each
step, the credentials map, Keycloak import files, rotation and
troubleshooting), read
[SSO and identity sync onboarding](../../docs/sso-and-identity-sync.md) first.
When portal sign-in fails or the `clims` client was deleted, follow
[SSO troubleshooting and client recovery](../../docs/sso-troubleshooting.md).

`clims.application.yaml` is the portal import template for launching CLIMS in
its own tab. Fill in the target environment, deployment URL, support URL and
owner details. The URLs and contact in the template are placeholders.

1. Use the MoH identity administration workflow to provision a confidential
   OpenID Connect client with client ID `clims` and client role `clims_access`
   in the same Keycloak realm as the target dashboard. Set its redirect URI to
   `https://<clims-host>/api/v1/auth/sso/callback`, require PKCE (S256), and add
   a client-role mapper that puts the `clims` client roles in the ID token as
   `clims_roles`. The dashboard's `infra/keycloak/realm-export.json` has the
   reference definition.
2. In the dashboard, open **Systems → Import manifest**, review the proposed
   registry entry and import it. Follow the dashboard activation workflow when
   CLIMS is ready for users. Assign the application role to the pilot group.
3. Provision or identify each pilot user's CLIMS account and confirm their
   existing role and facility assignment. Use a verified Keycloak issuer and
   subject from the same realm and the user's existing CLIMS UUID when recording
   the account link.

Migration 000014 establishes the account link. It allows an issuer and subject
to identify exactly one CLIMS user, and a CLIMS user to have one identity per
issuer. The issuer is the exact `iss` value and the subject is the stable
`sub` value. An authorized database operator can provision the link with this
parameterized statement after confirming both identities:

```sql
INSERT INTO user_oidc_identities (issuer, subject, user_id)
VALUES ($1, $2, $3::uuid);
```

## Portal sign-in

Set these on the backend to turn portal sign-in on. Without `OIDC_CLIENT_ID`,
CLIMS offers password sign-in only.

| Variable                   | Value                                                                                                                                                                                                                  |
| -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `OIDC_ISSUER`              | The realm issuer, exactly as it appears in `iss`, e.g. `https://sso.health.go.ug/realms/moh`. The dashboard reconciler must use the same value.                                                                        |
| `OIDC_CLIENT_ID`           | `clims`                                                                                                                                                                                                                |
| `OIDC_CLIENT_SECRET`       | The `clims` client secret                                                                                                                                                                                              |
| `OIDC_PUBLIC_ORIGIN`       | The CLIMS address users see, scheme and host only, e.g. `https://clims.health.go.ug`                                                                                                                                   |
| `IDENTITY_SYNC_CLIENT_ID`  | `clims-identity-sync`, the dashboard reconciler's service client. Optional; it turns on the identity-sync endpoints, which require an HTTPS issuer. Its service account holds the `clims` client role `identity_sync`. |
| `IDENTITY_SYNC_TEST_PROBE` | Leave unset. `1` adds the conformance suite's session probe; test environments only.                                                                                                                                   |
| `APP_ENV`                  | `production` (the default when unset), `development` or `test`. The backend refuses to start when `IDENTITY_SYNC_TEST_PROBE` is set unless `APP_ENV` is `development` or `test`.                                       |

### Rules from the portal core

The rules for portal sign-in, back-channel logout and identity sync are not
written in CLIMS. They come from the portal's Go core module
(`github.com/mohuganda/moh-sso-dashboard/backend/core`), which every connected
application shares:

| Flow                | Core package           | CLIMS code (`backend/internal/features/auth/`)                                         |
| ------------------- | ---------------------- | -------------------------------------------------------------------------------------- |
| Portal sign-in      | `appauth/signin`       | `sso.go`: the routes, code exchange, ID-token signature (go-oidc), session, handoff    |
| Back-channel logout | `appauth/backchannel`  | `sso_backchannel.go`: logout-token signature (go-oidc), ending sessions by `sid`/`sub` |
| Identity sync       | `identitysync/adapter` | `identity_sync.go`: token signature (go-oidc), accounts, links, revoke, test probe     |

Core decides what is checked, in which order, and what each refusal and status
code is; CLIMS supplies its accounts, sessions and token signature checks. What
core does, step by step, is in the portal's
[core flows](https://github.com/mohuganda/moh-sso-dashboard/blob/main/docs/integrations/core-flows.md) page. `make identity-sync-conformance` runs the portal's
identity-sync conformance suite against CLIMS (see
[Identity sync](#identity-sync-contract-11)).

The portal tile opens `/api/v1/auth/sso/start`. The flow is:

1. `GET /api/v1/auth/sso/start` stores state, nonce and a PKCE verifier in a
   short-lived cookie and redirects to Keycloak.
2. `GET /api/v1/auth/sso/callback` exchanges the code and verifies the ID
   token's signature, issuer, audience and expiry. Core's `signin.Gate` then
   checks its nonce, `aud` and `azp`, requires `clims_access` in `clims_roles`,
   asks the portal when `PORTAL_ORIGIN` is set, and looks up the account by the
   linked issuer and subject. Email is never used to find an account. The
   account must be active and hold at least one CLIMS role, the same rule
   identity sync uses.
3. The callback starts an ordinary CLIMS session and hands its refresh token to
   the browser in an HttpOnly cookie scoped to `/api/v1/auth/sso/exchange`
   that lasts 60 seconds. It redirects to `/sso/complete`.
4. That page posts to `/api/v1/auth/sso/exchange`. The exchange checks the
   `Origin` header, rotates the refresh token so the handoff works only once,
   and returns the same body as a password login.

The user keeps their existing CLIMS roles, permissions and facility
assignment, because the session belongs to their existing account.

When sign-in is refused, the callback redirects to
`/sign-in?sso_error=<reason>` and the sign-in page explains it:

| Reason        | Cause                                                                                                                                                                                 |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `denied`      | No `clims_access` role in the token, the portal refused, or access was removed after the token was issued                                                                             |
| `unavailable` | No account link for this Keycloak user, or the linked account is disabled or has no role                                                                                              |
| `invalid`     | Missing or mismatched state, nonce or ID token, or a token issued to another client (`aud`/`azp`). Usually a stale tab or a sign-in that was started somewhere other than the portal. |
| `failed`      | Keycloak or the database could not be reached                                                                                                                                         |
| `expired`     | The handoff was older than 60 seconds or had already been used                                                                                                                        |

Signing out of CLIMS ends the CLIMS session only; the Keycloak session stays.

### Back-channel logout: signing out of the portal ends CLIMS

When a Keycloak session ends, Keycloak tells CLIMS (OpenID Connect
Back-Channel Logout). That happens when the person signs out of the portal, an
administrator ends the session, or it times out. Keycloak POSTs a signed
`logout_token` to `POST /api/v1/auth/sso/backchannel-logout`. CLIMS ends the
sessions started from that Keycloak session: their access token stops working
at the next request, and their refresh token can't be used. Password and mobile
sign-ins, and portal sessions in other browsers, are left alone.

In Keycloak, **Clients → `clims` → Settings → Logout settings**:

| Setting                                    | Value                                                     |
| ------------------------------------------ | --------------------------------------------------------- |
| Backchannel logout URL                     | `<OIDC_PUBLIC_ORIGIN>/api/v1/auth/sso/backchannel-logout` |
| Backchannel logout session required        | On                                                        |
| Backchannel logout revoke offline sessions | Off                                                       |

`clims.keycloak-client.json` already carries these settings. Keycloak must
reach that URL from its own server. CLIMS needs no new environment setting.

CLIMS checks the signature against the realm's keys; core's
`appauth/backchannel` checks the rest:

- that the token is issued by `OIDC_ISSUER` for `OIDC_CLIENT_ID` (or the portal module's client), and issued within the last 5 minutes;
- that it carries the back-channel logout event and a `jti`, and has no `nonce`;
- that its `jti` hasn't been used before (remembered per process).

It answers 200, 400 (`invalid_request`) or 500. It matches the token's `sid`
against the Keycloak session id saved with each portal sign-in
(`user_sessions.oidc_sid`, migration 000045). A token with only a `sub` ends all
of the linked account's sessions, like `POST /sessions/revoke`. Each logout is
audited as `user.sessions_revoked` with source `backchannel_logout`. Sessions
started before migration 000045 have no saved `sid` and aren't matched.

## CLIMS inside the portal

CLIMS can also run inside the Integrated Health Portal as a hosted module: the
portal loads CLIMS's screens at `/apps/extensions/clims`, in the portal's own
page, instead of opening CLIMS's site in a tab. It is the same app, built a
second way (the `@moh-sso/clims` package, see `frontend/src/microfrontend/README.md`); CLIMS's own site keeps working.

How sign-in works: the person is already signed in to the portal, so the module
asks Keycloak for a token silently (check-sso with PKCE) through its own public
client, `clims-portal`, and sends it to `POST /api/v1/auth/sso/portal-module`.
The API checks it as strictly as the callback checks the ID token (issuer,
`aud` naming `clims`, `azp` = `clims-portal`, `clims_access`, the portal's
access check when `PORTAL_ORIGIN` is set, the recorded account link) and starts
an ordinary CLIMS session. The session stays in the page's memory; a reload
signs in again silently.

1. **Keycloak.** Import [`clims-portal.keycloak-client.json`](clims-portal.keycloak-client.json)
   into the portal's realm. Replace `https://portals.health.go.ug` if the portal
   has another address. It is public (no secret), allows the portal's
   `/silent-check-sso.html` and `/apps/extensions/clims/*`, and its access tokens
   carry `clims` in `aud` and the `clims` client roles as `clims_roles`. Replace
   `clims.example.org` in its back-channel logout URL with CLIMS's address. No
   user needs a role on `clims-portal`: access stays `clims_access` on `clims`.
2. **CLIMS API.** Set `OIDC_PORTAL_CLIENT_ID=clims-portal`, and the portal origin
   in `OIDC_PORTAL_ORIGINS` (comma-separated; it defaults to `PORTAL_ORIGIN`).
   Portal sign-in (`OIDC_*`) must already be on. The API then accepts module
   sign-ins and CORS requests from those origins only. If `PORTAL_ORIGIN` is set,
   the API also checks access with the portal, so give `clims-portal` the same
   scopes as `clims` (**Client scopes**: the portal-audience scope that adds
   `moh-platform-api` as **Default**, `identity:read` as **Optional**) and add
   `keycloakScope: identity:read` to the manifest's `launch.config`.
3. **Module.** Nothing to do: the module is the npm package `@moh-sso/clims`,
   published from `main` by `.github/workflows/publish-clims-portal-npm.yml`, and
   the manifest loads it from jsDelivr
   (`https://cdn.jsdelivr.net/npm/@moh-sso/clims@<version>/dist/single-spa.js`).
   The CLIMS image also serves a copy at `https://<clims-host>/portal/single-spa.js`,
   with CORS, for a portal that should not load from a CDN.
4. **Portal.** Fill in [`clims.portal-module.application.yaml`](clims.portal-module.application.yaml)
   (the CLIMS address in `apiBaseUrl`, support and owner; the package version in
   `entryUrl` and `metadata.version`). The
   portal won't change the manifest of an active application, so in
   **Admin → Systems** suspend CLIMS first, then **Import manifest**, then take
   it back through configured, validated, approved and active (CLIMS is hidden
   from users in between). The manifest has the same id and access role as
   `clims.application.yaml`, so it turns the existing CLIMS entry into the
   module; users who could open CLIMS still can. To go back to the tab, do the
   same with `clims.application.yaml`.

To try it on a local portal, run `npm run dev:lib` in `frontend/` (the module
on `http://localhost:4317`), start the API with `OIDC_PORTAL_CLIENT_ID=clims-portal`
and `OIDC_PORTAL_ORIGINS=http://localhost:3000`, create `clims-portal` in the
local realm with `http://localhost:3000` in place of the portal address, and
import [`clims.portal-module.development.application.yaml`](clims.portal-module.development.application.yaml).

Signing out of CLIMS inside the portal ends the CLIMS session only; the person
stays signed in to the portal and can open CLIMS again. Signing out of the portal
ends the module's CLIMS sessions through back-channel logout to `clims-portal`
(the API accepts logout tokens for that client while `OIDC_PORTAL_CLIENT_ID` is
set), as it does for the tab through `clims`.

## Identity sync (contract 1.1)

With `IDENTITY_SYNC_CLIENT_ID` set, CLIMS serves the MoH identity-sync contract
v1.1 at `/api/v1/internal/identity-sync`. The contract is defined in the
dashboard repository (`docs/integrations/identity-sync-contract.md`). Every
request needs a Keycloak access token whose `aud` contains CLIMS's own client
ID (`OIDC_CLIENT_ID`, or `clims` when that is unset), with `azp` equal to
`IDENTITY_SYNC_CLIENT_ID`, `typ` `Bearer`, and the client role `identity_sync`
on that same client. A token that is missing, badly signed, expired, from another
issuer or for another audience gets 401. A valid token that fails any of the
other checks gets 403.

Core's `identitysync/adapter` serves these routes: it checks every token
except its signature, validates each request and writes each response (always
`Cache-Control: no-store`; errors as `{"error": {"code", "message"}}`). CLIMS
answers a database failure with 503 and `Retry-After: 5`, so the dashboard
retries.

`make identity-sync-conformance` runs the portal's conformance suite (47 checks
of contract 1.1, the probe included) against these routes over HTTPS, with a
local stand-in for Keycloak and a throwaway PostgreSQL database
(`TEST_DATABASE_URL`). CI runs it on every change. The browser sign-in and the
dashboard's real calls are covered by the dashboard's end-to-end stack.

| Endpoint                      | Purpose                                                                                                                                                                                                                                              |
| ----------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /`                       | Descriptor: application `OIDC_CLIENT_ID` (default `clims`), account IDs `uuid`, page size 100, capabilities `accounts.list`, `identity.link`, `sessions.revoke`                                                                                      |
| `GET /accounts?after=&limit=` | Active accounts with at least one role, in UUID order, each with its current `link` for `OIDC_ISSUER` or `null`                                                                                                                                      |
| `PUT /accounts/{id}/identity` | Records a link. It never replaces a link or grants roles.                                                                                                                                                                                            |
| `POST /sessions/revoke`       | Ends every CLIMS session of the linked account at once. Access tokens stop working on their next request, because each request checks its session, and refresh tokens are refused. The link and roles stay. Returns 204 even when nothing is linked. |

When portal access to CLIMS is removed, the dashboard removes `clims_access` in
Keycloak, so new sign-ins are refused, and then calls `POST /sessions/revoke`,
which ends existing sessions immediately.

The revoke also records its time on the account (`users.sessions_revoked_at`).
The portal callback creates its session under the same account lock and refuses
an ID token whose `iat` is at or before that time, with `sso_error=denied`. A
sign-in that was already in progress when access was removed therefore cannot
leave a live session behind. This relies on the Keycloak and database clocks
agreeing (NTP); because `iat` has whole seconds, a sign-in in the same second as
a revoke is refused rather than allowed.

### Test session probe

`IDENTITY_SYNC_TEST_PROBE=1` adds two routes for the dashboard's conformance
suite. They use the same bearer checks as the endpoints above:

- `POST /test/sessions` with `{"issuer","subject"}` starts a real CLIMS session
  for the linked account and returns `201 {"sessionToken": "..."}`, or 404 when
  nothing is linked or the linked account is disabled or has no role.
- `GET /test/sessions/check` with header `X-Test-Session: <token>` returns 200
  while that session would still authorize a request, 401 once it is revoked
  or expired, and 400 when the header is missing, empty or repeated.

Never set this flag outside a disposable test environment. Without it the
routes do not exist. The backend refuses to start when the flag has any value
other than `1`, when `APP_ENV` is not exactly `development` or `test` (an unset
`APP_ENV` counts as production), or when `IDENTITY_SYNC_CLIENT_ID` is empty. It
logs a warning at startup whenever the probe is on.

Keep the launcher in the registration workflow until pilot users have signed
in from the portal and CLIMS authorization has been verified with users from
different facilities.

## Local browser checks

`frontend/dev/sso-browser-checks/` holds two Playwright scripts for checking
portal sign-in by hand against a local Keycloak. They are development aids, not
part of the test suites or CI. Both read the test users' password from
`SSO_CHECK_PASSWORD` and refuse to run without it; no password is stored in the
repository. Run them from `frontend/` with a directory for screenshots:

```sh
SSO_CHECK_PASSWORD=... node dev/sso-browser-checks/portal-sign-in.mjs /tmp/shots
SSO_CHECK_PASSWORD=... node dev/sso-browser-checks/portal-home.mjs /tmp/shots
```

- `portal-sign-in.mjs` starts CLIMS portal sign-in for each user in
  `SSO_CHECK_USERS` (default
  `clims-sso-linked,clims-sso-unlinked,clims-sso-norole`) at
  `SSO_CHECK_CLIMS_ORIGIN` (default `http://localhost:3014`) and prints where
  each one ended up.
- `portal-home.mjs` signs `SSO_CHECK_PORTAL_USER` (default `clims-sso-linked`)
  in to the portal at `SSO_CHECK_PORTAL_ORIGIN` (default
  `http://localhost:3000`) and counts the CLIMS tiles.
