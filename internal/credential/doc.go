// Package credential creates, hashes and checks the credentials nabu issues and
// accepts: usernames and passwords, session tokens, invite codes, API keys and OAuth
// secrets.
//
// Random credentials (InviteCode, APIKey, OAuthSecret) are handed to their holder once
// in raw form; only the hash is stored, and presented values are hashed again to look
// them up.
package credential
