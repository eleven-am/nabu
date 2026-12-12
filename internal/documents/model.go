package documents

type Generated struct {
	Day   string
	Date  string
	Banks []string
}

type Span struct {
	Text   string
	Strong bool
}

type Amount struct {
	Sign     string
	Symbol   string
	Whole    string
	Fraction string
	Incoming bool
}

type Fact struct {
	Label    string
	Value    string
	Mono     bool
	DotColor string
}

type Receipt struct {
	Generated Generated
	Eyebrow   string
	Title     string
	Logo      []byte
	Amount    Amount
	Sentence  []Span
	Facts     []Fact
}

type Tone int

const (
	Plain Tone = iota
	Incoming
	Muted
)

type Figure struct {
	Label string
	Value string
	Tone  Tone
}

type Entry struct {
	Date      string
	Name      string
	Detail    string
	Logo      []byte
	Initial   string
	Out       string
	In        string
	Uncounted bool
}

type BalancedEntry struct {
	Entry
	Balance string
}

type Balance struct {
	Date   string
	Amount string
}

type AccountStatement struct {
	Generated   Generated
	Account     string
	Period      string
	Details     []string
	Summary     []Figure
	Opening     Balance
	Lines       []BalancedEntry
	Closing     Balance
	Discrepancy []Span
}

type AllAccountsStatement struct {
	Generated Generated
	Period    string
	Details   []string
	Summary   []Figure
	Entries   []Entry
}

type Totals struct {
	Out string
	In  string
}

type Tab struct {
	Generated Generated
	Name      string
	Period    string
	Details   []string
	Summary   []Figure
	Entries   []Entry
	Total     Totals
}
