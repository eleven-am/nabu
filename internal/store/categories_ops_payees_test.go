package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

type payeeIdentitySeed struct {
	key                  string
	displayName          string
	domain               string
	descriptorName       string
	descriptorKind       string
	descriptorNormalized string

	descriptorProcessor   string
	descriptorCategory    string
	descriptorSubcategory string
	descriptorMCC         string
}

func (f categoryFixture) knowPayee(t *testing.T, seed payeeIdentitySeed) {
	t.Helper()
	values := []golem.CreateValue[store.PayeeIdentity]{
		store.PayeeIdentities.UserID.Create(f.owner.ID), store.PayeeIdentities.PayeeKey.Create(seed.key),
		store.PayeeIdentities.DisplayName.Create(seed.displayName), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
		store.PayeeIdentities.Domain.Create(seed.domain),
	}
	if seed.descriptorName != "" {
		values = append(values, store.PayeeIdentities.DescriptorName.Create(seed.descriptorName))
	}
	if seed.descriptorNormalized != "" {
		values = append(values, store.PayeeIdentities.DescriptorNormalized.Create(seed.descriptorNormalized))
	}
	if seed.descriptorKind != "" {
		values = append(values, store.PayeeIdentities.DescriptorKind.Create(seed.descriptorKind))
	}
	if seed.descriptorProcessor != "" {
		values = append(values, store.PayeeIdentities.DescriptorProcessor.Create(seed.descriptorProcessor))
	}
	if seed.descriptorCategory != "" {
		values = append(values, store.PayeeIdentities.DescriptorCategory.Create(seed.descriptorCategory))
	}
	if seed.descriptorSubcategory != "" {
		values = append(values, store.PayeeIdentities.DescriptorSubcategory.Create(seed.descriptorSubcategory))
	}
	if seed.descriptorMCC != "" {
		values = append(values, store.PayeeIdentities.DescriptorMerchantCategoryCode.Create(seed.descriptorMCC))
	}
	if _, err := f.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(values...)); err != nil {
		t.Fatalf("know payee %s: %v", seed.key, err)
	}
}
