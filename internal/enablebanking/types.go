package enablebanking

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type AuthRequest struct {
	Access     AuthAccess `json:"access"`
	ASPSP      ASPSP      `json:"aspsp"`
	State      string     `json:"state"`
	RedirectTo string     `json:"redirect_url"`
	PSUType    string     `json:"psu_type"`
}

type AuthAccess struct {
	ValidUntil   string   `json:"valid_until"`
	Balances     []string `json:"balances,omitempty"`
	Transactions []string `json:"transactions,omitempty"`
}

type ASPSP struct {
	Name    string `json:"name"`
	Country string `json:"country"`
}

type AuthResponse struct {
	URL string `json:"url"`
}

type SessionRequest struct {
	Code string `json:"code"`
}

type SessionResponse struct {
	SessionID string            `json:"session_id"`
	ASPSP     ASPSP             `json:"aspsp"`
	Access    SessionAccess     `json:"access"`
	PSUType   string            `json:"psu_type,omitempty"`
	Accounts  []AccountResponse `json:"accounts"`
}

type SessionAccess struct {
	ValidUntil time.Time `json:"valid_until"`
}

type AccountIdentifier struct {
	IBAN  string                 `json:"iban,omitempty"`
	Other *GenericIdentification `json:"other,omitempty"`
}

type GenericIdentification struct {
	Identification string `json:"identification,omitempty"`
	SchemeName     string `json:"scheme_name,omitempty"`
}

type FinancialInstitution struct {
	BIC  string `json:"bic_fi,omitempty"`
	Name string `json:"name,omitempty"`
}

type ExchangeRate struct {
	UnitCurrency     string  `json:"unit_currency,omitempty"`
	Rate             string  `json:"exchange_rate,omitempty"`
	InstructedAmount *Amount `json:"instructed_amount,omitempty"`
}

type AccountResponse struct {
	UID             string            `json:"uid"`
	AccountID       AccountIdentifier `json:"account_id"`
	Name            string            `json:"name,omitempty"`
	Currency        string            `json:"currency,omitempty"`
	CashAccountType string            `json:"cash_account_type,omitempty"`
}

type TransactionsResponse struct {
	Transactions []TransactionEntry `json:"transactions"`
	Continuation string             `json:"continuation_key,omitempty"`
}

type TransactionEntry struct {
	EntryReference                          string                  `json:"entry_reference,omitempty"`
	TransactionID                           string                  `json:"transaction_id"`
	Status                                  string                  `json:"status,omitempty"`
	BookingDate                             string                  `json:"booking_date"`
	ValueDate                               string                  `json:"value_date,omitempty"`
	TransactionDate                         string                  `json:"transaction_date,omitempty"`
	TransactionAmount                       Amount                  `json:"transaction_amount"`
	CreditDebitIndicator                    string                  `json:"credit_debit_indicator"`
	BalanceAfterTransaction                 *Amount                 `json:"balance_after_transaction,omitempty"`
	BankTransactionCode                     *BankTransactionCode    `json:"bank_transaction_code,omitempty"`
	MerchantCategoryCode                    string                  `json:"merchant_category_code,omitempty"`
	Debtor                                  *Party                  `json:"debtor,omitempty"`
	DebtorAccount                           *AccountIdentifier      `json:"debtor_account,omitempty"`
	DebtorAccountAdditionalIdentification   []GenericIdentification `json:"debtor_account_additional_identification,omitempty"`
	DebtorAgent                             *FinancialInstitution   `json:"debtor_agent,omitempty"`
	Creditor                                *Party                  `json:"creditor,omitempty"`
	CreditorAccount                         *AccountIdentifier      `json:"creditor_account,omitempty"`
	CreditorAccountAdditionalIdentification []GenericIdentification `json:"creditor_account_additional_identification,omitempty"`
	CreditorAgent                           *FinancialInstitution   `json:"creditor_agent,omitempty"`
	ReferenceNumber                         string                  `json:"reference_number,omitempty"`
	ReferenceNumberSchema                   string                  `json:"reference_number_schema,omitempty"`
	RemittanceInfo                          FlexString              `json:"remittance_information,omitempty"`
	RemittanceLines                         RemittanceLines         `json:"-"`
	ExchangeRate                            *ExchangeRate           `json:"exchange_rate,omitempty"`
	Note                                    string                  `json:"note,omitempty"`
	Raw                                     json.RawMessage         `json:"-"`
}

func (e *TransactionEntry) UnmarshalJSON(data []byte) error {
	type bankFields TransactionEntry
	var decoded bankFields
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var remittance struct {
		Lines RemittanceLines `json:"remittance_information"`
	}
	if err := json.Unmarshal(data, &remittance); err != nil {
		return err
	}
	*e = TransactionEntry(decoded)
	e.RemittanceLines = remittance.Lines
	e.Raw = slices.Clone(data)
	return nil
}

type BankTransactionCode struct {
	Code        string `json:"code,omitempty"`
	SubCode     string `json:"sub_code,omitempty"`
	Description string `json:"description,omitempty"`
}

func (e *TransactionEntry) DebtorName() string {
	if e.Debtor != nil && e.Debtor.Name != "" {
		return e.Debtor.Name
	}
	return ""
}

func (e *TransactionEntry) CreditorName() string {
	if e.Creditor != nil && e.Creditor.Name != "" {
		return e.Creditor.Name
	}
	return ""
}

type Party struct {
	Name string `json:"name,omitempty"`
}

type FlexString string

func (f *FlexString) UnmarshalJSON(data []byte) error {
	var lines RemittanceLines
	if err := lines.UnmarshalJSON(data); err != nil {
		return err
	}
	*f = FlexString(strings.Join(lines, " | "))
	return nil
}

type RemittanceLines []string

func (r *RemittanceLines) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}

	var line string
	if err := json.Unmarshal(data, &line); err == nil {
		*r = RemittanceLines{line}
		return nil
	}

	var lines []string
	if err := json.Unmarshal(data, &lines); err == nil {
		*r = lines
		return nil
	}

	return fmt.Errorf("remittance information must be a string or an array of strings: %s", data)
}

type Amount struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type BalancesResponse struct {
	Balances []BalanceEntry `json:"balances"`
}

type BalanceEntry struct {
	BalanceAmount Amount `json:"balance_amount"`
	BalanceType   string `json:"balance_type"`
}

type ASPSPEntry struct {
	Name               string   `json:"name"`
	Country            string   `json:"country"`
	Logo               string   `json:"logo,omitempty"`
	BIC                string   `json:"bic,omitempty"`
	Beta               bool     `json:"beta"`
	PSUTypes           []string `json:"psu_types"`
	RequiredPSUHeaders []string `json:"required_psu_headers,omitempty"`
}

type ListASPSPsResponse struct {
	ASPSPs []ASPSPEntry `json:"aspsps"`
}
