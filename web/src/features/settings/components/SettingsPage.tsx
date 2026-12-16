import type { ReactNode } from 'react'
import { Button } from '@/ui/Button'
import { ConfirmAction } from '@/ui/ConfirmAction'
import { PageHeader, Section } from '@/ui/PageHeader'
import { Switch } from '@/ui/Switch'
import { StateView } from '@/ui/StateView'
import { useSettingsSectionsViewModel } from '../hooks/useSettingsSectionsViewModel'
import { CategoryTag } from '@/features/categories/CategoryTag'
import { LoadMore } from '@/ui/LoadMore'
import { LegalNote } from '@/features/legal/components/LegalNote'

function Row({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <li className="flex items-center gap-4 py-3">
      <div className="min-w-0 flex-1">{children}</div>
      {action}
    </li>
  )
}

export function SettingsPage() {
  const view = useSettingsSectionsViewModel()
  return (
    <div>
      <PageHeader title="Settings">
        <Button tone="line" onClick={view.signOut}>
          Sign out
        </Button>
      </PageHeader>
      <div className="space-y-16">
        <Section className="rise" title="Categories" aside={<Button tone="text" onClick={view.newCategory}>New</Button>}>
          <StateView view={view.categories} empty={null} compact>
            {({ rows }) => (
              <ul className="grid grid-cols-1 gap-x-10 sm:grid-cols-2">
                {rows.map((category) => (
                  <Row
                    key={category.id}
                    action={
                      <span className="flex gap-4">
                        <Button tone="text" aria-label={`Edit ${category.name}`} onClick={() => view.editCategory(category.id)}>
                          Edit
                        </Button>
                        <ConfirmAction action="Remove" subject={category.name} question={`Remove ${category.name}?`} onConfirm={() => void view.removeCategory(category.id, category.name)} />
                      </span>
                    }
                  >
                    <CategoryTag label={category.label} className="text-[14px] text-ink" />
                  </Row>
                ))}
              </ul>
            )}
          </StateView>
          <LoadMore hasMore={view.hasMoreCategories} loading={view.loadingMoreCategories} onLoad={view.loadMoreCategories} endLabel="" />
        </Section>

        {view.managesCredentials ? (
          <Section className="rise" title="Connected apps">
            <StateView view={view.grants} empty="Nothing is connected." compact>
                {({ rows }) => (
                  <ul>
                    {rows.map((grant) => (
                      <Row key={grant.id} action={<ConfirmAction action="Disconnect" subject={grant.name} question={`Disconnect ${grant.name}?`} onConfirm={() => view.revokeGrant(grant.id)} />}>
                        <p className="text-[14px] text-ink">{grant.name}</p>
                        <p className="text-[12px] text-ink-3">{grant.detail}</p>
                      </Row>
                    ))}
                  </ul>
                )}
              </StateView>
              <LoadMore hasMore={view.hasMoreGrants} loading={view.loadingMoreGrants} onLoad={view.loadMoreGrants} endLabel="" />
          </Section>
        ) : null}

        {view.managesCredentials ? (
          <Section className="rise" title="API keys" aside={<Button tone="text" onClick={view.newKey}>New</Button>}>
            <StateView view={view.keys} empty="No keys." compact>
                {({ rows }) => (
                  <ul>
                    {rows.map((key) => (
                      <Row key={key.id} action={<ConfirmAction action="Revoke" subject={key.name} question={`Revoke ${key.name}?`} onConfirm={() => view.revokeKey(key.id)} />}>
                        <p className="text-[14px] text-ink">{key.name}</p>
                        <p className="text-[12px] text-ink-3">{key.detail}</p>
                      </Row>
                    ))}
                  </ul>
                )}
              </StateView>
              <LoadMore hasMore={view.hasMoreKeys} loading={view.loadingMoreKeys} onLoad={view.loadMoreKeys} endLabel="" />
          </Section>
        ) : null}

        {view.isAdmin && view.managesCredentials ? (
          <Section className="rise" title="Invites" aside={<Button tone="text" onClick={view.newInvite}>New</Button>}>
            <StateView view={view.invites} empty="No open invites." compact>
              {({ rows }) => (
                <ul>
                    {rows.map((invite) => (
                      <Row key={invite.id} action={<ConfirmAction action="Revoke" subject={`invite for ${invite.email}`} question={`Revoke the invite for ${invite.email}?`} onConfirm={() => view.revokeInvite(invite.id)} />}>
                        <p className="text-[14px] text-ink">{invite.email}</p>
                        <p className="text-[12px] text-ink-3">{invite.detail}</p>
                      </Row>
                    ))}
                  </ul>
              )}
            </StateView>
            <LoadMore hasMore={view.hasMoreInvites} loading={view.loadingMoreInvites} onLoad={view.loadMoreInvites} endLabel="" />
          </Section>
        ) : null}

        <Section className="rise" title="Email" aside={view.email.state === 'ready' ? <Button tone="text" onClick={view.editEmail}>{view.email.address ? 'Change' : 'Add'}</Button> : undefined}>
          <StateView view={view.email} empty="Your account could not be found." compact>
            {({ address }) => <p className="py-3 text-[14px]">{address ? <span className="text-ink-2">{address}</span> : <span className="text-ink-3">Add an address to receive reminders.</span>}</p>}
          </StateView>
        </Section>

        <Section className="rise" title="Notifications">
          <StateView view={view.notifications} empty={null} compact>
            {({ priceAlertEmails }) => <Switch label="Email me when a subscription gets more expensive" checked={priceAlertEmails} onChange={(on) => void view.setPriceAlertEmails(on)} />}
          </StateView>
        </Section>

        {view.isAdmin ? (
          <Section className="rise" title="Banking" aside={view.banking.state === 'ready' ? <Button tone="text" onClick={view.replaceCredentials}>{view.banking.appId ? 'Replace' : 'Set up'}</Button> : undefined}>
            <StateView view={view.banking} empty={null} compact>
              {({ appId }) => (
                <p className="py-3 text-[14px]">
                  {appId ? <span className="text-ink-2">Enable Banking app {appId.slice(0, 8)}… · used by everyone</span> : <span className="text-ink-3">Not set up. Nobody can connect a bank until it is.</span>}
                </p>
              )}
            </StateView>
          </Section>
        ) : null}

        {view.isAdmin ? (
          <Section className="rise"
            title="Mail server"
            aside={
              view.mail.state === 'ready' ? (
                <span className="flex gap-4">
                  {view.mail.server ? (
                    <Button tone="text" onClick={view.testMail} disabled={view.testingMail}>
                      Send test
                    </Button>
                  ) : null}
                  <Button tone="text" onClick={view.editMail}>
                    {view.mail.server ? 'Edit' : 'Set up'}
                  </Button>
                </span>
              ) : undefined
            }
          >
            <StateView view={view.mail} empty={null} compact>
              {({ server }) => (
                <p className="py-3 text-[14px]">
                  {server ? (
                    <span className="text-ink-2">
                      {server.host}:{server.port} · from {server.fromAddress}
                    </span>
                  ) : (
                    <span className="text-ink-3">Not set up. Nobody receives reminder emails until it is.</span>
                  )}
                </p>
              )}
            </StateView>
          </Section>
        ) : null}

        {view.isAdmin ? (
          <Section className="rise"
            title="Merchant logos"
            aside={
              view.logos.state === 'ready' ? (
                <span className="flex gap-4">
                  {view.logos.on ? (
                    <Button tone="text" onClick={view.turnOffLogos}>
                      Turn off
                    </Button>
                  ) : null}
                  <Button tone="text" onClick={view.addLogoKey}>
                    {view.logos.on ? 'Replace key' : 'Turn on'}
                  </Button>
                </span>
              ) : undefined
            }
          >
            <StateView view={view.logos} empty={null} compact>
              {({ on }) => <p className="py-3 text-[14px]">{on ? <span className="text-ink-2">On · logos come from logo.dev and are kept by nabu</span> : <span className="text-ink-3">Off. Transactions show category dots.</span>}</p>}
            </StateView>
          </Section>
        ) : null}

        {view.isAdmin ? (
          <Section className="rise"
            title="Payee names"
            aside={
              view.payeeNames.state === 'ready' ? (
                <span className="flex gap-4">
                  {view.payeeNames.on ? (
                    <Button tone="text" onClick={view.turnOffPayeeNames}>
                      Turn off
                    </Button>
                  ) : null}
                  <Button tone="text" onClick={view.addDescriptorKey}>
                    {view.payeeNames.on ? 'Replace key' : 'Turn on'}
                  </Button>
                </span>
              ) : undefined
            }
          >
            <StateView view={view.payeeNames} empty={null} compact>
              {(payeeNames) => (
                <p className="py-3 text-[14px]">
                  {payeeNames.on ? <span className={payeeNames.healthy ? 'text-ink-2' : 'text-accent'}>{payeeNames.summary}</span> : <span className="text-ink-3">Off. Payees keep the names the bank sends.</span>}
                </p>
              )}
            </StateView>
          </Section>
        ) : null}

        {view.managesCredentials ? (
          <Section className="rise" title="Password" aside={<Button tone="text" onClick={view.changePassword}>Change</Button>}>
            <p className="py-3 text-[13px] text-ink-3">Changing it signs you out everywhere in the browser. Keys and connected apps keep working.</p>
          </Section>
        ) : null}
      </div>
      <LegalNote className="mt-20" />
    </div>
  )
}
