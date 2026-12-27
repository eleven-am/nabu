import { graphql } from '@/lib/graphql/graphql'

export const ViewerFields = graphql(`
  fragment ViewerFields on User {
    id
    username
    role: effectiveRole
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

export const CHANGE_PASSWORD = graphql(`
  mutation ChangePassword($currentPassword: String!, $newPassword: String!) {
    changePassword(currentPassword: $currentPassword, newPassword: $newPassword)
  }
`)
