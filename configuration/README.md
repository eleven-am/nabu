# nabu configuration

Everything you can set, for people who need more than the [README](../README.md). Only `NABU_PUBLIC_URL` and `NABU_SECRET_KEY` are required.

## Signing in with your own identity provider

By default nabu has its own accounts: the first person to open it becomes the admin, and everyone else joins by invite. If you already run something like Authentik, Authelia, Keycloak or Pocket ID, nabu can let that decide who gets in instead. Set `NABU_AUTH_MODE` to pick how people sign in:

| `NABU_AUTH_MODE` | Who signs people in | Use it when |
| --- | --- | --- |
| `builtin` (default) | nabu, with a username and password. | You want nothing else to run. |
| `oidc` | Your provider, through a "Sign in with ..." button (OpenID Connect). | You have an OIDC provider and nabu is reachable directly. |
| `proxy` | A gateway in front of nabu that signs a JWT on every request. | You already put everything behind an authenticating gateway. |

Also set `NABU_AUTH_PROFILE` to say what kind of tokens your provider issues:

| `NABU_AUTH_PROFILE` | For |
| --- | --- |
| `isis` (default) | An isis server or gateway. |
| `standard` | Any other OpenID Connect provider or gateway, such as Authentik. |

With `oidc` or `proxy`, nabu's password sign-in, sign-up, invites, API keys and connected-apps screens are switched off, and **Sign out** also ends your session at the provider or gateway when its logout address is available or configured. Your data and existing accounts are untouched. If your provider is ever down, set `NABU_AUTH_MODE` back to `builtin` and restart: nothing was deleted, and the old accounts sign in with their passwords again.

**Who gets in.** These apply to both modes:

| Setting | What it does | Default |
| --- | --- | --- |
| `NABU_AUTH_ADMIN_GROUP` | Members of this provider group are nabu admins. Not allowed with an isis gateway (`proxy` mode, `isis` profile): nabu refuses to start if it is set there, even empty. | none: the first person to sign in becomes the admin |
| `NABU_AUTH_REQUIRED_GROUP` | Only members of this group may use nabu. Not allowed with an isis gateway, as above. | none: anyone your provider signs in |
| `NABU_MCP_READ_SCOPE` | Read scope for MCP credentials. Accepted on the isis gateway browser API as well. | `nabu:read` |
| `NABU_MCP_WRITE_SCOPE` | Read and write scope for MCP credentials. Accepted on the isis gateway browser API as well. | `nabu:write` |
| `NABU_BROWSER_READ_SCOPE` | Read entitlement from an isis gateway resource serving the browser API. | `nabu:browser.read` |
| `NABU_BROWSER_WRITE_SCOPE` | Read and write entitlement from an isis gateway resource serving the browser API. | `nabu:browser.write` |
| `NABU_BROWSER_ADMIN_SCOPE` | Administrator entitlement from an isis gateway resource serving the browser API. A verified browser session needs both this scope and the browser write scope to change shared settings; MCP credentials never administer nabu. | `nabu:browser.admin` |

The first time someone signs in, nabu matches them to an existing account by their verified email address; otherwise it creates one. An email only counts as verified when the provider's token says `email_verified: true`; a token without that claim is treated as unverified. Accounts from before you switched keep their banks and history.

Each account is linked to the issuer it signed in through (`NABU_OIDC_ISSUER` or `NABU_PROXY_ISSUER`). If you change the issuer address, people linked to the old one can no longer sign in, so treat it as fixed.

Use HTTPS for issuer URLs in production. Reserve HTTP issuer URLs for local development.

### OpenID Connect (`oidc`)

In your provider, create an OIDC application for nabu with:

- **Redirect (callback) URL:** `<NABU_PUBLIC_URL>/v1/auth/oidc/callback`, for example `https://nabu.example.com/v1/auth/oidc/callback`.
- **Scopes:** `openid`, `profile` and `email`, plus `groups` if you use the group settings above.
- **Post-logout redirect URI:** `<NABU_PUBLIC_URL>/`, for example `https://nabu.example.com/`, so **Sign out** can bring people back to nabu.

| Setting | What it does | Default |
| --- | --- | --- |
| `NABU_OIDC_ISSUER` | **Required.** The provider's issuer address. | none |
| `NABU_OIDC_CLIENT_ID` | **Required.** Client ID from the application. | none |
| `NABU_OIDC_CLIENT_SECRET` | Client secret. Optional; leave it unset for a public client, which signs in with PKCE only. | none |
| `NABU_OIDC_SCOPES` | Scopes nabu asks for, space or comma separated. Must include `openid`. | `openid profile email groups` |
| `NABU_OIDC_GROUPS_CLAIM` | `standard` profile only: token claim that lists the person's groups, as a dot-separated path such as `realm_access.roles`. It holds a list of names, or a single name. | `groups` |
| `NABU_OIDC_ACCESS_TOKEN_TYPES` | `standard` profile only: the `typ` headers your provider puts on access tokens (used by AI assistants), comma separated. Set `at+jwt,JWT` for a provider that issues `typ` `JWT`. `isis` always requires `at+jwt`. | `at+jwt` |
| `NABU_OIDC_PROVIDER_NAME` | Name on the button: "Sign in with ...". | `single sign-on` |
| `NABU_OIDC_SESSION_MAX_AGE` | The longest a browser stays signed in, counted from the moment of sign-in (between `1m` and `720h`). After it, nabu sends people back to the sign-in button, which signs them straight in again if their provider session is still alive. Groups and the admin role are re-read at every sign-in. | `12h` |

The sign-in attempt is kept in a `__Host-` cookie marked `Secure`, so signing in over plain `http://localhost` does not work in Safari.

**Example: Authentik with `oidc`.**

```
NABU_AUTH_MODE=oidc
NABU_AUTH_PROFILE=standard
NABU_OIDC_ISSUER=https://auth.example/application/o/nabu/
NABU_OIDC_CLIENT_ID=<the provider's client ID>
NABU_OIDC_CLIENT_SECRET=<the provider's client secret>
```

The issuer needs its trailing slash.

**What AI assistants (MCP) need in `oidc` mode.** Their bearer token must be a JWT whose `aud` is nabu's MCP address (`<NABU_PUBLIC_URL>/mcp`) and whose `typ` is one of `NABU_OIDC_ACCESS_TOKEN_TYPES`. A provider that addresses its access tokens to its client ID supports signing in from the browser, but not MCP. Check your provider's access tokens before connecting an assistant.

If sign-in fails, nabu returns to its sign-in page with a short reason, for example that your account isn't allowed to use nabu.

### Gateway (`proxy`)

nabu sits behind a gateway that authenticates people and adds a signed JWT to every request it forwards. nabu checks that signature against the gateway's published keys and trusts nothing else: a plain `X-Forwarded-User` or `Remote-User` style header is ignored. Because the gateway must be the only way in, `NABU_TRUSTED_PROXIES` is **required** in this mode; set it to the address range of the gateway.

| Setting | What it does | Default |
| --- | --- | --- |
| `NABU_TRUSTED_PROXIES` | **Required.** CIDRs of the gateway, e.g. `172.16.0.0/12`. | none |
| `NABU_PROXY_ISSUER` | **Required.** The `iss` the JWT must carry; also where nabu finds the signing keys. | none |
| `NABU_PROXY_AUDIENCE` | The `aud` the JWT must carry. | the origin of `NABU_PUBLIC_URL` (scheme, host and port, without any path) |
| `NABU_PROXY_ASSERTION_HEADER` | `standard` profile only, and **required** there: name of the header carrying the signed JWT. `isis` always uses `X-Isis-Assertion`. | none |
| `NABU_PROXY_TOKEN_TYPE` | `standard` profile only: the JWT `typ` header your gateway sets. `JWT` also accepts a token without one. `isis` always requires `isis-assertion+jwt`. | `JWT` |
| `NABU_PROXY_GROUPS_CLAIM` | `standard` profile only: claim listing their groups, as a dot-separated path. It holds a list of names, or a single name. | `groups` |
| `NABU_PROXY_SIGN_OUT_URL` | Where **Sign out** sends people, normally the gateway's logout address. | none: back to the front page |
| `NABU_PROXY_AUTHORIZATION_SERVER` | The authorization server AI assistants should get their tokens from. Leave it unset when the gateway serves the protected-resource metadata itself, as an isis-style gateway does. | none |
| `NABU_PROXY_SOCKET_LIFETIME` | Maximum time a live-updates connection stays open before the gateway session is checked again (minimum `1m`). An isis credential can expire sooner. | `10m` |

If the gateway session ends while nabu is open, nabu reloads the page once so the gateway can send you to sign in. If you are still signed out after that, it stops and shows a **Reload** button instead of looping.

**Example: an isis gateway.** Use isis v0.0.28 or later. Each forwarded request must carry a fresh assertion bound to its HTTP method and public URL. The default profile needs no header, type or claim settings:

```
NABU_AUTH_MODE=proxy
NABU_TRUSTED_PROXIES=10.0.0.0/8
NABU_PROXY_ISSUER=https://isis.example
```

The issuer is the gateway's origin (scheme and host). Before rolling out this version, configure the gateway to include a Nabu entitlement scope in browser assertions for the paths they use, including `/graphql`. A resource at the application's origin can grant `nabu:browser.read` for read access, `nabu:browser.write` for read and write access, and `nabu:browser.admin` for administration (an administrator's verified browser session must carry both `nabu:browser.write` and `nabu:browser.admin`). This keeps the browser scope names distinct from the `/mcp` resource. Limit each scope to the group that should have that access. With an isis gateway, access and the administrator role come only from these scopes: nobody becomes admin by signing in first, and the group settings above must be removed. Use one Nabu replica with the isis gateway because assertion replay protection uses a per-process cache.

If `NABU_PUBLIC_URL` includes a path such as `https://nabu.example.com/finance`, configure the trusted proxy to strip `/finance` before forwarding requests to nabu. Nabu removes trailing slashes from `NABU_PUBLIC_URL` when loading the setting, so the verifier receives the prefix `/finance`.

**Example: Authentik proxy provider.** Create a proxy provider and application for nabu, choose a signing key (RS256), then:

```
NABU_AUTH_MODE=proxy
NABU_AUTH_PROFILE=standard
NABU_TRUSTED_PROXIES=172.16.0.0/12
NABU_PROXY_ASSERTION_HEADER=X-authentik-jwt
NABU_PROXY_ISSUER=https://auth.example/application/o/nabu/
NABU_PROXY_AUDIENCE=<the provider's client ID>
```

Under `standard` everyone your gateway admits (and who is in `NABU_AUTH_REQUIRED_GROUP`, if set) is a browser session with full access. A `scope` or `scp` claim carrying `nabu:read` or `nabu:write` limits them to it, and is what lets AI assistants in.

### Moving from an earlier version

- Set `NABU_AUTH_PROFILE=standard` unless your provider is isis.
- Delete `NABU_PROXY_EMAIL_CLAIM`, `NABU_PROXY_NAME_CLAIM` and `NABU_PROXY_SCOPE_CLAIM`. nabu refuses to start while any of them is set, even when empty. Email, name and scope are read from the standard `email`, `name`, `scope` (or `scp`) claims.
- A browser session from a `standard` proxy can get access without a scope claim. An `isis` proxy must include a Nabu entitlement scope.
- With an `isis` proxy, remove `NABU_AUTH_REQUIRED_GROUP` and `NABU_AUTH_ADMIN_GROUP` (nabu refuses to start while either is set, even empty), and before upgrading make sure administrators' verified browser sessions carry both `nabu:browser.write` and `nabu:browser.admin`.
- With `isis`, remove `NABU_PROXY_ASSERTION_HEADER` and `NABU_PROXY_TOKEN_TYPE`, or leave them at exactly the fixed values above.
- With `standard`, a `NABU_PROXY_TOKEN_TYPE` you never set now defaults to `JWT`.
- Tokens must carry `iat` as well as `exp`.

### AI assistants (MCP) with `oidc` or `proxy`

nabu's own OAuth approval and API keys are off (keys and sessions from before you switched are refused too), so assistants authenticate with a token your provider issues, carrying either the configured MCP read scope (`nabu:read`) or write scope (`nabu:write`, which includes read). With `oidc`, each person must sign in to nabu in the browser once before their assistant can act as them; with `proxy`, the assistant's first request can create or link the account.

## Settings

Only the first two are required; everything else is optional.

| Setting | What it does | Default |
| --- | --- | --- |
| `NABU_PUBLIC_URL` | **Required.** The address nabu is served at. Must be `https://`. | none |
| `NABU_SECRET_KEY` | **Required.** 32 random bytes, base64 (`openssl rand -base64 32`). | none |
| `TZ` | Time zone for dates, months and schedules, e.g. `Europe/Paris`. | `UTC` |
| `NABU_PORT` | HTTP port. | `8080` |
| `SYNC_INTERVAL` | Time between scheduled syncs (minimum `1h`). | `6h` |
| `CONSENT_WARN_DAYS` | Days of warning before a bank connection expires (1 to 60). | `7` |
| `PUSHOVER_USER_KEY` | Pushover user key. | none |
| `PUSHOVER_API_TOKEN` | Pushover application token. | none |
| `NABU_TRUSTED_PROXIES` | CIDRs of reverse proxies whose `X-Forwarded-For` is trusted, e.g. `172.16.0.0/12`. Required when `NABU_AUTH_MODE=proxy`. | none |
| `NABU_AUTH_MODE` | How people sign in: `builtin`, `oidc` or `proxy` (see above). | `builtin` |
| `NABU_PSU_PUBLIC_ADDRESS` | Fixed public IP to report to your bank instead of detecting it. | none |
| `NABU_PSU_DETECT_ADDRESS` | `false` disables public IP detection. | `true` |
| `NABU_JWT_EXPIRY` | Sign-in session lifetime. | `1h` |
| `NABU_LOG_LEVEL` | `debug`, `info`, `warn` or `error`. | `info` |
| `NABU_DATABASE_PATH` | SQLite database file. | `/data/nabu.db` |
| `NABU_SQLITE_PROFILE` | How SQLite is opened: `local` for a disk attached to the server, `network` or `network-wal` when the data folder is on a network filesystem such as NFS. | `local` |
| `NABU_GOLEM_BIN` | Path to the `golem` binary used to apply database migrations at start. The `migrations` folder must sit beside it. The container image already provides both. | `/app/golem` |
| `ENABLE_BANKING_BASE_URL` | Address of the Enable Banking API. | `https://api.enablebanking.com` |
| `ENABLE_BANKING_CATALOGUE_BASE_URL` | Address nabu reads the bank catalogue from, if different from the API address. | `ENABLE_BANKING_BASE_URL` |

nabu refuses to start on a missing required value or an invalid one, and logs which setting is wrong.

**Public IP detection:** when you sync manually, Enable Banking is told the IP address of the person present. If you're on the same LAN as the server, your browser's address is private, so nabu reports your network's public IP instead, looked up through OpenDNS with Cloudflare as fallback and refreshed every 30 minutes. Set `NABU_PSU_PUBLIC_ADDRESS` to skip the lookup, or `NABU_PSU_DETECT_ADDRESS=false` to turn it off.

## Updating

```bash
docker compose pull
docker compose up -d
```

Data is kept; database migrations run automatically on startup.

Image tags: `latest` is the newest release, `0.1.0` (or `0.1`) pins a release, and `edge` follows the main branch between releases. Release notes are on the GitHub releases page.

## Privacy

Your data stays on your server. nabu talks only to Enable Banking, to the optional extras you enable, to the logo hosts in Enable Banking's bank catalogue, and, unless you set or disable it, to OpenDNS or Cloudflare for public IP detection. No analytics, no trackers, nothing sent to the author.

Logos are fetched by the server, never by your browser: bank logos from the logo addresses in Enable Banking's catalogue, and payee logos from Logo.dev when you add a Logo.dev key. nabu only downloads them over `https` from public addresses, never following a redirect to plain `http`. Logo downloads don't go through an `HTTP_PROXY` or `HTTPS_PROXY`, because the public-address check dials the host directly.

Emails nabu sends use the Geist font, so recipients' mail clients load it from Google Fonts when the message is opened.

### MCP write retries

Nabu serves one tool catalog at `/mcp`. Each write requires a write-scoped MCP credential and a client-generated `request_id` in the tool arguments. Use a fresh ID for each new action. It must be 1–128 ASCII characters, starting with a letter or digit. The remaining characters can be letters, digits, periods, underscores, colons or hyphens. A UUID works.

When retrying, keep the same ID and tool arguments. A refreshed credential works if it still grants write access for the same user. If the write committed, the call returns the same receipt in its MCP result metadata without applying the operation again or returning the original tool output. Reusing the ID with a different tool or input produces a conflict. Receipts become eligible for cleanup after 30 days. A retry after cleanup can execute again. In proxy mode, the trusted gateway must forward the original bearer it verified when issuing the assertion. Nabu records the original credential as a hash.

`start_bank_connection` commits a queued request and returns its `request_id`. The returned ID and the write receipt both identify the same bank job. Call `bank_connection_status` with that ID and a write credential for the same user to get the authorization URL when it is ready. If the first response was lost, retry the write with the original client-chosen ID and use the replayed receipt to check the bank job. A provider outcome can remain unknown after a lost response. Nabu makes at most one provider attempt for each queued request.

When upgrading from the classic MCP catalog, rediscover the tools and start with fresh cursors. The transaction feed uses Golem's page envelope and a maximum page size of 100. The requested date range is unrestricted. Continue with the returned cursor to read a longer period. Bank lines are available through `list_transaction_bank_lines`. Tab membership writes return an `applied` flag. Use `list_tabs` for current summaries.
