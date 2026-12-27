import { graphql } from '@/lib/graphql/graphql'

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
