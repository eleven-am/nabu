<p align="center">
  <img src="web/public/icons/icon-512.png" alt="nabu" width="128" height="128"/>
</p>

<h1 align="center">nabu</h1>

<p align="center">Your money, on your own server.</p>

nabu is a self-hosted personal finance app. It syncs all your bank accounts into one place, categorises your spending, finds your subscriptions and bills before they come out, groups costs such as a trip into tabs, and produces PDF statements and receipts.

Your bank data stays on your server. No ads, no tracking, no subscription.

![Overview](art/overview.png)

## What you need

- **Docker** with Compose.
- **An HTTPS address** behind your reverse proxy, for example `https://nabu.example.com`. Your bank redirects back to it after you sign in, so your browser must be able to reach it.
- **An [Enable Banking](https://enablebanking.com) account.** nabu reaches your bank through Enable Banking's open banking (PSD2) API. **It works with European banks only** (Enable Banking covers 29 European countries); banks outside Europe can't be connected.

## Install

`docker-compose.yml`:

```yaml
services:
  nabu:
    image: ghcr.io/eleven-am/nabu:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data
    environment:
      - NABU_PUBLIC_URL=https://nabu.example.com
      - NABU_SECRET_KEY=paste-your-secret-key-here
```

Set the two required values:

- `NABU_PUBLIC_URL`: the HTTPS address nabu is served at.
- `NABU_SECRET_KEY`: 32 random bytes, base64-encoded. Generate it with `openssl rand -base64 32`. nabu encrypts your Enable Banking key and the passwords and API keys you enter in Settings with it, and signs sign-in sessions. **Back it up.** If it is lost or changed, those stored secrets can't be read and must be entered again.

Start it:

```bash
docker compose up -d
```

Point your reverse proxy at port 8080 and open your address. Health checks can use `/healthz`.

`./data` holds the database. The container runs as `65534:65534`, so the directory must be writable by that user (`sudo chown 65534:65534 data`).

Or with `docker run`:

```bash
docker run -d --name nabu -p 8080:8080 -v "$(pwd)/data:/data" -e NABU_PUBLIC_URL=https://nabu.example.com -e NABU_SECRET_KEY=paste-your-secret-key-here ghcr.io/eleven-am/nabu:latest
```

## First steps

1. **Create your account.** The first person to sign up becomes the admin.
2. **Set up Enable Banking.**
   1. Sign up at [enablebanking.com](https://enablebanking.com) and open the control panel.
   2. Register a new application.
   3. When it asks for a redirect address, give it your web address followed by `/v1/auth/callback`, for example `https://nabu.example.com/v1/auth/callback`.
   4. Enable Banking gives you an **application ID** and a **private key file** (a `.pem` file).
   5. Back in nabu, setup asks for both: paste the application ID and choose the `.pem` file. You can change them later in **Settings > Banking**.
3. **Add a mail server** (optional, can be done later in **Settings > Mail server**).
4. **Connect your bank.** Choose your bank and sign in on its own page. Access is read-only: nabu can't move money.
5. **Wait for the first sync.** It imports up to two years of history, depending on what your bank allows. After that nabu syncs every 6 hours (`SYNC_INTERVAL`), and you can sync by hand from the app.

## Using nabu

### Overview

Balance over time, money in and out, and spending by category, for the time frame and currency you choose.

![Spending by category](art/overview-categories.png)

### Transactions

Every transaction across your accounts, grouped by day.

- Search payees and descriptions; filter by account, category, direction, date range and amount.
- Change a transaction's category for that payment alone or for the payee. Applied to the payee, later payments follow.
- Mark a payment as a move between your own accounts so it isn't counted as spending.
- Download a receipt for a payment, or a statement for the current filter.
- **Review** collects uncategorised transactions by payee so you can sort them in bulk.

![Transactions](art/transactions.png)
![A payee, with what you've paid them over the year](art/payee-sheet.png)

### Accounts

Balances for every account, when each bank connection expires, and the sync history.

- Open an account for its balance over time, money in and out, and transfers between your accounts.
- Download a statement for any account and period.

![Accounts](art/accounts.png)
![An account](art/account-sheet.png)

### Recurring

nabu detects subscriptions, bills and regular transfers.

- Upcoming bills, with a warning when a balance may not cover one.
- Price increases on recurring payments.
- Hide a false match; mark a missed one as recurring from its transaction.
- Each payment's full history.

![Recurring](art/recurring.png)

### Tabs

A tab groups transactions you choose: a trip, a renovation, costs you share with someone.

- Name it, add a note, and add transactions from anywhere in the app.
- See the total spent and the number of days it covers.
- Download it as a PDF.

![Tabs](art/tabs.png)
![A tab](art/tab.png)

### PDFs

Account statements, transaction receipts and tab summaries are generated as PDFs on demand.


### Settings

Each user manages their categories, email, notifications, password, API keys and connected apps.

The admin also manages invites, the Enable Banking credentials, the mail server and the optional extras below. nabu is multi-user: invite a partner or family member, and each person connects their own banks and sees only their own accounts.

![Settings](art/settings.png)

## Optional extras

nabu works without any of these.

| Extra | What you get | How to turn it on | Without it |
| --- | --- | --- | --- |
| [Pushover](https://pushover.net) | Push notifications to the admin when any bank connection is about to expire or has expired. | `PUSHOVER_USER_KEY` and `PUSHOVER_API_TOKEN` (set both or neither). | No push notifications; expiring connections still show in the app. |
| Email | Email invites; a reminder when a bank connection will expire within `CONSENT_WARN_DAYS` (default 7 days); a Monday email listing the charges due in the next 7 days; and an email when a recurring payment's price goes up (each user can turn this off in **Settings > Notifications**). | **Settings > Mail server** (admin), SMTP. | No email; you share invite codes yourself and reminders stay in the app. |
| [DescriptorAPI](https://descriptorapi.com) | Cleaner payee names and categories from raw bank text. | API key in **Settings > Payee names** (admin). | Categories come from card merchant codes and from your own choices (set a payee's category once and later payments follow). Payee names come from the bank text as nabu cleans it. |
| [Logo.dev](https://logo.dev) | Merchant logos. | API key in **Settings > Merchant logos** (admin). | No logos. |
| AI assistants (MCP) | Query your accounts and transactions, and categorise them, from an MCP client such as Claude. | Add `https://<your address>/mcp` to the client and approve it in nabu (OAuth), or send an API key from **Settings > API keys** as `Authorization: Bearer <key>`. | No AI access. |

Keys and passwords entered in Settings are encrypted with `NABU_SECRET_KEY` before they are stored.

## Signing in with your own identity provider (optional)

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

With `oidc` or `proxy`, nabu's password sign-in, sign-up, invites, API keys and connected-apps screens are switched off, and **Sign out** ends your session at the provider or gateway. Your data and existing accounts are untouched. If your provider is ever down, set `NABU_AUTH_MODE` back to `builtin` and restart: nothing was deleted, and the old accounts sign in with their passwords again.

**Who gets in.** These apply to both modes:

| Setting | What it does | Default |
| --- | --- | --- |
| `NABU_AUTH_ADMIN_GROUP` | Members of this provider group are nabu admins. | none: the first person to sign in becomes the admin |
| `NABU_AUTH_REQUIRED_GROUP` | Only members of this group may use nabu. | none: anyone your provider signs in |
| `NABU_MCP_READ_SCOPE` | Read scope for MCP credentials. Accepted on the isis gateway browser API as well. | `nabu:read` |
| `NABU_MCP_WRITE_SCOPE` | Read and write scope for MCP credentials. Accepted on the isis gateway browser API as well. | `nabu:write` |
| `NABU_BROWSER_READ_SCOPE` | Read entitlement from an isis gateway resource serving the browser API. | `nabu:browser.read` |
| `NABU_BROWSER_WRITE_SCOPE` | Read and write entitlement from an isis gateway resource serving the browser API. | `nabu:browser.write` |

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
| `NABU_PROXY_AUDIENCE` | The `aud` the JWT must carry. | your `NABU_PUBLIC_URL` address |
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

The issuer is the gateway's origin (scheme and host). Before rolling out this version, configure the gateway to include a Nabu entitlement scope in browser assertions for the paths they use, including `/graphql`. A resource at the application's origin can grant `nabu:browser.read` for read access and `nabu:browser.write` for read and write access. This keeps the browser scope names distinct from the `/mcp` resource. Limit each scope to the group that should have that access. Use one Nabu replica with the isis gateway because assertion replay protection uses a per-process cache.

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
- With `isis`, remove `NABU_PROXY_ASSERTION_HEADER` and `NABU_PROXY_TOKEN_TYPE`, or leave them at exactly the fixed values above.
- With `standard`, a `NABU_PROXY_TOKEN_TYPE` you never set now defaults to `JWT`.
- Tokens must carry `iat` as well as `exp`.

### AI assistants (MCP) with `oidc` or `proxy`

nabu's own OAuth approval and API keys are off (keys and sessions from before you switched are refused too), so assistants authenticate with a token your provider issues, carrying the `nabu:read` scope (and `nabu:write` to let them change things). Each person must sign in to nabu in the browser once before their assistant can act as them.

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

## Backing up

All state is in `./data`. Stop the container before copying so the SQLite files are consistent:

```bash
docker compose stop
sudo cp -a data data-backup
docker compose start
```

Back up `NABU_SECRET_KEY` with it; without the key, the encrypted secrets in the database can't be read.

## Privacy

Your data stays on your server. nabu talks only to Enable Banking, to the optional extras you enable, to the logo hosts in Enable Banking's bank catalogue, and, unless you set or disable it, to OpenDNS or Cloudflare for public IP detection. No analytics, no trackers, nothing sent to the author.

Logos are fetched by the server, never by your browser: bank logos from the logo addresses in Enable Banking's catalogue, and payee logos from Logo.dev when you add a Logo.dev key. nabu only downloads them over `https` from public addresses, never following a redirect to plain `http`. Logo downloads don't go through an `HTTP_PROXY` or `HTTPS_PROXY`, because the public-address check dials the host directly.

Emails nabu sends use the Geist font, so recipients' mail clients load it from Google Fonts when the message is opened.

## License

nabu is free software under the [GPLv3](LICENSE).

Developers: the source code is in this repository.
