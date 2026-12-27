import { graphql } from '@/lib/graphql/graphql'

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

export const INVITE_CODE_FORMAT = graphql(`
  query InviteCodeFormat {
    inviteCodeFormat {
      alphabet
      length
      groupLength
    }
  }
`)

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
