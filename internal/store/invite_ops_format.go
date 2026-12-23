package store

import (
	"context"

	"github.com/eleven-am/nabu/internal/credential"
)

// InviteCodeFormatArgs is the (empty) argument set of the InviteCodeFormat query.
type InviteCodeFormatArgs struct{}

// InviteCodeFormatView describes the shape of invite codes so clients can format and
// validate what a user types: the permitted alphabet, the total code length and the
// length of each dash-separated group.
type InviteCodeFormatView struct {
	Alphabet    string `golem:"graphql=alphabet"`
	Length      int32  `golem:"graphql=length"`
	GroupLength int32  `golem:"graphql=groupLength"`
}

// InviteCodeFormat returns the invite code shape defined by the credential package.
// Any caller may read it; it touches no storage and never fails.
func InviteCodeFormat(context.Context, *Caller[Principal], InviteCodeFormatArgs) (InviteCodeFormatView, error) {
	shape := credential.InviteCodeFormat()
	return InviteCodeFormatView{Alphabet: shape.Alphabet, Length: int32(shape.Length), GroupLength: int32(shape.GroupLength)}, nil
}
