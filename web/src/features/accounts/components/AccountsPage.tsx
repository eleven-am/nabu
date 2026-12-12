import { Button } from '@/ui/Button'
import { TextLink } from '@/ui/TextLink'
import { SyncStatus } from '@/features/sync/components/SyncStatus'
import { SyncHistoryList } from '@/features/sync/components/SyncHistoryList'
import { AllSyncsLink } from '@/features/sync/components/AllSyncsLink'
import { PageHeader, Section } from '@/ui/PageHeader'
import { BankMark } from '@/ui/BankMark'
import { Skeleton, StateView } from '@/ui/StateView'
import { cx } from '@/ui/cx'
import { LoadMore } from '@/ui/LoadMore'
import { AccessLine } from './AccessLine'
import { AccountRow } from './AccountRow'
import { useAccountsViewModel } from '../hooks/useAccountsViewModel'

export function AccountsPage() {
  const view = useAccountsViewModel()
  return (
    <div>
      <PageHeader title="Accounts">
        <Button tone="line" onClick={view.connectBank} disabled={view.bankingMissing}>
          Connect a bank
        </Button>
      </PageHeader>

      {view.bankingMissing ? (
        <p className="rise mb-10 text-[14px] text-ink-2">
          {view.isAdmin ? (
            <>
              Banking is not set up yet.{' '}
              <TextLink to="/settings">Set it up in Settings</TextLink>
            </>
          ) : (
            'Banking is not set up yet. Ask your admin to set it up.'
          )}
        </p>
      ) : null}

      <div className="mb-14">
        <SyncStatus />
      </div>

      <StateView view={view.view} empty="No accounts yet. Connect a bank and they appear here." skeleton={<Skeleton lines={8} />}>
        {(ready) => (
          <div className="space-y-14">
            {ready.banks.map((bank) => {
              const attention = bank.access.ending || bank.access.ended
              return (
                <section key={bank.id} className="rise">
                  <div className="mb-3 flex flex-wrap items-center gap-x-3 gap-y-2">
                    <BankMark name={bank.name} country={bank.country} />
                    <h2 className="text-[13px] text-ink-2">{bank.name}</h2>
                    <p className={cx('text-[12px]', attention ? 'text-accent' : 'text-ink-3')}>
                      · <AccessLine access={bank.access} />
                    </p>
                    {attention ? (
                      <Button tone="text" onClick={() => void view.reconnectTo(bank)} disabled={view.reconnecting} className="ml-auto">
                        Reconnect
                      </Button>
                    ) : null}
                  </div>
                  <ul>
                    {bank.accounts.map((account) => (
                      <AccountRow key={account.id} account={account} />
                    ))}
                  </ul>
                </section>
              )
            })}
            {ready.notices.map((notice) => (
              <p key={notice} className="text-[12px] text-ink-3">
                {notice}
              </p>
            ))}
            <LoadMore hasMore={view.hasMoreAccounts} loading={view.loadingMoreAccounts} onLoad={view.loadMoreAccounts} endLabel="" />
          </div>
        )}
      </StateView>

      {view.recentSyncs.state === 'ready' ? (
        <Section title="Sync history" className="rise mt-20">
          <SyncHistoryList entries={view.recentSyncs.entries} />
          {view.recentSyncs.more ? <AllSyncsLink /> : null}
        </Section>
      ) : null}
    </div>
  )
}
