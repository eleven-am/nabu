package store

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/eleven-am/golem/go/golem"
)

// errFeedRowWithoutKeyset is returned when a feed row lacks the date or ID its cursor needs.
var errFeedRowWithoutKeyset = errors.New("transaction feed row is missing its date or id")

// feedKeyset is a position in the transaction feed, which is ordered by date and then ID, both
// descending: the date and ID of the last event returned.
type feedKeyset struct {
	date golem.Date
	id   golem.UUID
}

// feedKeysetWire is the JSON form of a feed cursor.
type feedKeysetWire struct {
	Date string `json:"date"`
	ID   string `json:"id"`
}

// feedKeysetOf reads the position of an event row, failing with errFeedRowWithoutKeyset when its date
// or ID was not selected.
func feedKeysetOf(row golem.Row[Event]) (feedKeyset, error) {
	date, hasDate := golem.Value(row, Events.Date).Get()
	id, hasID := golem.Value(row, Events.ID).Get()
	if !hasDate || !hasID {
		return feedKeyset{}, errFeedRowWithoutKeyset
	}
	return feedKeyset{date: date, id: id}, nil
}

// encode returns the cursor text for the position.
func (keyset feedKeyset) encode() ([]byte, error) {
	return json.Marshal(feedKeysetWire{Date: keyset.date.String(), ID: keyset.id.String()})
}

var refuseInvalidFeedCursor = refusal{"INVALID_CURSOR", feedOperation, "after", "cursor must be the next_cursor of a previous page"}.err

// decodeFeedKeyset parses a feed cursor. An empty state returns no position, meaning the start of the
// feed; malformed state is refused with INVALID_CURSOR.
func decodeFeedKeyset(state []byte) (*feedKeyset, error) {
	if len(state) == 0 {
		return nil, nil
	}
	var wire feedKeysetWire
	if err := json.Unmarshal(state, &wire); err != nil {
		return nil, refuseInvalidFeedCursor(err)
	}
	date, err := golem.ParseDate(wire.Date)
	if err != nil {
		return nil, refuseInvalidFeedCursor(err)
	}
	id, err := golem.ParseUUID(wire.ID)
	if err != nil {
		return nil, refuseInvalidFeedCursor(err)
	}
	return &feedKeyset{date: date, id: id}, nil
}

// sharesDate matches events on the position's date.
func (keyset feedKeyset) sharesDate() golem.Predicate[Event] {
	return Events.Date.Eq(keyset.date)
}

// isBeforeDate matches events dated earlier than the position's date.
func (keyset feedKeyset) isBeforeDate() golem.Predicate[Event] {
	return Events.Date.LT(keyset.date)
}

// dropSeen keeps the rows of sharingDate whose ID sorts before the position's ID, which are the ones
// not yet returned.
func (keyset feedKeyset) dropSeen(sharingDate []golem.Row[Event]) []golem.Row[Event] {
	unseen := make([]golem.Row[Event], 0, len(sharingDate))
	for _, row := range sharingDate {
		if id, ok := golem.Value(row, Events.ID).Get(); ok && bytes.Compare(id[:], keyset.id[:]) < 0 {
			unseen = append(unseen, row)
		}
	}
	return unseen
}
