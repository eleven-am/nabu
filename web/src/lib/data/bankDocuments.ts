import { graphql } from '@/lib/graphql/graphql'

export const SyncRunFields = graphql(`
  fragment SyncRunFields on SyncRun {
    id
    trigger
    status
    requestedAt
    startedAt
    finishedAt
    accountsSynced
    accountsFailed
    transactionsIngested
    entriesSkipped
    errorCode
  }
`)

export const BankingCredentialFields = graphql(`
  fragment BankingCredentialFields on BankingCredential {
    id
    appID
    createdAt
    updatedAt
  }
`)

export const HOLDINGS = graphql(`
  query Holdings {
    holdings {
      currency
      total
      accounts
      accountsWithoutBalance
      oldestAsOf
      isDefault
    }
  }
`)

export const BALANCE_TREND = graphql(`
  query BalanceTrend($from: Date!, $to: Date!, $step: FlowBucket!, $account: UUID) {
    balanceTrend(from: $from, to: $to, step: $step, account: $account) {
      currency
      points {
        date
        total
      }
    }
  }
`)

export const BankSessionFields = graphql(`
  fragment BankSessionFields on BankSession {
    id
    aspspName
    aspspCountry
    state
    isCurrent
    currentSessionId
    validUntil
    createdAt
    bankState
    bankValidUntil
    bankStateChanges
  }
`)

export const AccountFields = graphql(`
  fragment AccountFields on Account {
    id
    bankSessionID
    iban
    displayName
    ibanTail
    currency
    accountType
    balanceIsFiller
  }
`)

export const BalancePointFields = graphql(`
  fragment BalancePointFields on Balance {
    asOf
    amount
  }
`)

export const BANK_ACCOUNTS = graphql(
  `
    query BankAccounts($take: Int!) {
      accounts(orderBy: [{ bankSessionID: desc }, { name: asc }, { id: asc }], take: $take) {
        ...AccountFields
        balanceTrace {
          ...BalancePointFields
        }
        bankSession {
          ...BankSessionFields
        }
      }
    }
  `,
  [AccountFields, BalancePointFields, BankSessionFields],
)

export const ACCOUNT_BY_ID = graphql(
  `
    query AccountById($accountId: UUID!) {
      account(where: { ID: $accountId }) {
        ...AccountFields
        balanceHistory {
          ...BalancePointFields
        }
        bankSession {
          ...BankSessionFields
        }
      }
    }
  `,
  [AccountFields, BalancePointFields, BankSessionFields],
)

export const ACCOUNT_OPTIONS = graphql(`
  query AccountOptions($take: Int!) {
    accounts(orderBy: [{ name: asc }, { id: asc }], take: $take) {
      id
      displayName
    }
  }
`)

export const SYNC_HISTORY = graphql(
  `
    query SyncHistory {
      syncHistory {
        items {
          runs
          from
          to
          run {
            ...SyncRunFields
          }
        }
      }
    }
  `,
  [SyncRunFields],
)

export const SYNC_AVAILABILITY = graphql(`
  query SyncAvailability($bankSessionId: UUID) {
    syncAvailability(bankSessionId: $bankSessionId) {
      state
      availableAt
      lastSyncedAt
    }
  }
`)

export const BANKS = graphql(`
  query Banks($country: String!, $search: String) {
    banks(country: $country, search: $search) {
      name
      country
    }
  }
`)

export const BANK_COUNTRIES = graphql(`
  query BankCountries {
    bankCountries {
      code
      default
    }
  }
`)

export const BANKING_CREDENTIALS = graphql(
  `
    query BankingCredentials {
      bankingCredentials(take: 1) {
        ...BankingCredentialFields
      }
    }
  `,
  [BankingCredentialFields],
)

export const REQUEST_SYNC = graphql(
  `
    mutation RequestSync($bankSessionId: UUID) {
      requestSync(bankSessionId: $bankSessionId) {
        ...SyncRunFields
      }
    }
  `,
  [SyncRunFields],
)

export const START_BANK_CONNECTION = graphql(`
  mutation StartBankConnection($aspspName: String!, $country: String!) {
    startBankConnection(aspspName: $aspspName, country: $country) {
      authorizationUrl
    }
  }
`)

export const SET_BANKING_CREDENTIALS = graphql(
  `
    mutation SetBankingCredentials($appId: String!, $privateKeyPem: String!) {
      setBankingCredentials(appId: $appId, privateKeyPem: $privateKeyPem) {
        ...BankingCredentialFields
      }
    }
  `,
  [BankingCredentialFields],
)
