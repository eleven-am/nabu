<p align="center">
  <img src="web/public/icons/icon-512.png" alt="nabu" width="128" height="128"/>
</p>

<h1 align="center">nabu</h1>

<p align="center">Your money, on your own server.</p>

Nabu brings your bank accounts, spending, and upcoming bills into one place. It runs on your server and reads bank activity through [Enable Banking](https://enablebanking.com). It can’t move money. Check that Enable Banking supports your bank before you start.

![Overview](art/overview.png)

## Get started

You need Docker Compose and an HTTPS address for Nabu, such as `https://nabu.example.com`.

1. Save this as `compose.yaml`:

   ```yaml
   services:
     nabu:
       image: ghcr.io/eleven-am/nabu:0.3.2
       restart: unless-stopped
       ports:
         - "127.0.0.1:8080:8080"
       volumes:
         - ./data:/data
       environment:
         NABU_PUBLIC_URL: https://nabu.example.com
         NABU_SECRET_KEY: ${NABU_SECRET_KEY:?Set NABU_SECRET_KEY in .env}
   ```

2. Replace the example URL. Run `openssl rand -base64 32` once and save the result as `NABU_SECRET_KEY=<result>` in a private `.env` file beside `compose.yaml`. Keep that key for future restarts and backups.
3. Create the data directory and start Nabu:

   ```sh
   mkdir -p data
   sudo chown 65534:65534 data
   docker compose up -d
   ```

4. Point your HTTPS reverse proxy at `127.0.0.1:8080` on the same host. Open your Nabu URL and create the first account. It becomes the administrator.

### Connect a bank

1. Create an application in Enable Banking. Use `https://nabu.example.com/v1/auth/callback` as its redirect URL, replacing the host with your own.
2. In **Settings → Banking**, enter the application ID and upload the private key file from Enable Banking.
3. Pick your bank and sign in on the bank’s page. Your accounts and transactions appear after the first sync.

## What you can do

### See where your money went

Check your balance over time and compare spending by category, date range, or currency.

![Spending by category](art/overview-categories.png)

### Find and organise transactions

Search by payee or description, filter the list, and categorise a single transaction or set a rule for a payee. Mark transfers between your own accounts so they stay out of spending totals.

![Transactions](art/transactions.png)
![A payee, with what you've paid them over the year](art/payee-sheet.png)

### Review your accounts

See balances and sync history, download statements, and check when bank connections need renewing.

![Accounts](art/accounts.png)
![An account](art/account-sheet.png)

### Track recurring payments

Find subscriptions and bills, check what’s due next, and see when prices go up.

![Recurring](art/recurring.png)

### Group expenses with tabs

Collect selected transactions for a trip, project, or shared expense. See the total and export it as a PDF.

![Tabs](art/tabs.png)
![A tab](art/tab.png)

### Make it yours

Manage categories and notifications in Settings. Administrators can configure mail, bank access, and optional payee and logo lookups. Each person connects and sees their own accounts.

![Settings](art/settings.png)

## Use your own sign-in

For **authentik or Authelia**, use OpenID Connect. Create an OIDC client in your provider, enable PKCE with S256, and set the redirect URL to `https://nabu.example.com/v1/auth/oidc/callback`. Then add these settings under `environment` in Compose:

```yaml
NABU_AUTH_MODE: oidc
NABU_AUTH_PROFILE: standard
NABU_OIDC_ISSUER: https://your-provider.example/
NABU_OIDC_CLIENT_ID: nabu
NABU_OIDC_CLIENT_SECRET: ${NABU_OIDC_CLIENT_SECRET}
```

Use the exact issuer shown by your provider and the client ID it assigned. Put the client secret in `.env`, or omit the secret setting for a public client. If you want group-based access or admin roles, have the provider include a `groups` claim, then set `NABU_AUTH_REQUIRED_GROUP` or `NABU_AUTH_ADMIN_GROUP`. See [authentik’s OIDC provider guide](https://docs.goauthentik.io/add-secure-apps/providers/oauth2/) or [Authelia’s OIDC provider guide](https://www.authelia.com/configuration/identity-providers/openid-connect/provider/).

Use **proxy mode** if your gateway sends a signed identity JWT upstream. Set `NABU_AUTH_MODE=proxy`, `NABU_AUTH_PROFILE=standard`, and configure `NABU_PROXY_ISSUER`, `NABU_PROXY_AUDIENCE`, `NABU_PROXY_ASSERTION_HEADER`, and `NABU_TRUSTED_PROXIES`. Nabu verifies the signature, issuer, audience, and expiry. Forward-auth identity headers alone are insufficient, so use OIDC if your proxy only sends those headers.

## Back up and update

Stop Nabu before copying `data/` so SQLite has a consistent backup. Save `NABU_SECRET_KEY` separately. Restoring the database needs the original key to read stored secrets.

To update, choose the new image version in `compose.yaml`, then run:

```sh
docker compose pull
docker compose up -d
```

Nabu applies database migrations at startup. See [releases](https://github.com/eleven-am/nabu/releases) for version notes.

## License

[GPLv3](LICENSE).
