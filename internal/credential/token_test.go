package credential

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	testSecret = []byte(strings.Repeat("s", 32))
	testNow    = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
)

func newTestIssuer(t *testing.T, secret []byte, now func() time.Time) *TokenIssuer {
	t.Helper()
	issuer, err := NewTokenIssuer(secret, time.Hour, now)
	if err != nil {
		t.Fatalf("NewTokenIssuer: %v", err)
	}
	return issuer
}

func fixedNow() time.Time { return testNow }

func TestTokenRoundTrip(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)

	token, err := issuer.Issue("user-1", 3)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	claims, err := issuer.Parse(token.Value)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if claims.UserID != "user-1" || claims.Version != 3 {
		t.Fatalf("claims = %+v, want user-1 at version 3", claims)
	}
	want := testNow.Add(time.Hour)
	if !claims.ExpiresAt.Equal(want) || !token.ExpiresAt.Equal(want) {
		t.Fatalf("expiry = %v / %v, want %v", claims.ExpiresAt, token.ExpiresAt, want)
	}
}

func TestTokenCarriesRegisteredClaims(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	token, err := issuer.Issue("user-1", 3)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	var registered tokenClaims
	if _, _, err = jwt.NewParser().ParseUnverified(token.Value, &registered); err != nil {
		t.Fatalf("ParseUnverified: %v", err)
	}

	if registered.Version == nil || *registered.Version != 3 {
		t.Fatalf("ver claim = %v, want 3", registered.Version)
	}
	if registered.Subject != "user-1" || registered.Issuer != "nabu" ||
		!registered.IssuedAt.Equal(testNow) || !registered.ExpiresAt.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("claims = %+v", registered)
	}
}

func TestTokenExpiredRefused(t *testing.T) {
	now := testNow
	issuer := newTestIssuer(t, testSecret, func() time.Time { return now })
	token, err := issuer.Issue("user-1", 3)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	now = testNow.Add(time.Hour + time.Second)

	if _, err = issuer.Parse(token.Value); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestTokenWrongSecretRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	other := newTestIssuer(t, []byte(strings.Repeat("o", 32)), fixedNow)
	token, err := other.Issue("user-1", 0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	if _, err = issuer.Parse(token.Value); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func signedWith(t *testing.T, method jwt.SigningMethod, key any) string {
	t.Helper()
	version := int32(0)
	claims := tokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			Issuer:    "nabu",
			IssuedAt:  jwt.NewNumericDate(testNow),
			ExpiresAt: jwt.NewNumericDate(testNow.Add(time.Hour)),
		},
		Version: &version,
	}
	value, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("SignedString: %v", err)
	}
	return value
}

func TestTokenOtherAlgorithmsRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	tests := map[string]string{
		"none":  signedWith(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType),
		"HS512": signedWith(t, jwt.SigningMethodHS512, testSecret),
	}

	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := issuer.Parse(raw); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestTokenWrongIssuerRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	claims := jwt.RegisteredClaims{
		Subject:   "user-1",
		Issuer:    "someone-else",
		ExpiresAt: jwt.NewNumericDate(testNow.Add(time.Hour)),
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(testSecret)
	if err != nil {
		t.Fatalf("SignedString: %v", err)
	}

	if _, err = issuer.Parse(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestTokenMissingSubjectOrExpiryRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	tests := map[string]jwt.RegisteredClaims{
		"no subject": {Issuer: "nabu", ExpiresAt: jwt.NewNumericDate(testNow.Add(time.Hour))},
		"no expiry":  {Issuer: "nabu", Subject: "user-1"},
	}

	for name, claims := range tests {
		t.Run(name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(testSecret)
			if err != nil {
				t.Fatalf("SignedString: %v", err)
			}
			if _, err = issuer.Parse(raw); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestTokenWithoutVersionClaimRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	claims := jwt.RegisteredClaims{
		Subject:   "user-1",
		Issuer:    "nabu",
		IssuedAt:  jwt.NewNumericDate(testNow),
		ExpiresAt: jwt.NewNumericDate(testNow.Add(time.Hour)),
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(testSecret)
	if err != nil {
		t.Fatalf("SignedString: %v", err)
	}

	if _, err = issuer.Parse(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestTokenGarbageRefused(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)

	if _, err := issuer.Parse("not-a-jwt"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestTokenIssuerConfigurationValidated(t *testing.T) {
	if _, err := NewTokenIssuer([]byte(strings.Repeat("s", 31)), time.Hour, fixedNow); err == nil {
		t.Error("31-byte secret accepted")
	}
	if _, err := NewTokenIssuer(testSecret, 0, fixedNow); err == nil {
		t.Error("zero ttl accepted")
	}
	if _, err := NewTokenIssuer(testSecret, time.Hour, nil); err == nil {
		t.Error("nil clock accepted")
	}
	issuer := newTestIssuer(t, testSecret, fixedNow)
	if _, err := issuer.Issue("", 0); err == nil {
		t.Error("empty subject accepted")
	}
}

func TestTokenRenewalIsDueOncePastHalfItsLifetime(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, fixedNow)
	cases := map[string]struct {
		remaining time.Duration
		due       bool
	}{
		"freshly issued":          {remaining: time.Hour, due: false},
		"exactly at half":         {remaining: 30 * time.Minute, due: false},
		"just past half":          {remaining: 30*time.Minute - time.Second, due: true},
		"about to expire":         {remaining: time.Second, due: true},
		"already past its expiry": {remaining: -time.Minute, due: true},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if due := issuer.RenewalDue(testNow.Add(c.remaining)); due != c.due {
				t.Fatalf("RenewalDue with %v left = %v, want %v", c.remaining, due, c.due)
			}
		})
	}
}

func TestTokenReportsTheSameWholeSecondExpiryItCarries(t *testing.T) {
	issuedWithNanoseconds := testNow.Add(123456789 * time.Nanosecond)
	issuer := newTestIssuer(t, testSecret, func() time.Time { return issuedWithNanoseconds })

	token, err := issuer.Issue("user-1", 0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	claims, err := issuer.Parse(token.Value)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !token.ExpiresAt.Equal(claims.ExpiresAt) || token.ExpiresAt.Nanosecond() != 0 {
		t.Fatalf("token reports expiry %v, carries %v", token.ExpiresAt, claims.ExpiresAt)
	}
}

func TestAnExternalSessionRecordsItsSignInAndNeverOutlivesTheMaximumAge(t *testing.T) {
	now := testNow
	issuer := newTestIssuer(t, testSecret, func() time.Time { return now })
	signedInAt := now

	first, err := issuer.IssueExternalSession("user-1", 3, signedInAt, 90*time.Minute)
	if err != nil {
		t.Fatalf("IssueExternalSession: %v", err)
	}
	now = now.Add(50 * time.Minute)
	renewed, err := issuer.IssueExternalSession("user-1", 3, signedInAt, 90*time.Minute)
	if err != nil {
		t.Fatalf("IssueExternalSession: %v", err)
	}
	claims, err := issuer.Parse(renewed.Value)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if !first.ExpiresAt.Equal(signedInAt.Add(time.Hour)) {
		t.Fatalf("first session expires %s, want one hour after sign-in", first.ExpiresAt)
	}
	if !renewed.ExpiresAt.Equal(signedInAt.Add(90 * time.Minute)) {
		t.Fatalf("renewed session expires %s, want the maximum age after sign-in", renewed.ExpiresAt)
	}
	if !claims.ExternalSignInAt.Equal(signedInAt) {
		t.Fatalf("sign-in time %s, want %s", claims.ExternalSignInAt, signedInAt)
	}
}

func TestABuiltinTokenCarriesNoExternalSignIn(t *testing.T) {
	issuer := newTestIssuer(t, testSecret, func() time.Time { return testNow })
	token, err := issuer.Issue("user-1", 1)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	claims, err := issuer.Parse(token.Value)

	if err != nil || !claims.ExternalSignInAt.IsZero() {
		t.Fatalf("claims %+v, err %v", claims, err)
	}
}
