// Package publicaddress tracks the public IPv4 address of the network nabu runs on.
//
// A Watcher holds the current address. Fixed builds one from a configured address;
// Detected builds one that refreshes itself from an ordered list of Lookups, such as
// DNS and Trace, trying each until one answers.
package publicaddress
