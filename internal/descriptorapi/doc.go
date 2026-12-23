// Package descriptorapi is the client for DescriptorAPI, the service that identifies
// the merchant behind a bank statement descriptor.
//
// New builds a Client from an API key. Enrich submits a batch of descriptors, bounded
// by the plan's monthly allowance, and Remaining reports how many lookups are left.
package descriptorapi
