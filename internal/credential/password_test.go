package credential

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const testCost = 10

func newTestVerifier(t *testing.T, cost int) *PasswordVerifier {
	t.Helper()
	verifier, err := NewPasswordVerifier(cost)
	if err != nil {
		t.Fatalf("NewPasswordVerifier: %v", err)
	}
	return verifier
}

func TestPasswordRoundTrip(t *testing.T) {
	verifier := newTestVerifier(t, bcrypt.MinCost)

	hash, err := verifier.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !verifier.Verify(hash, true, "correct horse battery") {
		t.Fatal("correct password was refused")
	}
}

func TestPasswordWrongPasswordRefused(t *testing.T) {
	verifier := newTestVerifier(t, bcrypt.MinCost)
	hash, err := verifier.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if verifier.Verify(hash, true, "wrong horse battery") {
		t.Fatal("wrong password was accepted")
	}
}

func TestPasswordUnknownUserRefusedEvenWithMatchingDummy(t *testing.T) {
	verifier := newTestVerifier(t, bcrypt.MinCost)
	hash, err := verifier.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if verifier.Verify(hash, false, "correct horse battery") {
		t.Fatal("unknown user was accepted")
	}
}

func TestPasswordCostOutOfRangeRefused(t *testing.T) {
	for _, cost := range []int{bcrypt.MinCost - 1, bcrypt.MaxCost + 1} {
		if _, err := NewPasswordVerifier(cost); err == nil {
			t.Fatalf("cost %d was accepted", cost)
		}
	}
}

func TestPasswordUnknownUserStillRunsBcrypt(t *testing.T) {
	verifier := newTestVerifier(t, testCost)
	hash, err := verifier.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	known, unknown := fastestInterleaved(7,
		func() { verifier.Verify(hash, true, "wrong horse battery") },
		func() { verifier.Verify("", false, "wrong horse battery") })

	if unknown < known/2 {
		t.Fatalf("fastest unknown-user attempt took %v against %v for a known user", unknown, known)
	}
}

func fastestInterleaved(samples int, first, second func()) (time.Duration, time.Duration) {
	fastestFirst, fastestSecond := time.Duration(1<<62), time.Duration(1<<62)
	for range samples {
		fastestFirst = min(fastestFirst, timeOf(first))
		fastestSecond = min(fastestSecond, timeOf(second))
	}
	return fastestFirst, fastestSecond
}

func timeOf(run func()) time.Duration {
	start := time.Now()
	run()
	return time.Since(start)
}

func TestPasswordTooLongNeverVerifies(t *testing.T) {
	verifier := newTestVerifier(t, bcrypt.MinCost)
	hash, err := verifier.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	if verifier.Verify(hash, true, strings.Repeat("a", 100)) {
		t.Fatal("over-long password was accepted")
	}
}
