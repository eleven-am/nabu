import { LegalPage, LegalParagraph, LegalSection } from './LegalPage'

const kept = [
  { term: 'Your account', detail: 'Username, email address, and a one-way hash of your password. nabu cannot read your password.' },
  { term: 'Bank data you connect', detail: "Account names, IBANs, balances and transactions, as your bank provides them, plus the record of your bank's consent and when it expires." },
  { term: 'What you add', detail: 'Categories, payee names and rules, recurring payments, notes and settings.' },
  { term: 'Sign-in records', detail: 'Sessions, API keys and apps you approve through OAuth, so you can see and revoke them.' },
]

const services = [
  { name: 'Enable Banking', role: 'Licensed provider that fetches your bank data with your consent, under PSD2.' },
  { name: 'Descriptor API', role: "Receives a transaction's merchant text, never your name or account, to name the payee." },
  { name: 'Logo.dev', role: "Receives a merchant's website address to show its logo." },
  { name: 'Email and Pushover', role: 'Carry the alerts you choose to receive.' },
  { name: 'OpenDNS and Cloudflare', role: 'Tell the server its own public address, so your bank can see that you, not a background job, asked for a sync. No user data is sent. Operators can turn this off.' },
]

export function PrivacyPage() {
  return (
    <LegalPage title="Privacy" updated="10 December 2026" lede="nabu is open-source software built by Roy Ossai, which each operator runs on their own server. This page explains what nabu keeps, why, and who else sees it.">
      <LegalSection title="Who is responsible">
        <LegalParagraph>
          The operator of this copy decides who can use it and holds its data, so they are responsible for it. Your data stays on their server. nabu's author receives none of it: the software sends nothing home and has no analytics or trackers.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="What nabu keeps">
        <dl className="mb-3 grid grid-cols-1 gap-y-0.5 sm:grid-cols-[11rem_1fr] sm:gap-x-5 sm:gap-y-2.5">
          {kept.map((entry) => (
            <div key={entry.term} className="contents">
              <dt className="text-ink-2">{entry.term}</dt>
              <dd className="mb-2.5 sm:mb-0">{entry.detail}</dd>
            </div>
          ))}
        </dl>
        <LegalParagraph>nabu never asks for or stores your bank password. You sign in to your bank on your bank's own page.</LegalParagraph>
      </LegalSection>
      <LegalSection title="Why">
        <LegalParagraph>Only to show you your own money: balances, spending, recurring bills, and the alerts you turn on. nabu is not built to sell, share or profile your data, and it shows no advertising.</LegalParagraph>
      </LegalSection>
      <LegalSection title="Who else sees it">
        <LegalParagraph>Depending on what the operator turns on, nabu talks to these services:</LegalParagraph>
        <table className="mb-3 w-full border-collapse">
          <tbody>
            {services.map((service) => (
              <tr key={service.name} className="border-b border-line">
                <th scope="row" className="w-32 py-2.5 pr-5 text-left align-top font-normal text-ink-2 sm:w-44">
                  {service.name}
                </th>
                <td className="py-2.5 align-top">{service.role}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <LegalParagraph>Each sees only what it needs for its task.</LegalParagraph>
      </LegalSection>
      <LegalSection title="How it is protected">
        <LegalParagraph>
          Bank credentials and service keys are encrypted at rest, and each user sees only their own data. How the server itself is secured, reached and backed up is up to the operator.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="How long">
        <LegalParagraph>
          Your data stays while your account exists on this copy. A bank's consent lasts until it expires or you remove the connection. The operator decides how long data and backups are kept after you leave.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="Your rights">
        <LegalParagraph>
          Depending on where you live, data-protection law such as the GDPR may let you see, correct, export or delete your data. Download a statement from any account at any time, and remove a bank in Accounts. For anything else, ask the operator of this copy.
        </LegalParagraph>
      </LegalSection>
    </LegalPage>
  )
}
