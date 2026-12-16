import { graphql } from '@/lib/graphql/graphql'

export const CategoryFields = graphql(`
  fragment CategoryFields on Category {
    id
    name
    color
    builtinKey
  }
`)

export const CategoryRefFields = graphql(`
  fragment CategoryRefFields on CategoryRef {
    id
    name
    color
    builtinKey
  }
`)

export const RecurringSeriesFields = graphql(
  `
    fragment RecurringSeriesFields on RecurringSeries {
      id
      payeeKey
      name
      currency
      amount
      frequency
      pricing
      standing
      timing
      status
      origin
      lastSeen
      occurrences
      previousAmount
      priceChangedOn
      priceChangeRecent
      nextExpected
      category {
        ...CategoryRefFields
      }
      logo {
        url
      }
    }
  `,
  [CategoryRefFields],
)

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

export const ApiKeyFields = graphql(`
  fragment ApiKeyFields on ApiKey {
    id
    name
    prefix
    scope
    createdAt
    expiresAt
    revokedAt
  }
`)

export const InviteFields = graphql(`
  fragment InviteFields on Invite {
    id
    email
    createdAt
    expiresAt
    usedAt
    revokedAt
  }
`)

export const OauthGrantFields = graphql(`
  fragment OauthGrantFields on OauthGrant {
    id
    clientName
    scope
    createdAt
    lastUsedAt
    revokedAt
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

export const MailSettingsFields = graphql(`
  fragment MailSettingsFields on MailSettingsView {
    host
    port
    username
    fromAddress
    security
    passwordSet
    updatedAt
  }
`)

export const ViewerFields = graphql(`
  fragment ViewerFields on User {
    id
    username
    role
    email
  }
`)

export const SetupFields = graphql(`
  fragment SetupFields on SetupStatus {
    needsAdmin
    mailConfigured
    authMode
    signInUrl
    signOutUrl
    providerName
  }
`)

export const SETUP_STATUS = graphql(
  `
    query SetupStatus {
      setupStatus {
        ...SetupFields
      }
    }
  `,
  [SetupFields],
)

export const VIEWER = graphql(
  `
    query Viewer {
      viewer {
        ...ViewerFields
      }
    }
  `,
  [ViewerFields],
)

export const BOOTSTRAP = graphql(
  `
    query Bootstrap {
      setupStatus {
        ...SetupFields
      }
      viewer {
        ...ViewerFields
      }
    }
  `,
  [SetupFields, ViewerFields],
)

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

export const UPCOMING_BILLS = graphql(`
  query UpcomingBills {
    upcomingBills {
      currencies {
        currency
        total
        count
        windowDays
        shortfalls {
          accountId
          accountName
          balance
          due
        }
        omittedShortfalls
      }
      omittedCurrencies
    }
  }
`)

export const UNCATEGORISED_PAYEES = graphql(`
  query UncategorisedPayees {
    uncategorisedPayees {
      items {
        payeeKey
        name
        paymentCount
        lastBookedOn
        totals {
          currency
          total
          count
        }
        logo {
          url
        }
      }
    }
  }
`)

export const SIMILAR_PAYEES = graphql(
  `
    query SimilarPayees($payeeKey: String!, $categoryId: UUID) {
      similarPayees(payeeKey: $payeeKey, categoryId: $categoryId) {
        items {
          payeeKey
          name
          paymentCount
          category {
            ...CategoryRefFields
          }
          logo {
            url
          }
        }
      }
    }
  `,
  [CategoryRefFields],
)

export const PAYEE_SUMMARY = graphql(`
  query PayeeSummary($payeeKey: String!) {
    payeeSummary(payeeKey: $payeeKey) {
      currencies {
        currency
        count
        paid
        received
        paidThisYear
        receivedThisYear
      }
      chartMonths
      months {
        month
        currency
        paid
        received
      }
      span {
        count
        first
        last
      }
    }
  }
`)

export const PAYEE_PROFILE = graphql(
  `
    query PayeeProfile($payeeKey: String!) {
      payeeProfile(payeeKey: $payeeKey) {
        aliases {
          payeeKey
          name
          source
        }
        ownAccount
        category {
          ...CategoryFields
        }
        flow {
          leading
          paidAny
          receivedAny
        }
      }
    }
  `,
  [CategoryFields],
)

export const INVITE_CODE_FORMAT = graphql(`
  query InviteCodeFormat {
    inviteCodeFormat {
      alphabet
      length
      groupLength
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

export const ATTENTION = graphql(`
  query Attention {
    attention {
      items {
        kind
        at
        bankSession {
          id
          aspspName
          validUntil
        }
        account {
          id
          displayName
          currency
        }
        syncRun {
          id
          status
          errorCode
        }
        gap {
          from
          amount
          currency
          others
        }
      }
    }
  }
`)

export const ACTIVITY_START = graphql(`
  query ActivityStart {
    activityStart {
      month
    }
  }
`)

export const MONTHLY_HISTORY = graphql(`
  query MonthlyHistory($months: Int!) {
    monthlyHistory(months: $months) {
      year
      month
      entries {
        currency
        direction
        total
        count
      }
    }
  }
`)

export const CATEGORY_TOTALS = graphql(
  `
    query CategoryTotals($currency: String!, $from: Date!, $to: Date!) {
      categoryTotals(currency: $currency, from: $from, to: $to) {
        categories {
          currency
          total
          count
          category {
            ...CategoryFields
          }
        }
        coverage
      }
    }
  `,
  [CategoryFields],
)

export const FLOW_TOTALS = graphql(`
  query FlowTotals($by: FlowBucket!, $currency: String!, $from: Date!, $to: Date!, $account: UUID) {
    flowTotals(by: $by, currency: $currency, from: $from, to: $to, account: $account) {
      bucket
      direction
      total
      transfer
    }
  }
`)

export const MONTH_TOTALS = graphql(`
  query MonthTotals($account: UUID, $direction: Direction, $from: Date, $to: Date, $min: Decimal, $max: Decimal, $text: String, $category: String, $payee: String, $event: UUID) {
    monthTotals(account: $account, direction: $direction, from: $from, to: $to, min: $min, max: $max, text: $text, category: $category, payee: $payee, event: $event) {
      month
      currency
      spent
      received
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

export const EventFields = graphql(
  `
    fragment EventFields on Event {
      id
      kind
      moveKind
      date
      amount
      currency
      direction
      accountID
      accountName
      faceRecordID
      counterAccountID
      counterAccount {
        name
      }
      counterLabel
      counterAmount
      counterCurrency
      payeeKey
      payeeName
      categoryReason
      groupedBy
      doubt
      status
      description
      category {
        ...CategoryFields
      }
      logo {
        url
        website
      }
      payeeMerge {
        payeeKey
        name
        source
      }
      recurringOffer {
        canMark
        trackSeparately
      }
      _count {
        records
      }
    }
  `,
  [CategoryFields],
)

export const TRANSACTION_FEED = graphql(
  `
    query TransactionFeed($account: UUID, $direction: Direction, $from: Date, $to: Date, $min: Decimal, $max: Decimal, $text: String, $category: String, $payee: String, $event: UUID, $viewedFrom: UUID, $take: Int = 60) {
      transactionFeed(account: $account, direction: $direction, from: $from, to: $to, min: $min, max: $max, text: $text, category: $category, payee: $payee, event: $event, take: $take) {
        items {
          ...EventFields
          shownDirection(account: $viewedFrom) {
            direction
          }
        }
      }
    }
  `,
  [EventFields],
)

export const EVENTS_TO_CHECK = graphql(
  `
    query EventsToCheck {
      eventsToCheck {
        items {
          ...EventFields
          shownDirection {
            direction
          }
        }
      }
    }
  `,
  [EventFields],
)

export const TabFields = graphql(`
  fragment TabFields on TabView {
    id
    name
    note
    createdAt
    updatedAt
    first
    last
    count
    days
    totals {
      currency
      spent
      received
    }
  }
`)

export const TABS = graphql(
  `
    query Tabs {
      tabs {
        items {
          ...TabFields
        }
      }
    }
  `,
  [TabFields],
)

export const TAB = graphql(
  `
    query Tab($id: UUID!) {
      tab(id: $id) {
        ...TabFields
      }
    }
  `,
  [TabFields],
)

export const TAB_TRANSACTIONS = graphql(
  `
    query TabTransactions($tabId: UUID!) {
      tabTransactions(tabId: $tabId) {
        items {
          ...EventFields
          shownDirection {
            direction
          }
        }
      }
    }
  `,
  [EventFields],
)

export const TAB_SUGGESTIONS = graphql(
  `
    query TabSuggestions($tabId: UUID!, $from: Date!, $to: Date!) {
      tabSuggestions(tabId: $tabId, from: $from, to: $to) {
        items {
          ...EventFields
          shownDirection {
            direction
          }
        }
      }
    }
  `,
  [EventFields],
)

export const EVENT_TABS = graphql(`
  query EventTabs($eventId: UUID!) {
    eventTabs(eventId: $eventId)
  }
`)

export const CREATE_TAB = graphql(
  `
    mutation CreateTab($name: String!, $note: String) {
      createTab(name: $name, note: $note) {
        ...TabFields
      }
    }
  `,
  [TabFields],
)

export const UPDATE_TAB = graphql(
  `
    mutation UpdateTab($id: UUID!, $name: String, $note: String) {
      updateTab(id: $id, name: $name, note: $note) {
        ...TabFields
      }
    }
  `,
  [TabFields],
)

export const DELETE_TAB = graphql(`
  mutation DeleteTab($id: UUID!) {
    deleteTab(id: $id)
  }
`)

export const ADD_TO_TAB = graphql(`
  mutation AddToTab($tabId: UUID!, $eventIds: [UUID!]!) {
    addToTab(tabId: $tabId, eventIds: $eventIds)
  }
`)

export const REMOVE_FROM_TAB = graphql(`
  mutation RemoveFromTab($tabId: UUID!, $eventIds: [UUID!]!) {
    removeFromTab(tabId: $tabId, eventIds: $eventIds)
  }
`)

export const EVENT_RECORDS = graphql(`
  query EventRecords($eventId: UUID!) {
    eventRecords(eventId: $eventId) {
      items {
        id
        accountID
        accountName
        effectiveDate
        amount
        currency
        direction
        remittanceInformation
      }
    }
  }
`)

export const AlertFields = graphql(`
  fragment AlertFields on Alert {
    id
    kind
    inviteEmail
    name
    currency
    fromAmount
    toAmount
    changedOn
    readAt
    logo {
      url
    }
  }
`)

export const ALERTS = graphql(
  `
    query Alerts {
      alerts {
        items {
          ...AlertFields
        }
      }
    }
  `,
  [AlertFields],
)

export const ALERT_UNREAD_COUNT = graphql(`
  query AlertUnreadCount {
    alertUnreadCount
  }
`)

export const NOTIFICATION_PREFERENCES = graphql(`
  query NotificationPreferences {
    notificationPreferences {
      priceAlertEmails
    }
  }
`)

export const PAYEE_SERIES = graphql(
  `
    query PayeeSeries($payeeKey: String!) {
      recurringList(payeeKey: $payeeKey) {
        items {
          ...RecurringSeriesFields
        }
      }
    }
  `,
  [RecurringSeriesFields],
)

export const RECURRING_VIEW = graphql(`
  query RecurringView($show: RecurringShow!, $search: String) {
    recurringView(show: $show, search: $search) {
      month
      groups
      hidden
      summary {
        kind
        totals {
          currency
          amount
        }
        omitted
      }
      searching
      matched
      following
      empty
    }
  }
`)

export const RECURRING_ENTRIES = graphql(
  `
    query RecurringEntries($show: RecurringShow!, $search: String) {
      recurringEntries(show: $show, search: $search) {
        items {
          group
          series {
            ...RecurringSeriesFields
          }
        }
      }
    }
  `,
  [RecurringSeriesFields],
)

export const RECURRING_SERIES_OF_EVENT = graphql(
  `
    query RecurringSeriesOfEvent($eventId: UUID!) {
      recurringSeriesOfEvent(eventId: $eventId) {
        ...RecurringSeriesFields
      }
    }
  `,
  [RecurringSeriesFields],
)

export const RECURRING_SERIES_BY_ID = graphql(
  `
    query RecurringSeriesById($seriesId: UUID!) {
      recurringList(seriesId: $seriesId, take: 1) {
        items {
          ...RecurringSeriesFields
        }
      }
    }
  `,
  [RecurringSeriesFields],
)

export const RecurringPaymentFields = graphql(`
  fragment RecurringPaymentFields on Event {
    id
    date
    amount
    currency
    accountName
  }
`)

export const RECURRING_PAYMENTS = graphql(
  `
    query RecurringPayments($seriesId: UUID!) {
      recurringPayments(seriesId: $seriesId) {
        items {
          ...RecurringPaymentFields
        }
      }
    }
  `,
  [RecurringPaymentFields],
)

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

export const API_KEYS = graphql(
  `
    query ApiKeys {
      activeApiKeys {
        items {
          ...ApiKeyFields
        }
      }
    }
  `,
  [ApiKeyFields],
)

export const OAUTH_GRANTS = graphql(
  `
    query OauthGrants {
      activeOAuthGrants {
        items {
          ...OauthGrantFields
        }
      }
    }
  `,
  [OauthGrantFields],
)

export const INVITES = graphql(
  `
    query Invites {
      openInvites {
        items {
          ...InviteFields
        }
      }
    }
  `,
  [InviteFields],
)

export const CATEGORIES = graphql(
  `
    query Categories {
      categories(orderBy: [{ name: asc }, { id: asc }], take: 100) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const MAIL_SETTINGS = graphql(
  `
    query MailSettings {
      mailSettings {
        ...MailSettingsFields
      }
    }
  `,
  [MailSettingsFields],
)

export const LOGO_SETTINGS = graphql(`
  query LogoSettings {
    logoSettings {
      configured
    }
  }
`)

export const DESCRIPTOR_SETTINGS = graphql(`
  query DescriptorSettings {
    descriptorSettings {
      configured
      health
      remainingLookups
    }
  }
`)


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

export const ASSIGN_CATEGORY = graphql(`
  mutation AssignCategory($scope: CategoryScopeInput!, $categoryId: UUID) {
    assignCategory(scope: $scope, categoryId: $categoryId)
  }
`)

export const ASSIGN_CATEGORY_TO_PAYEES = graphql(`
  mutation AssignCategoryToPayees($payeeKeys: [String!]!, $categoryId: UUID) {
    assignCategoryToPayees(payeeKeys: $payeeKeys, categoryId: $categoryId)
  }
`)

export const ASSIGN_CATEGORY_TO_SIMILAR_PAYEES = graphql(`
  mutation AssignCategoryToSimilarPayees($payeeKey: String!, $categoryId: UUID!) {
    assignCategoryToSimilarPayees(payeeKey: $payeeKey, categoryId: $categoryId)
  }
`)

export const MERGE_RECORDS = graphql(`
  mutation MergeRecords($recordId: UUID!, $otherRecordId: UUID!) {
    mergeRecords(recordId: $recordId, otherRecordId: $otherRecordId)
  }
`)

export const SPLIT_RECORD = graphql(`
  mutation SplitRecord($recordId: UUID!) {
    splitRecord(recordId: $recordId)
  }
`)

export const MARK_MOVE = graphql(`
  mutation MarkMove($recordId: UUID!, $accountId: UUID, $alwaysForPayee: Boolean!) {
    markMove(recordId: $recordId, accountId: $accountId, alwaysForPayee: $alwaysForPayee)
  }
`)

export const MARK_NOT_MOVE = graphql(`
  mutation MarkNotMove($recordId: UUID!) {
    markNotMove(recordId: $recordId)
  }
`)

export const MARK_REFUND = graphql(`
  mutation MarkRefund($recordId: UUID!) {
    markRefund(recordId: $recordId)
  }
`)

export const MARK_INCOME = graphql(`
  mutation MarkIncome($recordId: UUID!) {
    markIncome(recordId: $recordId)
  }
`)

export const SAME_PAYEE = graphql(`
  mutation SamePayee($payeeKey: String!, $sameAs: String!) {
    samePayee(payeeKey: $payeeKey, sameAs: $sameAs)
  }
`)

export const NOT_SAME_PAYEE = graphql(`
  mutation NotSamePayee($payeeKey: String!) {
    notSamePayee(payeeKey: $payeeKey)
  }
`)

export const RESET_CATEGORY = graphql(`
  mutation ResetCategory($scope: CategoryScopeInput!) {
    resetCategory(scope: $scope)
  }
`)

export const MARK_RECURRING = graphql(
  `
    mutation MarkRecurring($eventId: UUID!, $frequency: RecurringFrequency!, $pricing: RecurringPricing) {
      markRecurring(eventId: $eventId, frequency: $frequency, pricing: $pricing) {
        ...RecurringSeriesFields
      }
    }
  `,
  [RecurringSeriesFields],
)

export const DISMISS_RECURRING = graphql(
  `
    mutation DismissRecurring($seriesId: UUID!) {
      dismissRecurring(seriesId: $seriesId) {
        ...RecurringSeriesFields
      }
    }
  `,
  [RecurringSeriesFields],
)

export const RESTORE_RECURRING = graphql(
  `
    mutation RestoreRecurring($seriesId: UUID!) {
      restoreRecurring(seriesId: $seriesId) {
        ...RecurringSeriesFields
      }
    }
  `,
  [RecurringSeriesFields],
)

export const CREATE_CATEGORY = graphql(
  `
    mutation CreateCategory($name: String!, $color: CategoryColor!) {
      createCategory(name: $name, color: $color) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const UPDATE_CATEGORY = graphql(
  `
    mutation UpdateCategory($id: UUID!, $name: String, $color: CategoryColor) {
      updateCategory(id: $id, name: $name, color: $color) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const DELETE_CATEGORY = graphql(`
  mutation DeleteCategory($id: UUID!) {
    deleteCategory(id: $id)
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

export const CREATE_API_KEY = graphql(
  `
    mutation CreateApiKey($name: String!, $scope: Scope, $expiresInDays: Int) {
      createApiKey(name: $name, scope: $scope, expiresInDays: $expiresInDays) {
        key
        apiKey {
          ...ApiKeyFields
        }
      }
    }
  `,
  [ApiKeyFields],
)

export const REVOKE_API_KEY = graphql(
  `
    mutation RevokeApiKey($id: UUID!) {
      revokeApiKey(id: $id) {
        ...ApiKeyFields
      }
    }
  `,
  [ApiKeyFields],
)

export const REVOKE_OAUTH_GRANT = graphql(
  `
    mutation RevokeOAuthGrant($id: UUID!) {
      revokeOAuthGrant(id: $id) {
        ...OauthGrantFields
      }
    }
  `,
  [OauthGrantFields],
)

export const CREATE_INVITE = graphql(
  `
    mutation CreateInvite($email: String!, $expiresInDays: Int) {
      createInvite(email: $email, expiresInDays: $expiresInDays) {
        code
        emailed
        invite {
          ...InviteFields
        }
      }
    }
  `,
  [InviteFields],
)

export const REVOKE_INVITE = graphql(
  `
    mutation RevokeInvite($id: UUID!) {
      revokeInvite(id: $id) {
        ...InviteFields
      }
    }
  `,
  [InviteFields],
)

export const SET_MY_EMAIL = graphql(
  `
    mutation SetMyEmail($email: String!) {
      setMyEmail(email: $email) {
        ...ViewerFields
      }
    }
  `,
  [ViewerFields],
)

export const UPDATE_MAIL_SETTINGS = graphql(
  `
    mutation UpdateMailSettings($host: String!, $port: Int!, $username: String!, $password: String, $fromAddress: String!, $security: MailSecurity!) {
      updateMailSettings(host: $host, port: $port, username: $username, password: $password, fromAddress: $fromAddress, security: $security) {
        ...MailSettingsFields
      }
    }
  `,
  [MailSettingsFields],
)

export const SEND_TEST_EMAIL = graphql(`
  mutation SendTestEmail {
    sendTestEmail
  }
`)

export const SET_MERCHANT_WEBSITE = graphql(`
  mutation SetMerchantWebsite($merchantKey: String!, $domain: String) {
    setMerchantWebsite(merchantKey: $merchantKey, domain: $domain)
  }
`)

export const UPDATE_LOGO_SETTINGS = graphql(`
  mutation UpdateLogoSettings($apiKey: String) {
    updateLogoSettings(apiKey: $apiKey) {
      configured
    }
  }
`)

export const UPDATE_DESCRIPTOR_SETTINGS = graphql(`
  mutation UpdateDescriptorSettings($apiKey: String) {
    updateDescriptorSettings(apiKey: $apiKey) {
      configured
      health
      remainingLookups
    }
  }
`)

export const CHANGE_PASSWORD = graphql(`
  mutation ChangePassword($currentPassword: String!, $newPassword: String!) {
    changePassword(currentPassword: $currentPassword, newPassword: $newPassword)
  }
`)

export const MARK_ALERTS_READ = graphql(`
  mutation MarkAlertsRead {
    markAlertsRead
  }
`)

export const DISMISS_ALERT = graphql(`
  mutation DismissAlert($alertId: UUID!) {
    dismissAlert(alertId: $alertId)
  }
`)

export const UPDATE_NOTIFICATION_PREFERENCES = graphql(`
  mutation UpdateNotificationPreferences($priceAlertEmails: Boolean!) {
    updateNotificationPreferences(priceAlertEmails: $priceAlertEmails) {
      priceAlertEmails
    }
  }
`)
