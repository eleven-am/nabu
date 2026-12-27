<p align="center">
  <img src="web/public/icons/icon-512.png" alt="nabu" width="128" height="128"/>
</p>

<h1 align="center">nabu</h1>

<p align="center">Your money, on your own server.</p>

nabu brings your bank accounts, spending and upcoming bills into one place. It runs on your own server with read-only access to your banks through [Enable Banking](https://enablebanking.com), so your financial data never passes through anyone else's service. Check that Enable Banking supports your bank before you start.

![Overview](art/overview.png)

## What you can do

**See where your money goes.** The overview shows your balance over time, money in and out, and spending by category, for the period and currency you choose.

![Spending by category](art/overview-categories.png)

**Find any transaction.** Every payment across your accounts, grouped by day. Search payees and descriptions, and filter by account, category, direction, date or amount.
- Change a payment's category for that payment alone, or for the payee so later payments follow.
- Mark a payment as a move between your own accounts, so it isn't counted as spending.
- **Review** gathers uncategorised payments by payee so you can sort them in bulk.
- Open a payee to see everything you've paid them over the year.

![Transactions](art/transactions.png)
![A payee, with what you've paid them over the year](art/payee-sheet.png)

**Keep an eye on your accounts.** Balances for every account, when each bank connection needs renewing, and the sync history. Open an account for its balance over time and the transfers between your accounts.

![Accounts](art/accounts.png)
![An account](art/account-sheet.png)

**Never miss a bill.** nabu finds subscriptions, bills and regular transfers on its own. It lists what's due next, warns you when a balance may not cover a payment, and flags price increases. Hide a wrong match, or mark a missed one as recurring.

![Recurring](art/recurring.png)

**Group spending with tabs.** A tab collects the payments you choose: a trip, a renovation, costs you share with someone. Add a name and a note, see the total and the days it covers, and download it as a PDF.

![Tabs](art/tabs.png)
![A tab](art/tab.png)

**Download what you need.** Account statements, payment receipts and tab summaries as PDFs, on demand.

**Share it with your household.** nabu is multi-user. Invite a partner or family member; each person connects their own banks and sees only their own accounts. Everyone manages their own categories, notifications, password, API keys and connected apps in **Settings**.

![Settings](art/settings.png)

## Get started

You need Docker Compose and an HTTPS address for nabu, such as `https://nabu.example.com`.

1. Save this as `compose.yaml`.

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

2. Replace the example address. Run `openssl rand -base64 32` once and save the result as `NABU_SECRET_KEY=<result>` in a private `.env` file beside `compose.yaml`. Keep that key: nabu needs it to read the secrets it stores, now and after every restore.
3. Create the data folder and start nabu.

   ```sh
   mkdir -p data
   sudo chown 65534:65534 data
   docker compose up -d
   ```

4. Point your HTTPS reverse proxy at `127.0.0.1:8080` on the same host. Open your nabu address and create the first account. It becomes the administrator, and everyone else joins by invite.

### Connect a bank

1. Create an application in Enable Banking. Use `https://nabu.example.com/v1/auth/callback` as its redirect URL, with your own host.
2. In **Settings → Banking**, enter the application ID and upload the private key file from Enable Banking.
3. Pick your bank and sign in on your bank's page. Your accounts and transactions appear after the first sync, and nabu syncs again every six hours.

Bank access expires after a period your bank sets. nabu shows when each connection needs renewing and reminds you before it lapses.

## Optional extras

nabu works without any of these. Each one is turned on in **Settings** by the administrator, unless noted.

| Extra | What you get |
| --- | --- |
| Email (your SMTP server) | Email invites, a reminder before a bank connection expires, a Monday summary of the week's upcoming charges, and a notice when a recurring payment's price goes up. |
| [Pushover](https://pushover.net) | Push notifications when a bank connection is about to expire. Set `PUSHOVER_USER_KEY` and `PUSHOVER_API_TOKEN`. |
| [DescriptorAPI](https://descriptorapi.com) | Cleaner payee names and categories from raw bank text. |
| [Logo.dev](https://logo.dev) | Merchant logos. |
| AI assistants (MCP) | Ask an assistant such as Claude about your accounts and transactions, and let it categorise them. Add `https://<your address>/mcp` to the assistant and approve it in nabu. |

Keys and passwords you enter in Settings are encrypted with `NABU_SECRET_KEY` before they are stored.

## Use your own sign-in

nabu has its own accounts by default. If you already run an identity provider, it can decide who gets in instead:

- **OpenID Connect** (authentik, Authelia, Keycloak, Pocket ID): people sign in with a "Sign in with …" button.
- **A signing gateway**, such as an isis gateway: the gateway signs every request and nabu checks the signature.

With either, access and the administrator role come from your provider. Behind an isis gateway, grant `nabu:browser.read` to view, `nabu:browser.write` to make changes, and both `nabu:browser.write` and `nabu:browser.admin` to administer nabu. Setup steps and every option are in [configuration/README.md](configuration/README.md).

## Back up and update

Everything nabu keeps is in `data/`. Stop nabu before copying it so the database is consistent, and keep `NABU_SECRET_KEY` with your backup: without it, the stored secrets can't be read.

```sh
docker compose stop
sudo cp -a data data-backup
docker compose start
```

To update, choose the new image version in `compose.yaml`, then:

```sh
docker compose pull
docker compose up -d
```

Your data is kept, and database changes are applied automatically at startup. See [releases](https://github.com/eleven-am/nabu/releases) for what changed.

## Privacy

Your data stays on your server. nabu talks only to Enable Banking, to the extras you turn on, to bank logo hosts, and to a public-IP lookup your bank requires (which you can switch off). No analytics, no trackers, nothing sent to the author. Details are in [configuration/README.md](configuration/README.md#privacy).

## License

[GPLv3](LICENSE).
