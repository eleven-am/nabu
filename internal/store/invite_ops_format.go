package store

import (
	"context"

	"github.com/eleven-am/nabu/internal/credential"
)

type InviteCodeFormatArgs struct{}

type InviteCodeFormatView struct {
	Alphabet    string `golem:"graphql=alphabet"`
	Length      int32  `golem:"graphql=length"`
	GroupLength int32  `golem:"graphql=groupLength"`
}

func InviteCodeFormat(context.Context, *Caller[Principal], InviteCodeFormatArgs) (InviteCodeFormatView, error) {
	shape := credential.InviteCodeFormat()
	return InviteCodeFormatView{Alphabet: shape.Alphabet, Length: int32(shape.Length), GroupLength: int32(shape.GroupLength)}, nil
}
