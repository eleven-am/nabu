package ledger

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// PaymentProcessor is a payment intermediary such as a wallet or card acquirer, with its website.
type PaymentProcessor struct {
	Name    string `json:"name"`
	Website string `json:"website"`
}

type paymentIntermediaries struct {
	Processors      []PaymentProcessor `json:"processors"`
	GatewayWebsites []string           `json:"gatewayWebsites"`
}

//go:embed payment_processors.json
var paymentIntermediariesData []byte

var payments = mustParsePaymentIntermediaries(paymentIntermediariesData)

func mustParsePaymentIntermediaries(data []byte) paymentIntermediaries {
	parsed, err := parsePaymentIntermediaries(data)
	if err != nil {
		panic(fmt.Sprintf("ledger: payment_processors.json: %v", err))
	}
	return parsed
}

func parsePaymentIntermediaries(data []byte) (paymentIntermediaries, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var parsed paymentIntermediaries
	if err := decoder.Decode(&parsed); err != nil {
		return paymentIntermediaries{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return paymentIntermediaries{}, errors.New("content follows the JSON value")
	}
	for _, processor := range parsed.Processors {
		if NameKey(processor.Name) == "" || processor.Website == "" {
			return paymentIntermediaries{}, fmt.Errorf("processor %+v needs a name and a website", processor)
		}
	}
	if slices.Contains(parsed.GatewayWebsites, "") {
		return paymentIntermediaries{}, errors.New("a gateway website is empty")
	}
	return parsed, nil
}

// PaymentProcessors returns a copy of the known payment processors.
func PaymentProcessors() []PaymentProcessor {
	return slices.Clone(payments.Processors)
}

// PaymentWebsites returns the websites of every known processor and gateway.
func PaymentWebsites() []string {
	websites := slices.Clone(payments.GatewayWebsites)
	for _, processor := range payments.Processors {
		websites = append(websites, processor.Website)
	}
	return websites
}

// IsPaymentProcessor reports whether name is a known payment processor, ignoring case and punctuation.
func IsPaymentProcessor(name string) bool {
	_, known := paymentProcessorNamed(name)
	return known
}

// PaymentProcessorWebsite returns the website of the processor called name, and false when it is not known.
func PaymentProcessorWebsite(name string) (string, bool) {
	processor, known := paymentProcessorNamed(name)
	return processor.Website, known
}

func paymentProcessorNamed(name string) (PaymentProcessor, bool) {
	key := NameKey(name)
	at := slices.IndexFunc(payments.Processors, func(processor PaymentProcessor) bool { return NameKey(processor.Name) == key })
	if key == "" || at == -1 {
		return PaymentProcessor{}, false
	}
	return payments.Processors[at], true
}

func mentionsPaymentProcessor(text string) bool {
	return slices.ContainsFunc(strings.Fields(text), IsPaymentProcessor)
}

func isProcessorDescriptor(text string) bool {
	processor, payee, found := strings.Cut(text, "*")
	return found && mentionsPaymentProcessor(processor) && namesSomething(strings.Fields(strings.ReplaceAll(payee, "*", " ")))
}
