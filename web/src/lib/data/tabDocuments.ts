import { graphql } from '@/lib/graphql/graphql'
import { EventFields } from './transactionDocuments'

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
