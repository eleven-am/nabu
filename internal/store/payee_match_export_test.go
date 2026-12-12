package store

import "github.com/eleven-am/nabu/internal/descriptorapi"

type DescriptorMatch struct {
	Name   string
	Domain string
}

func AcceptDescriptorResult(result descriptorapi.Result, bankName, descriptor string) (DescriptorMatch, bool) {
	match, accepted := acceptDescriptorResult(result, bankName, descriptor)
	return DescriptorMatch{Name: match.name, Domain: match.domain}, accepted
}
