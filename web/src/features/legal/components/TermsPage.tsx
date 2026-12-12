import { LegalPage, LegalParagraph, LegalSection, ProjectLink } from './LegalPage'

export function TermsPage() {
  return (
    <LegalPage title="Terms" updated="10 December 2026" lede="nabu is free, open-source software built by Roy Ossai, which anyone can run on their own server. These terms cover using this copy of it.">
      <LegalSection title="Open source">
        <LegalParagraph>
          nabu was built by Roy Ossai and is published under the GNU General Public License v3. Anyone may run it, study it, change it and share it under that licence. The <ProjectLink>source code</ProjectLink> is public.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="Who runs this copy">
        <LegalParagraph>
          Each copy of nabu is run by its own operator, who invites its users and keeps its data. The operator of this copy alone is responsible for it: its hosting, security, backups and the data stored in it. nabu's author does not run, see or control it.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="What nabu does">
        <LegalParagraph>nabu shows your bank accounts in one place: balances, transactions, categories and recurring bills. It only reads. It cannot move money, make payments, or change anything at your bank.</LegalParagraph>
      </LegalSection>
      <LegalSection title="Your bank connection">
        <LegalParagraph>
          Bank data arrives through Enable Banking, with your explicit consent at your bank. You can withdraw that consent at your bank, or by removing the bank in nabu. Banks limit how often data can be fetched, so what you see can be a few hours behind.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="No financial advice">
        <LegalParagraph>
          Categories, recurring bills, totals and alerts are worked out automatically and can be wrong. They are for your information only. Check anything important against your bank, and don't base financial decisions on nabu alone.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="No warranty">
        <LegalParagraph>
          nabu is provided as it is, with no warranty of any kind, as the GPL v3 states. Neither its author nor this copy's operator promises that it is available, complete or free of errors. As far as the law allows, neither is liable for losses from using it, from it being unavailable, or from mistakes in what it shows.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="Using this copy">
        <LegalParagraph>
          Connect only accounts that are yours, keep your password to yourself, and don't try to reach other people's data or get around the service's limits. API keys and apps you connect act for you, and you are responsible for them. The operator can end access for anyone who breaks these terms.
        </LegalParagraph>
      </LegalSection>
      <LegalSection title="Changes">
        <LegalParagraph>
          When these terms change, the date at the top changes. Questions about this copy go to its operator; questions about the software go to the <ProjectLink>project</ProjectLink>.
        </LegalParagraph>
      </LegalSection>
    </LegalPage>
  )
}
