import { graphql } from '@/lib/graphql/graphql'
import { CategoryFields, CategoryRefFields } from './categoryDocuments'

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

export const SET_MERCHANT_WEBSITE = graphql(`
  mutation SetMerchantWebsite($merchantKey: String!, $domain: String) {
    setMerchantWebsite(merchantKey: $merchantKey, domain: $domain)
  }
`)
