package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

var newYearsEveLateUTC = time.Date(2026, time.December, 31, 23, 30, 0, 0, time.UTC)

func paris(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	return zone
}

func (f *fixture) recurringMonthIn(t *testing.T, user storetest.TestUser, zone string) string {
	t.Helper()
	request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/graphql", strings.NewReader(f.graphQLBody(`{ recurringView(show: all) { month } }`)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", bearer(f.jwtFor(user)))
	request.Header.Set("X-Nabu-Timezone", zone)
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	var body struct {
		Data struct {
			RecurringView struct {
				Month string `json:"month"`
			} `json:"recurringView"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodyOf(t, recorder)), &body), bodyOf(t, recorder))
	return body.Data.RecurringView.Month
}

func TestTheTimezoneHeaderSetsTheViewersMonth(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithClockStart(newYearsEveLateUTC)})
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	assert.Equal(t, "2027-01-01", f.recurringMonthIn(t, alice, "Europe/Paris"))
	assert.Equal(t, "2026-12-01", f.recurringMonthIn(t, alice, "America/New_York"))
}

func TestAnInvalidTimezoneHeaderFallsBackToTheApplicationZone(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithClockStart(newYearsEveLateUTC), storetest.WithApplicationZone(paris(t))})
	alice := f.env.AddUser(t, "alice", store.RoleMember)

	for _, invalid := range []string{"Mars/Olympus", "../../etc/passwd", "Local", ""} {
		assert.Equal(t, "2027-01-01", f.recurringMonthIn(t, alice, invalid), "zone %q", invalid)
	}
}

func TestTheLiveConnectionCarriesTheTimezoneOfItsInitialisation(t *testing.T) {
	env := storetest.New(t, storetest.WithClockStart(newYearsEveLateUTC))
	initialise := httpapi.GraphQLConfig(slog.New(slog.NewTextHandler(io.Discard, nil))).WebSocketInit
	require.NotNil(t, initialise)
	dayAfter := func(payload string) string {
		t.Helper()
		ctx, err := initialise(context.Background(), json.RawMessage(payload))
		require.NoError(t, err)
		today, err := env.Deps.ViewerToday(ctx)
		require.NoError(t, err)
		return today.String()
	}

	assert.Equal(t, "2027-01-01", dayAfter(`{"timezone":"Europe/Paris"}`))
	assert.Equal(t, "2026-12-31", dayAfter(`{"timezone":"Mars/Olympus"}`))
	assert.Equal(t, "2026-12-31", dayAfter(`null`))
}

func TestADocumentIsDatedOnTheViewersDay(t *testing.T) {
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithClockStart(newYearsEveLateUTC)})
	alice := newDocumentBook(t, f, "alice")
	statementIn := func(zone string) string {
		t.Helper()
		response := f.getWithBearer(httpapi.AllAccountsStatementPath+"?from=2026-12-01&to=2026-12-31&timezone="+zone, alice.owner, nil)
		require.Equal(t, http.StatusOK, response.Code)
		return response.Body.String()
	}

	newYork := statementIn("America/New_York")
	assert.NotEqual(t, newYork, statementIn("Europe/Paris"), "Paris is already on 1 January")
	assert.Equal(t, newYork, statementIn("Mars/Olympus"), "an unknown zone falls back to the server's day")
}
