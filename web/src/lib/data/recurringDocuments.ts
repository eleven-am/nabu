import { graphql } from '@/lib/graphql/graphql'
import { CategoryRefFields } from './categoryDocuments'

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
