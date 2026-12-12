package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

type eventFace struct {
	eventID      golem.UUID
	userID       golem.UUID
	accountID    golem.UUID
	payeeKey     string
	date         golem.Date
	record       ledger.Record
	merchantCode string
}

func (face eventFace) bankName() string {
	return ledger.PayeeNameOf(face.record)
}

func (face eventFace) lookupDescriptor() string {
	return ledger.DescriptorText(face.record)
}

func (face eventFace) owner() payeeOwner {
	return payeeOwner{userID: face.userID, key: face.payeeKey}
}

func eventFacesOf(ctx context.Context, system System[Principal], options ...golem.ReadOption[Event]) ([]eventFace, error) {
	rows, err := system.Events.FindMany(ctx, append(options,
		Events.Select(Events.ID, Events.UserID, Events.AccountID, Events.PayeeKey, Events.Date, Events.FaceRecordID))...)
	if err != nil {
		return nil, err
	}
	faces := make([]eventFace, len(rows))
	recordIDs := make([]golem.UUID, len(rows))
	for i, row := range rows {
		fields := rowFields[Event]{row: row}
		faces[i] = eventFace{
			eventID:   required(&fields, Events.ID),
			userID:    required(&fields, Events.UserID),
			accountID: required(&fields, Events.AccountID),
			payeeKey:  required(&fields, Events.PayeeKey),
			date:      required(&fields, Events.Date),
		}
		recordIDs[i] = required(&fields, Events.FaceRecordID)
		if fields.err != nil {
			return nil, fields.err
		}
	}
	records, err := faceRecordsOf(ctx, system.Records, recordIDs)
	if err != nil {
		return nil, err
	}
	for i := range faces {
		loaded := records[recordIDs[i]]
		faces[i].record, faces[i].merchantCode = loaded.record, loaded.merchantCode
	}
	return faces, nil
}

func faceRecordsOf(ctx context.Context, reader recordReader, recordIDs []golem.UUID) (map[golem.UUID]loadedRecord, error) {
	records := make(map[golem.UUID]loadedRecord, len(recordIDs))
	for chunk := range slices.Chunk(recordIDs, payeePageSize) {
		rows, err := reader.FindMany(ctx, Records.Where(Records.ID.In(chunk...)), Records.Take(len(chunk)), Records.Select(ledgerRecordColumns...))
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			loaded, err := loadedRecordOf(row)
			if err != nil {
				return nil, err
			}
			records[loaded.id] = loaded
		}
	}
	return records, nil
}

func eventFacesByID(ctx context.Context, system System[Principal], eventIDs []golem.UUID) ([]eventFace, error) {
	return eventFacesOf(ctx, system, Events.Where(Events.ID.In(eventIDs...)), Events.Take(len(eventIDs)))
}
