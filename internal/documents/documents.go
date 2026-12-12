package documents

type composer interface {
	compose(c *canvas) (flow, error)
}

func RenderReceipt(receipt Receipt) ([]byte, error) {
	return render(receipt, true)
}

func RenderAccountStatement(statement AccountStatement) ([]byte, error) {
	return render(statement.ledger(), true)
}

func RenderAllAccountsStatement(statement AllAccountsStatement) ([]byte, error) {
	return render(statement.ledger(), true)
}

func RenderTab(tab Tab) ([]byte, error) {
	return render(tab.ledger(), true)
}

func render(document composer, compressed bool) ([]byte, error) {
	c, err := newCanvas(compressed)
	if err != nil {
		return nil, err
	}
	f, err := document.compose(c)
	if err != nil {
		return nil, err
	}
	return f.print(c)
}

func (s AccountStatement) ledger() ledgerDocument {
	return ledgerDocument{
		generated: s.Generated,
		eyebrow:   "Statement of account",
		title:     s.Account,
		period:    s.Period,
		details:   s.Details,
		summary:   s.Summary,
		balances:  true,
		opening:   &boundary{date: s.Opening.Date, label: "Opening balance", balance: s.Opening.Amount},
		entries:   s.Lines,
		closing:   &boundary{date: s.Closing.Date, label: "Closing balance reported by the bank", balance: s.Closing.Amount},
		note:      s.Discrepancy,
	}
}

func (s AllAccountsStatement) ledger() ledgerDocument {
	return ledgerDocument{
		generated: s.Generated,
		eyebrow:   "Statement of all accounts",
		title:     "All accounts",
		period:    s.Period,
		details:   s.Details,
		summary:   s.Summary,
		entries:   unbalanced(s.Entries),
	}
}

func (t Tab) ledger() ledgerDocument {
	return ledgerDocument{
		generated: t.Generated,
		eyebrow:   "Tab",
		title:     t.Name,
		period:    t.Period,
		details:   t.Details,
		summary:   t.Summary,
		entries:   unbalanced(t.Entries),
		closing:   &boundary{label: "Total", out: t.Total.Out, in: t.Total.In},
	}
}

func unbalanced(entries []Entry) []BalancedEntry {
	lines := make([]BalancedEntry, len(entries))
	for index, entry := range entries {
		lines[index] = BalancedEntry{Entry: entry}
	}
	return lines
}
