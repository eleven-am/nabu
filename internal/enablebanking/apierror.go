package enablebanking

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxErrorBodyBytes      = 4 << 10
	maxRetryAfter          = time.Hour
	maxBankLimitRetryAfter = 24 * time.Hour

	codeASPSPError              = "ASPSP_ERROR"
	codeASPSPTimeout            = "ASPSP_TIMEOUT"
	codeASPSPRateLimitExceeded  = "ASPSP_RATE_LIMIT_EXCEEDED"
	codePSUHeaderNotProvided    = "PSU_HEADER_NOT_PROVIDED"
	codeWrongTransactionsPeriod = "WRONG_TRANSACTIONS_PERIOD"
	codeWrongDateInterval       = "WRONG_DATE_INTERVAL"
	codeExpiredSession          = "EXPIRED_SESSION"
	codeRevokedSession          = "REVOKED_SESSION"
	codeClosedSession           = "CLOSED_SESSION"
	codeSessionDoesNotExist     = "SESSION_DOES_NOT_EXIST"
)

type APIError struct {
	Status     int
	RetryAfter time.Duration
	Code       string
	body       []byte
}

func newAPIError(status int, header http.Header, body []byte, now time.Time) *APIError {
	code := errorCodeOf(body)
	return &APIError{
		Status:     status,
		RetryAfter: parseRetryAfter(header.Get("Retry-After"), now, retryAfterCeilingOf(code)),
		Code:       code,
		body:       body,
	}
}

func retryAfterCeilingOf(code string) time.Duration {
	if code == codeASPSPRateLimitExceeded {
		return maxBankLimitRetryAfter
	}
	return maxRetryAfter
}

func errorCodeOf(body []byte) string {
	var response struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil {
		return ""
	}
	return strings.TrimSpace(response.Error)
}

func (e *APIError) Error() string {
	return fmt.Sprintf("enable banking API error: status %d", e.Status)
}

func (e *APIError) Body() string {
	return string(e.body)
}

func (e *APIError) Retryable() bool {
	return e.Status >= http.StatusInternalServerError || e.Code == codeASPSPError || e.Code == codeASPSPTimeout
}

func (e *APIError) PeriodRefused() bool {
	return e.Code == codeWrongTransactionsPeriod || e.Code == codeWrongDateInterval
}

func (e *APIError) AccessDenied() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

func (e *APIError) SessionEnded() bool {
	switch e.Code {
	case codeExpiredSession, codeRevokedSession, codeClosedSession, codeSessionDoesNotExist:
		return true
	default:
		return false
	}
}

func (e *APIError) BankLimitReached() bool {
	return e.Code == codeASPSPRateLimitExceeded
}

func (e *APIError) PSUHeadersIncomplete() bool {
	return e.Code == codePSUHeaderNotProvided
}

func (e *APIError) RateLimited() bool {
	return e.Status == http.StatusTooManyRequests
}

func parseRetryAfter(value string, now time.Time, ceiling time.Duration) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return capRetryAfter(seconds, time.Second, ceiling)
	}
	if at, err := http.ParseTime(value); err == nil {
		return capRetryAfter(int64(at.Sub(now)), 1, ceiling)
	}
	return 0
}

func capRetryAfter(amount int64, unit, ceiling time.Duration) time.Duration {
	if amount <= 0 {
		return 0
	}
	if amount > int64(ceiling/unit) {
		return ceiling
	}
	return time.Duration(amount) * unit
}
