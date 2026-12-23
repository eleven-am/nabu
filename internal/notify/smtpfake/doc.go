// Package smtpfake is an in-process SMTP server for tests.
//
// New starts a server on a loopback port that accepts mail without encryption,
// optionally requires PLAIN authentication or refuses recipients, and records what it
// receives. Messages returns the parsed messages and Attempts counts recipient
// attempts.
package smtpfake
